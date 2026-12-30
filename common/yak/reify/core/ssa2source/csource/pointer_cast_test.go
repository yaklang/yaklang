package csource

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestPhiPointerIntBridgeUsesUintptr(t *testing.T) {
	// Loop traversing a 64-bit self-referential node list where the next
	// pointer field is loaded into a 64-bit integer register and fed back
	// into a loop-carried pointer phi.
	src := `
function f @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %r3 [read_register]
  0x1004  v2:i64 = constant 0x0
  0x1008  v3:i64 = constant 0x0
  0x100c  v4:i1 = eq v1, v2
  0x100c  branch v4 -> b4, b2
block b2 @ 0x1010
  0x1010  v5:i64 = constant 0x8
  0x1010  v6:ptr64 = add v1, v5
  0x1010  v7:i64 = load v6 [read_memory]
  0x1014  v8:i64 = load v1 [read_memory]
  0x1018  v9:i64 = add v3, v8
  0x101c  v10:i1 = eq v7, v2
  0x101c  branch v10 -> b4, b3
block b3 @ 0x1020
  0x1020  v11:i64 = add v7, v5
  0x1020  v12:i64 = load v11 [read_memory]
  0x1024  v13:i64 = load v7 [read_memory]
  0x1028  v14:i64 = add v9, v13
  0x102c  v15:i1 = eq v12, v2
  0x102c  branch v15 -> b4, b2
block b4 @ 0x1030
  0x1030  write_register %r3, v3 [write_register]
  0x1034  return [may_trap, unknown]
`
	ir, err := lowirtext.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	ir.Target = core.Target{OS: core.OSLinux, Architecture: core.ArchPPC64, Bits: 64, ByteOrder: core.LittleEndian}
	ir.Registers = core.RegisterModel{
		Naming:    core.RegisterNamingPlain,
		Width:     64,
		Arguments: []string{"r3"},
		Return:    "r3",
	}
	ir.Frame = core.FrameModel{StackPointer: "r1", StackGrowth: -1}
	res, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	var fn *ssa.Function
	res.Program.Funcs.ForEach(func(_ string, f *ssa.Function) bool {
		if f != nil && !f.IsExtern() {
			fn = f
			return false
		}
		return true
	})
	if fn == nil {
		t.Fatal("converted function not found")
	}
	nodeDef := &StructDef{Name: "Node", Size: 16}
	nodePtr := &CType{Kind: TypePointer, Elem: &CType{Kind: TypeStruct, Name: "Node", Size: 16}, Size: 8}
	nodeDef.Fields = []Field{
		{Name: "val", Type: &CType{Kind: TypeInt, Bits: 64, Size: 8}, Offset: 0, Size: 8},
		{Name: "next", Type: nodePtr, Offset: 8, Size: 8},
	}
	model := &Model{
		HasDWARF: true,
		Structs:  map[string]*StructDef{"Node": nodeDef},
		Order:    []string{"Node"},
		Functions: map[string]*Function{
			fn.GetName(): {
				Name:   fn.GetName(),
				Return: &CType{Kind: TypeUInt, Bits: 64, Size: 8},
				Params: []*Local{{Name: "head", Type: nodePtr, Param: true}},
			},
		},
		Externs:   map[string]*Function{},
		Recovered: map[int64]*CType{},
	}
	art := &core.Artifact{Target: ir.Target}
	em := &ssaEmitter{
		ctx:            context.Background(),
		program:        res.Program,
		artifact:       art,
		machine:        res.Machine,
		p:              newPlatform(art, ir),
		model:          model,
		data:           newSSAData(art, false),
		names:          make(map[string]int),
		functions:      []*ssa.Function{fn},
		selected:       map[string]bool{fn.GetName(): true},
		functionByName: map[string]*ssa.Function{fn.GetName(): fn},
	}
	em.assignCNames()
	em.function(fn)
	code := em.out.String()
	if !strings.Contains(code, "(uint64_t)(uintptr_t)(((struct Node *)(") {
		t.Fatalf("expected (uintptr_t) bridge for struct pointer load into uint64_t:\n%s", code)
	}
	if strings.Contains(code, "(uint64_t)(head->next)") {
		t.Fatalf("found unbridged struct pointer load into uint64_t:\n%s", code)
	}
	if strings.Contains(code, "struct Node * __phi_") && !strings.Contains(code, "(struct Node *)(uintptr_t)") {
		t.Fatalf("expected (uintptr_t) bridge in struct pointer phi copy:\n%s", code)
	}
	// Also unit-test needsUintptrBridge directly on scalar int <-> pointer pairs.
	u64 := &CType{Kind: TypeUInt, Bits: 64, Size: 8}
	if got := (&ssaEmitter{}).needsUintptrBridge(nodePtr, nil); got {
		t.Fatalf("unexpected bridge for nil src")
	}
	if !isScalarIntType(u64) {
		t.Fatalf("expected uint64 to be scalar int")
	}
	if clang, err := exec.LookPath("clang"); err == nil {
		header := "#include <stdint.h>\nstruct Node { int64_t val; struct Node *next; };\n"
		cFile := filepath.Join(t.TempDir(), "ptr_cast.c")
		if err := os.WriteFile(cFile, []byte(header+code), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(clang, "-fsyntax-only", "-Werror=int-conversion", "-Werror=int-to-pointer-cast", "-Werror=pointer-to-int-cast", cFile)
		if out, cerr := cmd.CombinedOutput(); cerr != nil {
			t.Fatalf("clang strict pointer-int check failed: %v\n%s\nSource:\n%s", cerr, out, code)
		}
	}
}

func TestSubregisterOverwriteDoesNotFabricateParameter(t *testing.T) {
	// Win64 function whose body reads rcx and rdx, then executes `mov r8b, 1`
	// (lifted as (r8 & ~0xff) | 1) followed only by an 8-bit store.
	// Entry r8 contributes zero live bits and must NOT appear as p2.
	src := `
function f @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rcx [read_register]
  0x1004  v2:i64 = read_register %rdx [read_register]
  0x1008  v3:i64 = read_register %r8 [read_register]
  0x100c  v4:i64 = constant 0xffffffffffffff00
  0x100c  v5:i64 = and v3, v4
  0x100c  v6:i64 = constant 0x1
  0x100c  v7:i64 = or v5, v6
  0x1010  v8:ptr64 = add v1, v2
  0x1014  v9:i8 = trunc v7
  0x1014  store v8, v9 [write_memory]
  0x1018  write_register %rax, v1 [write_register]
  0x101c  return [may_trap, unknown]
`
	ir, err := lowirtext.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	ir.Target = core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian}
	ir.Registers = core.RegisterModel{
		Naming:    core.RegisterNamingX86,
		Width:     64,
		Arguments: []string{"rcx", "rdx", "r8", "r9"},
		Return:    "rax",
	}
	ir.Frame = core.FrameModel{StackPointer: "rsp", StackGrowth: -1}
	res, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	var fn *ssa.Function
	res.Program.Funcs.ForEach(func(_ string, f *ssa.Function) bool {
		if f != nil && !f.IsExtern() {
			fn = f
			return false
		}
		return true
	})
	if fn == nil {
		t.Fatal("converted function not found")
	}
	art := &core.Artifact{Target: ir.Target}
	em := &ssaEmitter{
		ctx:            context.Background(),
		program:        res.Program,
		artifact:       art,
		machine:        res.Machine,
		p:              newPlatform(art, ir),
		model:          &Model{Functions: map[string]*Function{}, Externs: map[string]*Function{}, Recovered: map[int64]*CType{}},
		data:           newSSAData(art, false),
		names:          make(map[string]int),
		functions:      []*ssa.Function{fn},
		selected:       map[string]bool{fn.GetName(): true},
		functionByName: map[string]*ssa.Function{fn.GetName(): fn},
	}
	em.assignCNames()
	em.function(fn)
	code := em.out.String()
	if strings.Contains(code, "p2") {
		t.Fatalf("masked subregister overwrite fabricated phantom parameter p2:\n%s", code)
	}
}
