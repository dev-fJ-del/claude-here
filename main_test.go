package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"

	"github.com/dev-fJ-del/claude-here/internal/menu"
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
