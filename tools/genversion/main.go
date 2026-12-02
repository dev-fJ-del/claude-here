// Command genversion writes rsrc_windows_amd64.syso, which makes go build
// embed Windows version information (Properties > Details) in claude-here.exe.
// The release workflow runs it with the release tag before building:
//
//	go run ./tools/genversion -version v0.2.0
//	go build -trimpath -o claude-here.exe .
//
// Plain go build without it works too; the exe then has no version details.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/dev-fJ-del/claude-here/internal/winres"
)

func main() {
	version := flag.String("version", "", "release version, e.g. v0.2.0 (required)")
	out := flag.String("o", "rsrc_windows_amd64.syso", "output file")
	flag.Parse()
	if *version == "" || flag.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "usage: genversion -version v1.2.3 [-o file.syso]")
		os.Exit(2)
	}
	obj, err := winres.Object(winres.Info{
		Version:          *version,
		ProductName:      "claude-here",
		FileDescription:  "claude-here",
		InternalName:     "claude-here",
		OriginalFilename: "claude-here.exe",
		Copyright:        "Copyright (c) 2026 dev-fJ-del. MIT License.",
		Comments:         "Unofficial Windows Explorer menu for Claude Code. Not affiliated with Anthropic.",
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "genversion:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, obj, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "genversion:", err)
		os.Exit(1)
	}
}
