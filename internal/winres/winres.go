// Package winres writes a Windows resource object (.syso) that holds version
// information. The Go linker embeds any .syso file in the main package into
// the exe, where Windows shows it under Properties > Details and code-signing
// services read the product name and version. ProductVersion (Windows only)
// reads the version back from an installed exe.
//
// Only what claude-here needs is supported: one VERSIONINFO resource, US
// English, Unicode strings, amd64. The format is documented by Microsoft
// ("VS_VERSIONINFO", "PE Format: The .rsrc Section", "COFF File Header").
package winres

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Info is the version information to embed.
type Info struct {
	Version          string // "v1.2.3", optionally with a suffix such as "-rc.1"
	ProductName      string
	FileDescription  string
	InternalName     string
	OriginalFilename string
	Copyright        string
	Comments         string
}

// Version is a parsed version: four numbers for the binary fields and the
// text shown to users.
type Version struct {
	Nums       [4]uint16
	Text       string // without the leading "v"
	Prerelease bool
}

// ParseVersion parses "v1.2.3", "1.2.3", "v1.2.3.4" or any of these with a
// "-suffix" or "+suffix".
func ParseVersion(s string) (Version, error) {
	text := strings.TrimPrefix(s, "v")
	core, suffix := text, ""
	if i := strings.IndexAny(text, "-+"); i >= 0 {
		core, suffix = text[:i], text[i:]
	}
	parts := strings.Split(core, ".")
	if core == "" || len(parts) > 4 {
		return Version{}, fmt.Errorf("version %q: want 1 to 4 numbers like v1.2.3", s)
	}
	if suffix != "" && (len(suffix) == 1 || strings.TrimLeft(suffix[1:], "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz.-+") != "") {
		return Version{}, fmt.Errorf("version %q: the suffix may only contain letters, digits, '.', '-' and '+'", s)
	}
	var v Version
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil || p == "" || (len(p) > 1 && p[0] == '0') {
			return Version{}, fmt.Errorf("version %q: %q is not a number from 0 to 65535", s, p)
		}
		v.Nums[i] = uint16(n)
	}
	v.Text = text
	v.Prerelease = strings.HasPrefix(suffix, "-")
	return v, nil
}

const (
	langUSEnglish  = 0x0409
	codepageUTF16  = 0x04B0 // 1200
	rtVersion      = 16     // RT_VERSION
	versionInfoID  = 1      // VS_VERSION_INFO
	vsFFPrerelease = 0x2    // VS_FF_PRERELEASE
)

// Object returns the bytes of an amd64 COFF object file containing a
// VERSIONINFO resource built from info.
func Object(info Info) ([]byte, error) {
	data, err := versionInfo(info)
	if err != nil {
		return nil, err
	}
	rsrc, relocAt := resourceSection(data)
	return coff(rsrc, relocAt), nil
}

// versionInfo builds the VS_VERSIONINFO structure.
func versionInfo(info Info) ([]byte, error) {
	v, err := ParseVersion(info.Version)
	if err != nil {
		return nil, err
	}
	if info.ProductName == "" {
		return nil, errors.New("ProductName is required")
	}

	ms := uint32(v.Nums[0])<<16 | uint32(v.Nums[1])
	ls := uint32(v.Nums[2])<<16 | uint32(v.Nums[3])
	var flags uint32
	if v.Prerelease {
		flags = vsFFPrerelease
	}
	fixed := le32s(
		0xFEEF04BD, // signature
		0x00010000, // structure version
		ms, ls,     // file version
		ms, ls, // product version
		0x3F,       // valid flag bits
		flags,      // flags
		0x00040004, // VOS_NT_WINDOWS32
		0x1,        // VFT_APP
		0, 0, 0,    // subtype, date
	)

	var strs [][]byte
	for _, kv := range [][2]string{
		{"Comments", info.Comments},
		{"FileDescription", info.FileDescription},
		{"FileVersion", v.Text},
		{"InternalName", info.InternalName},
		{"LegalCopyright", info.Copyright},
		{"OriginalFilename", info.OriginalFilename},
		{"ProductName", info.ProductName},
		{"ProductVersion", v.Text},
	} {
		if kv[1] == "" {
			continue
		}
		val, err := utf16z(kv[1])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", kv[0], err)
		}
		n, err := node(kv[0], 1, val, uint16(len(val)/2))
		if err != nil {
			return nil, err
		}
		strs = append(strs, n)
	}
	table, err := node(fmt.Sprintf("%04X%04X", langUSEnglish, codepageUTF16), 1, nil, 0, strs...)
	if err != nil {
		return nil, err
	}
	sfi, err := node("StringFileInfo", 1, nil, 0, table)
	if err != nil {
		return nil, err
	}
	translation, err := node("Translation", 0, le16s(langUSEnglish, codepageUTF16), 4)
	if err != nil {
		return nil, err
	}
	vfi, err := node("VarFileInfo", 1, nil, 0, translation)
	if err != nil {
		return nil, err
	}
	return node("VS_VERSION_INFO", 0, fixed, uint16(len(fixed)), sfi, vfi)
}

// node builds one version-info block: length, value length, type, key,
// padding, value, then each child aligned to 4 bytes. The length covers the
// block up to the end of its last child.
func node(key string, typ uint16, value []byte, valueLen uint16, children ...[]byte) ([]byte, error) {
	k, err := utf16z(key)
	if err != nil {
		return nil, err
	}
	b := le16s(0, valueLen, typ)
	b = append(b, k...)
	b = pad4(b)
	b = append(b, value...)
	for _, c := range children {
		b = pad4(b)
		b = append(b, c...)
	}
	if len(b) > 0xFFFF {
		return nil, fmt.Errorf("version info block %q is too large", key)
	}
	binary.LittleEndian.PutUint16(b, uint16(len(b)))
	return b, nil
}

// resourceSection lays out the .rsrc section: a three-level directory
// (type → id → language) leading to one data entry, followed by the data.
// It returns the section and the offset of the data entry's address field,
// which the linker must relocate.
func resourceSection(data []byte) (sect []byte, relocAt uint32) {
	const (
		dirSize   = 16 + 8 // directory header + one entry
		subdir    = 0x80000000
		typeDir   = 0
		nameDir   = typeDir + dirSize
		langDir   = nameDir + dirSize
		dataEntry = langDir + dirSize
		dataStart = dataEntry + 16
	)
	dir := func(id, target uint32) []byte {
		// characteristics, timestamp, major/minor version, 0 named + 1 id entry, then the entry
		return append(le32s(0, 0), append(le16s(0, 0, 0, 1), le32s(id, target)...)...)
	}
	sect = append(sect, dir(rtVersion, subdir|nameDir)...)
	sect = append(sect, dir(versionInfoID, subdir|langDir)...)
	sect = append(sect, dir(langUSEnglish, dataEntry)...)
	// Address (section offset here; the linker adds the section's address), size, code page, reserved.
	sect = append(sect, le32s(dataStart, uint32(len(data)), 0, 0)...)
	sect = append(sect, data...)
	sect = pad4(sect)
	return sect, dataEntry
}

// coff wraps a .rsrc section in an amd64 COFF object with one relocation
// against the section's own symbol.
func coff(rsrc []byte, relocAt uint32) []byte {
	const (
		fileHeaderSize    = 20
		sectionHeaderSize = 40
		relocSize         = 10
	)
	rawAt := uint32(fileHeaderSize + sectionHeaderSize)
	relocsAt := rawAt + uint32(len(rsrc))
	symbolsAt := relocsAt + relocSize

	var name [8]uint8
	copy(name[:], ".rsrc")
	var b bytes.Buffer
	write := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) } // writes to a bytes.Buffer cannot fail
	write(pe.FileHeader{
		Machine:              pe.IMAGE_FILE_MACHINE_AMD64,
		NumberOfSections:     1,
		PointerToSymbolTable: symbolsAt,
		NumberOfSymbols:      1,
	})
	write(pe.SectionHeader32{
		Name:                 name,
		SizeOfRawData:        uint32(len(rsrc)),
		PointerToRawData:     rawAt,
		PointerToRelocations: relocsAt,
		NumberOfRelocations:  1,
		Characteristics:      pe.IMAGE_SCN_CNT_INITIALIZED_DATA | pe.IMAGE_SCN_MEM_READ,
	})
	b.Write(rsrc)
	write(pe.Reloc{VirtualAddress: relocAt, SymbolTableIndex: 0, Type: 0x0003}) // IMAGE_REL_AMD64_ADDR32NB
	write(pe.COFFSymbol{Name: name, SectionNumber: 1, StorageClass: 3})         // IMAGE_SYM_CLASS_STATIC
	write(uint32(4))                                                            // empty string table
	return b.Bytes()
}

func utf16z(s string) ([]byte, error) {
	if strings.ContainsRune(s, 0) {
		return nil, fmt.Errorf("%q contains a NUL character", s)
	}
	u := append(utf16.Encode([]rune(s)), 0)
	b := make([]byte, 2*len(u))
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}
	return b, nil
}

func pad4(b []byte) []byte {
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

func le16s(vs ...uint16) []byte {
	b := make([]byte, 2*len(vs))
	for i, v := range vs {
		binary.LittleEndian.PutUint16(b[2*i:], v)
	}
	return b
}

func le32s(vs ...uint32) []byte {
	b := make([]byte, 4*len(vs))
	for i, v := range vs {
		binary.LittleEndian.PutUint32(b[4*i:], v)
	}
	return b
}
