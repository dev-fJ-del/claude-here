package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"

	"github.com/dev-fJ-del/claude-here/internal/menu"
	"github.com/dev-fJ-del/claude-here/internal/setup"
)

func scratchStore(t *testing.T) menu.Store {
	t.Helper()
	prefix := fmt.Sprintf(`Software\claude-here-test-%d-%d`, os.Getpid(), time.Now().UnixNano())
	t.Cleanup(func() { deleteTree(t, prefix) })
	return menu.Store{Root: registry.CURRENT_USER, Prefix: prefix}
}

func deleteTree(t *testing.T, path string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return
	}
	names, _ := k.ReadSubKeyNames(-1)
	k.Close()
	for _, n := range names {
		deleteTree(t, path+`\`+n)
	}
	if err := registry.DeleteKey(registry.CURRENT_USER, path); err != nil {
		t.Errorf("cleanup %s: %v", path, err)
	}
}

func hasProblem(problems []string, substr string) bool {
	for _, p := range problems {
		if strings.Contains(p, substr) {
			return true
		}
	}
	return false
}

func TestDiagnose(t *testing.T) {
	s := scratchStore(t)
	exe := filepath.Join(t.TempDir(), "claude-here.exe")
	claude := filepath.Join(t.TempDir(), "claude.exe")
	for _, p := range []string{exe, claude} {
		if err := os.WriteFile(p, []byte("MZ"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	all := map[string]bool{"open": true, "resume": true, "continue": true, "init": true}

	// Nothing installed: nothing to complain about.
	if _, problems, err := diagnose(s, exe); err != nil || len(problems) != 0 {
		t.Fatalf("empty install: %v, %v", problems, err)
	}

	// Healthy install.
	if err := s.Apply(exe, claude+",0", all); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveConfig(menu.Config{ClaudePath: claude, Icon: "claude"}); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteAppsEntry(menu.AppsEntry{Exe: exe, InstallDir: filepath.Dir(exe), Version: "t"}); err != nil {
		t.Fatal(err)
	}
	if _, problems, err := diagnose(s, exe); err != nil || len(problems) != 0 {
		t.Fatalf("healthy install reported problems: %v, %v", problems, err)
	}

	// Installed exe deleted by hand: the menu is dead and status must say so.
	if err := os.Remove(exe); err != nil {
		t.Fatal(err)
	}
	if _, problems, _ := diagnose(s, exe); !hasProblem(problems, "claude-here.exe is missing") {
		t.Errorf("missing exe not reported: %v", problems)
	}

	// Entries pointing at another program, and a partly installed item.
	if err := s.Apply(`C:\elsewhere\claude-here.exe`, claude+",0", map[string]bool{"open": true}); err != nil {
		t.Fatal(err)
	}
	open, _ := menu.ItemByID("open")
	if err := registry.DeleteKey(s.Root, s.VerbPath(open, menu.Locations[1])+`\command`); err != nil {
		t.Fatal(err)
	}
	if err := registry.DeleteKey(s.Root, s.VerbPath(open, menu.Locations[1])); err != nil {
		t.Fatal(err)
	}
	_, problems, _ := diagnose(s, exe)
	if !hasProblem(problems, "points to a different program") || !hasProblem(problems, "only partly installed") {
		t.Errorf("outdated/partial entries not reported: %v", problems)
	}
}

// The installed exe's own version wins over the recorded one, which a setup
// that failed after replacing the exe leaves stale.
func TestInstalledVersionPrefersExe(t *testing.T) {
	s := scratchStore(t)
	exe := `C:\nowhere\claude-here.exe`
	if err := s.WriteAppsEntry(menu.AppsEntry{Exe: exe, InstallDir: filepath.Dir(exe), Version: "v0.2.0"}); err != nil {
		t.Fatal(err)
	}
	old := productVersion
	t.Cleanup(func() { productVersion = old })

	productVersion = func(string) (string, error) { return "0.3.0", nil }
	if v := installedVersion(s, exe); v != "0.3.0" {
		t.Errorf("exe with version info: got %q, want %q", v, "0.3.0")
	}
	productVersion = func(string) (string, error) { return "", errors.New("no version information") }
	if v := installedVersion(s, exe); v != "v0.2.0" {
		t.Errorf("exe without version info (v0.1.0): got %q, want the recorded %q", v, "v0.2.0")
	}
}

// The one-question upgrade is only for a different copy run over an install
// without flags. Modify (the installed copy), a first install and scripted
// setup behave as before.
func TestAskAnswersUpgradeGate(t *testing.T) {
	s := scratchStore(t)
	dir := t.TempDir()
	installedExe := filepath.Join(dir, "claude-here.exe")
	download := filepath.Join(t.TempDir(), "claude-here-v0.2.0-windows-amd64.exe")
	for _, p := range []string{installedExe, download} {
		if err := os.WriteFile(p, []byte("MZ"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.WriteAppsEntry(menu.AppsEntry{Exe: installedExe, InstallDir: dir, Version: "v0.1.0"}); err != nil {
		t.Fatal(err)
	}
	old := version
	version = "v0.2.0"
	t.Cleanup(func() { version = old })
	cur := map[string]bool{"open": true}

	run := func(opts setup.Options, src string, installed bool, input string) (setup.Answers, string, error) {
		t.Helper()
		var out strings.Builder
		a, err := askAnswers(bufio.NewReader(strings.NewReader(input)), &out, s, opts, src, installedExe, cur, installed, setup.IconClaude)
		return a, out.String(), err
	}
	const full = "Which menu items do you want?"

	// A download run over an install: one question, and Enter keeps everything.
	a, out, err := run(setup.Options{}, download, true, "\n")
	if err != nil || !strings.Contains(out, "Upgrade to v0.2.0") || strings.Contains(out, full) || !a.Enabled["open"] || a.Enabled["init"] {
		t.Errorf("upgrade, Enter: %+v, %v\n%s", a, err, out)
	}
	// "n" goes on to the full questions.
	a, out, err = run(setup.Options{}, download, true, "n\nn\nn\nn\ny\n2\n")
	if err != nil || !strings.Contains(out, full) || a.Enabled["open"] || !a.Enabled["init"] || a.Icon != setup.IconNeutral {
		t.Errorf("upgrade, n: %+v, %v\n%s", a, err, out)
	}
	// The installed copy itself, as Settings > Apps > Modify runs it: full questions only.
	_, out, err = run(setup.Options{}, installedExe, true, "\n\n\n\n\n")
	if err != nil || strings.Contains(out, "Upgrade") || !strings.Contains(out, full) {
		t.Errorf("modify: %v\n%s", err, out)
	}
	// First install (no trace of one anywhere): full questions only.
	var first strings.Builder
	a, err = askAnswers(bufio.NewReader(strings.NewReader("\n\n\n\n\n")), &first, scratchStore(t), setup.Options{}, download,
		filepath.Join(t.TempDir(), "claude-here.exe"), nil, false, "")
	if err != nil || strings.Contains(first.String(), "Upgrade") || !strings.Contains(first.String(), full) || !a.Enabled["init"] {
		t.Errorf("first install: %+v, %v\n%s", a, err, first.String())
	}
	// Scripted: no questions at all, even over an install.
	opts, err := setup.ParseFlags([]string{"-init=on"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	a, out, err = run(opts, download, true, "")
	if err != nil || out != "" || !a.Enabled["open"] || !a.Enabled["init"] {
		t.Errorf("scripted: %+v, %v\n%q", a, err, out)
	}
	// "n", then input ends during the full questions: cancelled.
	if _, out, err = run(setup.Options{}, download, true, "n\n"); !errors.Is(err, setup.ErrAborted) || !strings.Contains(out, full) {
		t.Errorf("n then end of input: %v\n%s", err, out)
	}
	// No saved icon (settings removed by hand): an upgrade goes straight to
	// the full questions, since "keep" can't keep the icon.
	var b strings.Builder
	if _, err := askAnswers(bufio.NewReader(strings.NewReader("\n\n\n\n\n")), &b, s, setup.Options{}, download, installedExe, cur, true, ""); err != nil ||
		strings.Contains(b.String(), "Upgrade") || !strings.Contains(b.String(), full) {
		t.Errorf("unknown icon: %v\n%s", err, b.String())
	}

	// Installed copy deleted by hand: still an install, so still one question.
	if err := os.Remove(installedExe); err != nil {
		t.Fatal(err)
	}
	if _, out, err = run(setup.Options{}, download, true, "\n"); err != nil || !strings.Contains(out, "Upgrade to v0.2.0") {
		t.Errorf("installed exe missing: %v\n%s", err, out)
	}

	// Downgrade: Enter and "n" both cancel, without the full questions.
	if err := s.WriteAppsEntry(menu.AppsEntry{Exe: installedExe, InstallDir: dir, Version: "v0.3.0"}); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{"\n", "n\n"} {
		_, out, err = run(setup.Options{}, download, true, input)
		if !errors.Is(err, setup.ErrAborted) || !strings.Contains(out, "older version") || strings.Contains(out, full) {
			t.Errorf("downgrade, %q: %v\n%s", input, err, out)
		}
	}

	// Only the Settings > Apps entry is left (no settings, no menu items): a
	// downgrade is still caught, and "y" goes on to first-install questions.
	only := func(input string) (setup.Answers, string, error) {
		var b strings.Builder
		a, err := askAnswers(bufio.NewReader(strings.NewReader(input)), &b, s, setup.Options{}, download, installedExe, nil, false, "")
		return a, b.String(), err
	}
	if _, out, err := only("\n"); !errors.Is(err, setup.ErrAborted) || !strings.Contains(out, "older version") || strings.Contains(out, full) {
		t.Errorf("apps entry only, downgrade: %v\n%s", err, out)
	}
	if a, out, err := only("y\n\n\n\n\n\n"); err != nil || !strings.Contains(out, full) || !a.Enabled["init"] {
		t.Errorf("apps entry only, downgrade accepted: %+v, %v\n%s", a, err, out)
	}

	// Only the installed exe is left (no registry entries at all): its own
	// version still catches a downgrade.
	exeOnly := filepath.Join(t.TempDir(), "claude-here.exe")
	if err := os.WriteFile(exeOnly, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	oldPV := productVersion
	t.Cleanup(func() { productVersion = oldPV })
	productVersion = func(p string) (string, error) {
		if p != exeOnly {
			t.Errorf("read the version of %s, want %s", p, exeOnly)
		}
		return "0.3.0", nil
	}
	var eo strings.Builder
	_, err = askAnswers(bufio.NewReader(strings.NewReader("\n")), &eo, scratchStore(t), setup.Options{}, download, exeOnly, nil, false, "")
	if !errors.Is(err, setup.ErrAborted) || !strings.Contains(eo.String(), "v0.3.0 is installed") || strings.Contains(eo.String(), full) {
		t.Errorf("exe only, downgrade: %v\n%s", err, eo.String())
	}
}
