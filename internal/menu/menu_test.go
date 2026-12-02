package menu

import (
	"fmt"
	"os"
	"sort"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

// scratch returns a store rooted at a throwaway HKCU key that is deleted after the test.
func scratch(t *testing.T) Store {
	t.Helper()
	prefix := fmt.Sprintf(`Software\claude-here-test-%d-%d`, os.Getpid(), time.Now().UnixNano())
	t.Cleanup(func() {
		if err := deleteTree(registry.CURRENT_USER, prefix); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	return Store{Root: registry.CURRENT_USER, Prefix: prefix}
}

func all(on bool) map[string]bool {
	m := map[string]bool{}
	for _, it := range Items {
		m[it.ID] = on
	}
	return m
}

func TestItemsOrderAndIDs(t *testing.T) {
	keys := make([]string, len(Items))
	seen := map[string]bool{}
	for i, it := range Items {
		keys[i] = it.Key
		if seen[it.ID] {
			t.Fatalf("duplicate id %q", it.ID)
		}
		seen[it.ID] = true
	}
	// Explorer orders static verbs by key name, so key order must equal menu order.
	if !sort.StringsAreSorted(keys) {
		t.Fatalf("keys not in menu order: %v", keys)
	}
	if it, _ := ItemByID("init"); it.OnDrive {
		t.Fatal("init must never be offered on drives")
	}
}

func TestCommand(t *testing.T) {
	exe := `C:\Users\A B\AppData\Local\Programs\claude-here\claude-here.exe`
	open, _ := ItemByID("open")
	cases := map[string]string{
		"folder":     `"` + exe + `" launch open "%1\."`,
		"background": `"` + exe + `" launch open "%V\."`,
		"drive":      `"` + exe + `" launch open "%1\."`,
	}
	for _, loc := range Locations {
		if got := Command(exe, open, loc); got != cases[loc.Name] {
			t.Errorf("%s: got %s, want %s", loc.Name, got, cases[loc.Name])
		}
	}
}

func TestApplyReadRemove(t *testing.T) {
	s := scratch(t)
	exe := `C:\x\claude-here.exe`
	icon := `C:\y\claude.exe,0`

	if err := s.Apply(exe, icon, all(true)); err != nil {
		t.Fatal(err)
	}
	states, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	// 4 items x 3 locations, minus init on drives.
	if len(states) != 11 {
		t.Fatalf("got %d verb states, want 11", len(states))
	}
	for _, st := range states {
		if !st.Present {
			t.Fatalf("%s/%s missing", st.Item.ID, st.Location.Name)
		}
		e := st.Entry
		if e.Label != st.Item.Label || e.Icon != icon || e.Command != Command(exe, st.Item, st.Location) {
			t.Errorf("%s/%s: unexpected entry %+v", st.Item.ID, st.Location.Name, e)
		}
		wantMulti := ""
		if st.Location.SingleOnly {
			wantMulti = "Single"
		}
		if e.MultiSelect != wantMulti {
			t.Errorf("%s/%s: MultiSelectModel %q, want %q", st.Item.ID, st.Location.Name, e.MultiSelect, wantMulti)
		}
	}
	init, _ := ItemByID("init")
	if _, ok, _ := s.readVerb(s.VerbPath(init, Locations[2])); ok {
		t.Fatal("init was written on drives")
	}

	// Turning items off removes them everywhere; applying again is idempotent.
	want := map[string]bool{"open": true, "resume": false, "continue": true, "init": false}
	for i := 0; i < 2; i++ {
		if err := s.Apply(exe, icon, want); err != nil {
			t.Fatal(err)
		}
	}
	states, _ = s.Read()
	got := Enabled(states)
	for id, on := range want {
		if got[id] != on {
			t.Errorf("%s: enabled=%v, want %v", id, got[id], on)
		}
	}

	if err := s.SaveConfig(Config{ClaudePath: `C:\c\claude.exe`, Icon: "claude"}); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteAppsEntry(AppsEntry{Exe: exe, InstallDir: `C:\x`, Version: "test", SizeKB: 1}); err != nil {
		t.Fatal(err)
	}
	if !s.HasAppsEntry() {
		t.Fatal("apps entry missing")
	}
	if v := s.InstalledVersion(); v != "test" {
		t.Errorf("InstalledVersion = %q, want %q", v, "test")
	}

	if err := s.RemoveAll(); err != nil {
		t.Fatal(err)
	}
	for _, p := range s.OwnedKeys() {
		if k, err := registry.OpenKey(s.Root, p, registry.QUERY_VALUE); err == nil {
			k.Close()
			t.Errorf("key still present after RemoveAll: %s", p)
		}
	}
	if _, ok, _ := s.LoadConfig(); ok {
		t.Error("config still present after RemoveAll")
	}
	if v := s.InstalledVersion(); v != "" {
		t.Errorf("InstalledVersion after RemoveAll = %q, want empty", v)
	}
}

func TestApplyRepairsPartialState(t *testing.T) {
	s := scratch(t)
	exe, icon := `C:\x\claude-here.exe`, `C:\y\claude.exe,0`
	if err := s.Apply(exe, icon, all(true)); err != nil {
		t.Fatal(err)
	}
	open, _ := ItemByID("open")
	if err := deleteTree(s.Root, s.VerbPath(open, Locations[1])); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(exe, icon, all(true)); err != nil {
		t.Fatal(err)
	}
	states, _ := s.Read()
	for _, st := range states {
		if !st.Present {
			t.Errorf("%s/%s not repaired", st.Item.ID, st.Location.Name)
		}
	}
}
