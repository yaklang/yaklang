package project

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// TextView is a rendered, optionally cached view such as pseudo-source.
type TextView struct {
	Function    Function `json:"function"`
	View        string   `json:"view"`
	Text        string   `json:"text"`
	ParseMillis int64    `json:"parse_millis"`
	CacheHit    bool     `json:"cache_hit"`
	// SourceMap is nil when the view predates stored source maps.
	SourceMap []core.SourceMapLine `json:"source_map,omitempty"`
}

// ViewOption tunes a rendered view request.
type ViewOption func(*viewConfig)

type viewConfig struct {
	forceRefresh bool
}

// WithForceRefresh bypasses a cached rendered view and renders it again.
func WithForceRefresh() ViewOption {
	return func(c *viewConfig) { c.forceRefresh = true }
}

// Source renders the pseudo-source for one function and caches it in the
// project. The view is optional: the assembly and LowIR layers work without it,
// and a version change drops it like every other derived layer.
func (p *Project) Source(ctx context.Context, ref string, opts ...ViewOption) (*TextView, error) {
	fn, err := p.ResolveFunction(ctx, ref)
	if err != nil {
		return nil, err
	}
	cfg := viewConfig{}
	for _, opt := range opts {
		opt(&cfg)
	}
	if cfg.forceRefresh {
		if p.parseCache != nil {
			p.parseCache.invalidate(fn.Address, fn.Size)
		}
		if err := p.deleteView(ctx, fn.ID, "source", "default"); err != nil {
			return nil, err
		}
	}
	hit, err := p.hasLayer(ctx, fn.ID, LayerSource)
	if err != nil {
		return nil, err
	}
	if err := p.ensure(ctx, fn, LayerSource); err != nil {
		return nil, err
	}
	text, _, parseMillis, err := readDerivedView(ctx, p.read, fn.ID, p.options.analyzerVersion, p.options.loaderVersion, "source", "default")
	if err != nil {
		return nil, err
	}
	sourceMap, mapErr := readSourceMap(ctx, p.read, fn.ID, p.options.analyzerVersion, p.options.loaderVersion, "source", "default")
	if mapErr != nil && !errors.Is(mapErr, ErrSourceMapUnavailable) {
		return nil, mapErr
	}
	return &TextView{Function: *fn, View: "source", Text: text, ParseMillis: parseMillis, CacheHit: hit, SourceMap: sourceMap}, nil
}

// SSAIR renders the SSA form for one function on demand. v1 does not persist
// it: see common/yak/reify/docs/binary-project-store.md for why it is treated as a volatile view.
func (p *Project) SSAIR(ctx context.Context, ref string) (*TextView, error) {
	fn, err := p.ResolveFunction(ctx, ref)
	if err != nil {
		return nil, err
	}
	if err := checkSource(p.binary.SourcePath, p.binary.SourceSize, p.binary.SourceSample); err != nil {
		return nil, err
	}
	if ProjectShareViewsEnabled {
		artifact, release, err := p.acquireArtifact(ctx)
		if err != nil {
			return nil, err
		}
		defer release()
		parsed, err := p.getOrParseFunction(ctx, artifact, *fn)
		if err != nil {
			return nil, err
		}
		text, err := p.renderSSAIRFromParsed(ctx, artifact, *fn, parsed)
		if err != nil {
			return nil, err
		}
		return &TextView{Function: *fn, View: "ssair", Text: text}, nil
	}
	result, err := reify.Lift(ctx, p.binary.SourcePath,
		reify.WithAddress(fmt.Sprintf("0x%x", fn.Address), fmt.Sprintf("0x%x", fn.Size)),
		reify.WithMode(reify.ModeSSAIR))
	if err != nil {
		return nil, fmt.Errorf("reify project: render SSAIR for %s: %w", fn.Name, err)
	}
	defer result.Close()
	return &TextView{Function: *fn, View: "ssair", Text: result.SSAIR}, nil
}

// SSAIRView returns the SSAIR text stored by the most recent successful SSAIR
// job for one function. It reads the project database and never parses the
// binary. A function that was never analyzed reports a clear error instead of
// silently re-parsing.
func (p *Project) SSAIRView(ctx context.Context, ref string) (*TextView, error) {
	fn, err := p.resolveUnit(ctx, ref)
	if err != nil {
		return nil, err
	}
	handle, err := p.latestSSAIRJob(ctx, fn.ID)
	if err != nil {
		return nil, err
	}
	if handle == nil {
		return nil, queryError("ssair", "%s has no stored SSAIR; run project analyze first", fn.Name)
	}
	text, _, err := p.readJobPayload(ctx, handle.JobID)
	if err != nil {
		return nil, err
	}
	if text == "" {
		return nil, queryError("ssair", "%s has no stored SSAIR payload; run project analyze again", fn.Name)
	}
	return &TextView{Function: *fn, View: "ssair", Text: text, ParseMillis: handle.ParseMillis, CacheHit: true}, nil
}

// SSAIRJob reports the latest successful SSAIR job for one function, or nil
// when the function has never been rendered. A caller uses it to skip a
// redundant render during resume.
func (p *Project) SSAIRJob(ctx context.Context, ref string) (*JobHandle, error) {
	fn, err := p.resolveUnit(ctx, ref)
	if err != nil {
		return nil, err
	}
	return p.latestSSAIRJob(ctx, fn.ID)
}

func (p *Project) latestSSAIRJob(ctx context.Context, functionID int64) (*JobHandle, error) {
	row := p.read.QueryRowContext(ctx, `SELECT `+jobColumns+` FROM parse_jobs
		WHERE function_id = ? AND mode = 'ssair' AND state = 'succeeded'
		  AND analyzer_version = ? AND loader_version = ?
		ORDER BY id DESC LIMIT 1`, functionID, p.options.analyzerVersion, p.options.loaderVersion)
	handle, err := scanJobHandle(row, p.projectID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reify project: read ssair job: %w", err)
	}
	return handle, nil
}

func (p *Project) deleteView(ctx context.Context, functionID int64, view, optionsKey string) error {
	if p.write == nil {
		return ErrReadOnly
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	if _, err := p.write.ExecContext(ctx, `DELETE FROM derived_views WHERE function_id = ? AND view = ? AND options_key = ?`,
		functionID, view, optionsKey); err != nil {
		return fmt.Errorf("reify project: drop %s view: %w", view, err)
	}
	if err := pruneOrphanPayloadBlobs(ctx, p.write); err != nil {
		return err
	}
	return nil
}
