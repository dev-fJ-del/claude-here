// Package launch starts Claude Code in a folder on the current console.
//
// Security rule: the claude.exe to run is resolved to an absolute path without
// ever looking in the clicked folder. Explorer runs these commands for whatever
// folder the user right-clicks, including untrusted downloads and cloned repos,
// so the folder must never be able to supply the program that runs.
package launch

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"

	"golang.org/x/sys/windows"
)

// ErrClaudeNotFound means no usable native claude.exe was found.
var ErrClaudeNotFound = errors.New("Claude Code (claude.exe) was not found")

// NormalizeDir turns the folder argument from the registry command (which
// always ends in `\.`) into a clean absolute path and checks it is a folder.
func NormalizeDir(arg string) (string, error) {
	if arg == "" {
		return "", errors.New("no folder was given")
	}
	p := filepath.Clean(arg)
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("not an absolute folder path: %q", arg)
	}
	fi, err := os.Stat(p)
	if err != nil {
		return "", fmt.Errorf("cannot open folder %s: %w", p, err)
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("not a folder: %s", p)
	}
	return p, nil
}

// DefaultClaudePath returns where the native installer puts claude.exe.
func DefaultClaudePath() (string, error) {
	home, err := windows.KnownFolderPath(windows.FOLDERID_Profile, 0)
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "bin", "claude.exe"), nil
}

// ResolveClaude returns the claude.exe to launch: the path recorded at setup,
// else the standard native install location. It never searches PATH or the
// current directory.
func ResolveClaude(recorded string) (string, error) {
	candidates := []string{recorded}
	if def, err := DefaultClaudePath(); err == nil {
		candidates = append(candidates, def)
	}
	return firstNativeExe(candidates)
}

// FindClaudeForSetup locates claude.exe when setup runs: an explicit path if
// given, else claude.exe on PATH (absolute entries only), else the standard
// native install location. Only a native .exe is accepted, never an npm
// claude.cmd shim, which would run via cmd.exe and search the current folder.
func FindClaudeForSetup(explicit string) (string, error) {
	if explicit != "" {
		return firstNativeExe([]string{explicit})
	}
	var candidates []string
	if p, err := exec.LookPath("claude.exe"); err == nil && filepath.IsAbs(p) {
		candidates = append(candidates, p)
	}
	if def, err := DefaultClaudePath(); err == nil {
		candidates = append(candidates, def)
	}
	return firstNativeExe(candidates)
}

func firstNativeExe(candidates []string) (string, error) {
	for _, c := range candidates {
		if c == "" || !filepath.IsAbs(c) || !strings.EqualFold(filepath.Ext(c), ".exe") {
			continue
		}
		if fi, err := os.Stat(c); err == nil && fi.Mode().IsRegular() {
			return filepath.Clean(c), nil
		}
	}
	return "", ErrClaudeNotFound
}

// ChildEnv returns env with NoDefaultCurrentDirectoryInExePath=1, so programs
// Claude runs by bare name are not looked up in the current folder first.
func ChildEnv(env []string) []string {
	const name = "NoDefaultCurrentDirectoryInExePath"
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if len(kv) > len(name) && strings.EqualFold(kv[:len(name)+1], name+"=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, name+"=1")
}

// Result describes how the Claude Code process ended.
type Result struct {
	ExitCode int
	Closing  bool // the console window was being closed
}

// Run starts claude (an absolute path) in dir, attached to this console, and
// waits for it to exit.
func Run(claude, dir string, args []string) (Result, error) {
	if !filepath.IsAbs(claude) {
		return Result{}, fmt.Errorf("refusing to run a relative path: %q", claude)
	}
	cmd := exec.Command(claude, args...)
	cmd.Dir = dir // set as a process attribute; the folder never appears in a command line
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = ChildEnv(os.Environ())

	// Claude shares this console, so Ctrl+C and Ctrl+Break reach both
	// processes. Catching them here (instead of SetConsoleCtrlHandler(NULL,
	// TRUE) or signal.Ignore, which the child would inherit) keeps this
	// process alive while Claude decides what they mean. Close, logoff and
	// shutdown arrive as SIGTERM.
	sig := make(chan os.Signal, 4)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)
	var closing atomic.Bool
	go func() {
		for s := range sig {
			if s == syscall.SIGTERM {
				closing.Store(true)
			}
		}
	}()

	if err := cmd.Start(); err != nil {
		return Result{}, err
	}
	err := cmd.Wait()
	res := Result{Closing: closing.Load()}
	var ee *exec.ExitError
	switch {
	case errors.As(err, &ee):
		res.ExitCode = ee.ExitCode()
	case err != nil:
		return res, err
	}
	return res, nil
}

// ShouldPause reports whether to keep the window open after Claude exits so
// the user can read what happened.
func ShouldPause(r Result) bool { return !r.Closing && r.ExitCode != 0 }
