package reify_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/amd64"
)

type synthSection struct {
	name  string
	vaddr uint64
	data  []byte
	exec  bool
	write bool
}

func buildSyntheticAMD64Artifact(t *testing.T, secs []synthSection, symbols []symbol.Symbol) *core.Artifact {
	t.Helper()
	var buf bytes.Buffer
	buf.Write(make([]byte, 64))
	mappedSections := make([]core.Section, 0, len(secs))
	var mappedExec []core.Region
	for _, s := range secs {
		off := uint64(buf.Len())
		buf.Write(s.data)
		sz := uint64(len(s.data))
		mappedSections = append(mappedSections, core.Section{
			Name:           s.name,
			FileOffset:     off,
			VirtualAddress: s.vaddr,
			FileSize:       sz,
			MemorySize:     sz,
			Alloc:          true,
			Writable:       s.write,
		})
		if s.exec {
			mappedExec = append(mappedExec, core.Region{Address: s.vaddr, Offset: off, Size: sz})
		}
	}
	data := buf.Bytes()
	reader, err := core.NewByteReader("synthetic-amd64", bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	img := &core.Image{
		Sections: mappedSections,
	}
	img.SetSymbols(symbols)
	return &core.Artifact{
		Origin: core.Origin{Name: "synthetic-amd64", Size: int64(len(data))},
		Kind:   core.KindNative,
		Format: core.FormatELF,
		Target: core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Image:  img,
		Hints:  &core.BoundaryHints{ExecSections: mappedExec},
		Reader: reader,
		Parser: amd64.Parser{},
	}
}

func recoverFunctionC(t *testing.T, art *core.Artifact, fnName string) string {
	t.Helper()
	ctx := context.Background()
	parsed, err := asm2lowir.Parse(ctx, art, asm2lowir.WithFunction(fnName))
	require.NoError(t, err)
	ssaRes, err := lowir2ssa.Convert(ctx, parsed.IR, lowir2ssa.WithMachineModel())
	require.NoError(t, err)
	rendered, err := ssa2source.RenderDetailed(ctx, ssaRes.Program, art, ssaRes.Machine, ssa2source.RenderOptions{})
	require.NoError(t, err)
	return rendered.Text
}

func compileAndRunSingleFunc(t *testing.T, recoveredC string, harnessC string) string {
	t.Helper()
	cc, err := exec.LookPath("clang")
	if err != nil {
		cc, err = exec.LookPath("gcc")
		if err != nil {
			t.Skip("no C compiler available")
		}
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "test.c")
	bin := filepath.Join(dir, "test.exe")
	full := recoveredC + "\n" + harnessC
	require.NoError(t, os.WriteFile(src, []byte(full), 0o644))
	out, err := exec.Command(cc, "-O1", "-Wno-everything", "-o", bin, src).CombinedOutput()
	require.NoError(t, err, "compile failed:\n%s\n--- C ---\n%s", string(out), full)
	runOut, err := exec.Command(bin).CombinedOutput()
	require.NoError(t, err, "run failed: %s", string(runOut))
	return strings.TrimSpace(string(runOut))
}

func TestG16ReachableCFGOverlappingPrefixAndEmbeddedData(t *testing.T) {
	// 1. Overlapping decode after opaque complementary Jcc pair:
	//    test edi, edi; jz +3; jnz +1; .byte 0xe8 (junk prefix); mov eax, 42; ret
	codeOverlap := []byte{
		0x85, 0xff, // test edi, edi
		0x74, 0x03, // jz +3 -> +0x7
		0x75, 0x01, // jnz +1 -> +0x7
		0xe8,                         // unreachable overlapping prefix byte
		0xb8, 0x2a, 0x00, 0x00, 0x00, // mov eax, 42
		0xc3, // ret
	}
	// 2. Embedded invalid opcode data skipped by jump:
	//    jmp +4; .byte 0x06, 0x0e, 0xff, 0xff; mov eax, 85; ret
	codeEmbed := []byte{
		0xeb, 0x04, // jmp +4 -> +0x6
		0x06, 0x0e, 0xff, 0xff, // embedded non-instruction bytes in .text
		0xb8, 0x55, 0x00, 0x00, 0x00, // mov eax, 85
		0xc3, // ret
	}
	text := make([]byte, 0x40)
	copy(text[0x00:], codeOverlap)
	copy(text[0x20:], codeEmbed)

	art := buildSyntheticAMD64Artifact(
		t,
		[]synthSection{{name: ".text", vaddr: 0x401000, exec: true, data: text}},
		[]symbol.Symbol{
			{Name: "fn_overlap", Address: 0x401000, Size: 0x20, Kind: symbol.SymbolFunction},
			{Name: "fn_embed", Address: 0x401020, Size: 0x20, Kind: symbol.SymbolFunction},
		},
	)

	src1 := recoverFunctionC(t, art, "fn_overlap")
	require.Contains(t, src1, "fn_overlap")
	got1 := compileAndRunSingleFunc(t, src1, `
#include <stdio.h>
int main(void) { printf("%llu\n", (unsigned long long)reify_fn_overlap(7)); return 0; }
`)
	require.Equal(t, "42", got1)

	src2 := recoverFunctionC(t, art, "fn_embed")
	require.Contains(t, src2, "fn_embed")
	got2 := compileAndRunSingleFunc(t, src2, `
#include <stdio.h>
int main(void) { printf("%llu\n", (unsigned long long)reify_fn_embed()); return 0; }
`)
	require.Equal(t, "85", got2)
}

func TestG17IntraFunctionPCSelfLocationAndColdUnlikelyBranch(t *testing.T) {
	// 1. Intra-function PC self-location reading inline .text data (4422):
	//    call over_data (+4); .long 4422; over_data: pop rax; mov eax, [rax]; ret
	var pcInline bytes.Buffer
	pcInline.Write([]byte{0xe8, 0x04, 0x00, 0x00, 0x00}) // call +4 (pushes 0x401005, jumps to 0x401009)
	_ = binary.Write(&pcInline, binary.LittleEndian, uint32(4422))
	pcInline.Write([]byte{
		0x58,       // pop rax
		0x8b, 0x00, // mov eax, [rax]
		0xc3, // ret
	})

	// 2. Intra-function PC self-location reading .rodata via call $+5; pop rax; add rax, delta:
	//    at 0x401020: call 0x401025 (pushes 0x401025); pop rax; add rax, (0x403000 - 0x401025); mov eax, [rax]; ret
	var pcRodata bytes.Buffer
	pcRodata.Write([]byte{0xe8, 0x00, 0x00, 0x00, 0x00}) // call $+5 -> 0x401025
	pcRodata.Write([]byte{0x58})                         // pop rax (= 0x401025)
	pcRodata.Write([]byte{0x48, 0x05})                   // add rax, imm32
	_ = binary.Write(&pcRodata, binary.LittleEndian, uint32(0x403000-0x401025))
	pcRodata.Write([]byte{0x8b, 0x00, 0xc3}) // mov eax, [rax]; ret

	// 3. Hot/cold split function across .text (0x401040) and .text.unlikely (0x402000):
	//    hot_func(edi): test edi, edi; jz cold (0x402000); mov eax, 100; ret
	//    hot_func.cold @ 0x402000: mov eax, 1480; jmp hot_done (0x401050)
	//    hot_done @ 0x401050: ret
	var hotFunc bytes.Buffer
	hotFunc.Write([]byte{0x85, 0xff}) // 0x401040: test edi, edi
	hotFunc.Write([]byte{0x0f, 0x84}) // 0x401042: jz rel32 (next = 0x401048)
	_ = binary.Write(&hotFunc, binary.LittleEndian, int32(0x402000-0x401048))
	hotFunc.Write([]byte{0xb8, 0x64, 0x00, 0x00, 0x00}) // 0x401048: mov eax, 100
	hotFunc.Write([]byte{0xc3})                         // 0x40104d: ret
	hotFunc.Write([]byte{0x90, 0x90})                   // 0x40104e..0x40104f: pad
	hotFunc.Write([]byte{0xc3})                         // 0x401050: hot_done: ret

	var coldFunc bytes.Buffer
	coldFunc.Write([]byte{0xb8}) // 0x402000: mov eax, 1480
	_ = binary.Write(&coldFunc, binary.LittleEndian, uint32(1480))
	coldFunc.Write([]byte{0xe9}) // 0x402005: jmp rel32 (next = 0x40200a) -> 0x401050
	_ = binary.Write(&coldFunc, binary.LittleEndian, int32(0x401050-0x40200a))

	text := make([]byte, 0x60)
	copy(text[0x00:], pcInline.Bytes())
	copy(text[0x20:], pcRodata.Bytes())
	copy(text[0x40:], hotFunc.Bytes())

	var rodata bytes.Buffer
	_ = binary.Write(&rodata, binary.LittleEndian, uint32(4422))

	art := buildSyntheticAMD64Artifact(
		t,
		[]synthSection{
			{name: ".text", vaddr: 0x401000, exec: true, data: text},
			{name: ".text.unlikely", vaddr: 0x402000, exec: true, data: coldFunc.Bytes()},
			{name: ".rodata", vaddr: 0x403000, data: rodata.Bytes()},
		},
		[]symbol.Symbol{
			{Name: "pc_inline", Address: 0x401000, Size: 0x20, Kind: symbol.SymbolFunction},
			{Name: "pc_rodata", Address: 0x401020, Size: 0x20, Kind: symbol.SymbolFunction},
			{Name: "hot_func", Address: 0x401040, Size: 0x11, Kind: symbol.SymbolFunction},
			{Name: "hot_func.cold", Address: 0x402000, Size: uint64(coldFunc.Len()), Kind: symbol.SymbolFunction},
		},
	)

	srcInline := recoverFunctionC(t, art, "pc_inline")
	gotInline := compileAndRunSingleFunc(t, srcInline, `
#include <stdio.h>
int main(void) { printf("%llu\n", (unsigned long long)reify_pc_inline()); return 0; }
`)
	require.Equal(t, "4422", gotInline)

	srcRodata := recoverFunctionC(t, art, "pc_rodata")
	gotRodata := compileAndRunSingleFunc(t, srcRodata, `
#include <stdio.h>
int main(void) { printf("%llu\n", (unsigned long long)reify_pc_rodata()); return 0; }
`)
	require.Equal(t, "4422", gotRodata)

	srcCold := recoverFunctionC(t, art, "hot_func")
	gotCold := compileAndRunSingleFunc(t, srcCold, `
#include <stdio.h>
int main(void) { printf("%llu %llu\n", (unsigned long long)reify_hot_func(0), (unsigned long long)reify_hot_func(1)); return 0; }
`)
	require.Equal(t, "1480 100", gotCold)
}
