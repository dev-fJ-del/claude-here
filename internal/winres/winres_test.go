package winres

import (
	"bytes"
	"debug/pe"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestParseVersion(t *testing.T) {
	good := []struct {
		in   string
		nums [4]uint16
		text string
		pre  bool
	}{
		{"v0.2.0", [4]uint16{0, 2, 0, 0}, "0.2.0", false},
		{"1.2.3", [4]uint16{1, 2, 3, 0}, "1.2.3", false},
		{"v1.2.3.4", [4]uint16{1, 2, 3, 4}, "1.2.3.4", false},
		{"v2", [4]uint16{2, 0, 0, 0}, "2", false},
		{"v1.2.3-rc.1", [4]uint16{1, 2, 3, 0}, "1.2.3-rc.1", true},
		{"v1.2.3+build.5", [4]uint16{1, 2, 3, 0}, "1.2.3+build.5", false},
		{"v1.2.3-rc.1+build.5", [4]uint16{1, 2, 3, 0}, "1.2.3-rc.1+build.5", true},
		{"v65535.0.0", [4]uint16{65535, 0, 0, 0}, "65535.0.0", false},
	}
	for _, g := range good {
		v, err := ParseVersion(g.in)
		if err != nil || v.Nums != g.nums || v.Text != g.text || v.Prerelease != g.pre {
			t.Errorf("ParseVersion(%q) = %+v, %v", g.in, v, err)
		}
	}
	for _, bad := range []string{"", "v", "dev", "vX.1", "v1..2", "v1.2.3.4.5", "v65536.0.0", "v1.02.3", "v-1.0", "v1.2.3 ",
		"v1.2.3-", "v1.2.3+", "v1.2.3-a/b", "v1.2.3-rc 1", "v1.2.3-ü"} {
		if v, err := ParseVersion(bad); err == nil {
			t.Errorf("ParseVersion(%q) accepted: %+v", bad, v)
		}
	}
}

var testInfo = Info{
	Version:          "v1.2.3-rc.1",
	ProductName:      "claude-here",
	FileDescription:  "claude-here",
	InternalName:     "claude-here",
	OriginalFilename: "claude-here.exe",
	Copyright:        "Copyright (c) 2026 Ünïcødé test",
	Comments:         "Unofficial test build",
}

func TestObjectStructure(t *testing.T) {
	obj, err := Object(testInfo)
	if err != nil {
		t.Fatal(err)
	}
	f, err := pe.NewFile(bytes.NewReader(obj))
	if err != nil {
		t.Fatalf("not a valid COFF object: %v", err)
	}
	if f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || len(f.Sections) != 1 || f.Sections[0].Name != ".rsrc" {
		t.Fatalf("machine %#x, sections %d", f.Machine, len(f.Sections))
	}
	s := f.Sections[0]
	if len(s.Relocs) != 1 || s.Relocs[0].Type != 3 || s.Relocs[0].SymbolTableIndex != 0 {
		t.Fatalf("relocations: %+v", s.Relocs)
	}
	if len(f.COFFSymbols) != 1 || f.COFFSymbols[0].SectionNumber != 1 || f.COFFSymbols[0].StorageClass != 3 {
		t.Fatalf("symbols: %+v", f.COFFSymbols)
	}
	data, err := s.Data()
	if err != nil {
		t.Fatal(err)
	}
	// The relocated field holds the data's offset within the section.
	at := s.Relocs[0].VirtualAddress
	off, size := le32(data[at:]), le32(data[at+4:])
	if int(off+size) > len(data) {
		t.Fatalf("data entry points outside the section: off %d size %d len %d", off, size, len(data))
	}
	// VS_VERSIONINFO header: total length, value length (the 52-byte fixed info), type 0 (binary).
	if got := le16(data[off:]); uint32(got) != size {
		t.Errorf("VS_VERSIONINFO length %d, data entry size %d", got, size)
	}
	if vl, typ := le16(data[off+2:]), le16(data[off+4:]); vl != 52 || typ != 0 {
		t.Errorf("VS_VERSIONINFO value length %d type %d, want 52 and 0", vl, typ)
	}

	if _, err := Object(Info{Version: "dev", ProductName: "x"}); err == nil {
		t.Error("accepted a bad version")
	}
	if _, err := Object(Info{Version: "v1.0.0"}); err == nil {
		t.Error("accepted a missing product name")
	}
	if _, err := Object(Info{Version: "v1.0.0", ProductName: "a\x00b"}); err == nil {
		t.Error("accepted a NUL in a string")
	}
}

// TestEmbeddedInExe links the object into a real program and reads the
// version back through the Windows API, as Explorer and signing tools do.
func TestEmbeddedInExe(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("the object is amd64-only")
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		goTool = filepath.Join(runtime.GOROOT(), "bin", "go.exe")
	}
	dir := t.TempDir()
	obj, err := Object(testInfo)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"go.mod":  "module example.com/vi\n\ngo 1.22\n",
		"main.go": "package main\n\nfunc main() {}\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "rsrc_windows_amd64.syso"), obj, 0o644); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "vi.exe")
	cmd := exec.Command(goTool, "build", "-trimpath", "-o", exe, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOFLAGS=", "GOWORK=off", "CGO_ENABLED=0", "GOOS=windows", "GOARCH=amd64")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build with the .syso failed: %v\n%s", err, out)
	}

	size, err := windows.GetFileVersionInfoSize(exe, nil)
	if err != nil {
		t.Fatalf("Windows found no version info in the exe: %v", err)
	}
	buf := make([]byte, size)
	if err := windows.GetFileVersionInfo(exe, 0, size, unsafe.Pointer(&buf[0])); err != nil {
		t.Fatal(err)
	}

	var fixed *windows.VS_FIXEDFILEINFO
	var n uint32
	if err := windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\`, unsafe.Pointer(&fixed), &n); err != nil {
		t.Fatal(err)
	}
	if fixed.Signature != 0xFEEF04BD || fixed.FileVersionMS != 1<<16|2 || fixed.FileVersionLS != 3<<16 ||
		fixed.ProductVersionMS != 1<<16|2 || fixed.ProductVersionLS != 3<<16 || fixed.FileFlags != vsFFPrerelease ||
		fixed.FileFlagsMask != 0x3F || fixed.FileOS != 0x00040004 || fixed.FileType != 1 || fixed.FileSubtype != 0 {
		t.Errorf("fixed info: %+v", *fixed)
	}

	var tr *[2]uint16
	if err := windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\VarFileInfo\Translation`, unsafe.Pointer(&tr), &n); err != nil || n != 4 {
		t.Fatalf("translation: %v (%d bytes)", err, n)
	}
	if tr[0] != langUSEnglish || tr[1] != codepageUTF16 {
		t.Errorf("translation %04x/%04x", tr[0], tr[1])
	}

	if v, err := ProductVersion(exe); err != nil || v != "1.2.3-rc.1" {
		t.Errorf("ProductVersion = %q, %v; want %q", v, err, "1.2.3-rc.1")
	}

	for key, want := range map[string]string{
		"ProductName":      "claude-here",
		"ProductVersion":   "1.2.3-rc.1",
		"FileVersion":      "1.2.3-rc.1",
		"FileDescription":  "claude-here",
		"InternalName":     "claude-here",
		"OriginalFilename": "claude-here.exe",
		"LegalCopyright":   "Copyright (c) 2026 Ünïcødé test",
		"Comments":         "Unofficial test build",
	} {
		var p *uint16
		if err := windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\StringFileInfo\040904B0\`+key, unsafe.Pointer(&p), &n); err != nil {
			t.Errorf("%s: %v", key, err)
			continue
		}
		if got := windows.UTF16PtrToString(p); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestProductVersion(t *testing.T) {
	// The test binary has no version information.
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if v, err := ProductVersion(self); err == nil {
		t.Errorf("exe without version info: got %q, want an error", v)
	}
	if _, err := ProductVersion(filepath.Join(t.TempDir(), "missing.exe")); err == nil {
		t.Error("missing file: want an error")
	}
}

func le16(b []byte) uint16 { return uint16(b[0]) | uint16(b[1])<<8 }
func le32(b []byte) uint32 { return uint32(le16(b)) | uint32(le16(b[2:]))<<16 }
