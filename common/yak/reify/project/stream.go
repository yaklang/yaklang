package project

import (
	"context"
	"fmt"
	"io"

	"github.com/yaklang/yaklang/common/yak/reify"
)

// LiftStream writes a bounded-memory streaming representation of path. It does
// not create a project or touch a project database; callers that only need a
// one-shot export should use this instead of Import + Lift.
func LiftStream(ctx context.Context, path string, w io.Writer, options ...reify.Option) (*reify.StreamResult, error) {
	return reify.LiftStream(ctx, path, w, options...)
}

// SaveSSA lifts path in bounded batches and writes each finished compile unit
// into the staged ssadb program. The project database is not involved.
func SaveSSA(ctx context.Context, path, stagedName string, options ...reify.Option) (*reify.SaveResult, error) {
	return reify.Save(ctx, path, stagedName, options...)
}

// SaveSSAForFunction is the per-function bridge to ssadb. It lifts only the
// resolved function region, writes SSAIR through reify.Save (which uses ssadb),
// and records the program/unit link in ssadb_links. The project database keeps
// metadata and the link, never a second copy of SSAIR.
func (p *Project) SaveSSAForFunction(ctx context.Context, ref, stagedName string, options ...reify.Option) (*reify.SaveResult, error) {
	if p.readOnly {
		return nil, ErrReadOnly
	}
	if stagedName == "" {
		return nil, queryError("staged", "must not be empty")
	}
	function, err := p.resolveUnit(ctx, ref)
	if err != nil {
		return nil, err
	}
	if function.Size == 0 {
		return nil, queryError("function", "%s has no bounded range", function.Name)
	}
	options = append(options,
		reify.WithAddress(fmt.Sprintf("0x%x", function.Address), fmt.Sprintf("0x%x", function.Size)),
	)
	result, err := reify.Save(ctx, p.binary.SourcePath, stagedName, options...)
	if err != nil {
		return nil, err
	}
	if err := p.recordSSADBLink(ctx, FunctionUnitID(*function), function.ID, result.ProgramName, "ssair"); err != nil {
		return nil, err
	}
	return result, nil
}

// RecordSSADBLink records a program-level ssadb association (for --all).
func (p *Project) RecordSSADBLink(ctx context.Context, unitID, programName, mode string) error {
	if p.readOnly {
		return ErrReadOnly
	}
	return p.recordSSADBLink(ctx, unitID, 0, programName, mode)
}

func (p *Project) recordSSADBLink(ctx context.Context, unitID string, functionID int64, programName, mode string) error {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	tx, err := p.write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("reify project: begin ssadb link: %w", err)
	}
	defer tx.Rollback()
	var function any
	if functionID > 0 {
		function = functionID
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO ssadb_links
		(target_id, unit_id, function_id, program_name, mode, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(unit_id, program_name) DO UPDATE SET created_at = excluded.created_at`,
		TargetID(p.projectID), unitID, function, programName, mode, nowMillis()); err != nil {
		return fmt.Errorf("reify project: record ssadb link: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("reify project: commit ssadb link: %w", err)
	}
	return nil
}

// ReadPayloadRange returns length bytes at offset from a content-addressed
// payload. The read is bounded by MaxByteReadLength and decompresses only the
// chunks it overlaps.
func (p *Project) ReadPayloadRange(ctx context.Context, digest string, offset, length int64) ([]byte, int64, bool, error) {
	return readPayloadRange(ctx, p.read, digest, offset, length)
}

// PayloadSize reports the uncompressed size of one payload blob.
func (p *Project) PayloadSize(ctx context.Context, digest string) (int64, error) {
	var size int64
	if err := p.read.QueryRowContext(ctx, `SELECT size FROM payload_blobs WHERE sha256 = ?`, digest).Scan(&size); err != nil {
		return 0, err
	}
	return size, nil
}
