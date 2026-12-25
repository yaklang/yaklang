package csource

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func renderFrameHome(t *testing.T, tail string) string {
	t.Helper()
	ir, err := lowirtext.Parse(`target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp flags=rflags saved=rbp,rbx growth=-1
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function home @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rsp
  0x1000  write_register %rbp, v1
  0x1001  jump -> b2
block b2 @ 0x1002
  0x1002  v2:i64 = read_register %rbp
  0x1002  v3:i64 = constant 0x18
  0x1002  v4:ptr64 = sub v2, v3
  0x1002  v5:i64 = read_register %rdi
  0x1002  store v4, v5 [write_memory]
` + tail)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	result, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel(), lowir2ssa.WithLowIRPasses(pass.DefaultNames()...))
	if err != nil {
		t.Fatal(err)
	}
	text, err := RenderSSA(ctx, result.Program, &core.Artifact{Format: core.FormatELF}, result.Machine)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestFrameArgumentSpill(t *testing.T) {
	text := renderFrameHome(t, "  0x1003  return v5\n")
	if strings.Contains(text, " = p0;") || !strings.Contains(text, "return p0;") {
		t.Fatalf("unused parameter home survived:\n%s", text)
	}
}

func TestFrameArgumentSpillEscapes(t *testing.T) {
	text := renderFrameHome(t, `  0x1003  write_register %rdi, v4
  0x1004  call @consume
  0x1005  return
`)
	if !strings.Contains(text, " = p0;") || !strings.Contains(text, "frame") || !strings.Contains(text, "consume(") {
		t.Fatalf("escaped home lost its initialization:\n%s", text)
	}
}

// A later write can replace a stack slot, and a merge can also skip the
// store that initialized it. A materialized load must use its own result.
func TestLoadedPointerKeepsItsAddress(t *testing.T) {
	var frame ssa.Parameter
	frame.SetId(1)
	var load ssa.Undefined
	load.SetId(2)
	e := &ssaEmitter{
		p:             &platform{pointerSize: 8},
		model:         &Model{},
		paramNames:    map[int64]string{1: "frame"},
		valueNames:    map[int64]string{2: "v2"},
		valueTypes:    map[int64]*CType{2: voidPointerCType()},
		locals:        []*ssaLocal{{Name: "slot_8", Local: &Local{Type: signedType(8)}}},
		loadResultIDs: map[int64]bool{2: true},
		loadResults:   map[int64]*ssamachine.Effect{2: {Address: &frame, Result: &load}},
	}
	info := e.analyze(&load, 0)
	if got := e.lvalue(info, signedType(8)); !strings.Contains(got, "v2") || strings.Contains(got, "slot_8") {
		t.Fatalf("dereference must use the materialized load: %s", got)
	}
	e.inlineLoads = map[int64]bool{2: true}
	// A new pass must recompute the address using the new load plan.
	e.resetEmissionPass(0)
	if got := e.lvalue(e.analyze(&load, 0), signedType(8)); !strings.Contains(got, "slot_8") {
		t.Fatalf("inline load must still read the stack slot: %s", got)
	}
}

// An unrelated write through %rdx keeps the machine load live. Only a
// private argument home can ignore that potential alias in generated C.
func TestForwardSavedArguments(t *testing.T) {
	const ir = `target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp flags=rflags saved=rbp,rbx growth=-1
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function home @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rsp
  0x1001  v2:i64 = constant 0x28
  0x1002  v3:ptr64 = sub v1, v2
  0x1003  v4:i64 = read_register %rdi
  0x1004  v5:i64 = read_register %rsi
  0x1005  store v3, v4 [write_memory]
  0x1006  jump -> b2
block b2 @ 0x1007
  0x1007  call @modify [call]
  0x1007  v8:ptr64 = read_register %rdx
  0x1007  store v8, v5 [write_memory]
  0x1008  v6:i64 = load v3 [read_memory]
  0x1009  call @observe, v5, v6 [call]
  0x100a  return v5
`
	for _, tc := range []struct{ name, edit string }{
		{"private", "call @modify [call]"},
		{"escape", "call @modify, v3 [call]"},
		{"duplicate", "call @modify [call]"},
		{"backedge", "call @modify [call]"},
		{"second-use", "call @modify [call]"},
		{"overwrite", "store v3, v5 [write_memory]\n  0x1007  call @modify [call]"},
		{"partial", "v7:i32 = constant 0x5\n  0x1007  store v3, v7 [write_memory]\n  0x1007  call @modify [call]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := strings.Replace(ir, "call @modify [call]", tc.edit, 1)
			if tc.name == "second-use" {
				body = strings.Replace(body, "call @observe, v5, v6", "store v8, v6 [write_memory]\n  0x1009  call @observe, v5, v6", 1)
			}
			input, err := lowirtext.Parse(body)
			if err != nil {
				t.Fatal(err)
			}
			for _, block := range input.Functions[0].Blocks {
				for i := range block.Instructions {
					ins := &block.Instructions[i]
					ins.ID, ins.Size, ins.Bytes = core.InstructionID(ins.Address), 1, []byte{0}
				}
			}
			ctx := context.Background()
			r, err := lowir2ssa.Convert(ctx, input, lowir2ssa.WithMachineModel())
			if err != nil {
				t.Fatal(err)
			}
			defer r.Program.Cache.CloseWithoutSave()
			if tc.name == "duplicate" || tc.name == "backedge" {
				for fn, effects := range r.Machine.Effects {
					if tc.name == "backedge" {
						block, _ := fn.GetBasicBlockByID(fn.EnterBlock)
						block.Preds = append(block.Preds, fn.EnterBlock)
					} else {
						for _, fx := range effects {
							if fx.Kind == ssamachine.Load && fx.Result != nil && isLoadMarker(fx.Result) {
								r.Machine.Effects[fn] = append(effects, fx)
							}
						}
					}
				}
			}
			result, err := RenderSSAWithOptions(ctx, r.Program, &core.Artifact{Format: core.FormatELF}, r.Machine, RenderOptions{})
			if err != nil {
				t.Fatal(err)
			}
			text := result.Text
			if tc.name == "private" {
				origins := map[uint64]bool{}
				for _, line := range result.SourceMap {
					if strings.Contains(line.Text, "observe(p1, p0)") {
						for _, ins := range line.Instructions {
							origins[ins.Address] = true
						}
					}
				}
				// Loads and stores are mapped to their original SSA anchors. The
				// entry store follows the address calculation at 0x1002.
				if !origins[0x1002] || !origins[0x1008] || !origins[0x1009] {
					t.Errorf("missing spill, reload or call origin: %v", origins)
				}
				if !strings.Contains(text, "observe(p1, p0);") || !strings.Contains(text, "return p1;") || strings.Contains(text, "frame_data") {
					t.Fatalf("saved argument was not forwarded:\n%s", text)
				}
			} else {
				fresh := false
				for _, line := range strings.Split(text, "\n") {
					if strings.Contains(line, " = frame_data.u64[") ||
						(strings.Contains(line, "observe(p1,") && strings.Contains(line, "frame_data.u64[")) {
						fresh = true
					}
				}
				if !fresh || strings.Contains(text, "observe(p1, p0);") {
					t.Fatalf("expected a fresh load after %s:\n%s", tc.name, text)
				}
			}
			if !strings.Contains(text, " = p1;") || !strings.Contains(text, "modify(") {
				t.Fatalf("lost intervening effects:\n%s", text)
			}
		})
	}
}
