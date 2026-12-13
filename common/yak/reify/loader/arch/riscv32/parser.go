// Package riscv32 parses 32-bit RISC-V machine code into LowIR. The decoder
// and lifter are shared with the other width through loader/arch/internal/riscv.
package riscv32

import (
	"context"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	internal "github.com/yaklang/yaklang/common/yak/reify/loader/arch/internal/riscv"
)

// Parser parses 32-bit RISC-V machine code.
type Parser struct{}

var _ core.Parser = Parser{}
var _ core.Disassembler = Parser{}
var _ core.BoundaryDiscoverer = Parser{}
var _ core.XrefScanner = Parser{}

func profile() internal.Profile { return internal.Profile32() }

// Facts describes the call frame, the register naming and the stack guard of
// this architecture.
func (Parser) Facts() core.ArchFacts {
	profile := internal.Profile32()
	return core.ArchFacts{
		Frame:     profile.Frame(),
		Registers: profile.Registers(),
		Canary:    profile.Canary,
	}
}

func (Parser) Kind() core.Architecture { return core.ArchRISCV32 }
func (Parser) Name() string            { return "riscv32" }
func (Parser) Available() bool         { return true }

func (Parser) Check(target core.Target) error { return profile().Check(target) }

func (Parser) Parse(ctx context.Context, request core.ParseRequest) (*core.ParseResult, error) {
	return internal.Parse(ctx, profile(), request)
}

func (Parser) Disassemble(ctx context.Context, request core.ParseRequest) (*core.Disassembly, error) {
	return internal.Disassemble(ctx, profile(), request)
}

func (Parser) DiscoverBoundaries(reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	return internal.DiscoverBoundaries(profile(), reader, hints, image)
}

func (Parser) DiscoverBoundariesWithContext(ctx context.Context, reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	hints.Context = ctx
	return internal.DiscoverBoundaries(profile(), reader, hints, image)
}

func (Parser) ScanXrefs(ctx context.Context, request core.XrefRequest) ([]core.Xref, error) {
	return internal.ScanXrefs(ctx, profile(), request)
}
