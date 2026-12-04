package ssa2source_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestAnnotateArtifactGoStringPairsStoresAndPackedASCII(t *testing.T) {
	// Place non-NUL-terminated length-delimited Go strings in .rdata.
	rdata := []byte("bad-argumentZZZZ")
	raw := make([]byte, 0x3000)
	copy(raw[0x1000:], rdata)
	reader, err := core.NewByteReader("fixture", bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	ordered, err := reader.WithOrder(core.LittleEndian)
	if err != nil {
		t.Fatal(err)
	}
	artifact := &core.Artifact{
		Target: core.Target{Architecture: core.ArchAMD64, ByteOrder: core.LittleEndian, Bits: 64},
		Image: &core.Image{
			Sections: []core.Section{
				{Name: ".rdata", VirtualAddress: 0x401000, FileOffset: 0x1000, FileSize: 0x1000, MemorySize: 0x1000, Writable: false},
			},
		},
		Reader: ordered,
	}

	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("annotate-test"))
	if err != nil {
		t.Fatal(err)
	}
	prog := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, nil, "", 0)
	fn := prog.NewFunction("main.check")
	b := fn.GetOrCreateBuilder()

	// 1. Packed 32-bit little-endian ASCII comparison: 0x706c6568 == "help".
	arg := ssa.NewParam("arg0", false, b)
	arg.SetType(ssa.NewBasicType(ssa.NumberTypeKind, "i32"))
	fn.Params = append(fn.Params, arg.GetId())
	magic := b.EmitConstInst(int64(0x706c6568))
	magic.SetType(ssa.NewBasicType(ssa.NumberTypeKind, "i32"))
	cmp := b.EmitBinOp(ssa.OpEq, arg, magic)
	cmp.SetType(ssa.NewBasicType(ssa.NumberTypeKind, "i1"))

	// 2. Call with adjacent (ptr, len) string pair: "bad-argument" (len 12).
	fmtFn := prog.NewFunction("fmt.Errorf")
	fmtFn.SetExtern(true)
	strPtr := b.EmitConstInst(int64(0x401000))
	strPtr.SetType(ssa.NewBasicType(ssa.NumberTypeKind, "ptr64"))
	strLen := b.EmitConstInst(int64(12))
	strLen.SetType(ssa.NewBasicType(ssa.NumberTypeKind, "i64"))
	call := b.EmitCall(b.NewCall(fmtFn, []ssa.Value{strPtr, strLen}))
	_ = call

	// 3. Adjacent Go struct stores: *(p+8) = 12; *p = 0x401000;
	box := ssa.NewParam("box", false, b)
	box.SetType(ssa.NewBasicType(ssa.NumberTypeKind, "ptr64"))
	fn.Params = append(fn.Params, box.GetId())
	off8 := b.EmitConstInst(int64(8))
	slot8 := b.EmitBinOp(ssa.OpAdd, box, off8)
	slot8.SetType(ssa.NewBasicType(ssa.NumberTypeKind, "ptr64"))
	len2 := b.EmitConstInst(int64(4))
	storeLen := b.EmitUndefined("")
	storeLen.SetType(ssa.NewBasicType(ssa.NumberTypeKind, "i64"))
	ssa.RecordMemoryWrite(storeLen, slot8, len2, storeLen.GetType())

	strPtr2 := b.EmitConstInst(int64(0x40100c)) // "ZZZZ"
	strPtr2.SetType(ssa.NewBasicType(ssa.NumberTypeKind, "ptr64"))
	storePtr := b.EmitUndefined("")
	storePtr.SetType(ssa.NewBasicType(ssa.NumberTypeKind, "ptr64"))
	ssa.RecordMemoryWrite(storePtr, box, strPtr2, storePtr.GetType())

	b.EmitReturn([]ssa.Value{cmp})
	fn.Finish()

	ssa2source.AnnotateArtifact(prog, artifact)
	out, err := ssa2source.RenderText(context.Background(), prog)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`0x706c6568 /* "help" */`, `0x401000 /* "bad-argument" */`, `0x40100c /* "ZZZZ" */`} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing annotation %q in output:\n%s", want, out)
		}
	}
}
