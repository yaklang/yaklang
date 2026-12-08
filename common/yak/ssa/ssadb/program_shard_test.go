package ssadb

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/utils/memedit"
)

func TestShardPublishReadReplaceAndDelete(t *testing.T) {
	t.Setenv("YAK_SSA_SINGLE_DB", "")
	dir := t.TempDir()
	db, err := consts.CreateSSAProjectDatabaseRaw(filepath.Join(dir, "catalog.db"))
	require.NoError(t, err)
	old := GetDB()
	SetDB(db)
	t.Cleanup(func() { SetDB(old); db.Close() })
	build := func(name, text string) string {
		b, err := BeginProgramShard(db, name)
		require.NoError(t, err)
		require.NotNil(t, b)
		defer b.Close()
		var tableCount int
		require.NoError(t, b.writer.DB().QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name LIKE 'ir_%'").Scan(&tableCount))
		require.Equal(t, 10, tableCount)
		require.NoError(t, b.writer.Create(&IrCode{ProgramName: name, CodeID: 1, Name: text}).Error)
		editor := memedit.NewMemEditor(text)
		editor.SetProgramName(name)
		editor.SetFileName("main.yak")
		require.NoError(t, b.writer.Create(MarshalFile(editor)).Error)
		require.NoError(t, b.Publish(context.Background(), &IrProgram{ProgramName: name, ProgramKind: Application}))
		return b.path
	}
	original := build("target", "old")
	require.Equal(t, "old", GetIrCodeItemById(db, "target", 1).Name)
	var catalogRows int
	require.NoError(t, db.Model(&IrCode{}).Count(&catalogRows).Error)
	require.Zero(t, catalogRows)
	aborted, err := BeginProgramShard(db, "target")
	require.NoError(t, err)
	require.Equal(t, "old", GetIrCodeItemById(db, "target", 1).Name)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, aborted.Publish(canceled, &IrProgram{ProgramName: "target"}), context.Canceled)
	aborted.Close()
	require.NoFileExists(t, aborted.path+".building")
	staged := build("stage", "new")
	require.NoError(t, FinalizeStagedProgramChecked(db, "stage", "target", true))
	require.NoFileExists(t, original)
	require.Equal(t, "new", GetIrCodeItemById(db, "target", 1).Name)
	var ids []int64
	for row := range YieldIrCode(db, nil, "target") {
		ids = append(ids, row.CodeID)
		require.Equal(t, "new", row.Name)
	}
	require.Equal(t, []int64{1}, ids)
	ed, err := GetEditorByFileName("/target/main.yak")
	require.NoError(t, err)
	require.Equal(t, "new", ed.GetSourceCode())
	require.NoError(t, DeleteProgramChecked(db, "target"))
	require.NoFileExists(t, staged)
	files, err := os.ReadDir(filepath.Join(dir, "programs"))
	require.NoError(t, err)
	require.Empty(t, files)
}

func TestShardConcurrentRecompileWhileOldReaderContinuesLazyReads(t *testing.T) {
	t.Setenv("YAK_SSA_SINGLE_DB", "")
	db, err := consts.CreateSSAProjectDatabaseRaw(filepath.Join(t.TempDir(), "catalog.db"))
	require.NoError(t, err)
	old := GetDB()
	SetDB(db)
	t.Cleanup(func() { SetDB(old); db.Close() })

	const name = "leased-program"
	const coldID = 33
	publish := func(t *testing.T, text string) string {
		shard, err := BeginProgramShard(db, name)
		require.NoError(t, err)
		defer shard.Close()
		editor := memedit.NewMemEditor(text)
		editor.SetProgramName(name)
		editor.SetFileName("main.yak")
		source := MarshalFile(editor)
		for _, row := range []any{
			&IrCode{ProgramName: name, CodeID: 1, Name: text + "_first"},
			&IrCode{ProgramName: name, CodeID: 2, Name: text + "_neighbor"},
			&IrCode{ProgramName: name, CodeID: coldID, Name: text + "_cold"},
			&IrType{ProgramName: name, TypeId: 1, String: text},
			&IrConst{ProgramName: name, ConstID: 1, Kind: int64(IrConstKindString), String: text},
			&IrOffset{ProgramName: name, ValueID: coldID, FileHash: source.SourceCodeHash, VariableName: "value", EndOffset: int64(len(text))},
			source,
		} {
			require.NoError(t, shard.Writer().Create(row).Error)
		}
		require.NoError(t, shard.Publish(context.Background(), &IrProgram{ProgramName: name, ProgramKind: Application}))
		return shard.path
	}
	firstPath := publish(t, "first")
	t.Cleanup(func() {
		if ref, err := programShardReference(db, name); err != nil || ref != "" {
			require.NoError(t, DeleteProgramChecked(db, name))
		}
	})
	readerA, releaseA := OpenProgramDBWithLease(name)
	defer releaseA()
	require.NoError(t, readerA.Error)
	require.Equal(t, "first_first", ReadIrCodeWithNeighbors(readerA, name, 1).Name)
	_, cached := GetIrCodeCacheForDB(readerA, name).Get(coldID)
	require.False(t, cached)
	shardReaders.Lock()
	evictShardReaderLocked(firstPath)
	shardReaders.Unlock()
	reopened, release := OpenProgramDBWithLease(name)
	defer release()
	require.NoError(t, reopened.Error)
	require.Same(t, readerA.DB(), reopened.DB())
	release()

	var secondPath string
	t.Run("publish replacement", func(t *testing.T) { secondPath = publish(t, "second") })
	require.NotEmpty(t, secondPath)
	require.FileExists(t, firstPath)
	_, err = openShardReader(firstPath, name)
	require.Error(t, err)
	readerB, releaseB := OpenProgramDBWithLease(name)
	defer releaseB()
	require.NoError(t, readerB.Error)

	check := func(db *gorm.DB, text string) {
		t.Helper()
		require.Equal(t, text+"_neighbor", ReadIrCodeWithNeighbors(db, name, 2).Name)
		require.Equal(t, text+"_cold", ReadIrCodeWithNeighbors(db, name, coldID).Name)
		require.Equal(t, text, GetIrTypeById(db, name, 1).String)
		require.Equal(t, text, GetIrConstValue(db, name, 1).Raw())
		offsets, err := GetOffsetByVariableInDB(db, "value", coldID, name)
		require.NoError(t, err)
		require.Len(t, offsets, 1)
		editor, start, end, err := offsets[0].GetStartAndEndPositionsInDB(db)
		require.NoError(t, err)
		require.Equal(t, text, editor.GetRangeByPosition(start, end).GetText())
		require.Equal(t, text, editor.GetSourceCode())
	}
	check(readerA, "first")
	check(readerB, "second")
	releaseA()
	releaseA()
	require.NoFileExists(t, firstPath)
	require.ErrorContains(t, readerA.DB().Ping(), "closed")
	require.FileExists(t, secondPath)
	check(readerB, "second")

	// Abandon a second lease and collect it after the explicit reader exits.
	abandoned := RetainShard(readerB)
	require.NoError(t, DeleteProgramChecked(db, name))
	releaseB()
	require.FileExists(t, secondPath)
	runtime.KeepAlive(abandoned)
	require.Eventually(t, func() bool {
		runtime.GC()
		_, err := os.Stat(secondPath)
		return os.IsNotExist(err)
	}, 5*time.Second, 20*time.Millisecond)
}

func TestRenamedShardLookupQueryPlans(t *testing.T) {
	t.Setenv("YAK_SSA_SINGLE_DB", "")
	db, err := consts.CreateSSAProjectDatabaseRaw(filepath.Join(t.TempDir(), "catalog.db"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	const old, name = "staged's name", "public's name"
	shard, err := BeginProgramShard(db, old)
	require.NoError(t, err)
	require.NotNil(t, shard)
	defer shard.Close()
	editor := memedit.NewMemEditor("println(42)")
	editor.SetProgramName(old)
	editor.SetFolderPath("/nested/")
	editor.SetFileName("main.yak")
	source := MarshalFile(editor)
	root := MarshalFolder([]string{"/", old})
	require.Equal(t, old, root.ProgramName)
	// Older writers stored this explicit program-root folder under "/".
	root.ProgramName = "/"
	for _, row := range []any{
		&IrCode{ProgramName: old, CodeID: 1},
		&IrOffset{ProgramName: old, ValueID: 1, FileHash: source.SourceCodeHash},
		&IrIndex{ProgramName: old, ValueID: 1},
		&IrType{ProgramName: old, TypeId: 1},
		&IrConst{ProgramName: old, ConstID: 1},
		&IrNamePool{ProgramName: old, Name: "symbol"},
		source, root,
	} {
		require.NoError(t, shard.Writer().Create(row).Error)
	}
	// Give the planner selective secondary indexes after Publish runs optimize.
	var names []IrNamePool
	var sources []IrSource
	for i := 0; i < 128; i++ {
		names = append(names, IrNamePool{ProgramName: old, Name: fmt.Sprintf("name_%d", i)})
		sources = append(sources, IrSource{
			ProgramName: old, SourceCodeHash: fmt.Sprintf("hash_%d", i), FileName: "other.yak",
			FolderPath: fmt.Sprintf("/%s/dir_%d/", old, i), QuotedCode: `"x = 42"`,
		})
	}
	require.NoError(t, shard.Writer().CreateInBatches(names, 128).Error)
	require.NoError(t, shard.Writer().CreateInBatches(sources, 128).Error)
	require.NoError(t, shard.Publish(context.Background(), &IrProgram{ProgramName: old, ProgramKind: Application}))
	require.NoError(t, FinalizeStagedProgramChecked(db, old, name, false))
	t.Cleanup(func() { require.NoError(t, DeleteProgramChecked(db, name)) })
	reader := programIRDB(db, name)
	require.NoError(t, reader.Error)

	for _, test := range []struct {
		label, table, predicate string
		args                    []any
		index                   string
	}{
		{"code", TableIrCodes, "code_id = ?", []any{1}, "ux_ir_codes_program_code (program_name=? AND code_id=?)"},
		{"offset", TableIrOffsets, "value_id = ?", []any{1}, "ux_ir_offsets_program_value_file_range (program_name=? AND value_id=?)"},
		{"index", TableIrIndices, "value_id = ?", []any{1}, "idx_ir_indices_program_value (program_name=? AND value_id=?)"},
		{"type", TableIrTypes, "type_id = ?", []any{1}, "ux_ir_types_program_type (program_name=? AND type_id=?)"},
		{"constant", TableIrConstPool, "const_id = ?", []any{1}, "ux_ir_const_pool_program_const (program_name=? AND const_id=?)"},
		{"name", TableIrNamePool, "name = ?", []any{"symbol"}, "idx_ir_name_pool_program_name_name (program_name=? AND name=?)"},
		{"source hash", TableIrSources, "source_code_hash = ?", []any{source.SourceCodeHash}, "(source_code_hash=?)"},
		{"source folder", TableIrSources, "folder_path = ?", []any{"/" + name + "/nested/"}, "idx_ir_sources_folder_file (folder_path=?)"},
		{"source root", TableIrSources, "folder_path = ? AND file_name = ?", []any{"/", name}, "idx_ir_sources_folder_file (folder_path=?"},
	} {
		t.Run(test.label, func(t *testing.T) {
			query := "SELECT program_name FROM " + quoteSQLIdent(test.table) + " WHERE program_name = ? AND " + test.predicate
			args := append([]any{name}, test.args...)
			rows, err := reader.DB().Query("EXPLAIN QUERY PLAN "+query, args...)
			require.NoError(t, err)
			defer rows.Close()
			var details []string
			for rows.Next() {
				var id, parent, unused int
				var detail string
				require.NoError(t, rows.Scan(&id, &parent, &unused, &detail))
				t.Log(detail)
				details = append(details, detail)
			}
			require.NoError(t, rows.Err())
			plan := strings.Join(details, "\n")
			require.Contains(t, plan, "SEARCH")
			require.Contains(t, plan, test.index)
			require.NotContains(t, plan, "SCAN")

			var found string
			require.NoError(t, reader.DB().QueryRow(query, args...).Scan(&found))
			require.Equal(t, name, found)
			args[0] = old
			require.ErrorIs(t, reader.DB().QueryRow(query, args...).Scan(&found), sql.ErrNoRows)
		})
	}

	var rootRow, fileRow IrSource
	require.NoError(t, reader.Where("folder_path = ? AND file_name = ?", "/", name).First(&rootRow).Error)
	require.Equal(t, name, rootRow.ProgramName)
	require.Equal(t, root.SourceCodeHash, rootRow.SourceCodeHash)
	require.NoError(t, reader.Where("folder_path = ? AND file_name = ?", "/"+name+"/nested/", "main.yak").First(&fileRow).Error)
	require.Equal(t, source.SourceCodeHash, fileRow.SourceCodeHash)
}

// A single-database compile has no shard rows. An unresolved source hash must
// remember that fact instead of issuing ir_programs and pragma lookups on every
// reload. Publishing a shard invalidates the memory so the next lookup sees it.
func TestShardForSourceCachesShardlessCatalog(t *testing.T) {
	db, err := gorm.Open("sqlite3", filepath.Join(t.TempDir(), "catalog.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&IrProgram{}).Error)

	dir := t.TempDir()
	stop, err := StartSQLFileLog(dir)
	require.NoError(t, err)
	attachSQLLogger(db)
	logPath := filepath.Join(dir, "db.log")
	countProgramsQueries := func() int {
		raw, readErr := os.ReadFile(logPath)
		require.NoError(t, readErr)
		return strings.Count(string(raw), "ir_programs")
	}

	_, err = shardForSource(db, "missing-hash", "")
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	first := countProgramsQueries()
	require.Positive(t, first)

	_, err = shardForSource(db, "missing-hash", "")
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	require.Equal(t, first, countProgramsQueries(), "a shardless catalog must not be queried twice")

	invalidateSourceDirectory()
	_, err = shardForSource(db, "missing-hash", "")
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	require.Greater(t, countProgramsQueries(), first, "invalidation must let a published shard be discovered")
	stop()
}
