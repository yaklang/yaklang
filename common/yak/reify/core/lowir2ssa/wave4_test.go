package lowir2ssa

import (
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestWave4S390XFlagsTstMasks1And14(t *testing.T) {
	for _, tc := range []struct {
		mask   string
		wantOp ssa.BinaryOpcode
	}{
		{mask: "1", wantOp: ssa.OpEq},
		{mask: "14", wantOp: ssa.OpNotEq},
	} {
		t.Run("cond."+tc.mask, func(t *testing.T) {
			src := `target: linux/s390x (64-bit, big-endian)
function f1 @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %r2 [read_register]
  0x1000  v2:i64 = constant 0x3
  0x1000  v3:i2 = intrinsic @flags.tst, v1, v2
  0x1000  write_register %cc, v3 [write_register]
  0x1004  v4:i2 = read_register %cc [read_register]
  0x1004  v5:i1 = intrinsic @cond.` + tc.mask + `, v4 [read_register]
  0x1004  branch v5 -> b2, b3
block b2 @ 0x1008
  0x1008  v6:i64 = constant 0x1
  0x1008  write_register %r2, v6 [write_register]
  0x1008  return [may_trap, unknown]
block b3 @ 0x100c
  0x100c  v7:i64 = constant 0x0
  0x100c  write_register %r2, v7 [write_register]
  0x100c  return [may_trap, unknown]
`
			ir, err := lowirtext.Parse(src)
			if err != nil {
				t.Fatal(err)
			}
			ir.Registers = core.RegisterModel{
				Naming:    core.RegisterNamingPlain,
				Width:     64,
				Arguments: []string{"r2"},
				Return:    "r2",
				Flags:     "cc",
			}
			ir.Frame = core.FrameModel{StackPointer: "r15"}
			res, err := Convert(context.Background(), ir)
			if err != nil {
				t.Fatalf("Convert failed: %v", err)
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
			andIDs := make(map[int64]bool)
			for _, bid := range fn.Blocks {
				blk, ok := fn.GetBasicBlockByID(bid)
				if !ok || blk == nil {
					continue
				}
				for _, iid := range blk.Insts {
					inst, ok := fn.GetInstructionById(iid)
					if !ok || inst == nil {
						continue
					}
					if bin, ok := ssa.ToBinOp(inst); ok && bin.Op == ssa.OpAnd {
						andIDs[bin.GetId()] = true
					}
				}
			}
			matched := false
			for _, bid := range fn.Blocks {
				blk, ok := fn.GetBasicBlockByID(bid)
				if !ok || blk == nil {
					continue
				}
				for _, iid := range blk.Insts {
					inst, ok := fn.GetInstructionById(iid)
					if !ok || inst == nil {
						continue
					}
					if bin, ok := ssa.ToBinOp(inst); ok && bin.Op == tc.wantOp && (andIDs[bin.X] || andIDs[bin.Y]) {
						matched = true
					}
				}
			}
			if !matched {
				t.Fatalf("expected %q over OpAnd result for flags.tst cond.%s (andIDs=%v)", tc.wantOp, tc.mask, andIDs)
			}
		})
	}
}

func TestWave4CReadOnlyPoolFoldsAcrossCall(t *testing.T) {
	src := `target: linux/arm (32-bit, little-endian)
function f_pool @ 0x10230
block b1 @ 0x10230
  0x10230  v1:ptr32 = constant 0x10280
  0x10230  v2:i32 = load v1 [read_memory]
  0x10234  call @helper [call, may_trap, unknown]
  0x10238  write_register %r0, v2 [write_register]
  0x10238  return [may_trap, unknown]
`
	ir, err := lowirtext.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	ir.Registers = core.RegisterModel{
		Naming: core.RegisterNamingPlain,
		Width:  32,
		Return: "r0",
	}
	ir.Frame = core.FrameModel{StackPointer: "sp"}
	res, err := Convert(
		context.Background(),
		ir,
		WithPointerReader(func(addr uint64, size uint16) (uint64, bool) {
			if addr == 0x10280 && size == 32 {
				return 0xfffeffb0, true
			}
			return 0, false
		}),
		WithReadOnlyChecker(func(addr uint64) bool {
			return addr == 0x10280
		}),
	)
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	foundConst := false
	res.Program.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
		if fn == nil || fn.IsExtern() {
			return true
		}
		for _, bid := range fn.Blocks {
			blk, ok := fn.GetBasicBlockByID(bid)
			if !ok || blk == nil {
				continue
			}
			for _, iid := range blk.Insts {
				inst, ok := fn.GetInstructionById(iid)
				if !ok || inst == nil {
					continue
				}
				if c, ok := ssa.ToConstInst(inst); ok {
					if v, ok := constInteger(c); ok && uint32(v) == 0xfffeffb0 {
						foundConst = true
					}
				}
			}
		}
		return true
	})
	if !foundConst {
		t.Fatal("expected read-only literal-pool load at 0x10280 to fold to 0xfffeffb0 even with a call in the function")
	}
}

func TestWave4DPPC64ELFv2GEPAliasAndExactKeyReject(t *testing.T) {
	// Verify hasPPC64ELFv2GEP detects addis r2, r12; addi r2, r2 prologue.
	gepSrc := `target: linux/ppc64 (64-bit, little-endian)
function odd_step @ 0x10410
block b1 @ 0x10410
  0x10410  v1:i64 = read_register %r12 [read_register]
  0x10410  v2:i64 = constant 0x20000
  0x10410  v3:i64 = add v1, v2
  0x10410  write_register %r2, v3 [write_register]
  0x10414  v4:i64 = read_register %r2 [read_register]
  0x10414  v5:i64 = constant 0x10
  0x10414  v6:i64 = add v4, v5
  0x10414  write_register %r2, v6 [write_register]
  0x10418  return [may_trap, unknown]
`
	ir, err := lowirtext.Parse(gepSrc)
	if err != nil {
		t.Fatal(err)
	}
	if !hasPPC64ELFv2GEP(ir.Functions[0]) {
		t.Fatal("expected hasPPC64ELFv2GEP to return true for addis r2,r12; addi r2,r2")
	}

	// Verify exact-key forwarding rejects a reg: unknown-address key.
	c := &converter{
		memoryValid:        map[string]bool{"reg:v1": true},
		memorySlotInterval: map[string]slotInterval{"reg:v1": {known: false}},
		memorySlotWidth:    map[string]int64{"reg:v1": 4},
	}
	desc := addrDesc{Known: false, Bytes: 4}
	if _, _, _, _, ok := c.findCoveringValidSlot("reg:v1", desc, 4); ok {
		t.Fatal("findCoveringValidSlot must reject exact-key forwarding on reg: unknown-address key")
	}
}

func TestWave4FCdeclStackArgsWithAlignedESP(t *testing.T) {
	// push ebp; mov ebp, esp; and esp, -8; sub esp, 0x28;
	// mov eax, [ebp+8]; mov ecx, [ebp+0xc]; mov [esp+0x1c], ecx; add eax, ecx; ret
	src := `target: windows/386 (32-bit, little-endian)
function cdecl_aligned @ 0x401000
block b1 @ 0x401000
  0x401000  v1:i32 = read_register %ebp [read_register]
  0x401000  v2:i32 = read_register %esp [read_register]
  0x401000  v3:i32 = constant 0x4
  0x401000  v4:i32 = sub v2, v3
  0x401000  write_register %esp, v4 [write_register]
  0x401000  v5:ptr32 = copy v4
  0x401000  store v5, v1 [write_memory]
  0x401001  v6:i32 = read_register %esp [read_register]
  0x401001  write_register %ebp, v6 [write_register]
  0x401003  v7:i32 = read_register %esp [read_register]
  0x401003  v8:i32 = constant 0xfffffff8
  0x401003  v9:i32 = and v7, v8
  0x401003  write_register %esp, v9 [write_register]
  0x401006  v10:i32 = read_register %esp [read_register]
  0x401006  v11:i32 = constant 0x28
  0x401006  v12:i32 = sub v10, v11
  0x401006  write_register %esp, v12 [write_register]
  0x401009  v13:i32 = read_register %ebp [read_register]
  0x401009  v14:ptr32 = copy v13
  0x401009  v15:i64 = constant 0x8
  0x401009  v16:ptr32 = add v14, v15
  0x401009  v17:i32 = load v16 [read_memory]
  0x40100c  v18:i32 = read_register %ebp [read_register]
  0x40100c  v19:ptr32 = copy v18
  0x40100c  v20:i64 = constant 0xc
  0x40100c  v21:ptr32 = add v19, v20
  0x40100c  v22:i32 = load v21 [read_memory]
  0x40100f  v23:i32 = read_register %esp [read_register]
  0x40100f  v24:ptr32 = copy v23
  0x40100f  v25:i64 = constant 0x1c
  0x40100f  v26:ptr32 = add v24, v25
  0x40100f  store v26, v22 [write_memory]
  0x401013  v27:i32 = add v17, v22
  0x401013  write_register %eax, v27 [write_register]
  0x401015  return [may_trap, unknown]
`
	ir, err := lowirtext.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	ir.Registers = core.RegisterModel{
		Naming:         core.RegisterNamingX86,
		Width:          32,
		Flags:          "eflags",
		FlagsWidth:     64,
		Return:         "eax",
		StackArguments: true,
	}
	ir.Frame = core.FrameModel{
		StackPointer: "esp",
		FramePointer: "ebp",
		Flags:        "eflags",
		StackGrowth:  -1,
	}
	res, err := Convert(context.Background(), ir)
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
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
	argCount := 0
	for _, pid := range fn.Params {
		if v, ok := fn.GetValueById(pid); ok && v != nil {
			if p, ok := v.(*ssa.Parameter); ok && p.GetName() != "frame" {
				argCount++
			}
		}
	}
	if argCount != 2 {
		t.Fatalf("expected 2 cdecl stack args recovered despite aligned esp store, got %d (params=%d)", argCount, len(fn.Params))
	}
}

func TestWave4GMIPSOrFPStaticFrameOffsets(t *testing.T) {
	src := `target: linux/mips (32-bit, big-endian)
function sum_points @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i32 = read_register %sp [read_register]
  0x1000  v2:i32 = constant 0x20
  0x1000  v3:i32 = sub v1, v2
  0x1000  write_register %sp, v3 [write_register]
  0x1004  v4:i32 = constant 0x1c
  0x1004  v5:ptr32 = add v3, v4
  0x1004  v6:i32 = read_register %fp [read_register]
  0x1004  store v5, v6 [write_memory]
  0x1008  v7:i32 = constant 0x0
  0x1008  v8:i32 = or v3, v7
  0x1008  write_register %fp, v8 [write_register]
  0x100c  v9:i32 = read_register %a0 [read_register]
  0x100c  v10:i32 = constant 0x18
  0x100c  v11:ptr32 = add v8, v10
  0x100c  store v11, v9 [write_memory]
  0x1010  v12:i32 = read_register %a1 [read_register]
  0x1010  v13:i32 = constant 0x14
  0x1010  v14:ptr32 = add v8, v13
  0x1010  store v14, v12 [write_memory]
  0x1014  v15:i32 = constant 0x10
  0x1014  v16:ptr32 = add v8, v15
  0x1014  store v16, v7 [write_memory]
  0x1018  v17:i32 = constant 0xc
  0x1018  v18:ptr32 = add v8, v17
  0x1018  store v18, v7 [write_memory]
  0x101c  jump -> b2
block b2 @ 0x1020
  0x1020  v19:i32 = read_register %fp [read_register]
  0x1020  v20:i32 = constant 0xc
  0x1020  v21:ptr32 = add v19, v20
  0x1020  v22:i32 = load v21 [read_memory]
  0x1024  v23:i32 = constant 0x14
  0x1024  v24:ptr32 = add v19, v23
  0x1024  v25:i32 = load v24 [read_memory]
  0x1028  v26:i1 = slt v22, v25
  0x1028  branch v26 -> b3, b4
block b3 @ 0x102c
  0x102c  v27:i32 = read_register %fp [read_register]
  0x102c  v28:i32 = constant 0x18
  0x102c  v29:ptr32 = add v27, v28
  0x102c  v30:i32 = load v29 [read_memory]
  0x1030  v31:i32 = constant 0xc
  0x1030  v32:ptr32 = add v27, v31
  0x1030  v33:i32 = load v32 [read_memory]
  0x1034  v34:i32 = constant 0x3
  0x1034  v35:i32 = shl v33, v34
  0x1034  v36:ptr32 = add v30, v35
  0x1034  v37:i32 = load v36 [read_memory]
  0x1038  v38:i32 = constant 0x4
  0x1038  v39:ptr32 = add v36, v38
  0x1038  v40:i32 = load v39 [read_memory]
  0x103c  v41:i32 = add v37, v40
  0x1040  v42:i32 = constant 0x10
  0x1040  v43:ptr32 = add v27, v42
  0x1040  v44:i32 = load v43 [read_memory]
  0x1044  v45:i32 = add v44, v41
  0x1044  store v43, v45 [write_memory]
  0x1048  v46:i32 = constant 0x1
  0x1048  v47:i32 = add v33, v46
  0x1048  store v32, v47 [write_memory]
  0x104c  jump -> b2
block b4 @ 0x1050
  0x1050  v48:i32 = read_register %fp [read_register]
  0x1050  v49:i32 = constant 0x10
  0x1050  v50:ptr32 = add v48, v49
  0x1050  v51:i32 = load v50 [read_memory]
  0x1050  write_register %v0, v51 [write_register]
  0x1054  return [may_trap, unknown]
`
	ir, err := lowirtext.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	ir.Registers = core.RegisterModel{
		Naming:    core.RegisterNamingPlain,
		Width:     32,
		Arguments: []string{"a0", "a1"},
		Return:    "v0",
	}
	ir.Frame = core.FrameModel{
		StackPointer: "sp",
		FramePointer: "fp",
		StackGrowth:  -1,
	}
	res, err := Convert(context.Background(), ir, WithMachineModel())
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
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
	// Verify staticFrameValOff resolved fp-relative address v29 (0x18(fp) = -0x20 + 0x18 = -8).
	ctx := context.Background()
	rawFn := ir.Functions[0]
	conv := &converter{
		ctx:       ctx,
		facts:     ir.Facts(),
		pointer:   4,
		byteOrder: core.BigEndian,
		defs:      make(map[core.ValueID]*core.Instruction),
	}
	for bi := range rawFn.Blocks {
		for ii := range rawFn.Blocks[bi].Instructions {
			inst := &rawFn.Blocks[bi].Instructions[ii]
			for _, r := range inst.Results {
				conv.defs[r.ID] = inst
			}
		}
	}
	cfg := buildFunctionCFG(ctx, rawFn)
	conv.cfg = cfg
	conv.predsOf = cfg.Preds
	conv.computeStaticFrameOffsets(cfg.View)
	if got, ok := conv.staticFrameValOff[29]; !ok || got != -8 {
		t.Fatalf("staticFrameValOff[v29 (24(fp))] = (%d, %v), want (-8, true)", got, ok)
	}
	if got, ok := conv.staticFrameValOff[19]; !ok || got != -32 {
		t.Fatalf("staticFrameValOff[v19 (fp)] = (%d, %v), want (-32, true)", got, ok)
	}
	// Verify that inside b3 (0x102c), loading 24(fp) forwarded directly to parameter p0 (a0)
	// rather than leaving an unforwarded reload effect at 0x102c.
	loadsAtPoints := 0
	for _, eff := range res.Machine.Effects[fn] {
		if eff.Address == nil || eff.Result == nil {
			continue
		}
		if bin, ok := ssa.ToBinOp(eff.Address); ok && bin.Op == ssa.OpAdd {
			if ry, ok := fn.GetValueById(bin.Y); ok {
				if c, ok := ssa.ToConstInst(ry); ok {
					if v, ok := constInteger(c); ok && (v == 0x18 || v == -8) {
						loadsAtPoints++
					}
				}
			}
		}
	}
	if loadsAtPoints != 0 {
		t.Fatalf("expected spilled points param at 24(fp) to forward in loop (0 reload effects), got %d", loadsAtPoints)
	}
}
