package setup

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"testing"
)

func ask(t *testing.T, input string, opts Options, current map[string]bool, installed bool, icon string) (Answers, string, error) {
	t.Helper()
	if opts.Items == nil {
		opts.Items = map[string]bool{}
	}
	var out strings.Builder
	a, err := Ask(bufio.NewReader(strings.NewReader(input)), &out, opts, current, installed, icon)
	return a, out.String(), err
}

func TestFirstInstallDefaultsAllOn(t *testing.T) {
	a, out, err := ask(t, "\n\n\n\n\n", Options{}, nil, false, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"open", "resume", "continue", "init"} {
		if !a.Enabled[id] {
			t.Errorf("%s should default on", id)
		}
	}
	if a.Icon != IconClaude {
		t.Errorf("icon = %q", a.Icon)
	}
	if strings.Contains(out, "[y/N]") {
		t.Error("first install should show [Y/n] for every item")
	}
}

func TestDefaultsFollowCurrentState(t *testing.T) {
	cur := map[string]bool{"open": true}
	a, out, err := ask(t, "\n\n\n\n\n", Options{}, cur, true, IconNeutral)
	if err != nil {
		t.Fatal(err)
	}
	if !a.Enabled["open"] || a.Enabled["resume"] || a.Enabled["init"] {
		t.Errorf("got %v", a.Enabled)
	}
	if a.Icon != IconNeutral || !strings.Contains(out, "Choose [2]") {
		t.Errorf("icon default not kept: %q", a.Icon)
	}
}

func TestAnswersAndRetry(t *testing.T) {
	a, out, err := ask(t, "maybe\nn\nYES\nno\ny\n2\n", Options{}, nil, false, "")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"open": false, "resume": true, "continue": false, "init": true}
	for id, v := range want {
		if a.Enabled[id] != v {
			t.Errorf("%s = %v, want %v", id, a.Enabled[id], v)
		}
	}
	if a.Icon != IconNeutral || !strings.Contains(out, "Please answer y or n") {
		t.Errorf("icon=%q out=%q", a.Icon, out)
	}
}

func TestFlagsSkipQuestions(t *testing.T) {
	opts, err := ParseFlags([]string{"-open=on", "-resume=off", "-continue=yes", "-init=0", "-icon=neutral"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	a, out, err := ask(t, "", opts, nil, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if out != "" {
		t.Errorf("asked questions despite flags: %q", out)
	}
	if !a.Enabled["open"] || a.Enabled["resume"] || !a.Enabled["continue"] || a.Enabled["init"] || a.Icon != IconNeutral {
		t.Errorf("got %+v", a)
	}
}

func TestPartialFlagsKeepCurrentAndNeverAsk(t *testing.T) {
	opts, err := ParseFlags([]string{"-open=off"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	// Installed with resume on, continue/init off, neutral icon; stdin is empty.
	cur := map[string]bool{"open": true, "resume": true}
	a, out, err := ask(t, "", opts, cur, true, IconNeutral)
	if err != nil {
		t.Fatalf("scripted setup read input: %v", err)
	}
	if out != "" {
		t.Errorf("asked questions: %q", out)
	}
	want := map[string]bool{"open": false, "resume": true, "continue": false, "init": false}
	for id, v := range want {
		if a.Enabled[id] != v {
			t.Errorf("%s = %v, want %v", id, a.Enabled[id], v)
		}
	}
	if a.Icon != IconNeutral {
		t.Errorf("icon = %q, want kept %q", a.Icon, IconNeutral)
	}

	// -claude-path alone is also scripted.
	opts, _ = ParseFlags([]string{`-claude-path=C:\x\claude.exe`}, io.Discard)
	if !opts.Scripted() {
		t.Error("-claude-path alone should be scripted")
	}
	if _, out, err := ask(t, "", opts, cur, true, IconNeutral); err != nil || out != "" {
		t.Errorf("-claude-path alone asked questions: %q, %v", out, err)
	}

	// First install with only -icon: every item takes the first-install default (on).
	opts, _ = ParseFlags([]string{"-icon=claude"}, io.Discard)
	a, _, err = ask(t, "", opts, nil, false, "")
	if err != nil || !a.Enabled["open"] || !a.Enabled["init"] {
		t.Errorf("first-install scripted defaults: %+v, %v", a, err)
	}
}

func TestEOFAborts(t *testing.T) {
	if _, _, err := ask(t, "y\n", Options{}, nil, false, ""); !errors.Is(err, ErrAborted) {
		t.Fatalf("err = %v, want ErrAborted", err)
	}
	// A final answer without a trailing newline still counts.
	if a, _, err := ask(t, "y\ny\ny\ny\n2", Options{}, nil, false, ""); err != nil || a.Icon != IconNeutral {
		t.Fatalf("got %+v, %v", a, err)
	}
}

func TestBadFlags(t *testing.T) {
	for _, args := range [][]string{{"-open=maybe"}, {"-icon=red"}, {"extra"}, {"-nope"}, {"-claude-path="}, {"-icon="}, {"-open="}} {
		if _, err := ParseFlags(args, io.Discard); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}
