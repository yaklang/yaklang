package project

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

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
		encodedMap, err = json.Marshal(sourceMap)
		if err != nil {
			return fmt.Errorf("reify project: encode %s source map: %w", view, err)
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
	var lines []core.SourceMapLine
	if err := json.Unmarshal(data, &lines); err != nil {
		return nil, fmt.Errorf("reify project: decode %s source map: %w", view, err)
	}
	return lines, nil
}
