//go:build !irify_exclude

package sfbuildin

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/syntaxflow/sfdb"
	"github.com/yaklang/yaklang/common/utils/filesys"
)

func TestBuiltinRuleUpgradeMetadata(t *testing.T) {
	// Release clients compare this generated content hash. The gzip monitor's
	// runtime hash identifies the archive bytes, including packaging metadata.
	hash, err := filesys.CreateLocalFSHash("buildin", filesys.WithIncludeExts(".sf"))
	require.NoError(t, err)
	require.Equal(t, hash, consts.ExistedSyntaxFlowEmbedFSHash, "installed clients use this hash to detect updates")

	// The C and Java rules already had this version before their descriptions changed.
	const previousDescriptionVersion = "20261202.0001"
	for _, tc := range []struct{ path, previousVersion string }{
		{"general/insecure-api/detect-insecure-websocket.sf", "20261109.0001"},
		{"c/cwe-77-command-injection/c-command-injection.sf", previousDescriptionVersion},
		{"c/cwe-89-sql-injection/c-sql-injection.sf", previousDescriptionVersion},
		{"java/cwe-611-xxe/java-sax-transformer-factory-unsafe.sf", previousDescriptionVersion},
		{"java/cwe-611-xxe/java-saxbuilder-unsafe.sf", previousDescriptionVersion},
		{"java/cwe-611-xxe/java-saxparser-factory-unsafe.sf", previousDescriptionVersion},
		{"java/cwe-611-xxe/java-saxreader-unsafe.sf", previousDescriptionVersion},
		{"java/cwe-611-xxe/java-transformer-factory-unsafe.sf", previousDescriptionVersion},
		{"java/cwe-611-xxe/java-xml-input-factory-unsafe.sf", previousDescriptionVersion},
		{"java/cwe-611-xxe/java-xmlreader-factory-unsafe.sf", previousDescriptionVersion},
		{"java/cwe-611-xxe/java-xstream-unsafe.sf", previousDescriptionVersion},
	} {
		t.Run(tc.path, func(t *testing.T) {
			path := filepath.Join("buildin", tc.path)
			source, err := os.ReadFile(path)
			require.NoError(t, err)
			expected, err := buildRuleInfoFromLocalFile("buildin", path, string(source))
			require.NoError(t, err)
			packaged, err := sfdb.GetRuleInfo(expected.RuleID)
			require.NoError(t, err)
			require.Equal(t, expected.Hash, packaged.Hash)
			require.True(t, sfdb.CheckNewerVersion(packaged.Version, tc.previousVersion),
				"clients with version %s must see the corrected rule as an upgrade", tc.previousVersion)
		})
	}
}

// A readable but partial/stale gzip archive must not pass by validating only
// the files it happens to contain. Compare the complete set and canonical bytes.
func TestBuiltinRiskEmbeddedParity(t *testing.T) {
	// init() has already opened the embedded filesystem; byte parity needs no
	// rule compilation or database synchronization.
	embedded := make(map[string][]byte)
	err := filesys.Recursive(".", filesys.WithFileSystem(ruleFSWithHash), filesys.WithFileStat(func(path string, info fs.FileInfo) error {
		if !strings.HasSuffix(info.Name(), ".sf") {
			return nil
		}
		raw, err := ruleFSWithHash.ReadFile(path)
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(strings.TrimPrefix(filepath.ToSlash(path), "./"), "buildin/")
		if _, exists := embedded[name]; exists {
			t.Errorf("duplicate embedded rule path: %s", name)
		}
		embedded[name] = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	err = filepath.WalkDir("buildin", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".sf") {
			return err
		}
		count++
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(filepath.ToSlash(path), "buildin/")
		if value, ok := embedded[name]; !ok || !bytes.Equal(value, bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))) {
			t.Errorf("missing or stale embedded rule: %s", name)
		}
		delete(embedded, name)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count == 0 || len(embedded) > 0 {
		t.Fatalf("source count=%d, unexpected embedded paths=%d", count, len(embedded))
	}
	t.Logf("all %d embedded rules match the LF-normalized checkout", count)
}
