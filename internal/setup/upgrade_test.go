package setup

import (
	"bufio"
	"errors"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	tests := []struct {
		a, b  string
		order int
		known bool
	}{
		{"v0.2.0", "v0.1.0", 1, true},
		{"v0.1.0", "v0.2.0", -1, true},
		{"v0.10.0", "v0.9.0", 1, true}, // numeric, not text, order
		{"v1.0.0", "v0.99.0", 1, true},
		{"v0.2.0", "v0.2.0", 0, true},
		{"v0.2", "v0.2.0", 0, true}, // trailing zeros don't matter
		{"0.2.0", "v0.2.0", 0, true},
		{"v0.2.0", "v0.2.0-rc.1", 1, true}, // a release is newer than its pre-releases
		{"v0.2.0-rc.1", "v0.2.0", -1, true},
		{"v0.2.0-rc.1", "v0.1.0", 1, true},
		{"v0.2.0-rc.1", "v0.2.0-rc.1", 0, true},
		{"v0.2.0-rc.2", "v0.2.0-rc.1", 0, false}, // pre-release order isn't worked out
		{"v0.2.0+b", "v0.2.0", 0, false},
		{"v0.2.0-rc.1", "v0.2.0+b", -1, true}, // build metadata on a release is still the release
		{"v1.2.3.4", "v1.2.3", 1, true},
		{"v1.2.3", "v1.2.3.4", -1, true},
		{"v0.2.0-beta", "v0.2.0-alpha", 0, false},
		{"dev", "v0.1.0", 0, false},
		{"v0.2.0", "", 0, false},
		{"v0.2.0", "garbage", 0, false},
	}
	for _, tt := range tests {
		order, known := compareVersions(tt.a, tt.b)
		if order != tt.order || known != tt.known {
			t.Errorf("compareVersions(%q, %q) = %d, %v; want %d, %v", tt.a, tt.b, order, known, tt.order, tt.known)
		}
	}
}

func TestAskUpgrade(t *testing.T) {
	cur := map[string]bool{"open": true, "continue": true}
	tests := []struct {
		name, installed, this, input string
		keep                         bool
		err                          error
		want                         []string // in the output
	}{
		{"newer, Enter", "v0.1.0", "v0.2.0", "\n", true, nil,
			[]string{"claude-here v0.1.0 is installed.", "Your menu items: Open, Continue (neutral icon)", "Upgrade to v0.2.0 and keep these menu items (n to choose again)? [Y/n]"}},
		{"newer, n", "v0.1.0", "v0.2.0", "n\n", false, nil, nil},
		{"same, Enter", "v0.2.0", "v0.2.0", "\n", true, nil,
			[]string{"claude-here v0.2.0 is already installed.", "Repair it and keep these menu items (n to choose again)? [Y/n]"}},
		{"same, n", "v0.2.0", "v0.2.0", "no\n", false, nil, nil},
		{"older, Enter cancels", "v0.3.0", "v0.2.0", "\n", false, ErrAborted,
			[]string{"This copy, v0.2.0, is an older version.", "Install v0.2.0 anyway and keep these menu items (n to cancel)? [y/N]"}},
		{"older, n cancels", "v0.3.0", "v0.2.0", "n\n", false, ErrAborted, nil},
		{"older, y", "v0.3.0", "v0.2.0", "y\n", true, nil, nil},
		{"unknown installed version", "", "v0.2.0", "\n", true, nil,
			[]string{"claude-here is already installed.", "Replace it with this copy (v0.2.0) and keep these menu items (n to choose again)? [Y/n]"}},
		{"dev build", "v0.1.0", "dev", "\n", true, nil,
			[]string{"claude-here v0.1.0 is installed.", `Replace it with this copy (version "dev")`}},
		{"retry then yes", "v0.1.0", "v0.2.0", "maybe\ny\n", true, nil, []string{"Please answer y or n."}},
		{"input ends", "v0.1.0", "v0.2.0", "", false, ErrAborted, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out strings.Builder
			a, keep, err := AskUpgrade(bufio.NewReader(strings.NewReader(tt.input)), &out, tt.installed, tt.this, cur, IconNeutral)
			if keep != tt.keep || !errors.Is(err, tt.err) {
				t.Fatalf("keep = %v, err = %v; want %v, %v\n%s", keep, err, tt.keep, tt.err, out.String())
			}
			for _, w := range tt.want {
				if !strings.Contains(out.String(), w) {
					t.Errorf("output lacks %q:\n%s", w, out.String())
				}
			}
			if !keep {
				return
			}
			want := map[string]bool{"open": true, "resume": false, "continue": true, "init": false}
			for id, v := range want {
				if on, ok := a.Enabled[id]; !ok || on != v {
					t.Errorf("%s = %v (set: %v), want %v", id, on, ok, v)
				}
			}
			if a.Icon != IconNeutral {
				t.Errorf("icon = %q, want kept %q", a.Icon, IconNeutral)
			}
		})
	}
}

func TestAskUpgradeNoItems(t *testing.T) {
	var out strings.Builder
	a, keep, err := AskUpgrade(bufio.NewReader(strings.NewReader("\n")), &out, "v0.1.0", "v0.2.0", nil, IconClaude)
	if err != nil || !keep {
		t.Fatalf("keep = %v, err = %v", keep, err)
	}
	if !strings.Contains(out.String(), "Your menu items: none") {
		t.Errorf("output:\n%s", out.String())
	}
	if len(a.Enabled) != 4 || a.Enabled["open"] || a.Icon != IconClaude {
		t.Errorf("got %+v, want all off and the Claude icon", a)
	}
}

// Without a known saved icon "keep" can't keep it: nothing is asked, except
// that a downgrade is still confirmed.
func TestAskUpgradeUnknownIcon(t *testing.T) {
	cur := map[string]bool{"open": true}
	for _, icon := range []string{"", "purple"} {
		var out strings.Builder
		_, keep, err := AskUpgrade(bufio.NewReader(strings.NewReader("")), &out, "v0.1.0", "v0.2.0", cur, icon)
		if err != nil || keep || out.String() != "" {
			t.Errorf("icon %q, upgrade: keep = %v, err = %v, output %q", icon, keep, err, out.String())
		}
	}
	tests := []struct {
		input string
		err   error
	}{{"\n", ErrAborted}, {"n\n", ErrAborted}, {"y\n", nil}, {"", ErrAborted}}
	for _, tt := range tests {
		var out strings.Builder
		_, keep, err := AskUpgrade(bufio.NewReader(strings.NewReader(tt.input)), &out, "v0.3.0", "v0.2.0", cur, "")
		if keep || !errors.Is(err, tt.err) {
			t.Errorf("downgrade, %q: keep = %v, err = %v; want false, %v", tt.input, keep, err, tt.err)
		}
		s := out.String()
		if !strings.Contains(s, "is an older version") || !strings.Contains(s, "Install v0.2.0 anyway (n to cancel)? [y/N]") || strings.Contains(s, "Your menu items") {
			t.Errorf("downgrade, %q: output:\n%s", tt.input, s)
		}
	}
}
