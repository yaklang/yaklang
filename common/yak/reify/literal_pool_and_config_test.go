package reify

import (
	"context"
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

type stubARMParser struct {
	fn core.Function
}

func (p *stubARMParser) Name() string            { return "stub-arm" }
func (p *stubARMParser) Kind() core.Architecture { return core.ArchARM }
func (p *stubARMParser) Available() bool         { return true }
func (p *stubARMParser) Check(core.Target) error { return nil }
func (p *stubARMParser) Parse(_ context.Context, _ core.ParseRequest) (*core.ParseResult, error) {
	return &core.ParseResult{
		IR: &core.LowIR{
			Target:    core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian, Mode: "thumb"},
			Registers: p.Facts().Registers,
			Functions: []core.Function{p.fn},
		},
	}, nil
}
func (p *stubARMParser) Facts() core.ArchFacts {
	return core.ArchFacts{
		Registers: core.RegisterModel{
			Naming:    core.RegisterNamingPlain,
			Width:     32,
			Arguments: []string{"r0", "r1", "r2", "r3"},
		},
	}
}

func buildARMLiteralPoolArtifact(t *testing.T, parser core.Parser) *core.Artifact {
	t.Helper()
	// Layout in flat memory:
	//   .text   VA 0x1000..0x1080 (file offset 0x000, size 0x80)
	//     literal pool at 0x1040: uint32(0x1000) -> PIC offset to .rodata+0x14 (0x2014 - 0x1014 = 0x1000)
	//     literal pool at 0x1044: uint32(0x2040) -> absolute VA of "alert.wav"
	//     literal pool at 0x1048: uint32(0x2060) -> absolute VA of "APP_CONFIG_OVERRIDE"
	//   .rodata VA 0x2000..0x2080 (file offset 0x080, size 0x80)
	//     0x2014: "cp /tmp/download.wav %s -f\x00"
	//     0x2040: "alert.wav\x00"
	//     0x2060: "APP_CONFIG_OVERRIDE\x00"
	raw := make([]byte, 0x100)
	binary.LittleEndian.PutUint32(raw[0x40:0x44], 0x1000)
	binary.LittleEndian.PutUint32(raw[0x44:0x48], 0x2040)
	binary.LittleEndian.PutUint32(raw[0x48:0x4c], 0x2060)

	copy(raw[0x80+0x14:], "cp /tmp/download.wav %s -f\x00")
	copy(raw[0x80+0x40:], "alert.wav\x00")
	copy(raw[0x80+0x60:], "APP_CONFIG_OVERRIDE\x00")

	reader, err := core.NewSliceReader("arm-literal-pool.elf", raw)
	require.NoError(t, err)

	image := &core.Image{
		ObjectType: "ET_EXEC",
		Sections: []core.Section{
			{Name: ".text", FileOffset: 0x00, FileSize: 0x80, VirtualAddress: 0x1000, MemorySize: 0x80, Writable: false},
			{Name: ".rodata", FileOffset: 0x80, FileSize: 0x80, VirtualAddress: 0x2000, MemorySize: 0x80, Writable: false},
		},
		Symbols: []symbol.Symbol{
			{Name: "downloadAlertAudioFile", Address: 0x1000, Size: 0x40, Kind: symbol.SymbolFunction},
			{Name: "load_config", Address: 0x1000, Size: 0x40, Kind: symbol.SymbolFunction},
		},
	}
	return &core.Artifact{
		Format: core.FormatELF,
		Target: core.Target{
			OS:           core.OSLinux,
			Architecture: core.ArchARM,
			Bits:         32,
			ByteOrder:    core.LittleEndian,
			Mode:         "thumb",
		},
		Image:  image,
		Reader: reader,
		Parser: parser,
		Hints: &core.BoundaryHints{
			ExecSections: []core.Region{{Address: 0x1000, Size: 0x80}},
			PLTTargets: []core.PLTEntry{
				{Address: 0x1060, Name: "sprintf"},
				{Address: 0x1068, Name: "getenv"},
			},
		},
	}
}

func TestFormatCallsResolvesARMLiteralPoolViaArtifact(t *testing.T) {
	t32 := core.ValueType{Kind: core.TypeInteger, Bits: 32}
	p32 := core.ValueType{Kind: core.TypePointer, Bits: 32}
	u32 := func(v uint64) []byte {
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(v))
		return b[:]
	}

	// ARM/Thumb PIC sequence:
	//   v1 = const 0x1040 (literal pool address in .text)
	//   v2 = load v1      (loads 0x1000)
	//   v3 = const 0x1014 (pc value for add r1, pc)
	//   v4 = add v2, v3   (= 0x2014 -> "cp /tmp/download.wav %s -f")
	//   write_register r1, v4
	//   v5 = const 0x1044 (literal pool address of "alert.wav")
	//   v6 = load v5      (loads 0x2040 -> "alert.wav")
	//   write_register r2, v6
	//   call 0x1060       (sprintf@plt)
	fn := core.Function{
		ID:      1,
		Name:    "downloadAlertAudioFile",
		Address: 0x1000,
		Blocks: []core.Block{
			{
				ID:      1,
				Address: 0x1000,
				Instructions: []core.Instruction{
					{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u32(0x1040), Type: p32}}, Results: []core.Value{{ID: 1, Type: p32}}, Address: 0x1000},
					{Kind: core.OpLoad, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: p32}}, Results: []core.Value{{ID: 2, Type: t32}}, Effects: core.EffectReadMemory, Address: 0x1004},
					{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u32(0x1014), Type: t32}}, Results: []core.Value{{ID: 3, Type: t32}}, Address: 0x1008},
					{Kind: core.OpAdd, Operands: []core.Operand{{Kind: core.OperandValue, Value: 2, Type: t32}, {Kind: core.OperandValue, Value: 3, Type: t32}}, Results: []core.Value{{ID: 4, Type: t32}}, Address: 0x100c},
					{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "r1", Type: t32}, {Kind: core.OperandValue, Value: 4, Type: t32}}, Address: 0x1010},
					{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u32(0x1044), Type: p32}}, Results: []core.Value{{ID: 5, Type: p32}}, Address: 0x1014},
					{Kind: core.OpLoad, Operands: []core.Operand{{Kind: core.OperandValue, Value: 5, Type: p32}}, Results: []core.Value{{ID: 6, Type: t32}}, Effects: core.EffectReadMemory, Address: 0x1018},
					{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "r2", Type: t32}, {Kind: core.OperandValue, Value: 6, Type: t32}}, Address: 0x101c},
					{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u32(0x1060), Type: p32}}, Address: 0x1020},
				},
			},
		},
	}

	parser := &stubARMParser{fn: fn}
	artifact := buildARMLiteralPoolArtifact(t, parser)
	regs := parser.Facts().Registers

	calls := functionFormatCalls(artifact, regs, fn, regs.Arguments)
	require.Len(t, calls, 1)
	require.Equal(t, "sprintf", calls[0].CalleeName)
	require.Equal(t, "cp /tmp/download.wav %s -f", calls[0].Format)
	require.Len(t, calls[0].Arguments, 1)
	require.True(t, calls[0].Arguments[0].Resolved)
	require.Equal(t, "alert.wav", calls[0].Arguments[0].Text)
	require.Equal(t, "cp /tmp/download.wav alert.wav -f", calls[0].Expansion)
	require.Equal(t, "cp /tmp/download.wav alert.wav -f", calls[0].BuiltCommand)
}

func TestConfigPathsFunctionEnvNamesResolvesARMLiteralPoolViaArtifact(t *testing.T) {
	t32 := core.ValueType{Kind: core.TypeInteger, Bits: 32}
	p32 := core.ValueType{Kind: core.TypePointer, Bits: 32}
	u32 := func(v uint64) []byte {
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(v))
		return b[:]
	}

	// Load "APP_CONFIG_OVERRIDE" pointer from literal pool at 0x1048 into r0, then call getenv@plt.
	fn := core.Function{
		ID:      1,
		Name:    "load_config",
		Address: 0x1000,
		Blocks: []core.Block{
			{
				ID:      1,
				Address: 0x1000,
				Instructions: []core.Instruction{
					{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u32(0x1048), Type: p32}}, Results: []core.Value{{ID: 1, Type: p32}}, Address: 0x1000},
					{Kind: core.OpLoad, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: p32}}, Results: []core.Value{{ID: 2, Type: t32}}, Effects: core.EffectReadMemory, Address: 0x1004},
					{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "r0", Type: t32}, {Kind: core.OperandValue, Value: 2, Type: t32}}, Address: 0x1008},
					{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u32(0x1068), Type: p32}}, Address: 0x100c},
				},
			},
		},
	}

	parser := &stubARMParser{fn: fn}
	artifact := buildARMLiteralPoolArtifact(t, parser)

	envNames := functionEnvNames(context.Background(), artifact, "load_config", nil, nil)
	require.Equal(t, []string{"APP_CONFIG_OVERRIDE"}, envNames)
}

func TestIsConfigPathExcludesSourceCodeFiles(t *testing.T) {
	rejected := []string{
		"/home/autobuilder/src/log_producer_config.c",
		"/src/app/config.cc",
		"/src/app/config_loader.cpp",
		"/src/app/config_parser.cxx",
		"/include/app_config.h",
		"/include/app_config.hpp",
		"./pkg/config/config.go",
		"./src/config.rs",
		"./scripts/config.py",
		"./src/ConfigManager.java",
		"./web/config.js",
		"./web/config.ts",
		"/build/config_init.S",
	}
	for _, sample := range rejected {
		require.False(t, isConfigPath(sample), "source path %q must not be reported as config file", sample)
	}

	accepted := []string{
		"/etc/app.conf",
		"/etc/myapp/config",
		"~/.apprc",
		"%s/config",
		"./config.yaml",
		"./settings.ini",
		"/var/lib/app/config.json",
		"/etc/default/service.env",
	}
	for _, sample := range accepted {
		require.True(t, isConfigPath(sample), "config path %q should be accepted", sample)
	}
}
