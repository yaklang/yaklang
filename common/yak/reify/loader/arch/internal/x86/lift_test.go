package x86

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func liftTestBlocks(t *testing.T, scratch *parseScratch, ops ...[]byte) core.Function {
	t.Helper()
	profile := Profile64()
	var fn function
	ids := make(map[uint64]core.BlockID)
	addr := uint64(0x1000)
	for i, code := range ops {
		ins, size, err := decodeInstruction(profile, code, addr)
		if err != nil {
			t.Fatal(err)
		}
		ids[addr] = core.BlockID(i + 1)
		fn.blocks = append(fn.blocks, block{start: addr, instructions: []instruction{ins}})
		addr += uint64(size)
	}
	return scratch.liftFunction(profile, core.Target{}, fn, 1, ids, &diagnostics{profile: profile})
}

func TestLiftFunctionPreservesEarlierBlocks(t *testing.T) {
	var scratch parseScratch
	got := liftTestBlocks(t, &scratch, []byte{0x90}, []byte{0x90}, []byte{0xc3})
	scratch.reset()
	for i := 0; i < 2; i++ {
		ops := got.Blocks[i].Instructions
		if len(ops) != 2 || ops[0].Address != uint64(0x1000+i) || ops[0].Kind != core.OpNop || ops[1].Kind != core.OpJump || len(ops[1].Targets) != 1 || ops[1].Targets[0] != core.BlockID(i+2) {
			t.Fatalf("block %d changed when lifting subsequent blocks: %+v", i, ops)
		}
	}
	last := got.Blocks[2].Instructions
	if len(last) != 1 || last[0].Kind != core.OpReturn {
		t.Fatalf("last block changed: %+v", last)
	}
	// A shorter final block must not retain the previous jump target.
	for _, unused := range last[len(last):cap(last)] {
		if len(unused.Targets) != 0 {
			t.Fatal("final block retained earlier jump targets")
		}
	}
}

func TestLiftScratchOwnership(t *testing.T) {
	var scratch parseScratch
	multi := liftTestBlocks(t, &scratch, []byte{0x48, 0x89, 0xd8}, []byte{0xc3})
	scratch.reset()
	// A return as the last block leaves earlier read/write operands in the tail.
	for _, op := range scratch.expanded[:cap(scratch.expanded)] {
		if op.Operands != nil || op.Results != nil || op.Targets != nil {
			t.Fatal("retained earlier block data")
		}
	}
	single := liftTestBlocks(t, &scratch, []byte{0xc3})
	scratch.reset()
	liftTestBlocks(t, &scratch, []byte{0x90}, []byte{0x90})
	scratch.reset()
	if ops := single.Blocks[0].Instructions; len(ops) != 1 || ops[0].Kind != core.OpReturn {
		t.Fatalf("single block changed after reuse: %+v", ops)
	}
	ops := multi.Blocks[0].Instructions
	if len(ops) != 3 || ops[0].Kind != core.OpReadRegister ||
		len(ops[0].Operands) != 1 || ops[0].Operands[0].Name != "rbx" ||
		len(ops[0].Results) != 1 || ops[0].Results[0].Type.Bits != 64 ||
		ops[1].Kind != core.OpWriteRegister || ops[2].Kind != core.OpJump {
		t.Fatalf("multi-block result changed after reuse: %+v", ops)
	}
}

func TestParseScratchReset(t *testing.T) {
	s := parseScratch{decoded: []instruction{{raw: []byte{0xc3}, vector: &vectorEncoding{}}}}
	s.reset()
	if len(s.decoded) != 0 {
		t.Fatal("next request would reuse decoded instructions")
	}
	for _, ins := range s.decoded[:cap(s.decoded)] {
		if ins.raw != nil || ins.vector != nil {
			t.Fatal("retained decoded instruction data")
		}
	}
	s.decoded = make([]instruction, 0, 16384)
	s.expanded = make([]core.Instruction, 0, 16384)
	s.values = make([]core.ValueType, 0, 16384)
	s.reset()
	if s.decoded != nil || s.expanded != nil || s.values != nil {
		t.Fatal("retained oversized scratch buffers")
	}
}
