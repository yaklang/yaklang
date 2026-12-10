package gzip_embed

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// embedArchiveDirective matches a //go:embed directive and captures its file list.
var embedArchiveDirective = regexp.MustCompile(`//go:embed\s+([^\n]+)`)

// archiveObfuscationAllowlist lists paths whose archives are intentionally kept
// as plain gzip. These are test/benchmark fixtures that exercise the legacy
// plain-archive compatibility path, not shipped resources.
func archiveObfuscationAllowlist() []string {
	return []string{
		filepath.Join("common", "utils", "gzip_embed", "test"),
		filepath.Join("common", "utils", "resources_monitor", "testdata"),
		filepath.Join("common", "ai", "rag", "test"),
	}
}

// TestEmbeddedArchivesAreXORObfuscated pins the resource convention used by the
// shipped resource archives (common/yso/resources/static.xor): an embedded archive is
// the gzip/tar payload XOR-encoded as a whole, so its first bytes are not the
// gzip magic 1f 8b 08. A plain archive means the build step forgot the XOR key,
// which silently defeats the resource obfuscation and hides a format drift.
//
// Archives that do not exist in the working tree are skipped: they are produced
// by the release build (scripts/generate-compressed-assets.sh) and are XORed by
// default there.
func TestEmbeddedArchivesAreXORObfuscated(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}

	allowlist := archiveObfuscationAllowlist()
	isAllowed := func(rel string) bool {
		for _, prefix := range allowlist {
			if strings.HasPrefix(rel, prefix+string(filepath.Separator)) {
				return true
			}
		}
		return false
	}

	var violations []string
	checked := 0

	err = filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() {
			switch info.Name() {
			case ".git", "node_modules", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		matches := embedArchiveDirective.FindAllStringSubmatch(string(raw), -1)
		if len(matches) == 0 {
			return nil
		}

		relFile, relErr := filepath.Rel(root, path)
		if relErr != nil {
			relFile = path
		}
		for _, m := range matches {
			for _, name := range strings.Fields(m[1]) {
				if !strings.HasSuffix(name, ".tar.gz") && !strings.HasSuffix(name, ".xor") {
					continue
				}
				archive := filepath.Join(filepath.Dir(path), name)
				header, err := os.ReadFile(archive)
				if err != nil || len(header) < 3 {
					// Produced by the release build, not committed.
					continue
				}
				relArchive, relErr := filepath.Rel(root, archive)
				if relErr != nil {
					relArchive = archive
				}
				if isAllowed(relArchive) {
					continue
				}
				checked++
				if header[0] == 0x1f && header[1] == 0x8b && header[2] == 0x08 {
					violations = append(violations, relArchive+" (embedded by "+relFile+")")
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("scan repository: %v", err)
	}

	if len(violations) > 0 {
		t.Fatalf("embedded archives must be XOR-obfuscated like common/yso/resources/static.xor; "+
			"regenerate them with gzip-embed so the gzip bytes are XOR-encoded (plain gzip found in %d archive(s)):\n  %s",
			len(violations), strings.Join(violations, "\n  "))
	}
	if checked == 0 {
		t.Fatal("no embedded archive matched; the scan may be broken")
	}
	t.Logf("checked %d embedded archives, all XOR-obfuscated", checked)
}
