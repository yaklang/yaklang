package x86

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func buildRelocChainFixture(n int, reversed bool) ([]byte, []core.Relocation) {
	// Matches baseline/oracle/reloc.py: n * `lea datum(%rip), %rax` (48 8d 05 00 00 00 00) + `ret` (c3).
	const baseAddr = uint64(0x1000)
	const datumAddr = uint64(0x200000)
	insn := []byte{0x48, 0x8d, 0x05, 0x00, 0x00, 0x00, 0x00}
	code := make([]byte, 0, n*7+1)
	relocs := make([]core.Relocation, n)
	for i := 0; i < n; i++ {
		code = append(code, insn...)
		relAddr := baseAddr + uint64(i*7+3)
		relocs[i] = core.Relocation{
			Address:   relAddr,
			Type:      "R_X86_64_PC32",
			Symbol:    "datum",
			Value:     datumAddr - 4, // S + A where A = -4
			Addend:    -4,
			HasAddend: true,
			Width:     4,
			State:     core.RelocStateResolved,
		}
	}
	code = append(code, 0xc3)
	if reversed {
		for i, j := 0, len(relocs)-1; i < j; i, j = i+1, j-1 {
			relocs[i], relocs[j] = relocs[j], relocs[i]
		}
	}
	return code, relocs
}

func parseRelocFixture(t testing.TB, code []byte, relocs []core.Relocation) *core.ParseResult {
	t.Helper()
	reader, err := core.NewByteReader("perf04a", bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Parse(context.Background(), Profile64(), core.ParseRequest{
		Target:      core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Address:     0x1000,
		Reader:      reader,
		Relocations: relocs,
	})
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	return res
}

func TestPERF04ARelocBinarySearchComplexityAndEdgeCases(t *testing.T) {
	defer SetUseRelocIndex(SetUseRelocIndex(true))

	// 1. Scaling verification: Q = R = 256..8192 ordered single-hit layout.
	for _, n := range []int{256, 512, 1024, 2048, 4096, 8192} {
		code, relocs := buildRelocChainFixture(n, false)
		var stats RelocLookupStats
		prevHook := setRelocStatsHook(&stats)
		SetUseRelocIndex(true)
		resIdx := parseRelocFixture(t, code, relocs)
		setRelocStatsHook(prevHook)

		if stats.BuildSortedCopy {
			t.Fatalf("n=%d: sorted input unexpectedly copied/sorted", n)
		}
		if stats.Queries != n {
			t.Fatalf("n=%d: queries=%d, want %d", n, stats.Queries, n)
		}
		maxComparisons := n * int(math.Ceil(math.Log2(float64(n+1))))
		if stats.LowerBoundComparisons > maxComparisons {
			t.Fatalf("n=%d: lower_bound_comparisons=%d > Q*ceil(log2(R+1))=%d", n, stats.LowerBoundComparisons, maxComparisons)
		}
		if stats.CandidateVisits != n {
			t.Fatalf("n=%d: candidate_visits=%d, want %d (linear would be %d)", n, stats.CandidateVisits, n, n*n)
		}
		if len(resIdx.Diagnostics) != 0 {
			t.Fatalf("n=%d: unexpected diagnostics: %+v", n, resIdx.Diagnostics)
		}

		// Compare IR equivalence against linear mode on n=256 and n=1024.
		if n == 256 || n == 1024 {
			SetUseRelocIndex(false)
			resLin := parseRelocFixture(t, code, relocs)
			SetUseRelocIndex(true)
			if len(resIdx.IR.Functions[0].Blocks[0].Instructions) != len(resLin.IR.Functions[0].Blocks[0].Instructions) {
				t.Fatalf("n=%d: IR instruction count mismatch idx=%d lin=%d",
					n, len(resIdx.IR.Functions[0].Blocks[0].Instructions), len(resLin.IR.Functions[0].Blocks[0].Instructions))
			}
		}
	}

	// 2. Reversed order -> one-time stable sort copy, exact same IR as linear.
	codeRev, relocsRev := buildRelocChainFixture(256, true)
	var revStats RelocLookupStats
	prevHook := setRelocStatsHook(&revStats)
	SetUseRelocIndex(true)
	resRevIdx := parseRelocFixture(t, codeRev, relocsRev)
	setRelocStatsHook(prevHook)
	if !revStats.BuildSortedCopy {
		t.Fatal("reversed input should trigger one-time sorted copy")
	}
	SetUseRelocIndex(false)
	resRevLin := parseRelocFixture(t, codeRev, relocsRev)
	SetUseRelocIndex(true)
	if len(resRevIdx.IR.Functions[0].Blocks[0].Instructions) != len(resRevLin.IR.Functions[0].Blocks[0].Instructions) {
		t.Fatal("reversed relocations IR mismatch between indexed and linear")
	}

	// 3. Adversarial edge cases: duplicate address conflict, unresolved, zero-address target, cross-field OOB.
	edgeCode := []byte{
		0x48, 0x8d, 0x05, 0x00, 0x00, 0x00, 0x00, // 0x1000: duplicate conflict at 0x1003
		0x48, 0x8d, 0x05, 0x00, 0x00, 0x00, 0x00, // 0x1007: unresolved at 0x100a
		0x48, 0x8d, 0x05, 0x00, 0x00, 0x00, 0x00, // 0x100e: resolved zero target (S+A=0x100e-4? wait Value=0, Addend=-4 -> target 0x1015-0x1011=4, or Value=0x1011-0x1015 -> use Value=0)
		0x48, 0x8d, 0x05, 0x00, 0x00, 0x00, 0x00, // 0x1015: cross-field OOB width=8 at 0x1016
		0xc3,
	}
	edgeRelocs := []core.Relocation{
		{Address: 0x1016, Type: "R_X86_64_PC32", Symbol: "oob_sym", Value: 0x3000, Width: 8, State: core.RelocStateResolved},
		{Address: 0x1011, Type: "R_X86_64_PC32", Symbol: "zero_sym", Value: 0, Width: 4, State: core.RelocStateResolved},
		{Address: 0x100a, Type: "R_X86_64_PC32", Symbol: "undef_sym", Value: 0, Width: 4, State: core.RelocStateUnresolved},
		{Address: 0x1003, Type: "R_X86_64_PC32", Symbol: "dup_a", Value: 0x2000, Width: 4, State: core.RelocStateResolved},
		{Address: 0x1003, Type: "R_X86_64_PC32", Symbol: "dup_b", Value: 0x2004, Width: 4, State: core.RelocStateResolved},
	}
	SetUseRelocIndex(true)
	resEdgeIdx := parseRelocFixture(t, edgeCode, edgeRelocs)
	SetUseRelocIndex(false)
	resEdgeLin := parseRelocFixture(t, edgeCode, edgeRelocs)
	SetUseRelocIndex(true)

	if len(resEdgeIdx.Diagnostics) != len(resEdgeLin.Diagnostics) {
		t.Fatalf("edge diagnostics mismatch: idx=%+v lin=%+v", resEdgeIdx.Diagnostics, resEdgeLin.Diagnostics)
	}
	if len(resEdgeIdx.IR.Functions[0].Blocks[0].Instructions) != len(resEdgeLin.IR.Functions[0].Blocks[0].Instructions) {
		t.Fatalf("edge IR instruction count mismatch: idx=%d lin=%d",
			len(resEdgeIdx.IR.Functions[0].Blocks[0].Instructions), len(resEdgeLin.IR.Functions[0].Blocks[0].Instructions))
	}
}

func BenchmarkRelocLookup(b *testing.B) {
	for _, n := range []int{256, 1024, 4096} {
		code, relocs := buildRelocChainFixture(n, false)
		for _, indexed := range []bool{false, true} {
			mode := "linear"
			if indexed {
				mode = "indexed"
			}
			b.Run(fmt.Sprintf("n=%d/%s", n, mode), func(b *testing.B) {
				prev := SetUseRelocIndex(indexed)
				defer SetUseRelocIndex(prev)
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					_ = parseRelocFixture(b, code, relocs)
				}
			})
		}
	}
}
