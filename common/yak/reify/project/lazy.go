package project

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ensure materialises layer for fn, coalescing concurrent requests. A request
// for a shallower layer that arrives while a deeper parse runs waits for that
// parse instead of starting a second one.
func (p *Project) ensure(ctx context.Context, fn *Function, layer Layer) error {
	group := "code"
	if layer == LayerSource {
		group = "source"
	}
	key := flightKey{functionID: fn.ID, group: group}
	for {
		has, err := p.hasLayer(ctx, fn.ID, layer)
		if err != nil {
			return err
		}
		if has {
			return nil
		}

		p.mu.Lock()
		if p.closed {
			p.mu.Unlock()
			return errProjectClosed
		}
		current, running := p.flights[key]
		if running {
			if layer > current.target {
				current.target = layer
			}
			p.mu.Unlock()
			select {
			case <-current.done:
				if current.err != nil {
					return current.err
				}
				continue
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		current = &flight{done: make(chan struct{}), target: layer}
		p.flights[key] = current
		p.mu.Unlock()

		// A previous leader may have finished between the cache check above
		// and installing this flight. Re-check before parsing so two leaders
		// never parse the same function.
		has, err = p.hasLayer(ctx, fn.ID, layer)
		if err != nil || has {
			p.finishFlight(current, key, err)
			if err != nil {
				return err
			}
			continue
		}
		return p.runFlight(ctx, fn, current, key)
	}
}

func (p *Project) runFlight(ctx context.Context, fn *Function, f *flight, key flightKey) error {
	p.mu.Lock()
	target := f.target
	p.mu.Unlock()

	started := time.Now()
	result, err := p.options.analyzer.Analyze(ctx, AnalyzeRequest{
		BinaryPath: p.binary.SourcePath,
		SourceSize: p.binary.SourceSize,
		Function:   *fn,
		Layer:      target,
	})
	if err == nil {
		elapsed := time.Since(started).Milliseconds()
		err = p.persistAnalysis(ctx, fn, result, elapsed)
	}
	p.finishFlight(f, key, err)
	return err
}

func (p *Project) finishFlight(f *flight, key flightKey, err error) {
	p.mu.Lock()
	f.err = err
	delete(p.flights, key)
	p.mu.Unlock()
	close(f.done)
}

func (p *Project) hasLayer(ctx context.Context, functionID int64, layer Layer) (bool, error) {
	var (
		query string
		arg   any
	)
	switch layer {
	case LayerAssembly:
		query = `SELECT 1 FROM asm_artifacts WHERE function_id = ? AND analyzer_version = ?`
		arg = p.options.analyzerVersion
	case LayerLowIR:
		query = `SELECT 1 FROM lowir_artifacts WHERE function_id = ? AND analyzer_version = ?`
		arg = p.options.analyzerVersion
	case LayerSource:
		query = `SELECT 1 FROM derived_views WHERE function_id = ? AND view = 'source' AND options_key = 'default' AND analyzer_version = ?`
		arg = p.options.analyzerVersion
	default:
		return false, fmt.Errorf("reify project: unknown layer %d", layer)
	}
	var exists int
	err := p.read.QueryRowContext(ctx, query, functionID, arg).Scan(&exists)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return false, fmt.Errorf("reify project: read layer state: %w", err)
}

func (p *Project) persistAnalysis(ctx context.Context, fn *Function, result *AnalyzeResult, elapsedMillis int64) error {
	if result == nil {
		return errors.New("reify project: analyzer returned no result")
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	tx, err := p.write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("reify project: begin layer write: %w", err)
	}
	defer tx.Rollback()

	if result.AssemblyText != "" {
		if err := writeASMArtifact(ctx, tx, p.binary.ID, fn.ID, p.options.analyzerVersion, p.options.loaderVersion, result, elapsedMillis); err != nil {
			return err
		}
	}
	if result.LowIR != nil {
		if err := writeLowIRArtifact(ctx, tx, p.binary.ID, fn.ID, p.options.analyzerVersion, p.options.loaderVersion, result, elapsedMillis); err != nil {
			return err
		}
	}
	if result.Source != "" {
		if err := writeDerivedView(ctx, tx, p.binary.ID, fn.ID, p.options.analyzerVersion, p.options.loaderVersion, "source", "default", result.Source, result.Diagnostics, elapsedMillis); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("reify project: commit layer: %w", err)
	}
	return nil
}

// resolveSymbolAddress looks up a call target in the base symbol table.
func resolveSymbolAddress(tx *sql.Tx, binaryID int64, name string) (uint64, error) {
	if name == "" {
		return 0, nil
	}
	var address uint64
	err := tx.QueryRow(`SELECT address FROM symbols WHERE binary_id = ? AND (name = ? OR mangled = ?) AND address != 0
		ORDER BY imported ASC, id ASC LIMIT 1`, binaryID, name, name).Scan(&address)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("reify project: resolve call target %s: %w", name, err)
	}
	return address, nil
}
