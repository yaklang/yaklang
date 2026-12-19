package xref

import (
	"context"
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type addrRangeParser struct{}

func (addrRangeParser) Kind() core.Architecture { return core.ArchARM64 }
func (addrRangeParser) Name() string            { return "arm64-test" }
func (addrRangeParser) Available() bool         { return true }
func (addrRangeParser) Check(core.Target) error { return nil }
func (addrRangeParser) Parse(context.Context, core.ParseRequest) (*core.ParseResult, error) {
	return &core.ParseResult{IR: &core.LowIR{}}, nil
}
func (addrRangeParser) ScanXrefs(_ context.Context, req core.XrefRequest) ([]core.Xref, error) {
	data, err := req.Reader.Bytes(0, uint64(req.Reader.Size()))
	if err != nil {
		return nil, err
	}
	var out []core.Xref
	for off := 0; off+4 <= len(data); off += 4 {
		val := binary.LittleEndian.Uint32(data[off : off+4])
		if val == 0xdeadbeef {
			out = append(out, core.Xref{
				From:        req.Address + uint64(off),
				To:          0x2000,
				Kind:        core.XrefCall,
				Instruction: "bl 0x2000",
				Size:        4,
			})
		}
	}
	return out, nil
}

func TestScanLargeWindowParallelDeterminism(t *testing.T) {
	const size = 2<<20 + 64
	code := make([]byte, size)
	binary.LittleEndian.PutUint32(code[0x100:], 0xdeadbeef)
	binary.LittleEndian.PutUint32(code[512<<10:], 0xdeadbeef)
	binary.LittleEndian.PutUint32(code[(1<<20)+16:], 0xdeadbeef)
	binary.LittleEndian.PutUint32(code[(2<<20)-4:], 0xdeadbeef)

	reader, err := core.NewByteReader("large", bytesReaderAt(code), int64(len(code)))
	require.NoError(t, err)
	artifact := &core.Artifact{
		Target: core.Target{Architecture: core.ArchARM64, Bits: 64, ByteOrder: core.LittleEndian},
		Hints:  &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x100000, Offset: 0, Size: size}}},
		Reader: reader,
		Parser: addrRangeParser{},
	}
	r1, err := Scan(context.Background(), artifact, Options{Targets: []uint64{0x2000}})
	require.NoError(t, err)
	r2, err := Scan(context.Background(), artifact, Options{Targets: []uint64{0x2000}})
	require.NoError(t, err)
	require.Len(t, r1.Refs, 4)
	require.Equal(t, r1.Refs, r2.Refs)
}
