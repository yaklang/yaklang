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

func openReadOnlyLegacyDatabase(t *testing.T, path string) *gorm.DB {
	t.Helper()
	path, err := filepath.Abs(path)
	require.NoError(t, err)
	dsn := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "mode=ro&_query_only=1"}
	if filepath.VolumeName(path) != "" {
		dsn.Path = "/" + dsn.Path
	}
	db, err := gorm.Open("sqlite3", dsn.String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestNativeIrCodeReadsWithoutStorageFlags(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	writer, err := gorm.Open("sqlite3", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = writer.Close() })
	require.NoError(t, writer.AutoMigrate(&IrCode{}).Error)
	require.NoError(t, writer.Create(&IrCode{ProgramName: "legacy", CodeID: 1, Name: "unchanged"}).Error)
	require.NoError(t, writer.Exec(`ALTER TABLE ir_codes DROP COLUMN storage_flags`).Error)
	require.NoError(t, writer.Close())

	db := openReadOnlyLegacyDatabase(t, path)
	got, err := nativeGetIrCodeItemByIdErr(db, "legacy", 1)
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, "unchanged", got.Name)
	batch, err := nativeGetIrCodesByIds(db, "legacy", []int64{1})
	require.NoError(t, err)
	require.Equal(t, []*IrCode{got}, batch)
}

// The optional archive exercises an unmodified release database through the
// same read API as the lazy loader. Ordinary CI runs the smaller legacy
// fixtures, including the indexes-absent, NULL, and explicit-zero cases.
func TestLegacySQLiteArchive(t *testing.T) {
	path := os.Getenv("YAK_SSA_TEST_LEGACY_ARCHIVE")
	if path == "" {
		t.Skip("set YAK_SSA_TEST_LEGACY_ARCHIVE to test an archived database")
	}
	db := openReadOnlyLegacyDatabase(t, path)
	require.False(t, hasNamedIndex(db, TableIrIndices, "idx_ir_indices_program_var_val"))
	var storageFlagsColumns int
	require.NoError(t, db.DB().QueryRow(`SELECT count(*) FROM pragma_table_info('ir_codes') WHERE name='storage_flags'`).Scan(&storageFlagsColumns))
	require.Zero(t, storageFlagsColumns)
	var program string
	var lastID int64
	require.NoError(t, db.DB().QueryRow("SELECT program_name,max(code_id) FROM ir_codes GROUP BY program_name LIMIT 1").Scan(&program, &lastID))
	var ids []int64
	var expectedCodes []*IrCode
	for _, start := range []int64{0, lastID / 2, lastID} {
		var want IrCode
		require.NoError(t, db.Where("program_name=? AND code_id>=? AND code_id>0", program, start).Order("code_id").First(&want).Error)
		got, err := nativeGetIrCodeItemByIdErr(db, program, want.CodeID)
		require.NoError(t, err)
		require.Equal(t, &want, got)
		ids = append(ids, want.CodeID)
		expectedCodes = append(expectedCodes, &want)
	}
	gotCodes, err := nativeGetIrCodesByIds(db, program, ids)
	require.NoError(t, err)
	require.Equal(t, expectedCodes, gotCodes)
	var nameID int64
	require.NoError(t, db.DB().QueryRow("SELECT variable_id FROM ir_indices_v1 WHERE program_name=? AND variable_id<>0 LIMIT 1", program).Scan(&nameID))
	var expected []int64
	require.NoError(t, db.Model(&IrIndex{}).Where("program_name=? AND (variable_id=? OR class_id=?)", program, nameID, nameID).Pluck("DISTINCT value_id", &expected).Error)
	actual, err := lookupSymbolIDs(context.Background(), db, program, NameMatch, []int64{nameID})
	require.NoError(t, err)
	require.NotEmpty(t, expected)
	require.ElementsMatch(t, expected, actual)
}

func TestLegacyProjectionAfterSamePoolMigration(t *testing.T) {
	db, err := gorm.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	db.DB().SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&IrCode{}).Error)
	require.NoError(t, db.Exec("ALTER TABLE ir_codes DROP COLUMN storage_flags").Error)
	legacy := nativeIrCodeColumnsFor(db)
	require.NoError(t, db.AutoMigrate(&IrCode{}).Error)
	require.NotEqual(t, legacy, nativeIrCodeColumnsFor(db))
	require.Contains(t, nativeIrCodeColumnsFor(db), "COALESCE(storage_flags,0)")
}
