package csource

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func testPlatform(t *testing.T, arch core.Architecture, bits int) *platform {
	t.Helper()
	return newPlatform(nil, &core.LowIR{Target: core.Target{Architecture: arch, Bits: bits}})
}

// TestPlatformFrameRegisters checks the ABI facts a renderer reads: stack and
// frame register, return register and the argument registers. The names are
// canonical, so an x86 alias such as esp becomes rsp.
func TestPlatformFrameRegisters(t *testing.T) {
	cases := []struct {
		name      string
		arch      core.Architecture
		bits      int
		sp        string
		fp        string
		ret       string
		arguments []string
		stackArgs bool
	}{
		{"amd64", core.ArchAMD64, 64, "rsp", "rbp", "rax", []string{"rdi", "rsi", "rdx", "rcx", "r8", "r9"}, false},
		{"386", core.Arch386, 32, "rsp", "rbp", "rax", nil, true},
		{"arm64", core.ArchARM64, 64, "sp", "x29", "x0", []string{"x0", "x1", "x2", "x3", "x4", "x5", "x6", "x7"}, false},
		{"arm", core.ArchARM, 32, "sp", "r11", "r0", []string{"r0", "r1", "r2", "r3"}, false},
		{"riscv64", core.ArchRISCV64, 64, "x2", "x8", "x10", []string{"x10", "x11", "x12", "x13", "x14", "x15", "x16", "x17"}, false},
		{"mips", core.ArchMIPS, 32, "sp", "fp", "v0", []string{"a0", "a1", "a2", "a3"}, false},
		{"ppc64", core.ArchPPC64, 64, "r1", "r31", "r3", []string{"r3", "r4", "r5", "r6", "r7", "r8", "r9", "r10"}, false},
		{"s390x", core.ArchS390X, 64, "r15", "r11", "r2", []string{"r2", "r3", "r4", "r5", "r6"}, false},
		{"loong64", core.ArchLOONG64, 64, "r3", "r22", "r4", []string{"r4", "r5", "r6", "r7", "r8", "r9", "r10", "r11"}, false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			p := testPlatform(t, test.arch, test.bits)
			if p.stackPointer != test.sp {
				t.Errorf("stack pointer = %q, want %q", p.stackPointer, test.sp)
			}
			if p.framePointer != test.fp {
				t.Errorf("frame pointer = %q, want %q", p.framePointer, test.fp)
			}
			if p.returnRegister != test.ret {
				t.Errorf("return register = %q, want %q", p.returnRegister, test.ret)
			}
			if p.pointerSize != int64(test.bits/8) {
				t.Errorf("pointer size = %d, want %d", p.pointerSize, test.bits/8)
			}
			if p.stackArguments != test.stackArgs {
				t.Errorf("stack arguments = %v, want %v", p.stackArguments, test.stackArgs)
			}
			if len(test.arguments) > 0 {
				if len(p.arguments) != len(test.arguments) {
					t.Fatalf("arguments = %v, want %v", p.arguments, test.arguments)
				}
				for index, argument := range test.arguments {
					if p.arguments[index] != argument {
						t.Errorf("argument %d = %q, want %q", index, p.arguments[index], argument)
					}
				}
			}
		})
	}
}

// TestRegisterCanonicalization checks that each naming convention folds the
// partial views of one register into a single field and keeps the view width.
func TestRegisterCanonicalization(t *testing.T) {
	amd64 := testPlatform(t, core.ArchAMD64, 64)
	arm64 := testPlatform(t, core.ArchARM64, 64)
	mips := testPlatform(t, core.ArchMIPS, 32)
	cases := []struct {
		name     string
		p        *platform
		input    string
		bits     uint16
		want     string
		width    int
		highByte bool
	}{
		{"amd64 al", amd64, "al", 8, "rax", 8, false},
		{"amd64 ah", amd64, "ah", 8, "rax", 8, true},
		{"amd64 eax", amd64, "eax", 32, "rax", 32, false},
		{"amd64 r10d", amd64, "r10d", 32, "r10", 32, false},
		{"amd64 xmm0", amd64, "xmm0", 128, "xmm0", 128, false},
		{"arm64 w3", arm64, "w3", 32, "x3", 32, false},
		{"arm64 x3", arm64, "x3", 64, "x3", 64, false},
		{"arm64 q3", arm64, "q3", 128, "q3", 128, false},
		{"arm64 sp", arm64, "sp", 64, "sp", 64, false},
		{"mips a0", mips, "a0", 32, "a0", 32, false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			name, width, high := test.p.canonical(test.input, test.bits)
			if name != test.want || width != test.width || high != test.highByte {
				t.Errorf("canonical(%q,%d) = (%q,%d,%v), want (%q,%d,%v)",
					test.input, test.bits, name, width, high, test.want, test.width, test.highByte)
			}
		})
	}
}

// TestDwarfRegisterNumbers checks that a location expression's register number
// becomes the name the parser writes into LowIR.
func TestDwarfRegisterNumbers(t *testing.T) {
	amd64 := testPlatform(t, core.ArchAMD64, 64)
	arm64 := testPlatform(t, core.ArchARM64, 64)
	i386 := testPlatform(t, core.Arch386, 32)
	mips := testPlatform(t, core.ArchMIPS, 32)
	cases := []struct {
		p      *platform
		number uint64
		want   string
	}{
		{amd64, 0, "rax"},
		{amd64, 7, "rsp"},
		{amd64, 16, "rip"},
		{arm64, 0, "x0"},
		{arm64, 29, "x29"},
		{arm64, 30, "x30"},
		{arm64, 31, "sp"},
		{i386, 0, "rax"},
		{i386, 4, "rsp"},
		{i386, 5, "rbp"},
		{mips, 29, "sp"},
		{mips, 30, "fp"},
		{mips, 31, "ra"},
	}
	for _, test := range cases {
		if got := test.p.dwarfRegister(test.number); got != test.want {
			t.Errorf("dwarfRegister(%d) = %q, want %q", test.number, got, test.want)
		}
	}
}

// TestFrameBaseAndLocation decodes the expressions the cross-target dumps
// produced: a register, a stack-relative frame base, and a CFA base.
func TestFrameBaseAndLocation(t *testing.T) {
	p := testPlatform(t, core.ArchARM64, 64)
	frame := parseFrameBase([]byte{0x6d}, p) // DW_OP_reg29
	if !frame.ok || frame.register != "x29" {
		t.Fatalf("frame base = %+v, want x29", frame)
	}
	location, ok := parseLocation([]byte{0x91, 0x70}, frame, p) // DW_OP_fbreg -16
	if !ok || location.base != "x29" || location.offset != -16 {
		t.Fatalf("fbreg location = %+v ok=%v, want x29-16", location, ok)
	}
	cfa := parseFrameBase([]byte{0x9c}, p) // DW_OP_call_frame_cfa
	if !cfa.ok || !cfa.cfa {
		t.Fatalf("cfa base = %+v, want cfa", cfa)
	}
	location, ok = parseLocation([]byte{0x91, 0x70}, cfa, p)
	if !ok || location.base != "" || location.offset != -16 {
		t.Fatalf("cfa location = %+v ok=%v, want unresolved -16", location, ok)
	}
	location, ok = parseLocation([]byte{0x8f, 0x20}, frameBase{}, p) // DW_OP_breg31 +32
	if !ok || location.base != "sp" || location.offset != 32 {
		t.Fatalf("breg location = %+v ok=%v, want sp+32", location, ok)
	}
	frame = parseFrameBase([]byte{0x92, 0x1f, 0x10}, p) // DW_OP_bregx 31 +16
	if !frame.ok || frame.register != "sp" || frame.offset != 16 {
		t.Fatalf("bregx frame base = %+v, want sp+16", frame)
	}
}

// TestSignedConstant checks that an unsigned constant is interpreted at the
// width of its operation, so a 32-bit -1 does not become a huge offset.
func TestSignedConstant(t *testing.T) {
	cases := []struct {
		value uint64
		bits  int
		want  int64
	}{
		{0xffffffff, 32, -1},
		{0xffffffffffffffff, 64, -1},
		{0x8000, 16, -32768},
		{0x7f, 8, 127},
		{0x100, 32, 256},
	}
	for _, test := range cases {
		if got := signedConstant(test.value, test.bits); got != test.want {
			t.Errorf("signedConstant(0x%x,%d) = %d, want %d", test.value, test.bits, got, test.want)
		}
	}
}

// TestHeaderExternsHaveFallbackPrototypes ensures every standard C / CRT
// function declared in the fixed prelude also has an explicit arity in
// fallbackExterns() so stripped 32-bit cdecl callers never exceed the header
// prototype's parameter count.
func TestHeaderExternsHaveFallbackPrototypes(t *testing.T) {
	p32 := testPlatform(t, core.Arch386, 32)
	fb := p32.fallbackExterns()
	for name := range headerExterns {
		if _, ok := fb[name]; !ok {
			t.Errorf("headerExterns[%q] is missing from fallbackExterns()", name)
		}
	}
}
