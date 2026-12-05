package ssadb

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils/memedit"
)

// TestLegacyDataFormatCompatibility ensures that MarshalFile produces FolderPath compatible with legacy data
// (containing programName and trailing slash)
func TestLegacyDataFormatCompatibility(t *testing.T) {
	sourceCode := "test code"
	programName := "application"
	folderPath := "/path/to/folder/"
	// Legacy format: /programName/path/to/folder/
	expectedFolderPath := "/application/path/to/folder/"

	editor := memedit.NewMemEditor(sourceCode)
	editor.SetProgramName(programName)
	editor.SetFolderPath(folderPath)
	editor.SetFileName("test.jsp")

	irSource := MarshalFile(editor)

	// Simulate BeforeSave behavior which adds leading slash if missing
	// We call BeforeSave directly to verify the final stored path
	_ = irSource.BeforeSave(&gorm.DB{})

	assert.Equal(t, expectedFolderPath, irSource.FolderPath, "FolderPath should be compatible with legacy format")
}

// The optional archive exercises an unmodified release database through the
// same read API as the lazy loader. Ordinary CI runs the smaller legacy
// fixtures, including the indexes-absent, NULL, and explicit-zero cases.
func TestLegacySQLiteArchive(t *testing.T) {
	path := os.Getenv("YAK_SSA_TEST_LEGACY_ARCHIVE")
	if path == "" {
		t.Skip("set YAK_SSA_TEST_LEGACY_ARCHIVE to test an archived database")
	}
	path, err := filepath.Abs(path)
	require.NoError(t, err)
	dsn := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "mode=ro&_query_only=1"}
	if filepath.VolumeName(path) != "" {
		dsn.Path = "/" + dsn.Path
	}
	db, err := gorm.Open("sqlite3", dsn.String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.False(t, hasNamedIndex(db, TableIrIndices, "idx_ir_indices_program_var_val"))
	var program string
	var lastID int64
	require.NoError(t, db.DB().QueryRow("SELECT program_name,max(code_id) FROM ir_codes GROUP BY program_name LIMIT 1").Scan(&program, &lastID))
	for _, start := range []int64{0, lastID / 2, lastID} {
		var want IrCode
		require.NoError(t, db.Where("program_name=? AND code_id>=?", program, start).Order("code_id").First(&want).Error)
		got := GetIrCodeItemById(db, program, want.CodeID)
		require.Equal(t, &want, got)
	}
	var nameID int64
	require.NoError(t, db.DB().QueryRow("SELECT variable_id FROM ir_indices_v1 WHERE program_name=? AND variable_id<>0 LIMIT 1", program).Scan(&nameID))
	var expected []int64
	require.NoError(t, db.Model(&IrIndex{}).Where("program_name=? AND (variable_id=? OR class_id=?)", program, nameID, nameID).Pluck("DISTINCT value_id", &expected).Error)
	actual, err := lookupSymbolIDs(context.Background(), db, program, NameMatch, []int64{nameID})
	require.NoError(t, err)
	require.NotEmpty(t, expected)
	require.ElementsMatch(t, expected, actual)
}
