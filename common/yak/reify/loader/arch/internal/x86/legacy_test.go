package x86

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// TestLegacyOpaqueInstructions covers the ISA groups the x86asm tables do not
// decode. Each case also decodes a following ret, which proves the length is
// right: a wrong length desynchronizes the stream and loses the ret.
func TestLegacyOpaqueInstructions(t *testing.T) {
	for _, tc := range []struct {
		name string
		code []byte
		size int
	}{
		{"sha1nexte", []byte{0x66, 0x0f, 0x38, 0xc8, 0xc1}, 5},
		{"sha1msg2", []byte{0x66, 0x0f, 0x38, 0xca, 0xd3}, 5},
		{"sha256rnds2", []byte{0x66, 0x0f, 0x38, 0xcb, 0xc1}, 5},
		{"sha256msg1", []byte{0x66, 0x0f, 0x38, 0xcc, 0xc1}, 5},
		{"sha1rnds4", []byte{0x66, 0x0f, 0x3a, 0xcc, 0xc5, 0x00}, 6},
		// SHA-NI has no mandatory prefix; the encoding in a real Go binary
		// (crypto/sha1.blockSHANI) leads with 0F 3A CC.
		{"sha1rnds4", []byte{0x0f, 0x3a, 0xcc, 0xc5, 0x00}, 5},
		{"sha256rnds2", []byte{0x0f, 0x38, 0xcb, 0xd1}, 4},
		{"sha1nexte", []byte{0x0f, 0x38, 0xc8, 0xc1}, 4},
		{"movbe", []byte{0x0f, 0x38, 0xf0, 0xc1}, 4},
		{"movbe", []byte{0x48, 0x0f, 0x38, 0xf0, 0x4c, 0x24, 0x08}, 7},
		{"movbe.store", []byte{0x0f, 0x38, 0xf1, 0x01}, 4},
		{"adcx", []byte{0x66, 0x0f, 0x38, 0xf6, 0xc1}, 5},
		{"adox", []byte{0xf3, 0x0f, 0x38, 0xf6, 0xc1}, 5},
		{"rdseed", []byte{0x0f, 0xc7, 0xf8}, 3},
		{"prefetchw", []byte{0x0f, 0x0d, 0xc1}, 3},
		{"movdir64b", []byte{0x66, 0x0f, 0x38, 0xf8, 0x01}, 5},
		{"movdiri", []byte{0x0f, 0x38, 0xf9, 0x01}, 4},
		{"rdssp", []byte{0xf3, 0x48, 0x0f, 0x1e, 0xc8}, 5},
		{"incssp", []byte{0xf3, 0x0f, 0xae, 0xe8}, 4},
		{"rdfsbase", []byte{0xf3, 0x0f, 0xae, 0xc0}, 4},
		{"wrfsbase", []byte{0xf3, 0x0f, 0xae, 0xd0}, 4},
		{"saveprevssp", []byte{0xf3, 0x0f, 0x01, 0xea}, 4},
		{"rstorssp", []byte{0xf3, 0x0f, 0x01, 0x28}, 4},
		{"clrssbsy", []byte{0xf3, 0x0f, 0xae, 0x30}, 4},
		{"wrss", []byte{0x0f, 0x38, 0xf6, 0x01}, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			region := append(append([]byte(nil), tc.code...), 0xc3)
			instruction, size, err := decodeInstruction(Profile64(), region, 0x1000)
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			if size != tc.size {
				t.Fatalf("size = %d, want %d", size, tc.size)
			}
			if instruction.vector == nil || instruction.vector.name != tc.name {
				t.Fatalf("encoding = %+v, want %s", instruction.vector, tc.name)
			}
			next, nextSize, err := decodeInstruction(Profile64(), region[size:], 0x1000+uint64(size))
			if err != nil || nextSize != 1 || next.inst.Op != 0xcb &&
				next.inst.Op.String() != "RET" {
				t.Fatalf("stream lost the ret: op=%v size=%d err=%v", next.inst.Op, nextSize, err)
			}
			result := parseTestRegion(t, region, 0x1000)
			for _, diagnostic := range result.Diagnostics {
				if diagnostic.Code == "unsupported-instruction" {
					t.Fatalf("%s reported as unsupported: %s", tc.name, diagnostic.Message)
				}
			}
			if _, ok := findIntrinsic(result, "x86."+tc.name); !ok {
				t.Fatalf("%s did not emit an intrinsic", tc.name)
			}
		})
	}
}

func findIntrinsic(result *core.ParseResult, symbol string) (core.Instruction, bool) {
	for _, function := range result.IR.Functions {
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				if instruction.Kind != core.OpIntrinsic || len(instruction.Operands) == 0 {
					continue
				}
				operand := instruction.Operands[0]
				if operand.Kind == core.OperandSymbol && operand.Name == symbol {
					return instruction, true
				}
			}
		}
	}
	return core.Instruction{}, false
}

// TestLegacyOpaqueOperands checks the register roles, not only the mnemonic:
// the opcode extension lives in ModRM.reg for RDSEED, so the destination is the
// r/m field.
func TestLegacyOpaqueOperands(t *testing.T) {
	rdseed, _, err := decodeInstruction(Profile64(), []byte{0x48, 0x0f, 0xc7, 0xf8, 0xc3}, 0x1000)
	if err != nil || rdseed.vector == nil || rdseed.vector.dest != "rax" {
		t.Fatalf("rdseed operands = %+v, err=%v", rdseed.vector, err)
	}
	sha, _, err := decodeInstruction(Profile64(), []byte{0x0f, 0x3a, 0xcc, 0xc5, 0x00, 0xc3}, 0x1000)
	if err != nil || sha.vector == nil || sha.vector.dest != "xmm0" ||
		len(sha.vector.sources) != 1 || sha.vector.sources[0] != "xmm5" {
		t.Fatalf("sha1rnds4 operands = %+v, err=%v", sha.vector, err)
	}
	movbe, _, err := decodeInstruction(Profile64(), []byte{0x48, 0x0f, 0x38, 0xf0, 0x4c, 0x24, 0x08, 0xc3}, 0x1000)
	if err != nil || movbe.vector == nil || movbe.vector.dest != "rcx" ||
		!movbe.vector.memory || movbe.vector.width != 64 {
		t.Fatalf("movbe operands = %+v, err=%v", movbe.vector, err)
	}
}

func TestGFNILengths(t *testing.T) {
	cases := []struct {
		name string
		code []byte
		size int
		dest string
		src  string
	}{
		{"gf2p8affineqb", []byte{0x66, 0x0f, 0x3a, 0xce, 0xe0, 0x00}, 6, "xmm4", "xmm0"},
		{"gf2p8affineinvqb", []byte{0x66, 0x0f, 0x3a, 0xcf, 0xd8, 0x01}, 6, "xmm3", "xmm0"},
		{"gf2p8mulb", []byte{0x66, 0x0f, 0x38, 0xcf, 0xc1}, 5, "xmm0", "xmm1"},
	}
	for _, tc := range cases {
		instruction, _, err := decodeInstruction(Profile{Name: "amd64", Mode: 64, Bits: 64}, tc.code, 0x1000)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if instruction.vector == nil {
			t.Fatalf("%s: no vector encoding", tc.name)
		}
		if instruction.vector.name != tc.name || instruction.size != tc.size {
			t.Fatalf("%s: name=%q size=%d", tc.name, instruction.vector.name, instruction.size)
		}
		if instruction.vector.dest != tc.dest {
			t.Fatalf("%s: dest=%q", tc.name, instruction.vector.dest)
		}
		if len(instruction.vector.sources) != 1 || instruction.vector.sources[0] != tc.src {
			t.Fatalf("%s: sources=%v", tc.name, instruction.vector.sources)
		}
	}
}

func TestXOPLengths(t *testing.T) {
	cases := []struct {
		code []byte
		name string
		size int
		dest string
		src  string
	}{
		{[]byte{0x8f, 0xe8, 0x78, 0xc2, 0xec, 0x0e}, "vprotd", 6, "xmm5", "xmm4"},
		{[]byte{0x8f, 0x48, 0x78, 0xc3, 0xc8, 0x38}, "vprotq", 6, "xmm9", "xmm8"},
		{[]byte{0x8f, 0xe8, 0x78, 0xc0, 0xd0, 0x03}, "vprotb", 6, "xmm2", "xmm0"},
	}
	for _, tc := range cases {
		instruction, _, err := decodeInstruction(Profile{Name: "amd64", Mode: 64, Bits: 64}, tc.code, 0x1000)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if instruction.vector == nil || instruction.vector.name != tc.name {
			t.Fatalf("%s: encoding=%+v", tc.name, instruction.vector)
		}
		if instruction.size != tc.size {
			t.Fatalf("%s: size=%d", tc.name, instruction.size)
		}
		if instruction.vector.dest != tc.dest || len(instruction.vector.sources) != 1 || instruction.vector.sources[0] != tc.src {
			t.Fatalf("%s: dest=%q sources=%v", tc.name, instruction.vector.dest, instruction.vector.sources)
		}
	}
}

func TestPadlockLengths(t *testing.T) {
	cases := []struct {
		code []byte
		name string
		size int
	}{
		{[]byte{0xf3, 0x0f, 0xa7, 0xc8}, "xcrypt-ecb", 4},
		{[]byte{0xf3, 0x0f, 0xa7, 0xd0}, "xcrypt-cbc", 4},
		{[]byte{0xf3, 0x0f, 0xa6, 0xc8}, "xsha1", 4},
		{[]byte{0xf3, 0x0f, 0xa6, 0xd0}, "xsha256", 4},
	}
	for _, tc := range cases {
		instruction, size, err := decodeInstruction(Profile{Name: "amd64", Mode: 64, Bits: 64}, tc.code, 0x1000)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if instruction.vector == nil || instruction.vector.name != tc.name || size != tc.size {
			t.Fatalf("%s: encoding=%+v size=%d", tc.name, instruction.vector, size)
		}
	}
}

func TestMonitorxAndRdpid(t *testing.T) {
	profile := Profile{Name: "amd64", Mode: 64, Bits: 64}
	for _, tc := range []struct {
		code []byte
		name string
		size int
	}{
		{[]byte{0x0f, 0x01, 0xfa}, "monitorx", 3},
		{[]byte{0x0f, 0x01, 0xfb}, "mwaitx", 3},
		{[]byte{0x0f, 0x01, 0xfc}, "clzero", 3},
		{[]byte{0xf3, 0x48, 0x0f, 0xc7, 0xf9}, "rdpid", 5},
	} {
		instruction, size, err := decodeInstruction(profile, tc.code, 0x1000)
		if err != nil || instruction.vector == nil || instruction.vector.name != tc.name || size != tc.size {
			t.Fatalf("%s: vector=%+v size=%d err=%v", tc.name, instruction.vector, size, err)
		}
	}
}

func TestSalcAndGroup1AliasIn32Bit(t *testing.T) {
	profile := Profile{Name: "386", Mode: 32, Bits: 32}
	salc, size, err := decodeInstruction(profile, []byte{0xd6}, 0x1000)
	if err != nil || size != 1 || salc.vector == nil || salc.vector.name != "salc" {
		t.Fatalf("salc: vector=%+v size=%d err=%v", salc.vector, size, err)
	}
	alias, size, err := decodeInstruction(profile, []byte{0x82, 0xc0, 0x01}, 0x1000)
	if err != nil || size != 3 || alias.vector == nil || alias.vector.name != "add" {
		t.Fatalf("82 alias: vector=%+v size=%d err=%v", alias.vector, size, err)
	}
}
