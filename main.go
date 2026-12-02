// Command claude-here adds "Open / Resume / Continue / Init with Claude Code"
// to the Windows Explorer right-click menu.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"

	"github.com/dev-fJ-del/claude-here/internal/install"
	"github.com/dev-fJ-del/claude-here/internal/launch"
	"github.com/dev-fJ-del/claude-here/internal/menu"
	"github.com/dev-fJ-del/claude-here/internal/setup"
	"github.com/dev-fJ-del/claude-here/internal/winapi"
	"github.com/dev-fJ-del/claude-here/internal/winres"
)

// version is set at release build time with -ldflags "-X main.version=...".
var version = "dev"

const setupURL = "https://code.claude.com/docs/en/setup"

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	if len(args) == 0 {
		return cmdSetup(nil)
	}
	switch args[0] {
	case "setup":
		return cmdSetup(args[1:])
	case "launch":
		return cmdLaunch(args[1:])
	case "status":
		return cmdStatus()
	case "uninstall":
		return cmdUninstall()
	case "version", "--version", "-version":
		fmt.Println("claude-here", version)
		return 0
	case "help", "-h", "--help", "-help", "/?":
		usage(os.Stdout)
		return 0
	}
	fmt.Fprintf(os.Stderr, "claude-here: unknown command %q\n\n", args[0])
	usage(os.Stderr)
	return 2
}

func usage(w io.Writer) {
	fmt.Fprint(w, `claude-here: Explorer right-click menu for Claude Code (unofficial)

Usage:
  claude-here                 same as "setup" (what double-clicking does)
  claude-here setup [flags]   choose which menu items to install; re-run to change
  claude-here status          show what is installed and check for problems
  claude-here uninstall       remove all menu items and the installed copy
  claude-here version

Setup flags. With none, setup asks; with any (including -claude-path), it
asks nothing and keeps current settings for the ones left out:
  -open=on|off  -resume=on|off  -continue=on|off  -init=on|off
  -icon=claude|neutral        -claude-path=C:\path\to\claude.exe

Menu items appear on folders, the empty space in a folder, and drives.
On Windows 11 they are under "Show more options" (or Shift + right-click).
`)
}

// pauseIfOwnConsole keeps a window that would vanish on exit open (for
// example after double-clicking the exe) so its output can be read.
func pauseIfOwnConsole() {
	if winapi.OwnsConsole() {
		winapi.WaitForKey("\nPress any key to close...")
	}
}

func cmdSetup(args []string) int {
	opts, err := setup.ParseFlags(args, os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "claude-here:", err)
		return 2
	}
	if !opts.Scripted() {
		defer pauseIfOwnConsole()
	}
	store := menu.Default()

	cfg, haveCfg, err := store.LoadConfig()
	if err != nil {
		return fail("reading settings: %v", err)
	}
	states, err := store.Read()
	if err != nil {
		return fail("reading menu entries: %v", err)
	}
	current := menu.Enabled(states)
	installed := haveCfg || len(current) > 0

	claude, err := launch.FindClaudeForSetup(opts.ClaudePath, cfg.ClaudePath)
	if err != nil {
		return fail("%v.\nInstall Claude Code first (%s), or pass -claude-path=C:\\path\\to\\claude.exe", err, setupURL)
	}
	fmt.Printf("claude-here %s (unofficial; not affiliated with Anthropic)\n", version)
	fmt.Printf("Claude Code: %s\n", claude)

	src, err := os.Executable()
	if err != nil {
		return fail("finding this program: %v", err)
	}
	dir, err := install.Dir()
	if err != nil {
		return fail("finding install folder: %v", err)
	}

	if !opts.Scripted() {
		fmt.Println()
	}
	in := bufio.NewReader(os.Stdin)
	answers, err := askAnswers(in, os.Stdout, store, opts, src, filepath.Join(dir, install.ExeName), current, installed, cfg.Icon)
	if err != nil {
		if errors.Is(err, setup.ErrAborted) {
			fmt.Fprintln(os.Stderr, "\n"+err.Error())
			return 1
		}
		return fail("%v", err)
	}

	exe, err := install.Install(src, dir)
	if err != nil {
		return fail("installing to %s: %v", dir, err)
	}
	install.CleanupOld(dir)
	install.CleanupTrash(dir)

	icon, err := iconValue(answers.Icon, claude)
	if err != nil {
		return fail("%v", err)
	}
	if err := store.Apply(exe, icon, answers.Enabled); err != nil {
		return fail("writing menu entries: %v\nRun setup again to repair.", err)
	}
	if err := store.SaveConfig(menu.Config{ClaudePath: claude, Icon: answers.Icon}); err != nil {
		return fail("saving settings: %v", err)
	}
	var sizeKB uint32
	if fi, err := os.Stat(exe); err == nil {
		sizeKB = uint32(fi.Size() / 1024)
	}
	if err := store.WriteAppsEntry(menu.AppsEntry{Exe: exe, InstallDir: dir, Version: version, SizeKB: sizeKB, Icon: icon}); err != nil {
		return fail("adding Settings > Apps entry: %v", err)
	}
	winapi.NotifyAssocChanged()

	if problems := checkEntries(store, exe, icon, answers.Enabled); len(problems) > 0 {
		for _, p := range problems {
			fmt.Fprintln(os.Stderr, "problem:", p)
		}
		return fail("some menu entries were not written correctly; run setup again")
	}

	fmt.Println("\nDone. Your menu items:")
	listed := false
	for _, it := range menu.Items {
		if answers.Enabled[it.ID] {
			fmt.Println("  +", it.Label)
			listed = true
		}
	}
	if !listed {
		fmt.Println("  (none)")
	}
	fmt.Println("\nRight-click a folder (on Windows 11: Show more options, or Shift + right-click).")
	fmt.Println("To change this later: Settings > Apps > Installed apps > claude-here > Modify,")
	fmt.Printf("or run: \"%s\" setup\n", exe)
	return 0
}

// askAnswers asks the setup questions, or none in scripted mode. A different
// copy run over an existing install (usually a newly downloaded release)
// first asks one question that keeps the current choices, and confirms a
// downgrade. Any trace of an install counts, so a downgrade is caught even
// when settings are gone. Running the installed copy, as Settings > Apps >
// Modify does, always asks everything.
func askAnswers(in *bufio.Reader, out io.Writer, store menu.Store, opts setup.Options, src, installedExe string, current map[string]bool, installed bool, currentIcon string) (setup.Answers, error) {
	existing := installed || store.HasAppsEntry() || fileExists(installedExe)
	if !opts.Scripted() && existing && !install.SamePath(src, installedExe) {
		a, keep, err := setup.AskUpgrade(in, out, installedVersion(store, installedExe), version, current, currentIcon)
		if err != nil || keep {
			return a, err
		}
	}
	return setup.Ask(in, out, opts, current, installed, currentIcon)
}

// productVersion reads an exe's version; tests replace it.
var productVersion = winres.ProductVersion

// installedVersion is the installed exe's own version, or failing that (it
// is missing, or older than v0.2.0 and has no version information) the one
// the last setup recorded in Settings > Apps. The exe comes first because a
// setup that failed after replacing it leaves the recorded version behind.
func installedVersion(store menu.Store, installedExe string) string {
	if v, err := productVersion(installedExe); err == nil && v != "" {
		return v
	}
	return store.InstalledVersion()
}

func iconValue(choice, claude string) (string, error) {
	if choice == setup.IconClaude {
		return claude + ",0", nil
	}
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	return filepath.Join(sys, "cmd.exe") + ",0", nil
}

// checkEntries reads the registry back and returns any mismatches.
func checkEntries(store menu.Store, exe, icon string, enabled map[string]bool) []string {
	states, err := store.Read()
	if err != nil {
		return []string{err.Error()}
	}
	var problems []string
	for _, st := range states {
		where := st.Item.Label + " (" + st.Location.Name + ")"
		want := enabled[st.Item.ID]
		switch {
		case want && !st.Present:
			problems = append(problems, where+": missing")
		case !want && st.Present:
			problems = append(problems, where+": should have been removed")
		case want && st.Entry.Command != menu.Command(exe, st.Item, st.Location):
			problems = append(problems, where+": outdated command")
		case want && icon != "" && st.Entry.Icon != icon:
			problems = append(problems, where+": outdated icon")
		}
	}
	return problems
}

func cmdLaunch(args []string) int {
	// Always exit 0: nothing reads this exit code, and a non-zero one makes
	// Windows Terminal keep a dead tab open.
	if len(args) != 2 {
		return launchFail("usage: claude-here launch <open|resume|continue|init> <folder>")
	}
	it, ok := menu.ItemByID(args[0])
	if !ok {
		return launchFail(fmt.Sprintf("unknown menu item %q", args[0]))
	}
	dir, err := launch.NormalizeDir(args[1])
	if err != nil {
		return launchFail(err.Error())
	}
	if !it.OnDrive && launch.ResolvesToRoot(dir) {
		return launchFail(fmt.Sprintf("%q is not run on a whole drive (%s). Open a project folder instead.", it.Label, dir))
	}
	cfg, _, _ := menu.Default().LoadConfig()
	claude, err := launch.ResolveClaude(cfg.ClaudePath)
	if err != nil {
		return launchFail(fmt.Sprintf("%v.\nInstall it from %s, then run claude-here setup again.", err, setupURL))
	}
	res, err := launch.Run(claude, dir, it.Args)
	if err != nil {
		return launchFail(fmt.Sprintf("could not start Claude Code: %v", err))
	}
	if launch.ShouldPause(res) {
		fmt.Fprintf(os.Stderr, "\nClaude Code exited with code %d.\n", res.ExitCode)
		if it.ID == "continue" && res.ExitCode == 1 {
			fmt.Fprint(os.Stderr, "If this folder has no earlier chat, use \"Open with Claude Code\" to start one.\n")
		}
		winapi.WaitForKey("Press any key to close...")
	}
	return 0
}

func launchFail(msg string) int {
	fmt.Fprintln(os.Stderr, "claude-here: "+msg)
	winapi.WaitForKey("\nPress any key to close...")
	return 0
}

func cmdStatus() int {
	defer pauseIfOwnConsole()
	fmt.Println("claude-here", version)
	dir, err := install.Dir()
	if err != nil {
		return fail("finding install folder: %v", err)
	}
	report, problems, err := diagnose(menu.Default(), filepath.Join(dir, install.ExeName))
	if err != nil {
		return fail("%v", err)
	}
	fmt.Print(report)
	if len(problems) == 0 {
		fmt.Println("\nNo problems found.")
		return 0
	}
	fmt.Println("\nProblems (run claude-here setup to repair):")
	for _, p := range problems {
		fmt.Println("  -", p)
	}
	return 1
}

// diagnose describes the installation and lists everything that would stop
// the menu from working.
func diagnose(store menu.Store, exe string) (report string, problems []string, err error) {
	var b strings.Builder
	cfg, haveCfg, err := store.LoadConfig()
	if err != nil {
		return "", nil, fmt.Errorf("reading settings: %w", err)
	}
	states, err := store.Read()
	if err != nil {
		return "", nil, fmt.Errorf("reading menu entries: %w", err)
	}
	anyVerb := len(menu.Enabled(states)) > 0

	exeOK := fileExists(exe)
	fmt.Fprintf(&b, "Installed copy: %s %s\n", exe, okMark(exeOK))
	if !exeOK && (anyVerb || haveCfg) {
		problems = append(problems, "the installed claude-here.exe is missing, so the menu items cannot start")
	}
	if !haveCfg {
		fmt.Fprintln(&b, "Setup has not been run.")
	} else {
		if claude, err := launch.ResolveClaude(cfg.ClaudePath); err != nil {
			fmt.Fprintf(&b, "Claude Code:    %s (missing)\n", cfg.ClaudePath)
			problems = append(problems, "claude.exe not found: reinstall Claude Code or run setup")
		} else {
			fmt.Fprintf(&b, "Claude Code:    %s (ok)\n", claude)
		}
		fmt.Fprintf(&b, "Icon:           %s\n", cfg.Icon)
	}
	apps := store.HasAppsEntry()
	fmt.Fprintf(&b, "Settings > Apps entry: %s\n", okMark(apps))
	if !apps && (anyVerb || haveCfg) {
		problems = append(problems, "the Settings > Apps entry is missing")
	}

	fmt.Fprintln(&b, "\nMenu items:")
	for _, it := range menu.Items {
		var cols []string
		present, offered := 0, 0
		for _, st := range states {
			if st.Item.ID != it.ID {
				continue
			}
			offered++
			mark := "-"
			if st.Present {
				present++
				mark = "on"
				if st.Entry.Command != menu.Command(exe, st.Item, st.Location) {
					mark = "OUTDATED"
					problems = append(problems, fmt.Sprintf("%s (%s) points to a different program", it.Label, st.Location.Name))
				}
			}
			cols = append(cols, fmt.Sprintf("%s: %s", st.Location.Name, mark))
		}
		if present > 0 && present < offered {
			problems = append(problems, it.Label+" is only partly installed")
		}
		fmt.Fprintf(&b, "  %-26s %s\n", it.Label, strings.Join(cols, "  "))
	}
	return b.String(), problems, nil
}

func cmdUninstall() int {
	defer pauseIfOwnConsole()
	if err := menu.Default().RemoveAll(); err != nil {
		return fail("removing menu entries: %v", err)
	}
	winapi.NotifyAssocChanged()
	fmt.Println("Removed all claude-here menu items and settings.")

	dir, err := install.Dir()
	if err != nil {
		return fail("finding install folder: %v", err)
	}
	if !fileExists(dir) {
		return 0
	}
	// Don't hold the folder open as our working directory while removing it.
	_ = os.Chdir(os.TempDir())
	moved, err := install.Remove(dir)
	switch {
	case err != nil:
		fmt.Printf("Could not fully remove %s: %v\nClose any Claude windows opened from the menu, then delete it by hand.\n", dir, err)
	case moved != "":
		fmt.Printf("Deleted %s.\n(Files that were still running were moved to %s and can be deleted later.)\n", dir, moved)
	default:
		fmt.Printf("Deleted %s.\n", dir)
	}
	return 0
}

func fail(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "claude-here: "+format+"\n", a...)
	return 1
}

func okMark(ok bool) string {
	if ok {
		return "(ok)"
	}
	return "(missing)"
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
