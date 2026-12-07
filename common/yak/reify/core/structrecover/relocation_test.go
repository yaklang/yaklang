package structrecover

import (
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

func recoverAdjacentGlobals(t *testing.T, hints []RelocationHint) []*Struct {
	t.Helper()
	ir, err := lowirtext.Parse(`target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp flags=rflags saved=rbp growth=-1
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function main @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = constant 0x1000
  0x1001  v2:i32 = constant 0x1
  0x1002  store v1, v2 [write_memory]
  0x1003  v3:i64 = constant 0x1004
  0x1004  v4:i32 = constant 0x2
  0x1005  store v3, v4 [write_memory]
  0x1006  return v4`)
	if err != nil {
		t.Fatal(err)
	}
	converted, err := lowir2ssa.Convert(context.Background(), ir)
	if err != nil {
		t.Fatal(err)
	}
	options := []Option{WithMinFields(1), WithMinHits(1), WithPointerSize(8)}
	if hints != nil {
		options = append(options, WithRelocationHints(hints))
	}
	result, err := RecoverDetailed(converted.Program, options...)
	if err != nil {
		t.Fatal(err)
	}
	return result.Structs
}

func TestRelocationHintsSplitAdjacentGlobals(t *testing.T) {
	without := recoverAdjacentGlobals(t, nil)
	if len(without) != 1 || len(without[0].Fields) != 2 {
		t.Fatalf("adjacency cluster = %+v, want one two-field object", without)
	}
	with := recoverAdjacentGlobals(t, []RelocationHint{
		{Address: 0x1000, Value: 0x1000},
		{Address: 0x1004, Value: 0x1004},
	})
	if len(with) != 2 {
		for _, candidate := range with {
			t.Logf("candidate size=%d fields=%+v members=%v", candidate.Size, candidate.Fields, candidate.Members)
		}
		t.Fatalf("relocation split = %d objects, want two", len(with))
	}
	for _, candidate := range with {
		if candidate.Size != 4 || len(candidate.Fields) != 1 || candidate.Fields[0].Offset != 0 {
			t.Fatalf("split object = %+v, want one field at zero with size 4", candidate)
		}
	}
}

func TestRelocationTargetFoldsGOTSlot(t *testing.T) {
	with := recoverAdjacentGlobals(t, []RelocationHint{
		{Address: 0x1000, Value: 0x1000},
		{Address: 0x1004, Value: 0x1000},
	})
	if len(with) != 1 || len(with[0].Fields) != 2 {
		t.Fatalf("GOT fold = %+v, want one two-field object", with)
	}
}
