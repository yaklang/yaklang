package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
)

// The wrapper and the prepared linker use the same cache identity.
//
// Go reuses a linked binary when the linker's `-V=full` output is unchanged, so
// the identity MUST cover every input that changes the retained method set: the
// legacy exclude patterns/file and the keep allowlist rules/file.
func printLinkFilterVersion(version, linker, patterns, filterFile, keepRules, keepFile string) error {
	f, err := os.Open(linker)
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return err
	}
	var contents []byte
	if filterFile != "" {
		contents, err = os.ReadFile(filterFile)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	var keepContents []byte
	if keepFile != "" {
		keepContents, err = os.ReadFile(keepFile)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	fmt.Fprintf(hash, "\npatterns=%q\nfile=%q\nkeep=%q\nkeepfile=%q", patterns, contents, keepRules, keepContents)
	prefix, _, _ := strings.Cut(strings.TrimSpace(version), " buildID=")
	// Release Go uses the whole line, development Go uses the final content ID.
	fmt.Printf("%s buildID=yak-reflect-prune/%x\n", prefix, hash.Sum(nil))
	return nil
}

// The Windows build installs the prepared binary as GOTOOLDIR/link.exe and
// invokes it without -toolexec. All ordinary invocations use Go's own flags.
func reportDirectLinkVersion() {
	if len(os.Args) != 2 || os.Args[1] != "-V=full" {
		return
	}
	linker, err := os.Executable()
	if err == nil {
		patterns := strings.TrimSpace(os.Getenv("YAK_REFLECT_PRUNE_EXCLUDE"))
		filterFile := strings.TrimSpace(os.Getenv("YAK_REFLECT_PRUNE_EXCLUDE_FILE"))
		keepRules := strings.TrimSpace(os.Getenv("YAK_REFLECT_PRUNE_KEEP_RULES"))
		keepFile := strings.TrimSpace(os.Getenv("YAK_REFLECT_PRUNE_KEEP_FILE"))
		err = printLinkFilterVersion("link version "+runtime.Version(), linker, patterns, filterFile, keepRules, keepFile)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}
