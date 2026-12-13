package csource

import (
	"context"
	"debug/dwarf"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// TestAuditDWARFAnonymousSelfReferentialStructNoStackOverflow guards REC-01:
// typedef struct { Node *next; } Node; (StructName == "") creates a pointer
// cycle in Go's dwarf.StructType; converting it must terminate without infinite
// recursion.
func TestAuditDWARFAnonymousSelfReferentialStructNoStackOverflow(t *testing.T) {
	node := &dwarf.StructType{
		CommonType: dwarf.CommonType{ByteSize: 8},
		StructName: "", // anonymous struct
		Kind:       "struct",
	}
	ptr := &dwarf.PtrType{
		CommonType: dwarf.CommonType{ByteSize: 8},
		Type:       node,
	}
	node.Field = []*dwarf.StructField{{
		Name:       "next",
		Type:       ptr,
		ByteOffset: 0,
	}}

	loader := &dwarfLoader{
		model:      &Model{Structs: make(map[string]*StructDef), Functions: make(map[string]*Function)},
		types:      make(map[dwarf.Offset]*CType),
		building:   make(map[dwarf.Offset]bool),
		byType:     make(map[dwarf.Type]*CType),
		inProgress: make(map[dwarf.Type]*CType),
		anonNames:  make(map[*dwarf.StructType]string),
		structOrig: make(map[string]*dwarf.StructType),
	}
	got := loader.convert(node, 0)
	if got == nil || got.Kind != TypeStruct || got.Name == "" {
		t.Fatalf("unexpected converted anonymous self-ref struct: %+v", got)
	}
	if len(loader.model.Structs) != 1 {
		t.Fatalf("expected exactly 1 struct definition, got %d", len(loader.model.Structs))
	}
}

// TestAuditNegativeConstant64BitUnsignedPreserved guards SEM-05:
// 64-bit constants in [0x80000000, 0xffffffff] (such as xxHash/golden-ratio
// 0x9e3779b9ULL) must NOT be rewritten as negative 32-bit subtractions when
// width == 64, and (-5) + x must never flip sign to (5 - x).
func TestAuditNegativeConstant64BitUnsignedPreserved(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("audit-neg-const"))
	if err != nil {
		t.Fatal(err)
	}
	prog := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, nil, "", 0)
	fn := prog.NewFunction("f")
	b := fn.GetOrCreateBuilder()

	cGolden := b.EmitConstInst(int64(0x9e3779b9))
	if _, neg := negativeConstantForWidth(cGolden, 64); neg {
		t.Fatal("64-bit constant 0x9e3779b9ULL was misclassified as negative!")
	}
	cNeg5_32 := b.EmitConstInst(int64(0xfffffffb))
	if mag, neg := negativeConstantForWidth(cNeg5_32, 32); !neg || mag != 5 {
		t.Fatalf("32-bit -5 = (%d, %v), want (5, true)", mag, neg)
	}
	cNeg5_64 := b.EmitConstInst(int64(-5))
	if mag, neg := negativeConstantForWidth(cNeg5_64, 64); !neg || mag != 5 {
		t.Fatalf("64-bit -5 = (%d, %v), want (5, true)", mag, neg)
	}

	// Verify (-5) + arg0 renders subtraction in the right direction (arg0 - 5),
	// NOT (0x5ULL - arg0).
	text := strings.Join([]string{
		"target: linux/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp",
		"registers: args=rdi returns=rax",
		"function add_neg_left @ 0x1000",
		"block b1 @ 0x1000",
		"  0x1000  v1:i64 = constant 0xfffffffffffffffb",
		"  0x1004  v2:i64 = read_register %rdi [read_register]",
		"  0x1008  v3:i64 = add v1, v2",
		"  0x100c  write_register %rax, v3 [write_register]",
		"  0x1010  return",
	}, "\n")
	ir, err := lowirtext.Parse(text)
	if err != nil {
		t.Fatalf("parse lowir: %v", err)
	}
	res, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	code, err := RenderSSA(context.Background(), res.Program, &core.Artifact{Target: ir.Target}, res.Machine)
	if err != nil {
		t.Fatalf("RenderSSA: %v", err)
	}
	if strings.Contains(code, "0x5ULL - ") || strings.Contains(code, "5ULL - ") {
		t.Fatalf("(-5) + x inverted sign to (5 - x):\n%s", code)
	}
}

// TestAuditNonEntryGuardedStoreNotHoisted guards SEM-05:
// A store inside a guarded non-entry block (if (p != NULL) *p = 1;) with no
// prior SSA value in that block must stay inside the if-branch, never hoisted
// to the function entry block before the null check!
func TestAuditNonEntryGuardedStoreNotHoisted(t *testing.T) {
	text := strings.Join([]string{
		"target: linux/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp",
		"registers: args=rdi,rsi returns=rax",
		"function guarded_store @ 0x1000",
		"block b1 @ 0x1000",
		"  0x1000  v1:i64 = read_register %rdi [read_register]",
		"  0x1004  v2:i64 = read_register %rsi [read_register]",
		"  0x1008  v3:i64 = constant 0x0",
		"  0x100c  v4:i1 = eq v1, v3",
		"  0x1010  branch v4 -> b3, b2",
		"block b2 @ 0x1020",
		"  0x1020  store v1, v2 [write_memory]",
		"  0x1024  jump -> b3",
		"block b3 @ 0x1030",
		"  0x1030  write_register %rax, v3 [write_register]",
		"  0x1034  return",
	}, "\n")
	ir, err := lowirtext.Parse(text)
	if err != nil {
		t.Fatalf("parse lowir: %v", err)
	}
	res, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	code, err := RenderSSA(context.Background(), res.Program, &core.Artifact{Target: ir.Target}, res.Machine)
	if err != nil {
		t.Fatalf("RenderSSA: %v", err)
	}
	ifIdx := strings.Index(code, "if (")
	storeIdx := strings.Index(code, "*(uint64_t *)")
	if storeIdx == -1 {
		storeIdx = strings.Index(code, "*(int64_t *)")
	}
	if ifIdx == -1 || storeIdx == -1 {
		t.Fatalf("expected both if-guard and memory store in emitted C:\n%s", code)
	}
	if storeIdx < ifIdx {
		t.Fatalf("guarded store was hoisted BEFORE the null check!\n%s", code)
	}
}
