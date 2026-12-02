// Package menu defines the Explorer context-menu items and manages every
// registry entry claude-here owns. All entries live under HKEY_CURRENT_USER;
// nothing is ever written machine-wide.
package menu

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows/registry"
)

// Item is one context-menu entry.
type Item struct {
	ID      string   // stable identifier used on the command line
	Key     string   // registry verb key; Explorer orders static verbs by key name
	Label   string   // text shown in the menu
	Args    []string // arguments passed to claude.exe
	OnDrive bool     // offered when right-clicking a drive
}

// Items lists every menu item in menu order.
var Items = []Item{
	{ID: "open", Key: "ClaudeHere.1Open", Label: "Open with Claude Code", OnDrive: true},
	{ID: "resume", Key: "ClaudeHere.2Resume", Label: "Resume with Claude Code", Args: []string{"--resume"}, OnDrive: true},
	{ID: "continue", Key: "ClaudeHere.3Continue", Label: "Continue with Claude Code", Args: []string{"--continue"}, OnDrive: true},
	// Init is never offered on drives: a misclick would run an agentic /init over a whole drive.
	{ID: "init", Key: "ClaudeHere.4Init", Label: "Init with Claude Code", Args: []string{"/init"}, OnDrive: false},
}

// ItemByID returns the item with the given ID.
func ItemByID(id string) (Item, bool) {
	for _, it := range Items {
		if it.ID == id {
			return it, true
		}
	}
	return Item{}, false
}

// Location is a kind of thing the user can right-click.
type Location struct {
	Name        string
	ShellKey    string // relative to Software\Classes
	Placeholder string // Explorer's substitution for the clicked path
	SingleOnly  bool   // only offer the verb when exactly one item is selected
	Drive       bool
}

// Locations lists where items can appear.
var Locations = []Location{
	{Name: "folder", ShellKey: `Directory\shell`, Placeholder: "%1", SingleOnly: true},
	{Name: "background", ShellKey: `Directory\Background\shell`, Placeholder: "%V"},
	{Name: "drive", ShellKey: `Drive\shell`, Placeholder: "%1", SingleOnly: true, Drive: true},
}

// Offered reports whether the item is shown at the location.
func (it Item) Offered(loc Location) bool { return !loc.Drive || it.OnDrive }

// Command returns the registry command line for an item at a location.
//
// The clicked path is followed by `\.` inside the quotes. Without it a drive
// root becomes "D:\" and the final backslash escapes the closing quote, so the
// program would receive `D:"`. With it the argument is `D:\\.`, which cleans
// to `D:\`. The launcher cleans and validates the path.
func Command(exe string, it Item, loc Location) string {
	return fmt.Sprintf(`"%s" launch %s "%s\."`, exe, it.ID, loc.Placeholder)
}

const (
	classesPath   = `Software\Classes`
	configPath    = `Software\claude-here`
	uninstallPath = `Software\Microsoft\Windows\CurrentVersion\Uninstall\claude-here`
)

// Store reads and writes claude-here's registry entries.
type Store struct {
	Root registry.Key
	// Prefix is prepended to every key path. It is empty in production; tests
	// point it at a scratch key so they never touch real menu entries.
	Prefix string
}

// Default returns the production store (HKEY_CURRENT_USER, no prefix).
func Default() Store { return Store{Root: registry.CURRENT_USER} }

func (s Store) path(p string) string {
	if s.Prefix == "" {
		return p
	}
	return s.Prefix + `\` + p
}

// VerbPath returns the key path for an item at a location, relative to Root.
func (s Store) VerbPath(it Item, loc Location) string {
	return s.path(classesPath + `\` + loc.ShellKey + `\` + it.Key)
}

// Entry is what is stored for one verb.
type Entry struct {
	Label       string
	Icon        string
	MultiSelect string
	Command     string
}

// VerbState is the observed state of one item at one location.
type VerbState struct {
	Item     Item
	Location Location
	Present  bool
	Entry    Entry
}

// Apply makes the registry match the wanted items exactly: each enabled item
// is (re)written at every location it is offered in, and every other verb
// claude-here owns is removed. Running it again repairs partial state.
func (s Store) Apply(exe, icon string, enabled map[string]bool) error {
	var errs []error
	for _, it := range Items {
		for _, loc := range Locations {
			p := s.VerbPath(it, loc)
			if enabled[it.ID] && it.Offered(loc) {
				errs = append(errs, s.writeVerb(p, it, loc, exe, icon))
			} else {
				errs = append(errs, deleteTree(s.Root, p))
			}
		}
	}
	return errors.Join(errs...)
}

func (s Store) writeVerb(p string, it Item, loc Location, exe, icon string) error {
	k, _, err := registry.CreateKey(s.Root, p, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return fmt.Errorf("create %s: %w", p, err)
	}
	defer k.Close()
	if err := k.SetStringValue("MUIVerb", it.Label); err != nil {
		return err
	}
	if err := setOrDelete(k, "Icon", icon); err != nil {
		return err
	}
	multi := ""
	if loc.SingleOnly {
		multi = "Single"
	}
	if err := setOrDelete(k, "MultiSelectModel", multi); err != nil {
		return err
	}
	ck, _, err := registry.CreateKey(s.Root, p+`\command`, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("create %s\\command: %w", p, err)
	}
	defer ck.Close()
	return ck.SetStringValue("", Command(exe, it, loc))
}

func setOrDelete(k registry.Key, name, value string) error {
	if value != "" {
		return k.SetStringValue(name, value)
	}
	if err := k.DeleteValue(name); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

// Read returns the state of every item at every location where it is offered.
func (s Store) Read() ([]VerbState, error) {
	var out []VerbState
	for _, it := range Items {
		for _, loc := range Locations {
			if !it.Offered(loc) {
				continue
			}
			st := VerbState{Item: it, Location: loc}
			e, ok, err := s.readVerb(s.VerbPath(it, loc))
			if err != nil {
				return nil, err
			}
			st.Present, st.Entry = ok, e
			out = append(out, st)
		}
	}
	return out, nil
}

func (s Store) readVerb(p string) (Entry, bool, error) {
	k, err := registry.OpenKey(s.Root, p, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return Entry{}, false, nil
	}
	if err != nil {
		return Entry{}, false, err
	}
	defer k.Close()
	var e Entry
	e.Label, _, _ = k.GetStringValue("MUIVerb")
	e.Icon, _, _ = k.GetStringValue("Icon")
	e.MultiSelect, _, _ = k.GetStringValue("MultiSelectModel")
	if ck, err := registry.OpenKey(s.Root, p+`\command`, registry.QUERY_VALUE); err == nil {
		e.Command, _, _ = ck.GetStringValue("")
		ck.Close()
	}
	return e, true, nil
}

// Enabled summarises verb states per item: true if the item is present at any location.
func Enabled(states []VerbState) map[string]bool {
	m := map[string]bool{}
	for _, st := range states {
		if st.Present {
			m[st.Item.ID] = true
		}
	}
	return m
}

// Config is claude-here's own settings.
type Config struct {
	ClaudePath string // absolute path of claude.exe, recorded at setup
	Icon       string // "claude" or "neutral"
}

// LoadConfig returns the saved config; ok is false if setup has never run.
func (s Store) LoadConfig() (c Config, ok bool, err error) {
	k, err := registry.OpenKey(s.Root, s.path(configPath), registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return Config{}, false, nil
	}
	if err != nil {
		return Config{}, false, err
	}
	defer k.Close()
	c.ClaudePath, _, _ = k.GetStringValue("ClaudePath")
	c.Icon, _, _ = k.GetStringValue("Icon")
	return c, true, nil
}

// SaveConfig stores the config.
func (s Store) SaveConfig(c Config) error {
	k, _, err := registry.CreateKey(s.Root, s.path(configPath), registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetStringValue("ClaudePath", c.ClaudePath); err != nil {
		return err
	}
	return k.SetStringValue("Icon", c.Icon)
}

// AppsEntry describes the "Apps & features" / "Installed apps" entry.
type AppsEntry struct {
	Exe        string
	InstallDir string
	Version    string
	SizeKB     uint32
	Icon       string // same icon as the menu items, "path,index"
}

// WriteAppsEntry registers claude-here in Settings > Apps, with Modify running
// setup and Uninstall running uninstall.
func (s Store) WriteAppsEntry(a AppsEntry) error {
	k, _, err := registry.CreateKey(s.Root, s.path(uninstallPath), registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	quoted := `"` + a.Exe + `"`
	icon := a.Icon
	if icon == "" {
		icon = a.Exe + ",0"
	}
	strs := []struct{ name, value string }{
		{"DisplayName", "claude-here (Explorer menu for Claude Code)"},
		{"DisplayVersion", a.Version},
		{"Publisher", "dev-fJ-del"},
		{"DisplayIcon", icon},
		{"InstallLocation", a.InstallDir},
		{"UninstallString", quoted + " uninstall"},
		{"ModifyPath", quoted + " setup"},
		{"URLInfoAbout", "https://github.com/dev-fJ-del/claude-here"},
		{"HelpLink", "https://github.com/dev-fJ-del/claude-here/issues"},
	}
	for _, v := range strs {
		if err := k.SetStringValue(v.name, v.value); err != nil {
			return err
		}
	}
	if err := k.SetDWordValue("NoRepair", 1); err != nil {
		return err
	}
	return k.SetDWordValue("EstimatedSize", a.SizeKB)
}

// HasAppsEntry reports whether the Settings > Apps entry exists.
func (s Store) HasAppsEntry() bool {
	k, err := registry.OpenKey(s.Root, s.path(uninstallPath), registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	k.Close()
	return true
}

// InstalledVersion returns the version recorded in the Settings > Apps entry
// by the last setup, or "" if there is no entry or no version.
func (s Store) InstalledVersion() string {
	k, err := registry.OpenKey(s.Root, s.path(uninstallPath), registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, _ := k.GetStringValue("DisplayVersion")
	return v
}

// OwnedKeys lists every key claude-here may create, relative to Root.
func (s Store) OwnedKeys() []string {
	var keys []string
	for _, it := range Items {
		for _, loc := range Locations {
			keys = append(keys, s.VerbPath(it, loc))
		}
	}
	return append(keys, s.path(configPath), s.path(uninstallPath))
}

// RemoveAll deletes every key claude-here owns, and nothing else.
func (s Store) RemoveAll() error {
	var errs []error
	for _, p := range s.OwnedKeys() {
		errs = append(errs, deleteTree(s.Root, p))
	}
	return errors.Join(errs...)
}

// deleteTree deletes a key and all its subkeys. A missing key is not an error.
func deleteTree(root registry.Key, path string) error {
	k, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	names, err := k.ReadSubKeyNames(-1)
	k.Close()
	if err != nil {
		return fmt.Errorf("list %s: %w", path, err)
	}
	for _, n := range names {
		if err := deleteTree(root, path+`\`+n); err != nil {
			return err
		}
	}
	if err := registry.DeleteKey(root, path); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf("delete %s: %w", path, err)
	}
	return nil
}
