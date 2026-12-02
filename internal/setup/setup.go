// Package setup asks which menu items to install, or reads the answers from flags.
package setup

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/dev-fJ-del/claude-here/internal/menu"
)

// ErrAborted means setup stopped before changing anything: input ended
// before all questions were answered, or the user declined a downgrade.
var ErrAborted = errors.New("setup cancelled; nothing was changed")

// Icon choices.
const (
	IconClaude  = "claude"
	IconNeutral = "neutral"
)

// Options holds answers given as flags. A missing entry means "ask".
type Options struct {
	Items      map[string]bool
	Icon       string
	ClaudePath string
}

type onOff struct {
	id   string
	opts *Options
}

func (o onOff) String() string { return "" }

func (o onOff) Set(v string) error {
	switch strings.ToLower(v) {
	case "on", "yes", "y", "true", "1":
		o.opts.Items[o.id] = true
	case "off", "no", "n", "false", "0":
		o.opts.Items[o.id] = false
	default:
		return fmt.Errorf("want on or off, got %q", v)
	}
	return nil
}

// ParseFlags parses setup's flags.
func ParseFlags(args []string, errOut io.Writer) (Options, error) {
	opts := Options{Items: map[string]bool{}}
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	fs.SetOutput(errOut)
	for _, it := range menu.Items {
		fs.Var(onOff{it.ID, &opts}, it.ID, fmt.Sprintf("on|off: %q", it.Label))
	}
	fs.StringVar(&opts.Icon, "icon", "", "claude|neutral: menu icon")
	fs.StringVar(&opts.ClaudePath, "claude-path", "", "full path to claude.exe (default: found automatically)")
	if err := fs.Parse(args); err != nil {
		return Options{}, err
	}
	if fs.NArg() > 0 {
		return Options{}, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	// An empty value (e.g. from an unset variable in a script) is an error,
	// not "ask me": scripted setup must never fall back to prompting.
	var emptyErr error
	fs.Visit(func(f *flag.Flag) {
		if (f.Name == "icon" || f.Name == "claude-path") && f.Value.String() == "" && emptyErr == nil {
			emptyErr = fmt.Errorf("-%s needs a value", f.Name)
		}
	})
	if emptyErr != nil {
		return Options{}, emptyErr
	}
	if opts.Icon != "" && opts.Icon != IconClaude && opts.Icon != IconNeutral {
		return Options{}, fmt.Errorf("-icon: want claude or neutral, got %q", opts.Icon)
	}
	return opts, nil
}

// Scripted reports whether any flag was given. Scripted setup never asks
// anything: omitted choices keep their current value (or the first-install
// default), so automation can't hang or abort on input.
func (o Options) Scripted() bool { return len(o.Items) > 0 || o.Icon != "" || o.ClaudePath != "" }

// Answers is the final selection.
type Answers struct {
	Enabled map[string]bool
	Icon    string
}

// Ask fills in every answer not given as a flag. Defaults are the current
// state if installed, otherwise everything on and the Claude icon. In
// scripted mode the defaults are used without asking.
func Ask(in *bufio.Reader, out io.Writer, opts Options, current map[string]bool, installed bool, currentIcon string) (Answers, error) {
	a := Answers{Enabled: map[string]bool{}, Icon: opts.Icon}
	asked := false
	for _, it := range menu.Items {
		if v, ok := opts.Items[it.ID]; ok {
			a.Enabled[it.ID] = v
			continue
		}
		def := true
		if installed {
			def = current[it.ID]
		}
		if opts.Scripted() {
			a.Enabled[it.ID] = def
			continue
		}
		if !asked {
			fmt.Fprintln(out, "Which menu items do you want? Press Enter to keep the default (capital letter).")
			asked = true
		}
		v, err := askYesNo(in, out, fmt.Sprintf("  %-26s %-20s", it.Label, "("+cmdText(it)+")"), def)
		if err != nil {
			return Answers{}, err
		}
		a.Enabled[it.ID] = v
	}
	if a.Icon == "" {
		def := defaultIcon(installed, currentIcon)
		if opts.Scripted() {
			a.Icon = def
			return a, nil
		}
		v, err := askIcon(in, out, def)
		if err != nil {
			return Answers{}, err
		}
		a.Icon = v
	}
	return a, nil
}

// defaultIcon is the icon to suggest: the current one if installed, else
// the Claude icon.
func defaultIcon(installed bool, currentIcon string) string {
	if installed && currentIcon == IconNeutral {
		return IconNeutral
	}
	return IconClaude
}

func cmdText(it menu.Item) string {
	s := "claude"
	for _, arg := range it.Args {
		if strings.HasPrefix(arg, "/") {
			s += ` "` + arg + `"`
		} else {
			s += " " + arg
		}
	}
	return s
}

func askYesNo(in *bufio.Reader, out io.Writer, q string, def bool) (bool, error) {
	hint := "[Y/n]"
	if !def {
		hint = "[y/N]"
	}
	for {
		fmt.Fprintf(out, "%s %s: ", q, hint)
		line, err := readLine(in)
		if err != nil {
			return false, err
		}
		switch strings.ToLower(line) {
		case "":
			return def, nil
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		}
		fmt.Fprintln(out, "  Please answer y or n.")
	}
}

func askIcon(in *bufio.Reader, out io.Writer, def string) (string, error) {
	d := "1"
	if def == IconNeutral {
		d = "2"
	}
	fmt.Fprintln(out, "\nMenu icon:")
	fmt.Fprintln(out, "  1) Claude icon (read from your installed claude.exe)")
	fmt.Fprintln(out, "  2) Neutral icon")
	for {
		fmt.Fprintf(out, "Choose [%s]: ", d)
		line, err := readLine(in)
		if err != nil {
			return "", err
		}
		if line == "" {
			line = d
		}
		switch line {
		case "1":
			return IconClaude, nil
		case "2":
			return IconNeutral, nil
		}
		fmt.Fprintln(out, "  Please answer 1 or 2.")
	}
}

// readLine returns one trimmed line. Input that ends without a final newline
// still counts as an answer; input that has ended aborts setup.
func readLine(in *bufio.Reader) (string, error) {
	line, err := in.ReadString('\n')
	if err != nil && !(errors.Is(err, io.EOF) && line != "") {
		return "", ErrAborted
	}
	return strings.TrimSpace(line), nil
}
