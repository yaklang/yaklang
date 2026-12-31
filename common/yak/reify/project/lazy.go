package project

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ensure materialises layer for fn, coalescing concurrent requests. A request
// for a shallower layer that arrives while a deeper parse runs waits for that
// parse instead of starting a second one.
func (p *Project) ensure(ctx context.Context, fn *Function, layer Layer) error {
	if p.write == nil {
		has, err := p.hasLayer(ctx, fn.ID, layer)
		if err != nil {
			return err
		}
		if has {
			return nil
		}
		return ErrReadOnly
	}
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
	request := AnalyzeRequest{
		BinaryPath:   p.binary.SourcePath,
		SourceSize:   p.binary.SourceSize,
		SourceSample: p.binary.SourceSample,
		Function:     *fn,
		Layer:        target,
	}
	_, isDefaultAnalyzer := p.options.analyzer.(defaultAnalyzer)
	var (
		result *AnalyzeResult
		err    error
	)
	if ProjectShareViewsEnabled && isDefaultAnalyzer && (target == LayerLowIR || target == LayerSource) {
		artifact, release, acqErr := p.acquireArtifact(ctx)
		if acqErr != nil {
			p.finishFlight(f, key, acqErr)
			return acqErr
		}
		defer release()
		parsed, parseErr := p.getOrParseFunction(ctx, artifact, *fn)
		if parseErr != nil {
			p.finishFlight(f, key, parseErr)
			return parseErr
		}
		if target == LayerLowIR {
			result = &AnalyzeResult{
				Layer:            LayerLowIR,
				AssemblyText:     parsed.Assembly,
				InstructionCount: disassemblyInstructionCount(parsed),
				ByteCount:        int(fn.Size),
				LowIR:            parsed.IR,
				Diagnostics:      parsed.Diagnostics,
			}
		} else {
			result, err = p.renderSourceFromParsed(ctx, artifact, *fn, parsed)
		}
	} else {
		// Every layer decodes from the one shared image. A source render that
		// opens the binary itself re-parses 100MB+ of image once per function.
		artifact, release, acqErr := p.acquireArtifact(ctx)
		if acqErr != nil {
			p.finishFlight(f, key, acqErr)
			return acqErr
		}
		defer release()
		request.Artifact = artifact
		result, err = p.options.analyzer.Analyze(ctx, request)
	}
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
		query = `SELECT 1 FROM asm_artifacts WHERE function_id = ? AND analyzer_version = ? AND loader_version = ?`
		arg = p.options.analyzerVersion
	case LayerLowIR:
		query = `SELECT 1 FROM lowir_artifacts WHERE function_id = ? AND analyzer_version = ? AND loader_version = ?`
		arg = p.options.analyzerVersion
	case LayerSource:
		query = `SELECT 1 FROM derived_views WHERE function_id = ? AND view = 'source' AND options_key = 'default' AND analyzer_version = ? AND loader_version = ?`
		arg = p.options.analyzerVersion
	default:
		return false, fmt.Errorf("reify project: unknown layer %d", layer)
	}
	var exists int
	err := p.read.QueryRowContext(ctx, query, functionID, arg, p.options.loaderVersion).Scan(&exists)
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
		if err := writeDerivedView(ctx, tx, p.binary.ID, fn.ID, p.options.analyzerVersion, p.options.loaderVersion, "source", "default", result.Source, result.SourceMap, result.Diagnostics, elapsedMillis); err != nil {
			return err
		}
	}
	if err := pruneOrphanPayloadBlobs(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("reify project: commit layer: %w", err)
	}
	return nil
}

// resolveSymbolAddresses resolves the distinct call targets of one function in
// a few batched queries. The old per-call query scanned every symbol in the
// binary when SQLite chose the address index, which made a 1646-call function
// take hundreds of seconds before the first row was committed.
func resolveSymbolAddresses(ctx context.Context, tx *sql.Tx, binaryID int64, targets map[string]struct{}) (map[string]uint64, error) {
	addresses := make(map[string]uint64, len(targets))
	if len(targets) == 0 {
		return addresses, nil
	}
	names := make([]string, 0, len(targets))
	for name := range targets {
		if name != "" {
			names = append(names, name)
		}
	}
	const chunkSize = 400
	for start := 0; start < len(names); start += chunkSize {
		end := start + chunkSize
		if end > len(names) {
			end = len(names)
		}
		chunk := names[start:end]
		placeholders := strings.Repeat("?,", len(chunk))
		placeholders = placeholders[:len(placeholders)-1]
		args := make([]any, 0, len(chunk)+1)
		args = append(args, binaryID)
		for _, name := range chunk {
			args = append(args, name)
		}
		for _, column := range []string{"name", "mangled"} {
			query := fmt.Sprintf(`SELECT %s, address FROM symbols WHERE binary_id = ? AND %s IN (%s) AND address != 0
				ORDER BY imported ASC, id ASC`, column, column, placeholders)
			rows, err := tx.QueryContext(ctx, query, args...)
			if err != nil {
				return nil, fmt.Errorf("reify project: resolve call targets: %w", err)
			}
			for rows.Next() {
				var name string
				var address uint64
				if err := rows.Scan(&name, (*sqliteUint64)(&address)); err != nil {
					rows.Close()
					return nil, fmt.Errorf("reify project: scan call target: %w", err)
				}
				if _, exists := addresses[name]; !exists {
					addresses[name] = address
				}
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return nil, fmt.Errorf("reify project: resolve call targets: %w", err)
			}
			rows.Close()
		}
	}
	return addresses, nil
}
