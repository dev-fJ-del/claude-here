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
	"path/filepath"
	"strings"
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
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasPrefix(strings.ToLower(e.Name()), strings.ToLower(ExeName)+".old") {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

const trashPrefix = "claude-here-removed-"

// isOwnFile reports whether name is a file claude-here itself creates:
// claude-here.exe and its .new / .old* upgrade copies. Removal never touches
// anything else.
func isOwnFile(name string) bool {
	n, exe := strings.ToLower(name), strings.ToLower(ExeName)
	return n == exe || strings.HasPrefix(n, exe+".")
}

// isPlainDir reports whether path is a real folder, not a junction, symbolic
// link or other reparse point that could redirect deletion elsewhere.
func isPlainDir(path string) (bool, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	return fi.IsDir() && fi.Mode()&(os.ModeSymlink|os.ModeIrregular) == 0, nil
}

// Remove deletes claude-here's files and then its install folder, right away.
// Only files claude-here created are deleted; anything else is left, along
// with the folder. Windows won't delete a running program (this uninstaller,
// or the launcher behind an open Claude window) but does allow moving it
// within the same drive, so such files are moved into a trash folder in
// %TEMP%, or next to the install folder if %TEMP% is on another drive;
// CleanupTrash deletes them on a later run. No helper process or delayed
// deletion is involved, so a quick reinstall is never affected. It returns
// the trash folder used, if any.
func Remove(dir string) (moved string, err error) {
	if !filepath.IsAbs(dir) || !strings.EqualFold(filepath.Base(dir), dirName) {
		return "", fmt.Errorf("refusing to remove unexpected folder %q", dir)
	}
	plain, err := isPlainDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !plain {
		return "", fmt.Errorf("refusing to remove %s: it is a link or not a normal folder", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	trash := map[string]string{} // base folder -> trash folder created in it
	moveAside := func(p, name string) error {
		var last error
		for _, base := range trashBases(dir) {
			t, ok := trash[base]
			if !ok {
				nt, mkErr := os.MkdirTemp(base, trashPrefix)
				if mkErr != nil {
					last = mkErr
					continue
				}
				t = nt
				trash[base] = t
			}
			if err := os.Rename(p, filepath.Join(t, name)); err != nil {
				last = err
				continue
			}
			moved = t
			return nil
		}
		return last
	}
	var errs []error
	var others []string
	for _, e := range entries {
		if !isOwnFile(e.Name()) {
			others = append(others, e.Name())
			continue
		}
		p := filepath.Join(dir, e.Name())
		if os.Remove(p) == nil { // os.Remove never recurses; on a link it removes only the link
			continue
		}
		if err := moveAside(p, e.Name()); err != nil {
			errs = append(errs, err)
		}
	}
	for _, t := range trash {
		_ = os.Remove(t) // only succeeds if nothing was moved into it
	}
	if len(others) > 0 {
		errs = append(errs, fmt.Errorf("left the folder because it contains files claude-here did not create: %s", strings.Join(others, ", ")))
	} else if err := os.Remove(dir); err != nil {
		errs = append(errs, err)
	}
	return moved, errors.Join(errs...)
}

func trashBases(installDir string) []string {
	return []string{os.TempDir(), filepath.Dir(installDir)}
}

// CleanupTrash empties trash folders left by earlier uninstalls. Folder names
// are matched literally (no wildcards), only claude-here's own files are
// deleted, and a trash folder is removed only once it is empty. Files still
// in use are skipped and retried next time.
func CleanupTrash(installDir string) {
	for _, base := range trashBases(installDir) {
		entries, _ := os.ReadDir(base)
		for _, e := range entries {
			if !strings.HasPrefix(e.Name(), trashPrefix) {
				continue
			}
			t := filepath.Join(base, e.Name())
			if plain, err := isPlainDir(t); err != nil || !plain {
				continue
			}
			files, _ := os.ReadDir(t)
			for _, f := range files {
				if isOwnFile(f.Name()) {
					_ = os.Remove(filepath.Join(t, f.Name()))
				}
			}
			_ = os.Remove(t)
		}
	}
}
