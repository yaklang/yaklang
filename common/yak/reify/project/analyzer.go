package project

import (
	"context"
	"fmt"
	"os"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
	"github.com/yaklang/yaklang/common/yak/reify/loader"
)

// AnalyzeRequest asks an Analyzer for one layer of one function.
type AnalyzeRequest struct {
	BinaryPath string
	SourceSize int64
	// SourceSample is the sample hash recorded at import. An empty value skips
	// the drift check for legacy projects.
	SourceSample string
	Function     Function
	Layer        Layer
	// Artifact is an optional already-open image. A worker holds one artifact
	// per project so a 100MB+ binary is not re-parsed for every function.
	Artifact *core.Artifact
}

// AnalyzeResult is the parsed payload. AssemblyText is filled for the assembly
// layer and also when the LowIR layer is requested, because one parse yields
// both views.
type AnalyzeResult struct {
	Layer            Layer
	AssemblyText     string
	InstructionCount int
	ByteCount        int
	LowIR            *core.LowIR
	Source           string
	SourceMap        []core.SourceMapLine
	Diagnostics      []core.Diagnostic
}

// Analyzer materialises a layer. The exported interface exists so tests can
// inject a counting or failing analyzer without touching the real reify
// pipeline.
type Analyzer interface {
	Analyze(ctx context.Context, req AnalyzeRequest) (*AnalyzeResult, error)
}

type defaultAnalyzer struct{}

func (defaultAnalyzer) Analyze(ctx context.Context, req AnalyzeRequest) (*AnalyzeResult, error) {
	if req.Layer == LayerSource {
		return analyzeSource(ctx, req)
	}
	artifact := req.Artifact
	if artifact == nil {
		opened, err := loader.Default.OpenFile(ctx, req.BinaryPath)
		if err != nil {
			return nil, fmt.Errorf("reify project: open binary for parse: %w", err)
		}
		defer opened.Close()
		artifact = opened
	}

	region, err := artifact.RegionAt(req.Function.Address, req.Function.Size)
	if err != nil {
		return nil, fmt.Errorf("reify project: function %s region 0x%x+0x%x: %w",
			req.Function.Name, req.Function.Address, req.Function.Size, err)
	}
	if req.Layer == LayerAssembly {
		disassembly, err := asm2lowir.Disassemble(ctx, artifact, asm2lowir.WithRegion(region), asm2lowir.WithExact())
		if err != nil {
			return nil, fmt.Errorf("reify project: disassemble %s: %w", req.Function.Name, err)
		}
		return &AnalyzeResult{
			Layer:            LayerAssembly,
			AssemblyText:     disassembly.Text,
			InstructionCount: disassembly.Instructions,
			ByteCount:        int(req.Function.Size),
			Diagnostics:      disassembly.Diagnostics,
		}, nil
	}

	parsed, err := asm2lowir.Parse(ctx, artifact, asm2lowir.WithRegion(region), asm2lowir.WithExact(), asm2lowir.WithAssembly())
	if err != nil {
		return nil, fmt.Errorf("reify project: lift %s: %w", req.Function.Name, err)
	}
	return &AnalyzeResult{
		Layer:            LayerLowIR,
		AssemblyText:     parsed.Assembly,
		InstructionCount: disassemblyInstructionCount(parsed),
		ByteCount:        int(req.Function.Size),
		LowIR:            parsed.IR,
		Diagnostics:      parsed.Diagnostics,
	}, nil
}

func analyzeSource(ctx context.Context, req AnalyzeRequest) (*AnalyzeResult, error) {
	options := []reify.Option{
		reify.WithAddress(fmt.Sprintf("0x%x", req.Function.Address), fmt.Sprintf("0x%x", req.Function.Size)),
		reify.WithMode(reify.ModeSource),
		// The store holds one view per function. Inlining the data sections in
		// every view repeats the same bytes hundreds of times, so the view
		// keeps the one-line data note instead of the initializer.
		reify.WithCodeOnly(),
	}
	if req.Artifact != nil {
		// The worker opened and validated the image once. Reopening it here
		// parses the whole binary again for every function.
		options = append(options, reify.WithArtifact(req.Artifact))
	} else if err := checkSource(req.BinaryPath, req.SourceSize, req.SourceSample); err != nil {
		return nil, err
	}
	result, err := reify.Lift(ctx, req.BinaryPath, options...)
	if err != nil {
		return nil, fmt.Errorf("reify project: render source for %s: %w", req.Function.Name, err)
	}
	defer result.Close()
	source := result.Source
	return &AnalyzeResult{
		Layer:            LayerSource,
		Source:           source,
		SourceMap:        result.SourceMap,
		InstructionCount: result.Instructions,
		ByteCount:        int(req.Function.Size),
		Diagnostics:      result.Diagnostics,
	}, nil
}

func disassemblyInstructionCount(parsed *asm2lowir.Result) int {
	if parsed == nil || parsed.IR == nil {
		return 0
	}
	total := 0
	for _, function := range parsed.IR.Functions {
		for _, block := range function.Blocks {
			total += len(block.Instructions)
		}
	}
	return total
}

// checkSource rejects a source file that no longer matches the imported
// binary. Size equality is a cheap guard; a project is identified by the hash
// captured at import time.
func checkSource(path string, expected int64, expectedSample string) error {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("%w: %s", ErrSourceUnavailable, path)
		}
		return fmt.Errorf("reify project: stat source: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: %s is not a regular file", ErrSourceUnavailable, path)
	}
	if expected > 0 && info.Size() != expected {
		return fmt.Errorf("%w: %w: %s changed size (%d != %d); call Reimport",
			ErrSourceUnavailable, ErrInputChanged, path, info.Size(), expected)
	}
	if expectedSample != "" {
		sample, err := sourceSampleSHA256(path, info.Size())
		if err != nil {
			return err
		}
		if sample != expectedSample {
			return fmt.Errorf("%w: %w: %s sample changed; call Reimport",
				ErrSourceUnavailable, ErrInputChanged, path)
		}
	}
	return nil
}
