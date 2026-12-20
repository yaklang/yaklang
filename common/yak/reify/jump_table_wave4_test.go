package reify

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

func TestJumpTableWave4DBoundsAndGuards(t *testing.T) {
	t.Run("FlagsTstCond1Bound", func(t *testing.T) {
		src := `target: linux/s390x (64-bit, big-endian)
function s390_tmll @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %r2 [read_register]
  0x1000  v2:i64 = constant 0x7
  0x1000  v3:i2 = intrinsic @flags.tst, v1, v2
  0x1000  write_register %cc, v3 [write_register]
  0x1004  v4:i2 = read_register %cc [read_register]
  0x1004  v5:i1 = intrinsic @cond.1, v4 [read_register]
  0x1004  branch v5 -> b3, b2
block b2 @ 0x1008
  0x1008  return
block b3 @ 0x100c
  0x100c  return
`
		ir, err := lowirtext.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		idx := indexLowIR(core.RegisterModel{Naming: core.RegisterNamingPlain, Width: 64, Flags: "cc"}, ir.Functions[0])
		bound, ok := idx.blockBound(1, len(ir.Functions[0].Blocks[0].Instructions))
		if !ok || bound != 7 {
			t.Fatalf("flags.tst + cond.1 blockBound = (%d, %v), want (7, true)", bound, ok)
		}
	})

	t.Run("OpEqualOpAndMaskBound", func(t *testing.T) {
		src := `target: linux/arm64 (64-bit, little-endian)
function and_mask @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %x0 [read_register]
  0x1000  v2:i64 = constant 0x7
  0x1000  v3:i64 = and v1, v2
  0x1004  v4:i1 = eq v3, v2
  0x1004  branch v4 -> b3, b2
block b2 @ 0x1008
  0x1008  return
block b3 @ 0x100c
  0x100c  return
`
		ir, err := lowirtext.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		idx := indexLowIR(core.RegisterModel{Naming: core.RegisterNamingPlain, Width: 64}, ir.Functions[0])
		bound, ok := idx.blockBound(1, len(ir.Functions[0].Blocks[0].Instructions))
		if !ok || bound != 7 {
			t.Fatalf("OpEqual(OpAnd(x,7),7) blockBound = (%d, %v), want (7, true)", bound, ok)
		}
	})

	t.Run("ReachingWriterBlocksEntryAndGlobalPointer", func(t *testing.T) {
		src := `target: linux/ppc64 (64-bit, big-endian)
function clobbered_gp @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = constant 0x9999
  0x1000  write_register %r2, v1 [write_register]
  0x1004  write_register %r12, v1 [write_register]
  0x1004  jump -> b2
block b2 @ 0x1008
  0x1008  v2:i64 = read_register %r2 [read_register]
  0x1008  v3:i64 = read_register %r12 [read_register]
  0x1008  return
`
		ir, err := lowirtext.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		regs := core.RegisterModel{
			Naming:               core.RegisterNamingPlain,
			Width:                64,
			GlobalPointer:        "r2",
			GlobalPointerAddress: 0x307c8,
			EntryAddress:         "r12",
		}
		idx := indexLowIR(regs, ir.Functions[0])
		if _, ok := idx.globalPointerValueAt(2, 0, "r2"); ok {
			t.Fatal("clobbered r2 must not report entry global pointer value")
		}
		if idx.isEntryAddressRegisterAt(2, 1, "r12") {
			t.Fatal("clobbered r12 must not report entry address register")
		}
	})
}
