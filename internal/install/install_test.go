package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// With CLAUDE_HERE_SLEEP set, the test binary just stays running, standing in
// for an installed claude-here.exe that hosts an open Claude window.
func TestMain(m *testing.M) {
	if os.Getenv("CLAUDE_HERE_SLEEP") != "" {
		time.Sleep(60 * time.Second)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func write(t *testing.T, p, data string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(data), 0o755); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInstallFreshUpgradeAndNoop(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), dirName)

	// Fresh install of a real executable (this test binary).
	dst, err := Install(self, dir)
	if err != nil {
		t.Fatal(err)
	}
	if dst != filepath.Join(dir, ExeName) || !sameContent(t, self, dst) {
		t.Fatalf("fresh install: %s differs from source", dst)
	}

	// Upgrade while the installed copy is running, as when a Claude window is open.
	running := exec.Command(dst, "-test.run=^$")
	running.Env = append(os.Environ(), "CLAUDE_HERE_SLEEP=1")
	if err := running.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = running.Process.Kill(); _, _ = running.Process.Wait() }()

	src := filepath.Join(t.TempDir(), "download.exe")
	write(t, src, "v2")
	if _, err := Install(src, dir); err != nil {
		t.Fatalf("upgrade over running exe: %v", err)
	}
	if read(t, dst) != "v2" {
		t.Fatalf("after upgrade: %q", read(t, dst))
	}
	if _, err := os.Stat(dst + ".new"); !os.IsNotExist(err) {
		t.Error("staging file left behind")
	}

	// The old copy is still locked by the running process; once it exits, cleanup removes it.
	_ = running.Process.Kill()
	_, _ = running.Process.Wait()
	var left []string
	for i := 0; i < 20; i++ {
		CleanupOld(dir)
		if left, _ = filepath.Glob(filepath.Join(dir, ExeName+".old*")); len(left) == 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(left) != 0 {
		t.Errorf("old copies not cleaned: %v", left)
	}

	// Running from the installed copy is a no-op.
	if got, err := Install(dst, dir); err != nil || got != dst || read(t, dst) != "v2" {
		t.Fatalf("self install: %q, %v", got, err)
	}
}

func sameContent(t *testing.T, a, b string) bool {
	t.Helper()
	ha, err := hashFile(a)
	if err != nil {
		t.Fatal(err)
	}
	hb, err := hashFile(b)
	if err != nil {
		t.Fatal(err)
	}
	return string(ha) == string(hb)
}

func TestRemoveWhileRunning(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// A profile path with characters cmd.exe treats specially must not matter.
	dir := filepath.Join(t.TempDir(), "R&D (100%)", dirName)
	dst, err := Install(self, dir)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, ExeName+".old-123"), "x") // an upgrade leftover is ours too

	running := exec.Command(dst, "-test.run=^$")
	running.Env = append(os.Environ(), "CLAUDE_HERE_SLEEP=1")
	if err := running.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = running.Process.Kill(); _, _ = running.Process.Wait() }()

	moved, err := Remove(dir)
	if err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("install folder still exists: %v", err)
	}
	if moved == "" || !strings.HasPrefix(filepath.Base(moved), trashPrefix) {
		t.Fatalf("running exe not moved to a trash folder: %q", moved)
	}
	if _, err := os.Stat(filepath.Join(moved, ExeName)); err != nil {
		t.Errorf("moved exe missing: %v", err)
	}
	// (moved != "" also proves the exe was locked by the running copy.)
	_ = running.Process.Kill()
	_, _ = running.Process.Wait()
	for i := 0; i < 20; i++ {
		CleanupTrash(dir)
		if _, err := os.Stat(moved); os.IsNotExist(err) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if _, err := os.Stat(moved); !os.IsNotExist(err) {
		t.Errorf("CleanupTrash left %s", moved)
	}

	// Removing again is a no-op; unexpected folders are refused.
	if _, err := Remove(dir); err != nil {
		t.Errorf("second Remove: %v", err)
	}
	for _, bad := range []string{t.TempDir(), `C:\`, "claude-here"} {
		if _, err := Remove(bad); err == nil {
			t.Errorf("Remove accepted %q", bad)
		}
	}
}

func TestRemoveDeletesOnlyOwnFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), dirName)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, ExeName), "exe")
	write(t, filepath.Join(dir, "notes.txt"), "keep me")
	if _, err := Remove(dir); err == nil {
		t.Error("Remove reported success while leaving another file")
	}
	if _, err := os.Stat(filepath.Join(dir, ExeName)); !os.IsNotExist(err) {
		t.Error("own exe not deleted")
	}
	if read(t, filepath.Join(dir, "notes.txt")) != "keep me" {
		t.Error("deleted a file claude-here did not create")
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

func TestRemoveRefusesJunction(t *testing.T) {
	// If the install folder is a link to someone's data, nothing there may be deleted.
	data := filepath.Join(t.TempDir(), "Work")
	if err := os.Mkdir(data, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(data, ExeName), "looks like ours but lives in Work")
	link := filepath.Join(t.TempDir(), dirName)
	junction(t, link, data)
	if _, err := Remove(link); err == nil {
		t.Fatal("Remove followed a junction")
	}
	if read(t, filepath.Join(data, ExeName)) == "" {
		t.Fatal("file behind the junction was touched")
	}
}

func TestCleanupTrashLiteralAndOwnFilesOnly(t *testing.T) {
	// A '[' in the temp path must not be treated as a wildcard.
	tmp := filepath.Join(t.TempDir(), "Temp[1]")
	decoy := filepath.Join(filepath.Dir(tmp), "Temp1")
	for _, d := range []string{tmp, decoy} {
		if err := os.MkdirAll(filepath.Join(d, trashPrefix+"a"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	installDir := filepath.Join(t.TempDir(), dirName)

	ours := filepath.Join(tmp, trashPrefix+"a")
	write(t, filepath.Join(ours, ExeName), "x")
	mixed := filepath.Join(tmp, trashPrefix+"b")
	if err := os.Mkdir(mixed, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(mixed, ExeName), "x")
	write(t, filepath.Join(mixed, "someone-elses.txt"), "keep")
	write(t, filepath.Join(decoy, trashPrefix+"a", ExeName), "decoy")

	CleanupTrash(installDir)

	if _, err := os.Stat(ours); !os.IsNotExist(err) {
		t.Error("trash folder with only our files not removed")
	}
	if read(t, filepath.Join(mixed, "someone-elses.txt")) != "keep" {
		t.Error("deleted a file claude-here did not create")
	}
	if _, err := os.Stat(filepath.Join(mixed, ExeName)); !os.IsNotExist(err) {
		t.Error("our file in a mixed trash folder not removed")
	}
	if read(t, filepath.Join(decoy, trashPrefix+"a", ExeName)) != "decoy" {
		t.Error("glob-like path matched a different folder")
	}
}
