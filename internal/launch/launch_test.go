package launch

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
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

func TestShouldPauseWhenClosing(t *testing.T) {
	if ShouldPause(Result{ExitCode: 1, Closing: true}) {
		t.Error("must not pause while the window is closing")
	}
}
