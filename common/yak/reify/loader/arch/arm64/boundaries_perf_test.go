package arm64

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

func TestIsInsideKnownFunctionIndexedAndCrossing(t *testing.T) {
	const count = 50000
	base := uint64(0x100000000)
	scanner := &boundaryScanner{
		hints: core.BoundaryHints{
			ExecSections: []core.Region{{Address: base, Size: count*0x40 + 0x1000}},
		},
		entries: make(map[uint64]*arm64Boundary, count+8),
	}
	startAdd := time.Now()
	for i := uint64(0); i < count; i++ {
		addr := base + i*0x40
		scanner.add(addr, 0x30, "", core.BoundarySymbol, prioritySymbol)
	}
	// Overlapping outer boundary spanning across an inner unsized boundary.
	outerAddr := base + count*0x40
	scanner.add(outerAddr, 0x100, "outer", core.BoundarySymbol, prioritySymbol)
	scanner.add(outerAddr+0x20, 0, "inner_unsized", core.BoundaryFunctionStart, priorityFunctionStart)

	startQuery := time.Now()
	for i := uint64(0); i < count; i++ {
		addr := base + i*0x40
		gotStart, gotSize, ok := scanner.isInsideKnownFunction(addr + 0x10)
		if !ok || gotStart != addr || gotSize != 0x30 {
			t.Fatalf("inside query %d: got (0x%x, 0x%x, %v), want (0x%x, 0x30, true)", i, gotStart, gotSize, ok, addr)
		}
		if _, _, ok := scanner.isInsideKnownFunction(addr + 0x38); ok {
			t.Fatalf("gap query %d: unexpectedly reported inside known function", i)
		}
	}
	queryElapsed := time.Since(startQuery)
	totalElapsed := time.Since(startAdd)
	if queryElapsed > 2*time.Second {
		t.Fatalf("50k*2 isInsideKnownFunction queries took %v (expected O(log N) milliseconds)", queryElapsed)
	}
	t.Logf("50k add+100k queries: total=%v queries=%v", totalElapsed, queryElapsed)

	// Query past the inner unsized boundary must still resolve to the crossing outer boundary.
	if gotStart, gotSize, ok := scanner.isInsideKnownFunction(outerAddr + 0x80); !ok || gotStart != outerAddr || gotSize != 0x100 {
		t.Fatalf("crossing query = (0x%x, 0x%x, %v), want (0x%x, 0x100, true)", gotStart, gotSize, ok, outerAddr)
	}

	// Inserting an inner boundary after crossingBuilt must also record the enclosing entry.
	lateAddr := base + 10*0x40
	scanner.add(lateAddr+0x10, 0, "late_inner", core.BoundaryCall, priorityCall)
	if gotStart, gotSize, ok := scanner.isInsideKnownFunction(lateAddr + 0x20); !ok || gotStart != lateAddr || gotSize != 0x30 {
		t.Fatalf("post-build crossing query = (0x%x, 0x%x, %v), want (0x%x, 0x30, true)", gotStart, gotSize, ok, lateAddr)
	}
}

func TestDiscoverBoundariesRespectsMetadataOnly(t *testing.T) {
	// Function at 0x1000: bl 0x1020; ret
	// Unindexed function at 0x1020: ret
	var code [0x40]byte
	binary.LittleEndian.PutUint32(code[0x00:], 0x94000008) // bl +0x20 (0x1020)
	binary.LittleEndian.PutUint32(code[0x04:], 0xd65f03c0) // ret
	binary.LittleEndian.PutUint32(code[0x20:], 0xd65f03c0) // ret

	reader, err := core.NewByteReader("arm64-meta-only", bytes.NewReader(code[:]), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	img := &core.Image{
		Symbols: []sym.Symbol{
			{Name: "entry_fn", Address: 0x1000, Size: 8, Kind: sym.SymbolFunction},
		},
	}
	hints := core.BoundaryHints{
		ExecSections: []core.Region{{Address: 0x1000, Offset: 0, Size: uint64(len(code))}},
		MetadataOnly: true,
	}
	res, err := (Parser{}).DiscoverBoundaries(reader, hints, img)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Functions) != 1 || res.Functions[0].Address != 0x1000 {
		t.Fatalf("MetadataOnly discovered %+v, want only symbol at 0x1000", res.Functions)
	}
	if res.Stats.Call != 0 || res.Stats.Scan != 0 {
		t.Fatalf("MetadataOnly ran call/tail scan: %+v", res.Stats)
	}
}
