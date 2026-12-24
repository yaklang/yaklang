package arm64

import (
	"testing"

	"golang.org/x/arch/arm64/arm64asm"
)

func TestPACBranchEncoding(t *testing.T) {
	const base = 0xd71f0800
	// braa x16, x17: Rn = 16, Rm = 17.
	raw := uint32(base | 16<<5 | 17)
	ins, ok := decodePAC(raw, 0x1000)
	if !ok || ins.inst.Op != arm64asm.BR || !isX16(ins.inst.Args[0]) {
		t.Fatalf("braa decode: ok=%v op=%v args=%v text=%q", ok, ins.inst.Op, ins.inst.Args, ins.text)
	}
	synth, ok := pacInstruction(raw)
	if !ok || synth.Op != arm64asm.BR || !isX16(synth.Args[0]) {
		t.Fatalf("braa pacInstruction: ok=%v op=%v args=%v", ok, synth.Op, synth.Args)
	}
	// blraa x16, x17: link bit 21 set.
	link := raw | 0x200000
	ins, ok = decodePAC(link, 0x1000)
	if !ok || ins.inst.Op != arm64asm.BLR || !isX16(ins.inst.Args[0]) {
		t.Fatalf("blraa decode: ok=%v op=%v args=%v text=%q", ok, ins.inst.Op, ins.inst.Args, ins.text)
	}
	// braaz x16: Z form (bit 24 clear, Rm = 31), target is still Rn.
	z := uint32(0xd61f0800 | 16<<5 | 31)
	ins, ok = decodePAC(z, 0x1000)
	if !ok || ins.inst.Op != arm64asm.BR || !isX16(ins.inst.Args[0]) {
		t.Fatalf("braaz decode: ok=%v op=%v args=%v text=%q", ok, ins.inst.Op, ins.inst.Args, ins.text)
	}
}

func isX16(arg arm64asm.Arg) bool {
	name, _, ok := argRegister(arg)
	return ok && name == "x16"
}
