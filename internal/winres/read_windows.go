package winres

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ProductVersion reads the ProductVersion string from an exe's version
// information, in the exe's first listed language. It fails if the exe has
// none, as releases before v0.2.0 don't.
func ProductVersion(exe string) (string, error) {
	size, err := windows.GetFileVersionInfoSize(exe, nil)
	if err != nil {
		return "", err
	}
	buf := make([]byte, size)
	if err := windows.GetFileVersionInfo(exe, 0, size, unsafe.Pointer(&buf[0])); err != nil {
		return "", err
	}
	var tr *[2]uint16
	var n uint32
	if err := windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\VarFileInfo\Translation`, unsafe.Pointer(&tr), &n); err != nil {
		return "", err
	}
	if n < 4 {
		return "", errors.New("no language listed in the version information")
	}
	var p *uint16
	key := fmt.Sprintf(`\StringFileInfo\%04X%04X\ProductVersion`, tr[0], tr[1])
	if err := windows.VerQueryValue(unsafe.Pointer(&buf[0]), key, unsafe.Pointer(&p), &n); err != nil {
		return "", err
	}
	return windows.UTF16PtrToString(p), nil
}
