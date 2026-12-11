package project

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"runtime"
	"sync"
)

const (
	// PayloadChunkSize is the uncompressed size of one stored chunk. A ranged
	// read decompresses at most the chunks it overlaps.
	PayloadChunkSize = 256 << 10
	// MaxByteReadLength bounds one ranged read, matching the PCAP catalog
	// contract so an API caller cannot ask for an unbounded slice.
	MaxByteReadLength = 8 << 20
)

// payloadQuerier is satisfied by *sql.DB and *sql.Tx.
type payloadQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// putPayload stores content as zlib-compressed chunks under its sha256. The
// same bytes are stored once even when several functions share them.
func putPayload(ctx context.Context, tx *sql.Tx, content []byte) (string, error) {
	sum := sha256.Sum256(content)
	digest := hex.EncodeToString(sum[:])
	var exists int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM payload_blobs WHERE sha256 = ?`, digest).Scan(&exists)
	switch {
	case err == nil:
		return digest, nil
	case errors.Is(err, sql.ErrNoRows):
	default:
		return "", fmt.Errorf("reify project: look up payload: %w", err)
	}

	chunkCount := (len(content) + PayloadChunkSize - 1) / PayloadChunkSize
	if _, err := tx.ExecContext(ctx, `INSERT INTO payload_blobs (sha256, size, chunk_size, chunk_count, created_at)
		VALUES (?, ?, ?, ?, ?)`, digest, len(content), PayloadChunkSize, chunkCount, nowMillis()); err != nil {
		return "", fmt.Errorf("reify project: insert payload blob: %w", err)
	}
	compressed, err := compressPayloadChunks(content, chunkCount)
	if err != nil {
		return "", err
	}
	for index, data := range compressed {
		start := index * PayloadChunkSize
		end := start + PayloadChunkSize
		if end > len(content) {
			end = len(content)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO payload_chunks (sha256, chunk_index, raw_offset, raw_size, data)
			VALUES (?, ?, ?, ?, ?)`, digest, index, start, end-start, data); err != nil {
			return "", fmt.Errorf("reify project: insert payload chunk %d: %w", index, err)
		}
	}
	return digest, nil
}

// compressPayloadChunks compresses independent fixed-size chunks in parallel.
// A 4-5 MiB function payload has ~18 chunks; serial zlib at BestSpeed was a
// measurable part of the 64 KiB persist latency.
func compressPayloadChunks(content []byte, chunkCount int) ([][]byte, error) {
	out := make([][]byte, chunkCount)
	if chunkCount < 4 {
		for index := 0; index < chunkCount; index++ {
			start := index * PayloadChunkSize
			end := start + PayloadChunkSize
			if end > len(content) {
				end = len(content)
			}
			data, err := compressChunk(content[start:end])
			if err != nil {
				return nil, err
			}
			out[index] = data
		}
		return out, nil
	}
	workers := runtime.GOMAXPROCS(0)
	if workers > 4 {
		workers = 4
	}
	if workers > chunkCount {
		workers = chunkCount
	}
	jobs := make(chan int)
	errs := make(chan error, 1)
	var wg sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range jobs {
				start := index * PayloadChunkSize
				end := start + PayloadChunkSize
				if end > len(content) {
					end = len(content)
				}
				data, err := compressChunk(content[start:end])
				if err != nil {
					select {
					case errs <- err:
					default:
					}
					continue
				}
				out[index] = data
			}
		}()
	}
	for index := 0; index < chunkCount; index++ {
		jobs <- index
	}
	close(jobs)
	wg.Wait()
	select {
	case err := <-errs:
		return nil, err
	default:
	}
	return out, nil
}

func compressChunk(raw []byte) ([]byte, error) {
	var buffer bytes.Buffer
	writer, err := zlib.NewWriterLevel(&buffer, zlib.BestSpeed)
	if err != nil {
		return nil, fmt.Errorf("reify project: compress payload: %w", err)
	}
	if _, err := writer.Write(raw); err != nil {
		return nil, fmt.Errorf("reify project: compress payload: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("reify project: compress payload: %w", err)
	}
	return buffer.Bytes(), nil
}

// readPayloadRange returns length bytes at offset. total is the full payload
// size and eof reports whether the returned slice reaches the end.
func readPayloadRange(ctx context.Context, db payloadQuerier, digest string, offset, length int64) ([]byte, int64, bool, error) {
	if offset < 0 {
		return nil, 0, false, queryError("offset", "must not be negative")
	}
	if length <= 0 {
		return nil, 0, false, queryError("length", "must be positive")
	}
	if length > MaxByteReadLength {
		return nil, 0, false, queryError("length", "%d exceeds the %d byte limit", length, MaxByteReadLength)
	}
	var (
		total     int64
		chunkSize int
	)
	if err := db.QueryRowContext(ctx, `SELECT size, chunk_size FROM payload_blobs WHERE sha256 = ?`, digest).
		Scan(&total, &chunkSize); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, 0, false, fmt.Errorf("reify project: payload %s is missing", digest)
		}
		return nil, 0, false, fmt.Errorf("reify project: read payload header: %w", err)
	}
	if chunkSize <= 0 {
		return nil, 0, false, fmt.Errorf("reify project: payload %s has an invalid chunk size", digest)
	}
	if offset >= total {
		return nil, total, true, nil
	}
	if remaining := total - offset; length > remaining {
		length = remaining
	}

	firstChunk := int(offset / int64(chunkSize))
	lastChunk := int((offset + length - 1) / int64(chunkSize))
	rows, err := db.QueryContext(ctx, `SELECT chunk_index, raw_offset, raw_size, data FROM payload_chunks
		WHERE sha256 = ? AND chunk_index BETWEEN ? AND ? ORDER BY chunk_index`, digest, firstChunk, lastChunk)
	if err != nil {
		return nil, 0, false, fmt.Errorf("reify project: read payload chunks: %w", err)
	}
	defer rows.Close()

	out := make([]byte, 0, length)
	for rows.Next() {
		var (
			index   int
			rawOff  int64
			rawSize int
			data    []byte
		)
		if err := rows.Scan(&index, &rawOff, &rawSize, &data); err != nil {
			return nil, 0, false, fmt.Errorf("reify project: scan payload chunk: %w", err)
		}
		raw, err := decompressChunk(data, rawSize)
		if err != nil {
			return nil, 0, false, err
		}
		chunkStart := rawOff
		chunkEnd := rawOff + int64(len(raw))
		from := maxInt64(offset, chunkStart)
		to := minInt64(offset+length, chunkEnd)
		if to <= from {
			continue
		}
		out = append(out, raw[from-chunkStart:to-chunkStart]...)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, false, fmt.Errorf("reify project: read payload chunks: %w", err)
	}
	if int64(len(out)) != length {
		return nil, 0, false, fmt.Errorf("reify project: payload %s is truncated: got %d bytes, want %d", digest, len(out), length)
	}
	return out, total, offset+length >= total, nil
}

// readPayload reads the whole payload. Callers that only need a preview should
// use readPayloadRange so they do not decompress the tail.
func readPayload(ctx context.Context, db payloadQuerier, digest string, size int64) (string, error) {
	if size > MaxByteReadLength {
		return "", queryError("payload", "full payload is %d bytes; read it in ranges", size)
	}
	data, _, _, err := readPayloadRange(ctx, db, digest, 0, size)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func decompressChunk(data []byte, rawSize int) ([]byte, error) {
	reader, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("reify project: decompress payload chunk: %w", err)
	}
	defer reader.Close()
	// Limit reads to rawSize+1 so a corrupt or hostile chunk cannot expand
	// without bound.
	out, err := io.ReadAll(io.LimitReader(reader, int64(rawSize)+1))
	if err != nil {
		return nil, fmt.Errorf("reify project: decompress payload chunk: %w", err)
	}
	if len(out) != rawSize {
		return nil, fmt.Errorf("reify project: payload chunk size mismatch: got %d, want %d", len(out), rawSize)
	}
	return out, nil
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
