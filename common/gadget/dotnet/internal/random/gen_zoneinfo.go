//go:build ignore

// Command gen_zoneinfo writes zoneinfo_names.txt from the IANA time zone database
// shipped with the Go toolchain, so RandTimezone draws from the same canonical zone
// names as the standard library without a hand-maintained list. The posix and right
// variant trees and the non-zone files (zone.tab, leapseconds, ...) are dropped.
// Regenerate with: go generate ./random
package random

import (
	"archive/zip"
	"go/build"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func main() {
	archivePath := filepath.Join(build.Default.GOROOT, "lib", "time", "zoneinfo.zip")
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		log.Fatalf("open %s: %v", archivePath, err)
	}
	defer func() { _ = reader.Close() }()

	var names []string
	for _, file := range reader.File {
		if name := file.Name; isCanonicalZone(name) {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	content := strings.Join(names, "\n") + "\n"
	if err := os.WriteFile("zoneinfo_names.txt", []byte(content), 0o600); err != nil {
		log.Fatalf("write zoneinfo_names.txt: %v", err)
	}
	log.Printf("wrote %d zone names", len(names))
}

func isCanonicalZone(name string) bool {
	if strings.HasPrefix(name, "posix/") || strings.HasPrefix(name, "right/") {
		return false
	}
	base := name
	if idx := strings.LastIndex(name, "/"); idx >= 0 {
		base = name[idx+1:]
	}
	if base == "" || strings.Contains(base, ".") {
		return false
	}

	return name[0] >= 'A' && name[0] <= 'Z'
}
