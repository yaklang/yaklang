package ssaapi_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/sfreport"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// TestDBProgramInit_NoFullEditorLoad proves that FromDatabase/ssa.GetProgram
// does not create all source editors (RuneOffsetMap) at initialization time.
// On Hadoop with 11K sources, this would create ~1.19GB of RuneOffsetMap.
// The LRU(2000) on irSourceCache should prevent this, but we verify.
func TestDBProgramInit_NoFullEditorLoad(t *testing.T) {
	programName := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), programName)

	// Compile a small multi-file Go project
	_, err := ssaapi.Parse(
		`package main
import "fmt"
func main() { fmt.Println(add(1, 2)) }
func add(a, b int) int { return a + b }`,
		ssaapi.WithLanguage(ssaconfig.GO),
		ssaconfig.WithSetProgramName(programName),
	)
	require.NoError(t, err)

	// Count ir_sources in DB
	var sourceCount int64
	ssadb.GetDBInProgram(programName).Table("ir_sources").Count(&sourceCount)
	require.Greater(t, sourceCount, int64(0), "should have sources in DB")
	t.Logf("ir_sources in DB: %d", sourceCount)

	// Record heap before FromDatabase
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	t.Logf("Before FromDatabase: HeapInuse=%dMB HeapObjects=%d",
		before.HeapInuse/1024/1024, before.HeapObjects)

	// Load program from database (DBRead mode)
	prog, err := ssaapi.FromDatabase(programName)
	require.NoError(t, err)
	require.NotNil(t, prog)

	// Record heap immediately after FromDatabase (before any rule scan)
	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	t.Logf("After FromDatabase: HeapInuse=%dMB HeapObjects=%d",
		after.HeapInuse/1024/1024, after.HeapObjects)

	heapDelta := int64(after.HeapInuse) - int64(before.HeapInuse)
	objDelta := int64(after.HeapObjects) - int64(before.HeapObjects)
	t.Logf("Heap delta: %dMB, Objects delta: %d", heapDelta/1024/1024, objDelta)

	// The delta should be small — FromDatabase should NOT load all source
	// editors at init. If sourceCount is small (e.g. 3), the delta should
	// be < 10MB. For large projects (11K sources), the LRU(2000) should
	// prevent loading all at once.
	// For this small test: delta should be < 50MB
	require.Less(t, heapDelta, int64(50*1024*1024),
		"FromDatabase heap delta (%dMB) should be < 50MB — should not load all editors at init",
		heapDelta/1024/1024)

	// Verify the program is usable
	require.Equal(t, programName, prog.GetProgramName(),
		"FromDatabase should return the correct program")
}

func TestDBProgramInit_ReportReusesShardedSource(t *testing.T) {
	t.Setenv("YAK_SSA_SINGLE_DB", "")
	db, err := consts.CreateSSAProjectDatabaseRaw(filepath.Join(t.TempDir(), "catalog.db"))
	require.NoError(t, err)
	old := ssadb.GetDB()
	ssadb.SetDB(db)
	t.Cleanup(func() {
		ssadb.SetDB(old)
		require.NoError(t, db.Close())
	})

	const name, code = "report-source-shard", "x = 42\nprintln(x)\n"
	fs := filesys.NewVirtualFs()
	fs.AddFile("/src/main.yak", code)
	_, err = ssaapi.ParseProjectWithFS(fs, ssaapi.WithLanguage(ssaconfig.Yak), ssaapi.WithSetProgramName(name))
	require.NoError(t, err)
	t.Cleanup(func() {
		ssaapi.ProgramCache.Remove(name)
		require.NoError(t, ssadb.DeleteProgramChecked(db, name))
	})
	program, err := ssadb.GetApplicationProgram(name)
	require.NoError(t, err)
	require.NotEmpty(t, program.IrDBPath)

	var source, root ssadb.IrSource
	reader := ssadb.GetDBInProgram(name)
	require.NoError(t, reader.Where("file_name = ?", "main.yak").First(&source).Error)
	require.NoError(t, reader.Where("folder_path = ? AND file_name = ?", "/", name).First(&root).Error)
	require.Equal(t, name, root.ProgramName)
	file := &sfreport.File{Path: source.FolderPath + source.FileName, IrSourceHash: source.SourceCodeHash}
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		return file.SaveToDB(tx, name)
	}))
	var catalogRows int64
	require.NoError(t, db.Model(&ssadb.IrSource{}).Where("source_code_hash = ?", file.IrSourceHash).Count(&catalogRows).Error)
	require.Zero(t, catalogRows)

	// An older report import may already have left an empty catalog row.
	placeholder := &ssadb.IrSource{ProgramName: "older-report", SourceCodeHash: file.IrSourceHash, QuotedCode: `""`}
	require.NoError(t, db.Create(placeholder).Error)
	editor, err := ssadb.GetEditorByHash(file.IrSourceHash)
	require.NoError(t, err)
	require.Equal(t, code, editor.GetSourceCode())
}
