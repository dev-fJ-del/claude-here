// Package winapi wraps the few Windows console and shell calls not covered by
// x/sys/windows.
package winapi

import (
	"bufio"
	"fmt"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32                  = windows.NewLazySystemDLL("kernel32.dll")
	procGetConsoleProcessList = kernel32.NewProc("GetConsoleProcessList")
	procReadConsoleInputW     = kernel32.NewProc("ReadConsoleInputW")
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

// SaveConsole records the console input and output modes and returns a
// function that restores them. Call the function after a child process exits:
// if the child died with mouse/focus/paste reporting switched on, those would
// otherwise turn mouse moves and focus changes into keystrokes.
func SaveConsole() (restore func()) {
	in, out := windows.Handle(os.Stdin.Fd()), windows.Handle(os.Stdout.Fd())
	var inMode, outMode uint32
	inOK := windows.GetConsoleMode(in, &inMode) == nil
	outOK := windows.GetConsoleMode(out, &outMode) == nil
	return func() {
		var cur uint32
		if outOK && windows.GetConsoleMode(out, &cur) == nil && cur&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0 {
			// Mouse, focus and bracketed-paste reporting off; cursor visible.
			fmt.Fprint(os.Stdout, "\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1004l\x1b[?1006l\x1b[?2004l\x1b[?25h")
		}
		if outOK {
			_ = windows.SetConsoleMode(out, outMode)
		}
		if inOK {
			_ = windows.SetConsoleMode(in, inMode)
		}
	}
}

// inputRecord is the KEY_EVENT layout of the Win32 INPUT_RECORD (20 bytes).
type inputRecord struct {
	EventType uint16
	_         uint16
	KeyDown   int32
	Repeat    uint16
	VirtKey   uint16
	ScanCode  uint16
	Char      uint16
	CtrlState uint32
}

// Compile-time check that inputRecord is exactly 20 bytes.
var (
	_ [unsafe.Sizeof(inputRecord{}) - 20]byte
	_ [20 - unsafe.Sizeof(inputRecord{})]byte
)

const keyEvent = 0x0001

func isModifier(vk uint16) bool {
	switch vk {
	case 0x10, 0x11, 0x12, 0x14, 0x5B, 0x5C, 0x90, 0x91, 0xA0, 0xA1, 0xA2, 0xA3, 0xA4, 0xA5:
		return true
	}
	return false
}

// WaitForKey prints prompt and waits for a real key press. Keys typed earlier
// are discarded, mouse and focus events are ignored, and Ctrl+C counts as a
// key press instead of killing the process.
func WaitForKey(prompt string) {
	fmt.Fprint(os.Stderr, prompt)
	defer fmt.Fprintln(os.Stderr)
	h := windows.Handle(os.Stdin.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) != nil {
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		return
	}
	// No processed input: Ctrl+C arrives as an ordinary key event.
	_ = windows.SetConsoleMode(h, 0)
	defer windows.SetConsoleMode(h, mode)
	// Let late replies to terminal queries from the exited program arrive,
	// then discard them along with any keys typed earlier.
	time.Sleep(100 * time.Millisecond)
	_ = windows.FlushConsoleInputBuffer(h)
	var rec inputRecord
	for {
		var n uint32
		r, _, _ := procReadConsoleInputW.Call(uintptr(h), uintptr(unsafe.Pointer(&rec)), 1, uintptr(unsafe.Pointer(&n)))
		if r == 0 {
			return
		}
		if n == 1 && rec.EventType == keyEvent && rec.KeyDown != 0 && !isModifier(rec.VirtKey) {
			return
		}
	}
}

// NotifyAssocChanged tells Explorer that shell registrations changed.
func NotifyAssocChanged() {
	const shcneAssocChanged, shcnfIDList = 0x08000000, 0
	procSHChangeNotify.Call(shcneAssocChanged, shcnfIDList, 0, 0)
}
