package project

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader"
)

// openVerifiedSource opens the source recorded at import time, verifies the
// recorded size, mtime and content sample through that same handle, and loads
// an artifact from it. The artifact never reopens the path, so a file replaced
// after the check cannot reach the exporter.
//
// The caller must call the returned close function after it is done with the
// artifact; closing releases both the artifact and the file handle.
func (p *Project) openVerifiedSource(ctx context.Context) (*core.Artifact, func(), error) {
	path := p.binary.SourcePath
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, fmt.Errorf("%w: %s", ErrSourceUnavailable, path)
		}
		return nil, nil, fmt.Errorf("reify project: open source: %w", err)
	}
	fail := func(err error) (*core.Artifact, func(), error) {
		_ = file.Close()
		return nil, nil, err
	}
	info, err := file.Stat()
	if err != nil {
		return fail(fmt.Errorf("reify project: stat open source: %w", err))
	}
	if !info.Mode().IsRegular() {
		return fail(fmt.Errorf("%w: %s is not a regular file", ErrSourceUnavailable, path))
	}
	if err := p.verifySourceStat(info.Size(), info.ModTime().UnixNano()); err != nil {
		return fail(err)
	}
	if err := p.verifySourceContent(file, info.Size()); err != nil {
		return fail(err)
	}
	artifact, err := loader.Default.OpenAs(ctx, path, file, info.Size(), core.FormatUnknown)
	if err != nil {
		return fail(fmt.Errorf("reify project: load verified source: %w", err))
	}
	closeSource := func() {
		_ = artifact.Close()
		_ = file.Close()
	}
	return artifact, closeSource, nil
}

func (p *Project) verifySourceStat(size, mtimeNS int64) error {
	path := p.binary.SourcePath
	if p.binary.SourceSize > 0 && size != p.binary.SourceSize {
		return fmt.Errorf("%w: %w: %s changed size (%d != %d); call Reimport",
			ErrSourceUnavailable, ErrInputChanged, path, size, p.binary.SourceSize)
	}
	if p.binary.SourceMTimeNS > 0 && mtimeNS != p.binary.SourceMTimeNS {
		return fmt.Errorf("%w: %w: %s changed mtime; call Reimport",
			ErrSourceUnavailable, ErrInputChanged, path)
	}
	return nil
}

func (p *Project) verifySourceContent(file *os.File, size int64) error {
	path := p.binary.SourcePath
	if p.binary.SourceSample != "" {
		sample, err := sourceSampleSHA256At(file, size)
		if err != nil {
			return err
		}
		if sample != p.binary.SourceSample {
			return fmt.Errorf("%w: %w: %s sample changed; call Reimport",
				ErrSourceUnavailable, ErrInputChanged, path)
		}
		return nil
	}
	if p.binary.SHA256 == "" {
		return fmt.Errorf("%w: %s has no recorded fingerprint; call Reimport",
			ErrSourceUnavailable, path)
	}
	sum, err := sourceSHA256At(file, size)
	if err != nil {
		return err
	}
	if !strings.EqualFold(sum, p.binary.SHA256) {
		return fmt.Errorf("%w: %w: %s content changed; call Reimport",
			ErrSourceUnavailable, ErrInputChanged, path)
	}
	return nil
}

// checkExecutableRange proves that a recorded function range still maps to
// file-backed executable bytes in the verified image. The fingerprint check
// makes this true for the imported bytes; the check turns a corrupt range in
// the project database into a clear refusal instead of a decode error.
func checkExecutableRange(artifact *core.Artifact, address, size uint64) error {
	if size == 0 {
		return fmt.Errorf("%w: function 0x%x has no bounded range; call Reimport", ErrInputChanged, address)
	}
	if _, err := artifact.ExecutableRegionAt(address, size); err != nil {
		return fmt.Errorf("%w: function 0x%x+0x%x: %v; call Reimport", ErrInputChanged, address, size, err)
	}
	return nil
}
