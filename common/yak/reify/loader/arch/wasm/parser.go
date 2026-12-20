package wasm

import (
	"context"
	"fmt"
	"sort"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

var argRegNames = []string{
	"p0", "p1", "p2", "p3", "p4", "p5", "p6", "p7",
	"p8", "p9", "p10", "p11", "p12", "p13", "p14", "p15",
}

// Parser parses WebAssembly Core bytecode into LowIR.
type Parser struct{}

var (
	_ core.Parser             = Parser{}
	_ core.Disassembler       = Parser{}
	_ core.BoundaryDiscoverer = Parser{}
)

// Facts describes the virtual argument and return register model for lifted
// WebAssembly functions.
func Facts() core.ArchFacts {
	return core.ArchFacts{
		Registers: core.RegisterModel{
			Naming:    core.RegisterNamingPlain,
			Width:     64,
			Arguments: argRegNames,
			Return:    "r0",
		},
		Frame: core.FrameModel{
			StackPointer: "wsp",
			StackGrowth:  -1,
		},
	}
}

func (Parser) Kind() core.Architecture { return core.ArchWASM }
func (Parser) Name() string            { return "wasm" }
func (Parser) Available() bool         { return true }
func (Parser) Facts() core.ArchFacts   { return Facts() }

func (Parser) Check(target core.Target) error {
	if target.Architecture != core.ArchWASM {
		return fmt.Errorf("wanted architecture %s, got %s", core.ArchWASM, target.Architecture)
	}
	if target.Bits != 32 && target.Bits != 64 {
		return fmt.Errorf("wasm requires 32-bit or 64-bit addresses, got %d", target.Bits)
	}
	return nil
}

func (Parser) Parse(ctx context.Context, request core.ParseRequest) (*core.ParseResult, error) {
	if err := (Parser{}).Check(request.Target); err != nil {
		return nil, err
	}
	return parse(ctx, request)
}

func (Parser) Disassemble(ctx context.Context, request core.ParseRequest) (*core.Disassembly, error) {
	if err := (Parser{}).Check(request.Target); err != nil {
		return nil, err
	}
	return disassemble(ctx, request)
}

func (Parser) DiscoverBoundaries(_ *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	if hints.Context != nil {
		if err := hints.Context.Err(); err != nil {
			return core.BoundaryResult{}, err
		}
	}
	if image == nil {
		return core.BoundaryResult{}, nil
	}
	var funcs []core.FunctionBoundary
	var stats core.BoundaryStats
	for _, s := range image.Symbols {
		if s.Imported || s.Kind != sym.SymbolFunction || s.Size == 0 {
			continue
		}
		funcs = append(funcs, core.FunctionBoundary{
			Address: s.Address,
			Size:    s.Size,
			Name:    s.Name,
			Source:  core.BoundarySymbol,
		})
		stats.Symbol++
	}
	sort.Slice(funcs, func(i, j int) bool { return funcs[i].Address < funcs[j].Address })
	return core.BoundaryResult{Functions: funcs, Stats: stats}, nil
}

func (p Parser) DiscoverBoundariesWithContext(ctx context.Context, r *core.ByteReader, h core.BoundaryHints, img *core.Image) (core.BoundaryResult, error) {
	h.Context = ctx
	return p.DiscoverBoundaries(r, h, img)
}
