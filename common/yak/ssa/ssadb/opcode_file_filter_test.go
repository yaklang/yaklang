package ssadb

import (
	"context"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/memedit"
)

// seedOpcodeFileFixture writes three files with four codes each plus one row
// without a source hash (extern/lib) and one whose hash has no source row.
//
//	a.go     code 1-4
//	b.go     code 5-8
//	c.go     code 9-12
//	extern   code 13 (empty hash)
//	missing  code 14 (hash without an ir_sources row)
func seedOpcodeFileFixture(t *testing.T, prog string) {
	t.Helper()
	db := GetDB()
	require.NoError(t, db.AutoMigrate(&IrSource{}).Error)

	codeID := int64(1)
	var codes []*IrCode
	for _, name := range []string{"a.go", "b.go", "c.go"} {
		editor := memedit.NewMemEditor("// " + prog + " " + name)
		editor.SetProgramName(prog)
		editor.SetFolderPath("/src/")
		editor.SetFileName(name)
		source := MarshalFile(editor)
		require.NoError(t, source.Save(db))
		for i := 0; i < 4; i++ {
			codes = append(codes, &IrCode{
				CodeID:         codeID,
				ProgramName:    prog,
				Opcode:         1,
				SourceCodeHash: source.SourceCodeHash,
			})
			codeID++
		}
	}
	codes = append(codes,
		&IrCode{CodeID: codeID, ProgramName: prog, Opcode: 1},
		&IrCode{CodeID: codeID + 1, ProgramName: prog, Opcode: 1, SourceCodeHash: "no-such-source-hash"},
	)
	require.NoError(t, db.CreateInBatches(codes, 50).Error)
}

func pluckFilteredOpcodeIDs(t *testing.T, prog string, includeFiles, excludeFiles []string) []int64 {
	t.Helper()
	query := GetDB().Model(&IrCode{}).Where(TableIrCodes+".program_name = ?", prog)
	query = applyIrCodeFileFilter(query, prog, includeFiles, excludeFiles)
	var ids []int64
	require.NoError(t, query.Pluck(TableIrCodes+".code_id", &ids).Error)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// TestApplyIrCodeFileFilterSelectsIDsInSQL proves the filter runs while the
// id list is plucked. yieldIrCodes only ever loads these ids, so a dropped id
// means the excluded row is never read and no LazyInstruction is built.
func TestApplyIrCodeFileFilterSelectsIDsInSQL(t *testing.T) {
	setupA2LoaderDB(t)
	prog := "opcode-file-filter"
	seedOpcodeFileFixture(t, prog)

	all := []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14}
	withoutB := []int64{1, 2, 3, 4, 9, 10, 11, 12, 13, 14}
	onlyA := []int64{1, 2, 3, 4, 13, 14}
	noFile := []int64{13, 14}

	require.Equal(t, all, pluckFilteredOpcodeIDs(t, prog, nil, nil), "no filter keeps every row")
	require.Equal(t, withoutB, pluckFilteredOpcodeIDs(t, prog, nil, []string{"/src/b.go"}))
	require.Equal(t, onlyA, pluckFilteredOpcodeIDs(t, prog, []string{"/src/a.go"}, nil),
		"include keeps the listed file plus rows that carry no path")
	require.Equal(t, noFile, pluckFilteredOpcodeIDs(t, prog, []string{"/src/a.go"}, []string{"/src/a.go"}),
		"exclude wins over include")
	require.Equal(t, all, pluckFilteredOpcodeIDs(t, prog, nil, []string{"/src/nope.go"}),
		"a file with no rows filters nothing")
}

// TestApplyIrCodeFileFilterAcceptsProgramPrefixedPaths covers filters written
// as editor URLs ("/<program>/src/a.go") next to filters written as bare paths.
func TestApplyIrCodeFileFilterAcceptsProgramPrefixedPaths(t *testing.T) {
	setupA2LoaderDB(t)
	prog := "opcode-file-filter-url"
	seedOpcodeFileFixture(t, prog)

	require.Equal(t,
		pluckFilteredOpcodeIDs(t, prog, nil, []string{"/src/b.go"}),
		pluckFilteredOpcodeIDs(t, prog, nil, []string{"/" + prog + "/src/b.go"}),
		"the program prefix must not change the filtered set")
}

// TestSearchIrCodeByOpcodesWithFileFilterEndToEnd runs the public entry point
// used by ssa: opcode match plus file filter, then the row load.
func TestSearchIrCodeByOpcodesWithFileFilterEndToEnd(t *testing.T) {
	setupA2LoaderDB(t)
	prog := "opcode-file-filter-e2e"
	seedOpcodeFileFixture(t, prog)

	ctx := context.Background()
	collect := func(includeFiles, excludeFiles []string) []int64 {
		ch := SearchIrCodeByOpcodesWithFileFilter(GetDB(), ctx, prog, includeFiles, excludeFiles, 1)
		var ids []int64
		for ir := range ch {
			ids = append(ids, ir.CodeID)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		return ids
	}

	require.Equal(t, []int64{1, 2, 3, 4, 9, 10, 11, 12, 13, 14}, collect(nil, []string{"/src/b.go"}))
	require.Equal(t, []int64{1, 2, 3, 4, 13, 14}, collect([]string{"/src/a.go"}, nil))
	require.Equal(t, []int64{13, 14}, collect(nil, []string{"/src/a.go", "/src/b.go", "/src/c.go"}),
		"every file excluded leaves only the rows that carry no path")
}

func TestBuildSQLPathSetCoversStoredForms(t *testing.T) {
	paths := buildSQLPathSet([]string{"/src/a.go"}, "prog")
	require.Contains(t, paths, "/src/a.go")
	require.Contains(t, paths, "src/a.go")
	require.Contains(t, paths, "/prog/src/a.go", "the stored folder path carries the program name")
	require.True(t, sort.SliceIsSorted(paths, func(i, j int) bool { return paths[i] < paths[j] }))

	prefixed := buildSQLPathSet([]string{"prog/src/b.go"}, "prog")
	require.Contains(t, prefixed, "/src/b.go", "an editor URL is stripped to its bare path")
	require.Contains(t, prefixed, "/prog/src/b.go")
}

// seedOpcodeBench spreads codesPerFile codes over three files under prog.
func seedOpcodeBench(b *testing.B, prog string, codesPerFile int) {
	b.Helper()
	db := GetDB()
	require.NoError(b, db.AutoMigrate(&IrSource{}).Error)
	codeID := int64(1)
	var codes []*IrCode
	for _, name := range []string{"a.go", "b.go", "c.go"} {
		editor := memedit.NewMemEditor("// " + prog + " " + name)
		editor.SetProgramName(prog)
		editor.SetFolderPath("/src/")
		editor.SetFileName(name)
		source := MarshalFile(editor)
		require.NoError(b, source.Save(db))
		for i := 0; i < codesPerFile; i++ {
			codes = append(codes, &IrCode{CodeID: codeID, ProgramName: prog, Opcode: 1, SourceCodeHash: source.SourceCodeHash})
			codeID++
		}
	}
	require.NoError(b, db.CreateInBatches(codes, 200).Error)
}

// BenchmarkOpcodeFileFilter compares loading every opcode match and filtering
// in memory (the previous shape) with filtering while plucking ids. Two of
// three files are excluded, so the old shape loads three times the rows.
func BenchmarkOpcodeFileFilter(b *testing.B) {
	setupA2LoaderDB(b)
	prog := "opcode-file-bench"
	seedOpcodeBench(b, prog, 200)
	exclude := []string{"/src/b.go", "/src/c.go"}
	ctx := context.Background()

	b.Run("filter-after-load", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			deleteCache(prog)
			ch := SearchIrCodeByOpcodes(GetDB(), ctx, prog, 1)
			kept := 0
			for range FilterIrCodeChan(ctx, ch, exclude, FileFilterExclude, prog) {
				kept++
			}
			if kept != 200 {
				b.Fatalf("kept=%d, want 200", kept)
			}
		}
	})
	b.Run("filter-in-sql", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			deleteCache(prog)
			kept := 0
			for range SearchIrCodeByOpcodesWithFileFilter(GetDB(), ctx, prog, nil, exclude, 1) {
				kept++
			}
			if kept != 200 {
				b.Fatalf("kept=%d, want 200", kept)
			}
		}
	})
}
