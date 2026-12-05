package filesys

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
)

func TestCreateLocalFSHashCanonicalSyntaxFlowLineEndings(t *testing.T) {
	dir := t.TempDir()
	rule := filepath.Join(dir, "rule.sf")
	lf := []byte("desc(title: \"test\")\nvalue as $hit\nalert $hit\n")
	crlf := []byte("desc(title: \"test\")\r\nvalue as $hit\r\nalert $hit\r\n")
	hash := func(ext string) string {
		t.Helper()
		digest, err := CreateLocalFSHash(dir, WithIncludeExts(ext))
		require.NoError(t, err)
		return digest
	}

	require.NoError(t, os.WriteFile(rule, lf, 0o644))
	want := codec.Sha256([]byte(codec.Sha256(lf)))
	require.Equal(t, want, hash(".sf"))
	require.NoError(t, os.WriteFile(rule, crlf, 0o644))
	require.Equal(t, want, hash(".sf"))

	require.NoError(t, os.WriteFile(filepath.Join(dir, "data.bin"), crlf, 0o644))
	require.Equal(t, codec.Sha256([]byte(codec.Sha256(crlf))), hash(".bin"))
}
