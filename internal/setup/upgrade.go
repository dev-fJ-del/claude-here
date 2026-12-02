package setup

import (
	"bufio"
	"cmp"
	"fmt"
	"io"
	"strings"

	"github.com/dev-fJ-del/claude-here/internal/menu"
	"github.com/dev-fJ-del/claude-here/internal/winres"
)

// AskUpgrade asks the single question shown when a different copy of
// claude-here is run over an existing install, such as a newly downloaded
// release. keep is true if the user chose to keep the current menu items and
// icon, which are then returned in a. keep is false if the user wants to
// choose again: the caller then asks the full questions. A declined
// downgrade, or input that ends, returns ErrAborted.
//
// Keeping needs a known saved icon. Without one (settings removed by hand)
// nothing is asked and keep is false, except that a downgrade is still
// confirmed first.
//
// installedVersion is the installed copy's version ("" if unknown);
// thisVersion is the running copy's.
func AskUpgrade(in *bufio.Reader, out io.Writer, installedVersion, thisVersion string, current map[string]bool, currentIcon string) (a Answers, keep bool, err error) {
	canKeep := currentIcon == IconClaude || currentIcon == IconNeutral
	keepAnswers := Answers{Enabled: map[string]bool{}, Icon: currentIcon}
	for _, it := range menu.Items {
		keepAnswers.Enabled[it.ID] = current[it.ID]
	}

	installed, this := showVersion(installedVersion), showVersion(thisVersion)
	order, known := compareVersions(thisVersion, installedVersion)
	downgrade := known && order < 0
	if !canKeep && !downgrade {
		return Answers{}, false, nil
	}
	var status, question string
	switch {
	case downgrade:
		status = fmt.Sprintf("claude-here %s is installed. This copy, %s, is an older version.", installed, this)
		question = fmt.Sprintf("Install %s anyway and keep these menu items (n to cancel)?", this)
		if !canKeep {
			question = fmt.Sprintf("Install %s anyway (n to cancel)?", this)
		}
	case known && order > 0:
		status = fmt.Sprintf("claude-here %s is installed.", installed)
		question = fmt.Sprintf("Upgrade to %s and keep these menu items (n to choose again)?", this)
	case known && order == 0:
		status = fmt.Sprintf("claude-here %s is already installed.", installed)
		question = "Repair it and keep these menu items (n to choose again)?"
	default:
		status = "claude-here is already installed."
		if installedVersion != "" {
			status = fmt.Sprintf("claude-here %s is installed.", installed)
		}
		question = fmt.Sprintf("Replace it with this copy (%s) and keep these menu items (n to choose again)?", this)
	}

	fmt.Fprintln(out, status)
	if canKeep {
		fmt.Fprintln(out, "Your menu items:", describe(keepAnswers))
	}
	yes, err := askYesNo(in, out, question, !downgrade)
	switch {
	case err != nil:
		return Answers{}, false, err
	case yes && canKeep:
		return keepAnswers, true, nil
	case !yes && downgrade:
		return Answers{}, false, ErrAborted
	}
	// Choose again, or a confirmed downgrade with nothing to keep.
	fmt.Fprintln(out)
	return Answers{}, false, nil
}

// describe lists the enabled items by short name, plus the icon.
func describe(a Answers) string {
	var names []string
	for _, it := range menu.Items {
		if a.Enabled[it.ID] {
			names = append(names, strings.TrimSuffix(it.Label, " with Claude Code"))
		}
	}
	if len(names) == 0 {
		return "none"
	}
	icon := "Claude icon"
	if a.Icon == IconNeutral {
		icon = "neutral icon"
	}
	return strings.Join(names, ", ") + " (" + icon + ")"
}

// showVersion formats a version for display: "v1.2.3", or the raw text in
// quotes when it is not a release version (for example a local "dev" build).
func showVersion(s string) string {
	if v, err := winres.ParseVersion(s); err == nil {
		return "v" + v.Text
	}
	return fmt.Sprintf("version %q", s)
}

// compareVersions returns -1, 0 or +1 as a is older than, the same as or
// newer than b. known is false when the order can't be told: a version that
// doesn't parse (such as "dev" or ""), or two different suffixes on the same
// numbers. On equal numbers a release is newer than its pre-releases, and
// trailing zeros don't matter ("v1.2" is "v1.2.0").
func compareVersions(a, b string) (order int, known bool) {
	va, errA := winres.ParseVersion(a)
	vb, errB := winres.ParseVersion(b)
	if errA != nil || errB != nil {
		return 0, false
	}
	for i := range va.Nums {
		if c := cmp.Compare(va.Nums[i], vb.Nums[i]); c != 0 {
			return c, true
		}
	}
	sa, sb := suffix(va), suffix(vb)
	switch {
	case sa == sb:
		return 0, true
	case va.Prerelease && !vb.Prerelease:
		return -1, true
	case vb.Prerelease && !va.Prerelease:
		return 1, true
	}
	return 0, false
}

// suffix returns the part of the version after the numbers, such as "-rc.1".
func suffix(v winres.Version) string {
	if i := strings.IndexAny(v.Text, "-+"); i >= 0 {
		return v.Text[i:]
	}
	return ""
}
