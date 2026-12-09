package xref

import (
	"context"
	"io"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

type fakeParser struct {
	refs []core.Xref
}

func (fakeParser) Kind() core.Architecture { return core.ArchAMD64 }
func (fakeParser) Name() string            { return "fake" }
func (fakeParser) Available() bool         { return true }
func (fakeParser) Check(core.Target) error { return nil }
func (p fakeParser) Parse(context.Context, core.ParseRequest) (*core.ParseResult, error) {
	return &core.ParseResult{IR: &core.LowIR{}}, nil
}
func (p fakeParser) ScanXrefs(context.Context, core.XrefRequest) ([]core.Xref, error) {
	return p.refs, nil
}

func TestScanAttributesReferencesToFunctions(t *testing.T) {
	code := make([]byte, 0x100)
	reader, err := core.NewByteReader("fixture", bytesReaderAt(code), int64(len(code)))
	require.NoError(t, err)
	parser := fakeParser{refs: []core.Xref{
		{From: 0x1010, To: 0x2000, Kind: core.XrefRIPRead, Instruction: "lea rdi, [rip+0x...]"},
		{From: 0x1050, To: 0x2000, Kind: core.XrefRIPRead, Instruction: "mov rax, [rip+0x...]"},
		{From: 0x1020, To: 0x3000, Kind: core.XrefRIPRead, Instruction: "mov rbx, [rip+0x...]"},
	}}
	artifact := &core.Artifact{
		Target: core.Target{Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image: &core.Image{Symbols: []sym.Symbol{
			{Name: "first", Kind: sym.SymbolFunction, Address: 0x1000, Size: 0x50},
		}},
		Hints:  &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x1000, Offset: 0, Size: 0x100}}},
		Reader: reader,
		Parser: parser,
	}
	result, err := Scan(context.Background(), artifact, Options{Targets: []uint64{0x2000}, Discover: true})
	require.NoError(t, err)
	require.Len(t, result.Refs, 2)
	require.Equal(t, uint64(0x1010), result.Refs[0].From)
	require.Equal(t, "first", result.Refs[0].FuncName)
	require.Equal(t, uint64(0x1000), result.Refs[0].FuncAddress)
	require.Equal(t, ConfidenceHeuristic, result.Refs[0].Confidence)
	require.Equal(t, uint64(0x1050), result.Refs[1].From)
	require.Empty(t, result.Refs[1].FuncName)
	require.Equal(t, 2, result.Stats.Xrefs)
	require.Equal(t, uint64(0x100), result.Stats.ScannedBytes)
}

type sliceReaderAt []byte

func bytesReaderAt(data []byte) sliceReaderAt { return sliceReaderAt(data) }

func (r sliceReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(r)) {
		return 0, io.EOF
	}
	n := copy(p, r[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}
