// Package bpf parses RFC 9669 eBPF 64-bit bytecode into LowIR.
package bpf

import (
	"context"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	internalbpf "github.com/yaklang/yaklang/common/yak/reify/loader/arch/internal/bpf"
)

// Parser parses standard RFC 9669 eBPF bytecode.
type Parser struct{}

var (
	_ core.Parser             = Parser{}
	_ core.Disassembler       = Parser{}
	_ core.BoundaryDiscoverer = Parser{}
)

func (Parser) Kind() core.Architecture { return core.ArchBPF }
func (Parser) Name() string            { return "bpf" }
func (Parser) Available() bool         { return true }
func (Parser) Facts() core.ArchFacts   { return internalbpf.Facts(internalbpf.DialectEBPF) }

func (Parser) Check(target core.Target) error {
	return internalbpf.CheckTarget(internalbpf.DialectEBPF, target)
}

func (Parser) Parse(ctx context.Context, request core.ParseRequest) (*core.ParseResult, error) {
	if err := internalbpf.CheckTarget(internalbpf.DialectEBPF, request.Target); err != nil {
		return nil, err
	}
	return internalbpf.Parse(ctx, internalbpf.DialectEBPF, request)
}

func (Parser) Disassemble(ctx context.Context, request core.ParseRequest) (*core.Disassembly, error) {
	if err := internalbpf.CheckTarget(internalbpf.DialectEBPF, request.Target); err != nil {
		return nil, err
	}
	return internalbpf.Disassemble(ctx, internalbpf.DialectEBPF, request)
}

func (Parser) DiscoverBoundaries(reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	return internalbpf.DiscoverBoundaries(internalbpf.DialectEBPF, reader, hints, image)
}

func (Parser) DiscoverBoundariesWithContext(ctx context.Context, reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	hints.Context = ctx
	return internalbpf.DiscoverBoundaries(internalbpf.DialectEBPF, reader, hints, image)
}
