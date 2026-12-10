package ssadb

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/memedit"
)

func seedScale(b *testing.B, prog string, files, codesPerFile int) {
	b.Helper()
	db := GetDB()
	require.NoError(b, db.AutoMigrate(&IrSource{}).Error)
	codeID := int64(1)
	var sources []*IrSource
	for i := 0; i < files; i++ {
		editor := memedit.NewMemEditor(fmt.Sprintf("// %s %d", prog, i))
		editor.SetProgramName(prog)
		editor.SetFolderPath(fmt.Sprintf("/pkg%d/", i%50))
		editor.SetFileName(fmt.Sprintf("f%d.go", i))
		sources = append(sources, MarshalFile(editor))
	}
	require.NoError(b, db.CreateInBatches(sources, 500).Error)
	var codes []*IrCode
	for i := 0; i < files; i++ {
		for j := 0; j < codesPerFile; j++ {
			codes = append(codes, &IrCode{CodeID: codeID, ProgramName: prog, Opcode: 1, SourceCodeHash: sources[i].SourceCodeHash})
			codeID++
		}
		if len(codes) >= 20000 {
			require.NoError(b, db.CreateInBatches(codes, 500).Error)
			codes = codes[:0]
		}
	}
	if len(codes) > 0 {
		require.NoError(b, db.CreateInBatches(codes, 500).Error)
	}
}

// BenchmarkOpcodeFileFilterScale guards the SQL plan on a project-sized
// database: 10000 source files, 100000 codes. An include filter must not turn
// into a full row load, and the exclude subquery must not become correlated.
func BenchmarkOpcodeFileFilterScale(b *testing.B) {
	if testing.Short() {
		b.Skip("writes 100000 codes")
	}
	setupA2LoaderDB(b)
	prog := "opcode-scale-bench"
	seedScale(b, prog, 10000, 10)
	var exclude []string
	for i := 0; i < 50; i++ {
		exclude = append(exclude, fmt.Sprintf("/pkg%d/f%d.go", i%50, i))
	}
	ctx := context.Background()

	b.Run("filter-after-load", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			deleteCache(prog)
			ch := SearchIrCodeByOpcodes(GetDB(), ctx, prog, 1)
			for range FilterIrCodeChan(ctx, ch, exclude, FileFilterExclude, prog) {
			}
		}
	})
	b.Run("filter-in-sql", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			deleteCache(prog)
			for range SearchIrCodeByOpcodesWithFileFilter(GetDB(), ctx, prog, nil, exclude, 1) {
			}
		}
	})

	include := []string{"/pkg0/f0.go"}
	b.Run("include-after-load", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			deleteCache(prog)
			ch := SearchIrCodeByOpcodes(GetDB(), ctx, prog, 1)
			for range FilterIrCodeChan(ctx, ch, include, FileFilterInclude, prog) {
			}
		}
	})
	b.Run("include-in-sql", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			deleteCache(prog)
			for range SearchIrCodeByOpcodesWithFileFilter(GetDB(), ctx, prog, include, nil, 1) {
			}
		}
	})
}
