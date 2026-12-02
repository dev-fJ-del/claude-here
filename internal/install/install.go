// Package install copies claude-here to a stable per-user location and
// removes it again.
package install

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

const (
	dirName = "claude-here"
	// ExeName is the installed executable's file name.
	ExeName = "claude-here.exe"
)

// Dir returns %LOCALAPPDATA%\Programs\claude-here.
func Dir() (string, error) {
	local, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return "", err
	}
	return filepath.Join(local, "Programs", dirName), nil
}

// SamePath reports whether a and b are the same existing file.
func SamePath(a, b string) bool {
	fa, err := os.Stat(a)
	if err != nil {
		return false
	}
	fb, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(fa, fb)
}

// Install copies src into dir as claude-here.exe and returns the installed
// path. Running from the installed copy is a no-op. An installed copy that is
// still running (an open Claude window) is renamed out of the way, which
// Windows allows, and the new copy is put in place. If anything fails, the
// previous install is left working.
func Install(src, dir string) (string, error) {
	dst := filepath.Join(dir, ExeName)
	if SamePath(src, dst) {
		return dst, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp := dst + ".new"
	// A byte copy does not carry the Zone.Identifier (Mark-of-the-Web) stream,
	// which would otherwise make Windows show a security prompt on every click.
	if err := copyVerified(src, tmp); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if _, err := os.Stat(dst); err == nil {
		old := dst + ".old"
		_ = os.Remove(old)
		if err := os.Rename(dst, old); err != nil {
			old = fmt.Sprintf("%s.old-%d", dst, time.Now().UnixNano())
			if err := os.Rename(dst, old); err != nil {
				os.Remove(tmp)
				return "", fmt.Errorf("cannot replace %s: %w", dst, err)
			}
		}
		if err := os.Rename(tmp, dst); err != nil {
			_ = os.Rename(old, dst)
			os.Remove(tmp)
			return "", err
		}
		return dst, nil
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return dst, nil
}

func copyVerified(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	hIn := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, hIn), in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	hOut, err := hashFile(dst)
	if err != nil {
		return err
	}
	if !bytes.Equal(hIn.Sum(nil), hOut) {
		return errors.New("copied file does not match the original")
	}
	return nil
}

func hashFile(p string) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}

// CleanupOld deletes copies left behind by earlier upgrades. Copies still in
// use by an open Claude window are skipped and retried next time.
func CleanupOld(dir string) {
	matches, _ := filepath.Glob(filepath.Join(dir, ExeName+".old*"))
	for _, m := range matches {
		_ = os.Remove(m)
	}
}

// RunningFrom reports whether exe is inside dir.
func RunningFrom(exe, dir string) bool {
	rel, err := filepath.Rel(dir, filepath.Dir(exe))
	return err == nil && rel == "."
}

// CheckRemovable validates dir before it is deleted by ScheduleRemoval: it
// must be a claude-here folder and contain no characters cmd.exe would treat
// specially.
func CheckRemovable(dir string) error {
	if !filepath.IsAbs(dir) || !strings.EqualFold(filepath.Base(dir), dirName) {
		return fmt.Errorf("refusing to remove unexpected folder %q", dir)
	}
	if strings.ContainsAny(dir, "\"%^!&|<>()\r\n") {
		return fmt.Errorf("folder path has characters that cannot be passed safely to cmd.exe: %q", dir)
	}
	return nil
}

// ScheduleRemoval deletes dir a few seconds after this process exits, via a
// hidden, detached cmd.exe. Windows does not let a running program delete its
// own executable.
func ScheduleRemoval(dir string) error {
	if err := CheckRemovable(dir); err != nil {
		return err
	}
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	cmdExe := filepath.Join(sys, "cmd.exe")
	ping := filepath.Join(sys, "PING.EXE")
	// /s: strip exactly the outer quotes around the command string.
	line := fmt.Sprintf(`"%s" /d /q /s /c ""%s" -n 4 127.0.0.1 >nul & rd /s /q "%s""`, cmdExe, ping, dir)
	cmd := exec.Command(cmdExe)
	cmd.Dir = sys
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine:       line,
		CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
