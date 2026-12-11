package project

import (
	"context"
	"fmt"
	"strings"
)

// Stats reports counts and logical layer volumes.
func (p *Project) Stats(ctx context.Context) (*Stats, error) {
	stats := &Stats{
		ProjectID:       p.projectID,
		DatabasePath:    p.dbPath,
		DatabaseBytes:   databaseBytes(p.dbPath),
		SourceBytes:     p.binary.SourceSize,
		SchemaVersion:   p.info.SchemaVersion,
		AnalyzerVersion: p.info.AnalyzerVersion,
		LoaderVersion:   p.info.LoaderVersion,
		ImportMillis:    p.binary.ImportMillis,
	}
	counts := []struct {
		query string
		dest  *int64
	}{
		{`SELECT COUNT(*) FROM sections WHERE binary_id = ?`, &stats.Sections},
		{`SELECT COUNT(*) FROM symbols WHERE binary_id = ?`, &stats.Symbols},
		{`SELECT COUNT(*) FROM functions WHERE binary_id = ?`, &stats.Functions},
		{`SELECT COUNT(*) FROM relocations WHERE binary_id = ?`, &stats.Relocations},
		{`SELECT COUNT(*) FROM asm_artifacts WHERE binary_id = ? AND analyzer_version = ? AND loader_version = ?`, &stats.AssemblyArtifacts},
		{`SELECT COUNT(*) FROM lowir_artifacts WHERE binary_id = ? AND analyzer_version = ? AND loader_version = ?`, &stats.LowIRArtifacts},
		{`SELECT COALESCE(SUM(a.block_count), 0) FROM lowir_artifacts a WHERE a.binary_id = ? AND a.analyzer_version = ? AND a.loader_version = ?`, &stats.LowIRBlocks},
		{`SELECT COALESCE(SUM(a.instruction_count), 0) FROM lowir_artifacts a WHERE a.binary_id = ? AND a.analyzer_version = ? AND a.loader_version = ?`, &stats.LowIRInstructions},
		{`SELECT COALESCE(SUM(a.memory_access_count), 0) FROM lowir_artifacts a WHERE a.binary_id = ? AND a.analyzer_version = ? AND a.loader_version = ?`, &stats.MemoryAccesses},
		{`SELECT COUNT(*) FROM lowir_calls c JOIN lowir_artifacts a ON a.id = c.artifact_id WHERE a.binary_id = ? AND a.analyzer_version = ? AND a.loader_version = ?`, &stats.Calls},
		{`SELECT COUNT(*) FROM derived_views WHERE binary_id = ? AND view = 'source' AND analyzer_version = ? AND loader_version = ?`, &stats.SourceViews},
		{`SELECT COUNT(*) FROM payload_blobs`, &stats.PayloadBlobs},
		{`SELECT COUNT(*) FROM payload_chunks`, &stats.PayloadChunks},
	}
	for _, count := range counts {
		args := []any{p.binary.ID}
		if strings.Contains(count.query, "analyzer_version = ?") {
			args = append(args, p.options.analyzerVersion, p.options.loaderVersion)
		}
		if err := p.read.QueryRowContext(ctx, count.query, args...).Scan(count.dest); err != nil {
			return nil, fmt.Errorf("reify project: count layer rows: %w", err)
		}
	}
	sums := []struct {
		query string
		dest  *int64
	}{
		{`SELECT COALESCE(SUM(p.size), 0) FROM asm_artifacts a JOIN payload_blobs p ON p.sha256 = a.text_sha256 WHERE a.binary_id = ?`, &stats.AssemblyBytes},
		{`SELECT COALESCE(SUM(a.instruction_count), 0) FROM asm_artifacts a WHERE a.binary_id = ?`, &stats.AssemblyInstructions},
		{`SELECT COALESCE(SUM(CASE WHEN a.payload_sha256 <> '' THEN a.payload_size ELSE COALESCE(l.size, 0) END), 0)
			FROM lowir_artifacts a
			LEFT JOIN (SELECT artifact_id, SUM(LENGTH(text)) AS size FROM lowir_instructions GROUP BY artifact_id) l
			ON l.artifact_id = a.id WHERE a.binary_id = ?`, &stats.LowIRBytes},
		{`SELECT COALESCE(SUM(v.content_size), 0) FROM derived_views v WHERE v.binary_id = ? AND v.view = 'source'`, &stats.SourceViewBytes},
		{`SELECT COALESCE(SUM(c.raw_size), 0) FROM payload_chunks c`, &stats.PayloadBytes},
	}
	for _, sum := range sums {
		if err := p.read.QueryRowContext(ctx, sum.query, p.binary.ID).Scan(sum.dest); err != nil {
			return nil, fmt.Errorf("reify project: sum layer volume: %w", err)
		}
	}
	return stats, nil
}
