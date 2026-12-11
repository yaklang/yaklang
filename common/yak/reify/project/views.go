package project

import (
	"bytes"
	"compress/zlib"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func writeDerivedView(ctx context.Context, tx *sql.Tx, binaryID, functionID int64, analyzerVersion, loaderVersion, view, optionsKey, content string, sourceMap []core.SourceMapLine, diagnostics []core.Diagnostic, elapsedMillis int64) error {
	var existingAnalyzer, existingLoader string
	err := tx.QueryRowContext(ctx, `SELECT analyzer_version, loader_version FROM derived_views WHERE function_id = ? AND view = ? AND options_key = ?`,
		functionID, view, optionsKey).Scan(&existingAnalyzer, &existingLoader)
	if err == nil {
		if existingAnalyzer == analyzerVersion && existingLoader == loaderVersion {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM derived_views WHERE function_id = ? AND view = ? AND options_key = ?`,
			functionID, view, optionsKey); err != nil {
			return fmt.Errorf("reify project: replace stale %s view: %w", view, err)
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("reify project: read view state: %w", err)
	}
	digest, err := putPayload(ctx, tx, []byte(content))
	if err != nil {
		return err
	}
	encoded, err := encodeDiagnostics(diagnostics)
	if err != nil {
		return err
	}
	var encodedMap []byte
	if len(sourceMap) > 0 {
		rawMap, err := json.Marshal(sourceMap)
		if err != nil {
			return fmt.Errorf("reify project: encode %s source map: %w", view, err)
		}
		// A line map is 2-5x the text it describes: repetitive JSON at one row
		// per line. Packed it costs a fraction of the raw column.
		encodedMap, err = compressChunk(rawMap)
		if err != nil {
			return fmt.Errorf("reify project: compress %s source map: %w", view, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO derived_views
		(function_id, binary_id, view, analyzer_version, loader_version, options_key, content_sha256, content_size, parse_millis, diagnostics, sourcemap, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		functionID, binaryID, view, analyzerVersion, loaderVersion, optionsKey, digest, len(content), elapsedMillis, encoded, encodedMap, nowMillis()); err != nil {
		return fmt.Errorf("reify project: insert %s view: %w", view, err)
	}
	return nil
}

func readDerivedView(ctx context.Context, db *sql.DB, functionID int64, analyzerVersion, loaderVersion, view, optionsKey string) (string, int64, int64, error) {
	var (
		digest      string
		size        int64
		parseMillis int64
	)
	err := db.QueryRowContext(ctx, `SELECT content_sha256, content_size, parse_millis FROM derived_views
		WHERE function_id = ? AND analyzer_version = ? AND loader_version = ? AND view = ? AND options_key = ?`,
		functionID, analyzerVersion, loaderVersion, view, optionsKey).
		Scan(&digest, &size, &parseMillis)
	if err != nil {
		return "", 0, 0, fmt.Errorf("reify project: read %s view: %w", view, err)
	}
	text, err := readPayload(ctx, db, digest, size)
	if err != nil {
		return "", 0, 0, err
	}
	return text, size, parseMillis, nil
}

// ErrSourceMapUnavailable marks a view written before source maps were stored.
// The text is still usable; only the line-to-instruction mapping is missing.
var ErrSourceMapUnavailable = errors.New("reify project: source map is unavailable; re-render the source view")

// maxStoredSourceMapSize bounds one inflated line map. A line map is one row
// per rendered line, so the cap only rejects a corrupt or hostile column.
const maxStoredSourceMapSize = 256 << 20

// inflateSourceMap unpacks the compressed column form.
func inflateSourceMap(data []byte) ([]byte, error) {
	reader, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("reify project: open packed source map: %w", err)
	}
	defer reader.Close()
	raw, err := io.ReadAll(io.LimitReader(reader, maxStoredSourceMapSize+1))
	if err != nil {
		return nil, fmt.Errorf("reify project: unpack source map: %w", err)
	}
	if len(raw) > maxStoredSourceMapSize {
		return nil, fmt.Errorf("reify project: source map exceeds %d bytes", maxStoredSourceMapSize)
	}
	return raw, nil
}

// readSourceMap reads the stored line map of a rendered view. A NULL column is
// an old view: it reports ErrSourceMapUnavailable instead of fabricating lines.
func readSourceMap(ctx context.Context, db *sql.DB, functionID int64, analyzerVersion, loaderVersion, view, optionsKey string) ([]core.SourceMapLine, error) {
	var data []byte
	err := db.QueryRowContext(ctx, `SELECT sourcemap FROM derived_views
		WHERE function_id = ? AND analyzer_version = ? AND loader_version = ? AND view = ? AND options_key = ?`,
		functionID, analyzerVersion, loaderVersion, view, optionsKey).Scan(&data)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrSourceMapUnavailable
		}
		return nil, fmt.Errorf("reify project: read %s source map: %w", view, err)
	}
	if len(data) == 0 {
		return nil, ErrSourceMapUnavailable
	}
	// A JSON array starts with '['. Anything else is the packed form this
	// store writes since the source map became a compressed column; a view
	// written before that is still plain JSON.
	if data[0] != '[' {
		raw, err := inflateSourceMap(data)
		if err != nil {
			return nil, err
		}
		data = raw
	}
	var lines []core.SourceMapLine
	if err := json.Unmarshal(data, &lines); err != nil {
		return nil, fmt.Errorf("reify project: decode %s source map: %w", view, err)
	}
	return lines, nil
}
