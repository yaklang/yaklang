package x86

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

func TestDiscoverBoundariesManySymbolsFastAndNonOverlappingGap(t *testing.T) {
	const count = 10000
	codeSize := uint64(count*16 + 64)
	code := bytes.Repeat([]byte{0xc3}, int(codeSize))
	// Gap functions aligned at 16 bytes after symbol functions (push rbp; mov rbp, rsp; ret).
	gapStart := count * 16
	copy(code[gapStart:], []byte{0x55, 0x48, 0x89, 0xe5, 0xc3, 0xcc, 0xcc, 0xcc, 0xcc, 0xcc, 0xcc, 0xcc, 0xcc, 0xcc, 0xcc, 0xcc})
	copy(code[gapStart+16:], []byte{0x55, 0x48, 0x89, 0xe5, 0xc3})

	symbols := make([]sym.Symbol, count)
	for i := 0; i < count; i++ {
		symbols[i] = sym.Symbol{
			Name:    fmt.Sprintf("fn_%d", i),
			Address: 0x1000 + uint64(i*16),
			Kind:    sym.SymbolFunction,
		}
	}
	reader, err := core.NewByteReader("many.bin", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	hints := core.BoundaryHints{
		ExecSections: []core.Region{{Address: 0x1000, Offset: 0, Size: codeSize}},
	}
	image := &core.Image{Symbols: symbols}
	start := time.Now()
	res, err := discoverBoundaries(Profile64(), reader, hints, image)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("discoverBoundaries took too long: %v", elapsed)
	}
	if len(res.Functions) < count+2 {
		t.Fatalf("got %d functions, want at least %d including the two in the gap", len(res.Functions), count+2)
	}
	for i := 0; i+1 < len(res.Functions); i++ {
		cur := res.Functions[i]
		next := res.Functions[i+1]
		if cur.Size > 0 && cur.Address+cur.Size > next.Address {
			t.Fatalf("overlapping boundaries: [%#x, %#x) and %#x", cur.Address, cur.Address+cur.Size, next.Address)
		}
	}
}

func TestDiscoverBoundaries32BitStrippedMSVCProloguesAndTailCall(t *testing.T) {
	// Simulate a stripped 32-bit PE .text with:
	//   0x401000..0x40101f: merged .rdata pointer table (non-code)
	//   0x401020: callee with MSVC hotpatch prologue (8b ff 55 8b ec ... c3)
	//   0x401030: CRT helper reached via backward near-JMP tail call from entry,
	//             calling 0x401020 and 0x401050 (leaf helper without prologue)
	//   0x401050: leaf function (31 c0 c3) discovered via direct call
	//   0x401060: unreferenced dispatch handler with hotpatch prologue (8b ff 55 8b ec 5d c3)
	//   0x401070: entry stub: call 0x401020; jmp 0x401030 (backward tail call)
	code := bytes.Repeat([]byte{0xcc}, 0x90)
	// Merged .rdata bytes at 0x401000
	copy(code[0x00:], []byte{0x58, 0x32, 0x43, 0x00, 0xa8, 0x32, 0x43, 0x00})
	// 0x401020: mov edi, edi; push ebp; mov ebp, esp; pop ebp; ret
	copy(code[0x20:], []byte{0x8b, 0xff, 0x55, 0x8b, 0xec, 0x5d, 0xc3})
	// 0x401030: push ebp; mov ebp, esp; call +0x18 (0x401050); pop ebp; ret
	//   next after call at 0x401033 is 0x401038; 0x401050 - 0x401038 = 0x18
	copy(code[0x30:], []byte{0x55, 0x8b, 0xec, 0xe8, 0x18, 0x00, 0x00, 0x00, 0x5d, 0xc3})
	// 0x401050: xor eax, eax; ret (leaf function, no prologue)
	copy(code[0x50:], []byte{0x31, 0xc0, 0xc3})
	// 0x401060: mov edi, edi; push ebp; mov ebp, esp; pop ebp; ret (unreferenced callback)
	copy(code[0x60:], []byte{0x8b, 0xff, 0x55, 0x8b, 0xec, 0x5d, 0xc3})
	// 0x401070: call 0x401020 (rel = 0x401020 - 0x401075 = -0x55 = 0xffffffab);
	//           jmp  0x401030 (rel = 0x401030 - 0x40107a = -0x4a = 0xffffffb6)
	copy(code[0x70:], []byte{0xe8, 0xab, 0xff, 0xff, 0xff, 0xe9, 0xb6, 0xff, 0xff, 0xff})

	reader, err := core.NewByteReader("wow64.exe", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	entry := uint64(0x401070)
	hints := core.BoundaryHints{
		ExecSections: []core.Region{{Address: 0x401000, Offset: 0, Size: uint64(len(code))}},
	}
	image := &core.Image{Entry: &entry}
	res, err := discoverBoundaries(Profile32(), reader, hints, image)
	if err != nil {
		t.Fatal(err)
	}
	got := map[uint64]core.FunctionBoundary{}
	for _, fn := range res.Functions {
		got[fn.Address] = fn
	}
	for _, want := range []uint64{0x401020, 0x401030, 0x401050, 0x401060, 0x401070} {
		if _, ok := got[want]; !ok {
			t.Fatalf("missing expected 32-bit function at 0x%x; got=%v", want, res.Functions)
		}
	}
	for i := 0; i+1 < len(res.Functions); i++ {
		cur := res.Functions[i]
		next := res.Functions[i+1]
		if cur.Size > 0 && cur.Address+cur.Size > next.Address {
			t.Fatalf("overlapping boundaries: [%#x, %#x) and %#x", cur.Address, cur.Address+cur.Size, next.Address)
		}
	}
}

// TestBoundaryWalkKeepsVEXLength pins the walker to the parser's decoder. A raw
// x86asm decode of c4-e2-7d-5a-06 returns POP with length 4, because x86asm has
// no AVX tables, and the function then ends inside the vector instruction.
func TestBoundaryWalkKeepsVEXLength(t *testing.T) {
	code := make([]byte, 32)
	copy(code, []byte{0xc4, 0xe2, 0x7d, 0x5a, 0x06, 0xc3})
	for i := 6; i < len(code); i++ {
		code[i] = 0xcc
	}
	reader, err := core.NewByteReader("vex.bin", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	hints := core.BoundaryHints{ExecSections: []core.Region{{Address: 0x1000, Offset: 0, Size: uint64(len(code))}}}
	image := &core.Image{Symbols: []sym.Symbol{{Name: "f", Address: 0x1000, Kind: sym.SymbolFunction}}}
	result, err := discoverBoundaries(Profile64(), reader, hints, image)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Functions) == 0 {
		t.Fatal("no boundaries discovered")
	}
	found := result.Functions[0]
	if found.Address != 0x1000 {
		t.Fatalf("first boundary at %#x", found.Address)
	}
	if found.Size != 6 {
		t.Fatalf("function size = %d, want 6 (vector instruction plus ret)", found.Size)
	}
}
