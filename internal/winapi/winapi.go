// Package winapi wraps the few Windows calls not covered by x/sys/windows.
package winapi

import (
	"bufio"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32                  = windows.NewLazySystemDLL("kernel32.dll")
	procGetConsoleProcessList = kernel32.NewProc("GetConsoleProcessList")
	shell32                   = windows.NewLazySystemDLL("shell32.dll")
	procSHChangeNotify        = shell32.NewProc("SHChangeNotify")
)

// OwnsConsole reports whether this is the only process attached to its
// console, i.e. the window closes as soon as we exit (double-clicked, or run
// from Settings > Apps) rather than returning to a shell.
func OwnsConsole() bool {
	var pids [2]uint32
	n, _, _ := procGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	return n == 1
}

// IsConsole reports whether f is attached to a console.
func IsConsole(f *os.File) bool {
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(f.Fd()), &mode) == nil
}

// WaitForKey prints prompt and waits for one key press. Keys typed earlier are
// discarded first so they cannot dismiss the message unread.
func WaitForKey(prompt string) {
	fmt.Fprint(os.Stderr, prompt)
	defer fmt.Fprintln(os.Stderr)
	h := windows.Handle(os.Stdin.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) != nil {
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		return
	}
	_ = windows.FlushConsoleInputBuffer(h)
	_ = windows.SetConsoleMode(h, mode&^(windows.ENABLE_LINE_INPUT|windows.ENABLE_ECHO_INPUT))
	defer windows.SetConsoleMode(h, mode)
	var buf [1]uint16
	var n uint32
	_ = windows.ReadConsole(h, &buf[0], 1, &n, nil)
}

// NotifyAssocChanged tells Explorer that shell registrations changed.
func NotifyAssocChanged() {
	const shcneAssocChanged, shcnfIDList = 0x08000000, 0
	procSHChangeNotify.Call(shcneAssocChanged, shcnfIDList, 0, 0)
}
