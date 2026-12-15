// Package sbpf parses Solana BPF (sBPF) 64-bit bytecode into LowIR with
// Solana-specific syscall and CALLX semantics strictly isolated from RFC 9669 eBPF.
package sbpf

import (
	"context"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	internalbpf "github.com/yaklang/yaklang/common/yak/reify/loader/arch/internal/bpf"
)

// Parser parses Solana sBPF bytecode.
type Parser struct{}

var (
	_ core.Parser             = Parser{}
	_ core.Disassembler       = Parser{}
	_ core.BoundaryDiscoverer = Parser{}
)

func (Parser) Kind() core.Architecture { return core.ArchSBPF }
func (Parser) Name() string            { return "sbpf" }
func (Parser) Available() bool         { return true }
func (Parser) Facts() core.ArchFacts   { return internalbpf.Facts(internalbpf.DialectSBPF) }

func (Parser) Check(target core.Target) error {
	return internalbpf.CheckTarget(internalbpf.DialectSBPF, target)
}

func (Parser) Parse(ctx context.Context, request core.ParseRequest) (*core.ParseResult, error) {
	if err := internalbpf.CheckTarget(internalbpf.DialectSBPF, request.Target); err != nil {
		return nil, err
	}
	return internalbpf.Parse(ctx, internalbpf.DialectSBPF, request)
}

func (Parser) Disassemble(ctx context.Context, request core.ParseRequest) (*core.Disassembly, error) {
	if err := internalbpf.CheckTarget(internalbpf.DialectSBPF, request.Target); err != nil {
		return nil, err
	}
	return internalbpf.Disassemble(ctx, internalbpf.DialectSBPF, request)
}

func (Parser) DiscoverBoundaries(reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	return internalbpf.DiscoverBoundaries(internalbpf.DialectSBPF, reader, hints, image)
}

func (Parser) DiscoverBoundariesWithContext(ctx context.Context, reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	hints.Context = ctx
	return internalbpf.DiscoverBoundaries(internalbpf.DialectSBPF, reader, hints, image)
}
