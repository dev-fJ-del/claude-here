package launch

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/dev-fJ-del/claude-here/internal/menu"
)

// When run with CLAUDE_HERE_HELPER set, the test binary acts as a fake
// claude.exe: it records its working directory and environment, then exits
// with the requested code.
func TestMain(m *testing.M) {
	if out := os.Getenv("CLAUDE_HERE_HELPER"); out != "" {
		wd, _ := os.Getwd()
		data := wd + "\n" + os.Getenv("NoDefaultCurrentDirectoryInExePath") + "\n" + strings.Join(os.Args[1:], " ")
		_ = os.WriteFile(out, []byte(data), 0o644)
		code, _ := strconv.Atoi(os.Getenv("CLAUDE_HERE_HELPER_EXIT"))
		os.Exit(code)
	}
	os.Exit(m.Run())
}

func TestNormalizeDir(t *testing.T) {
	base := t.TempDir()
	odd := filepath.Join(base, `a & b %PATH% ;!^() ünï`)
	if err := os.Mkdir(odd, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(base, "f.txt")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	vol := filepath.VolumeName(base) // e.g. C:

	ok := map[string]string{
		odd + `\.`:  odd,
		odd + `\\.`: odd,
		base + `\.`: base,
		vol + `\\.`: vol + `\`, // drive root as produced by "%1\." for D:\
		vol + `\.`:  vol + `\`,
	}
	for in, want := range ok {
		got, err := NormalizeDir(in)
		if err != nil || got != want {
			t.Errorf("NormalizeDir(%q) = %q, %v; want %q", in, got, err, want)
		}
	}

	bad := []string{
		"",
		vol + `"`, // what a drive root becomes without the \. suffix
		vol,       // drive-relative
		`relative\dir`,
		file + `\.`,
		filepath.Join(base, "missing") + `\.`,
	}
	for _, in := range bad {
		if got, err := NormalizeDir(in); err == nil {
			t.Errorf("NormalizeDir(%q) = %q, want error", in, got)
		}
	}
}

func TestNormalizeDirUNC(t *testing.T) {
	// An administrative share is not always reachable (needs admin rights or
	// the Server service), so skip rather than fail when it is not.
	base := t.TempDir()
	vol := filepath.VolumeName(base)
	unc := `\\localhost\` + strings.TrimSuffix(vol, ":") + `$` + strings.TrimPrefix(base, vol)
	if _, err := os.Stat(unc); err != nil {
		t.Skipf("UNC path not reachable: %v", err)
	}
	got, err := NormalizeDir(unc + `\.`)
	if err != nil || !strings.EqualFold(got, unc) {
		t.Fatalf("NormalizeDir(UNC) = %q, %v; want %q", got, err, unc)
	}
}

func TestResolveNeverUsesCurrentFolder(t *testing.T) {
	// A claude.exe planted in the working folder must never be chosen.
	dir := t.TempDir()
	planted := filepath.Join(dir, "claude.exe")
	if err := os.WriteFile(planted, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	got, err := firstNativeExe([]string{"claude.exe", `.\claude.exe`, "", filepath.Join(t.TempDir(), "claude.exe")})
	if err == nil {
		t.Fatalf("resolved %q from relative candidates; want ErrClaudeNotFound", got)
	}
}

func TestFirstNativeExe(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "claude.exe")
	cmdShim := filepath.Join(dir, "claude.cmd")
	for _, p := range []string{exe, cmdShim} {
		if err := os.WriteFile(p, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := firstNativeExe([]string{cmdShim, dir, exe}); err != nil || got != exe {
		t.Fatalf("got %q, %v; want %q (shim and folder skipped)", got, err, exe)
	}
	if _, err := firstNativeExe([]string{cmdShim}); err == nil {
		t.Fatal("accepted an npm .cmd shim")
	}
}

func TestChildEnv(t *testing.T) {
	env := ChildEnv([]string{"A=1", "nodefaultcurrentdirectoryinexepath=0", "B=2"})
	count := 0
	for _, kv := range env {
		if strings.HasPrefix(strings.ToLower(kv), "nodefaultcurrentdirectoryinexepath=") {
			count++
			if kv != "NoDefaultCurrentDirectoryInExePath=1" {
				t.Errorf("got %q", kv)
			}
		}
	}
	if count != 1 || len(env) != 3 {
		t.Fatalf("env = %v", env)
	}
}

func TestRun(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(t.TempDir(), "work dir & co")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out.txt")
	t.Setenv("CLAUDE_HERE_HELPER", out)

	for _, code := range []int{0, 3} {
		t.Setenv("CLAUDE_HERE_HELPER_EXIT", strconv.Itoa(code))
		res, err := Run(self, work, []string{"--resume"})
		if err != nil {
			t.Fatal(err)
		}
		if res.ExitCode != code || ShouldPause(res) != (code != 0) {
			t.Errorf("exit %d: got %+v, pause=%v", code, res, ShouldPause(res))
		}
		data, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(data), "\n")
		if lines[0] != work || lines[1] != "1" || lines[2] != "--resume" {
			t.Errorf("child saw cwd=%q env=%q args=%q", lines[0], lines[1], lines[2])
		}
	}

	if _, err := Run("claude.exe", work, nil); err == nil {
		t.Error("Run accepted a relative program path")
	}
}

func TestShouldPause(t *testing.T) {
	cases := []struct {
		r    Result
		want bool
	}{
		{Result{ExitCode: 0}, false},
		{Result{ExitCode: 1}, true},
		{Result{ExitCode: 1, Closing: true}, false},
		{Result{ExitCode: 0xC000013A}, false}, // ended by Ctrl+C
	}
	for _, c := range cases {
		if got := ShouldPause(c.r); got != c.want {
			t.Errorf("ShouldPause(%+v) = %v, want %v", c.r, got, c.want)
		}
	}
}

func TestPathCandidates(t *testing.T) {
	got := PathCandidates(`.;relative\bin;"C:\Program Files\x";;C:\tools`)
	want := []string{`C:\Program Files\x\claude.exe`, `C:\tools\claude.exe`}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFindClaudeForSetup(t *testing.T) {
	recorded := filepath.Join(t.TempDir(), "claude.exe")
	onPath := filepath.Join(t.TempDir(), "claude.exe")
	for _, p := range []string{recorded, onPath} {
		if err := os.WriteFile(p, []byte("MZ"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// A planted claude.exe in the current folder, with "." on PATH, must lose.
	cwd := t.TempDir()
	if err := os.WriteFile(filepath.Join(cwd, "claude.exe"), []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
	t.Setenv("PATH", ".;"+filepath.Dir(onPath))

	if got, err := FindClaudeForSetup("", recorded); err != nil || got != recorded {
		t.Errorf("recorded path not kept: %q, %v", got, err)
	}
	if got, err := FindClaudeForSetup("", filepath.Join(t.TempDir(), "gone.exe")); err != nil || got != onPath {
		t.Errorf("PATH fallback: %q, %v; want %q", got, err, onPath)
	}
	if got, err := FindClaudeForSetup(onPath, recorded); err != nil || got != onPath {
		t.Errorf("explicit path not preferred: %q, %v", got, err)
	}
	if _, err := FindClaudeForSetup(`.\claude.exe`, recorded); err == nil {
		t.Error("explicit relative path accepted")
	}
}

func TestIsRoot(t *testing.T) {
	for p, want := range map[string]bool{
		`D:\`: true, `D:\\.`: true, `\\srv\share\`: true, `\\srv\share`: true,
		`D:\proj`: false, `\\srv\share\proj`: false,
	} {
		if IsRoot(p) != want {
			t.Errorf("IsRoot(%q) = %v, want %v", p, !want, want)
		}
	}
}

// junction creates a directory junction (no admin rights needed).
func junction(t *testing.T, link, target string) {
	t.Helper()
	cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "/d", "/c", "mklink", "/J", link, target)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("cannot create junction: %v %s", err, out)
	}
}

func TestResolvesToRootFollowsJunctions(t *testing.T) {
	base := t.TempDir()
	vol := filepath.VolumeName(base) + `\`
	toRoot := filepath.Join(base, "drive-link")
	junction(t, toRoot, vol)
	if !ResolvesToRoot(toRoot) {
		t.Errorf("junction to %s not treated as a drive root", vol)
	}
	if got, err := FinalPath(toRoot); err != nil || !strings.EqualFold(got, vol) {
		t.Errorf("FinalPath(%s) = %q, %v; want %q", toRoot, got, err, vol)
	}

	project := filepath.Join(base, "project")
	if err := os.Mkdir(project, 0o755); err != nil {
		t.Fatal(err)
	}
	toProject := filepath.Join(base, "project-link")
	junction(t, toProject, project)
	if ResolvesToRoot(toProject) || ResolvesToRoot(project) {
		t.Error("ordinary folder (or a junction to one) treated as a drive root")
	}
}

// TestRegistryCommandRoundTrip follows a path the way Explorer does: substitute
// it into the registry command, split the command line with Windows' rules,
// and normalise the folder argument.
func TestRegistryCommandRoundTrip(t *testing.T) {
	base := t.TempDir()
	odd := filepath.Join(base, `My Project & co (1) 100%`)
	if err := os.Mkdir(odd, 0o755); err != nil {
		t.Fatal(err)
	}
	vol := filepath.VolumeName(base)
	exe := `C:\Users\A B\AppData\Local\Programs\claude-here\claude-here.exe`
	for _, loc := range menu.Locations {
		for _, clicked := range []string{odd, vol + `\`} {
			it, _ := menu.ItemByID("resume")
			line := strings.Replace(menu.Command(exe, it, loc), loc.Placeholder, clicked, 1)
			args, err := windows.DecomposeCommandLine(line)
			if err != nil {
				t.Fatal(err)
			}
			if len(args) != 4 || args[0] != exe || args[1] != "launch" || args[2] != "resume" {
				t.Fatalf("%s: split %q into %q", loc.Name, line, args)
			}
			got, err := NormalizeDir(args[3])
			if err != nil || !strings.EqualFold(got, filepath.Clean(clicked)) {
				t.Errorf("%s %q: got %q, %v", loc.Name, clicked, got, err)
			}
		}
	}
}
