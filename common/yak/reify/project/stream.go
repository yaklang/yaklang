package project

import (
	"context"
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
