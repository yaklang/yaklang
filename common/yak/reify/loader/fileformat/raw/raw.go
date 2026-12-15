// Package raw loads flat headerless binary firmware images. Because raw
// images carry no magic bytes, this loader never auto-matches; callers must
// select format "raw" and provide at least the target architecture.
package raw

import (
	"context"
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader/fileformat/internal/firmware"
)

// Loader loads raw flat binary firmware images.
type Loader struct{}

var (
	_ core.Loader         = Loader{}
	_ core.ProfileLoader  = Loader{}
	_ core.ProfileChecker = Loader{}
)

func (Loader) Kind() core.Format        { return core.FormatRaw }
func (Loader) Name() string             { return "Raw" }
func (Loader) Description() string      { return core.FormatDescription(core.FormatRaw) }
func (Loader) Match(prefix []byte) bool { return false }

func (Loader) Check(reader *core.ByteReader) (*core.CheckResult, error) {
	return Loader{}.CheckProfile(reader, core.LoadOptions{})
}

func (Loader) CheckProfile(reader *core.ByteReader, options core.LoadOptions) (*core.CheckResult, error) {
	artifact, err := Loader{}.LoadProfile(context.Background(), reader, options)
	if err != nil {
		return nil, err
	}
	return &core.CheckResult{
		Kind:        core.KindNative,
		Format:      core.FormatRaw,
		Target:      artifact.Target,
		ObjectType:  artifact.Image.ObjectType,
		Sections:    len(artifact.Image.Sections),
		Diagnostics: artifact.Diagnostics,
	}, nil
}

func (Loader) Load(ctx context.Context, reader *core.ByteReader) (*core.Artifact, error) {
	return Loader{}.LoadProfile(ctx, reader, core.LoadOptions{})
}

func (Loader) LoadProfile(ctx context.Context, reader *core.ByteReader, options core.LoadOptions) (*core.Artifact, error) {
	if reader == nil {
		return nil, fmt.Errorf("raw: nil reader")
	}
	if reader.Size() == 0 {
		return nil, fmt.Errorf("raw: empty binary image")
	}
	target, diagnostics, err := firmware.ResolveTarget(options.Target, true, options.Target.BaseAddr+uint64(reader.Size()))
	if err != nil {
		return nil, fmt.Errorf("raw: %w", err)
	}
	baseAddr := options.Target.BaseAddr
	if !options.Target.HasBaseAddr {
		diagnostics = append(diagnostics, core.Diagnostic{
			Code:    "firmware-base-default",
			Message: "raw binary loaded at default base address 0x0; specify --base-addr to set the load address",
		})
	}
	return firmware.BuildFlatArtifact(ctx, reader, core.FormatRaw, "RAW", target, baseAddr, diagnostics)
}
