package pcapdb

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/yaklang/gorm"
)

const (
	// SQLite 3.45+ (required for jsonb()) supports 32766 bind parameters.
	// Stay comfortably below the limit while keeping multi-row INSERTs large
	// enough to amortize cgo transitions and statement execution overhead.
	maxBatchBindParams = 12000
	maxBatchInsertRows = 256
)

var emptyBlob = []byte{}

func nonNilBlob(b []byte) []byte {
	if b == nil {
		return emptyBlob
	}
	return b
}

func nullableUint(v uint) any {
	if v == 0 {
		return nil
	}
	return v
}

func nullableUintPtr(v *uint) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullableInt64Ptr(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

const sqliteTimestampFormat = "2006-01-02 15:04:05.999999999-07:00"

func batchTimestampString(t time.Time, fallback string) string {
	if t.IsZero() {
		return fallback
	}
	return t.Format(sqliteTimestampFormat)
}

func sqlExecutor(db *gorm.DB) (indexSQLConnection, error) {
	if db == nil {
		return nil, fmt.Errorf("pcapdb: SQL executor is nil")
	}
	switch c := db.CommonDB().(type) {
	case indexConnection:
		if c.connection == nil {
			return nil, fmt.Errorf("pcapdb: wrapped SQL executor is nil")
		}
		return c.connection, nil
	case indexSQLConnection:
		return c, nil
	default:
		return nil, fmt.Errorf("pcapdb: unsupported SQL executor %T", db.CommonDB())
	}
}

func buildBatchInsertSQL(prefix, rowTuple, suffix string, rows int) string {
	var b strings.Builder
	b.Grow(len(prefix) + rows*(len(rowTuple)+1) + len(suffix))
	b.WriteString(prefix)
	for i := 0; i < rows; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(rowTuple)
	}
	b.WriteString(suffix)
	return b.String()
}

func execBatchedRows(ctx context.Context, db *gorm.DB, prefix, rowTuple, suffix string, paramsPerRow, totalRows int, fill func(args []any, rowIdx int)) error {
	if totalRows <= 0 {
		return nil
	}
	if paramsPerRow <= 0 {
		return fmt.Errorf("pcapdb: invalid batch parameter count %d", paramsPerRow)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	conn, err := sqlExecutor(db)
	if err != nil {
		return err
	}
	chunkSize := maxBatchBindParams / paramsPerRow
	if chunkSize > maxBatchInsertRows {
		chunkSize = maxBatchInsertRows
	}
	if chunkSize < 1 {
		chunkSize = 1
	}
	args := make([]any, min(totalRows, chunkSize)*paramsPerRow)
	offset := 0
	if totalRows >= chunkSize {
		query := buildBatchInsertSQL(prefix, rowTuple, suffix, chunkSize)
		stmt, err := conn.PrepareContext(ctx, query)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for ; offset+chunkSize <= totalRows; offset += chunkSize {
			for i := 0; i < chunkSize; i++ {
				fill(args[i*paramsPerRow:(i+1)*paramsPerRow], offset+i)
			}
			if _, err := stmt.ExecContext(ctx, args...); err != nil {
				return err
			}
		}
	}
	rem := totalRows - offset
	if rem > 0 {
		remArgs := args[:rem*paramsPerRow]
		for i := 0; i < rem; i++ {
			fill(remArgs[i*paramsPerRow:(i+1)*paramsPerRow], offset+i)
		}
		query := buildBatchInsertSQL(prefix, rowTuple, suffix, rem)
		if _, err := conn.ExecContext(ctx, query, remArgs...); err != nil {
			return err
		}
	}
	return nil
}

func insertCaptureInterfacesBatch(ctx context.Context, db *gorm.DB, rows []PCAPCaptureInterface) error {
	if len(rows) == 0 {
		return nil
	}
	nowStr := time.Now().UTC().Format(sqliteTimestampFormat)
	const prefix = `INSERT INTO "capture_interfaces" ("id","created_at","updated_at","section","interface_id","link_type","snaplen","timestamp_resolution","timestamp_offset","name") VALUES `
	const tuple = `(?,?,?,?,?,?,?,?,?,?)`
	return execBatchedRows(ctx, db, prefix, tuple, "", 10, len(rows), func(a []any, i int) {
		r := &rows[i]
		a[0] = r.ID
		a[1] = batchTimestampString(r.CreatedAt, nowStr)
		a[2] = batchTimestampString(r.UpdatedAt, nowStr)
		a[3] = r.Section
		a[4] = r.Interface
		a[5] = r.LinkType
		a[6] = r.Snaplen
		a[7] = r.TimestampResolution
		a[8] = r.TimestampOffset
		a[9] = r.Name
	})
}

func insertPacketsBatch(ctx context.Context, db *gorm.DB, rows []Packet) error {
	if len(rows) == 0 {
		return nil
	}
	nowStr := time.Now().UTC().Format(sqliteTimestampFormat)
	const prefix = `INSERT INTO "packets" ("id","created_at","updated_at","capture_interface_id","section","interface_id","link_type","data","captured_length","original_length","timestamp_ns","src_ip","dst_ip","src_port","dst_port","src_mac","dst_mac","vlan_stack","transport","summary","decode_error") VALUES `
	const tuple = `(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`
	return execBatchedRows(ctx, db, prefix, tuple, "", 21, len(rows), func(a []any, i int) {
		r := &rows[i]
		a[0] = r.ID
		a[1] = batchTimestampString(r.CreatedAt, nowStr)
		a[2] = batchTimestampString(r.UpdatedAt, nowStr)
		a[3] = r.CaptureInterfaceID
		a[4] = r.Section
		a[5] = r.Interface
		a[6] = r.LinkType
		a[7] = nonNilBlob(r.Data)
		a[8] = r.CapturedLength
		a[9] = r.OriginalLength
		a[10] = nullableInt64Ptr(r.TimestampNS)
		a[11] = r.SourceIP
		a[12] = r.DestinationIP
		a[13] = r.SourcePort
		a[14] = r.DestinationPort
		a[15] = r.SourceMAC
		a[16] = r.DestinationMAC
		a[17] = r.VLANStack
		a[18] = r.Transport
		a[19] = r.Summary
		a[20] = r.DecodeError
	})
}

func insertCaptureRecordsBatch(ctx context.Context, db *gorm.DB, rows []PCAPCaptureRecord) error {
	if len(rows) == 0 {
		return nil
	}
	nowStr := time.Now().UTC().Format(sqliteTimestampFormat)
	const prefix = `INSERT INTO "capture_records" ("id","created_at","updated_at","packet_id","prefix","suffix") VALUES `
	const tuple = `(?,?,?,?,?,?)`
	return execBatchedRows(ctx, db, prefix, tuple, "", 6, len(rows), func(a []any, i int) {
		r := &rows[i]
		a[0] = r.ID
		a[1] = batchTimestampString(r.CreatedAt, nowStr)
		a[2] = batchTimestampString(r.UpdatedAt, nowStr)
		a[3] = nullableUintPtr(r.PacketID)
		a[4] = nonNilBlob(r.Prefix)
		a[5] = nonNilBlob(r.Suffix)
	})
}

func upsertSessionsBatch(ctx context.Context, db *gorm.DB, rows []PCAPSession) error {
	if len(rows) == 0 {
		return nil
	}
	nowStr := time.Now().UTC().Format(sqliteTimestampFormat)
	const prefix = `INSERT INTO "sessions" ("id","created_at","updated_at","transport","section","interface_id","encapsulation","src_ip","dst_ip","src_port","dst_port","first_timestamp_ns","last_timestamp_ns","packet_count","byte_count","midstream","has_gaps","complete","close_reason") VALUES `
	const tuple = `(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`
	const suffix = ` ON CONFLICT("id") DO UPDATE SET "updated_at"=excluded."updated_at","first_timestamp_ns"=excluded."first_timestamp_ns","last_timestamp_ns"=excluded."last_timestamp_ns","packet_count"=excluded."packet_count","byte_count"=excluded."byte_count","has_gaps"=excluded."has_gaps","complete"=excluded."complete","close_reason"=excluded."close_reason"`
	return execBatchedRows(ctx, db, prefix, tuple, suffix, 19, len(rows), func(a []any, i int) {
		r := &rows[i]
		a[0] = r.ID
		a[1] = batchTimestampString(r.CreatedAt, nowStr)
		a[2] = nowStr
		a[3] = r.Transport
		a[4] = r.Section
		a[5] = r.Interface
		a[6] = r.Encapsulation
		a[7] = r.SourceIP
		a[8] = r.DestinationIP
		a[9] = r.SourcePort
		a[10] = r.DestinationPort
		a[11] = nullableInt64Ptr(r.FirstTimestampNS)
		a[12] = nullableInt64Ptr(r.LastTimestampNS)
		a[13] = r.PacketCount
		a[14] = r.ByteCount
		a[15] = r.Midstream
		a[16] = r.HasGaps
		a[17] = r.Complete
		a[18] = r.CloseReason
	})
}

func upsertStreamsBatch(ctx context.Context, db *gorm.DB, rows []PCAPStream) error {
	if len(rows) == 0 {
		return nil
	}
	nowStr := time.Now().UTC().Format(sqliteTimestampFormat)
	const prefix = `INSERT INTO "streams" ("id","created_at","updated_at","session_id","direction","kind","byte_count","chunk_count") VALUES `
	const tuple = `(?,?,?,?,?,?,?,?)`
	const suffix = ` ON CONFLICT("id") DO UPDATE SET "updated_at"=excluded."updated_at","byte_count"=excluded."byte_count","chunk_count"=excluded."chunk_count"`
	return execBatchedRows(ctx, db, prefix, tuple, suffix, 8, len(rows), func(a []any, i int) {
		r := &rows[i]
		a[0] = r.ID
		a[1] = batchTimestampString(r.CreatedAt, nowStr)
		a[2] = nowStr
		a[3] = r.SessionID
		a[4] = r.Direction
		a[5] = r.Kind
		a[6] = r.ByteCount
		a[7] = r.ChunkCount
	})
}

func insertSessionPacketsBatch(ctx context.Context, db *gorm.DB, rows []PCAPSessionPacket) error {
	if len(rows) == 0 {
		return nil
	}
	nowStr := time.Now().UTC().Format(sqliteTimestampFormat)
	const prefix = `INSERT INTO "session_packets" ("created_at","updated_at","session_id","stream_id","packet_id") VALUES `
	const tuple = `(?,?,?,?,?)`
	return execBatchedRows(ctx, db, prefix, tuple, "", 5, len(rows), func(a []any, i int) {
		r := &rows[i]
		a[0] = nowStr
		a[1] = nowStr
		a[2] = r.SessionID
		a[3] = r.StreamID
		a[4] = r.PacketID
	})
}

func insertStreamChunksBatch(ctx context.Context, db *gorm.DB, rows []PCAPStreamChunk) error {
	if len(rows) == 0 {
		return nil
	}
	nowStr := time.Now().UTC().Format(sqliteTimestampFormat)
	const prefix = `INSERT INTO "stream_chunks" ("id","created_at","updated_at","stream_id","byte_offset","length","references_complete","sequence","timestamp_ns","data") VALUES `
	const tuple = `(?,?,?,?,?,?,?,?,?,?)`
	return execBatchedRows(ctx, db, prefix, tuple, "", 10, len(rows), func(a []any, i int) {
		r := &rows[i]
		a[0] = r.ID
		a[1] = batchTimestampString(r.CreatedAt, nowStr)
		a[2] = batchTimestampString(r.UpdatedAt, nowStr)
		a[3] = r.StreamID
		a[4] = r.ByteOffset
		a[5] = r.Length
		a[6] = r.ReferencesComplete
		a[7] = r.Sequence
		a[8] = nullableInt64Ptr(r.TimestampNS)
		a[9] = nonNilBlob(r.Data)
	})
}

func insertStreamChunkPacketsBatch(ctx context.Context, db *gorm.DB, rows []PCAPStreamChunkPacket) error {
	if len(rows) == 0 {
		return nil
	}
	nowStr := time.Now().UTC().Format(sqliteTimestampFormat)
	const prefix = `INSERT INTO "stream_chunk_packets" ("created_at","updated_at","chunk_id","packet_id") VALUES `
	const tuple = `(?,?,?,?)`
	return execBatchedRows(ctx, db, prefix, tuple, "", 4, len(rows), func(a []any, i int) {
		r := &rows[i]
		a[0] = nowStr
		a[1] = nowStr
		a[2] = r.ChunkID
		a[3] = r.PacketID
	})
}

// insertProtocolMessagesBatch writes protocol messages in a single pass with
// SQLite jsonb(?) conversion directly inside INSERT, avoiding a second UPDATE
// rewrite of every message row and its WAL pages.
func insertProtocolMessagesBatch(ctx context.Context, db *gorm.DB, rows []PCAPProtocolMessage) error {
	if len(rows) == 0 {
		return nil
	}
	nowStr := time.Now().UTC().Format(sqliteTimestampFormat)
	const prefix = `INSERT INTO "protocol_messages" ("id","created_at","updated_at","event_id","flow_id","timestamp_ns","protocol","transport","source","destination","direction","logical_offset","length","status","summary","error","decode_error","section","interface_id","encapsulation","profile","rule","entry","completeness","expert_code","transaction_id","response_to","data_length","completed_in_packet_id","data","session_id","stream_id","fields","session","source_bytes") VALUES `
	const tuple = `(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,jsonb(?),jsonb(?),jsonb(?))`
	return execBatchedRows(ctx, db, prefix, tuple, "", 35, len(rows), func(a []any, i int) {
		r := &rows[i]
		a[0] = r.ID
		a[1] = batchTimestampString(r.CreatedAt, nowStr)
		a[2] = batchTimestampString(r.UpdatedAt, nowStr)
		a[3] = r.EventID
		a[4] = r.FlowID
		a[5] = nullableInt64Ptr(r.TimestampNS)
		a[6] = r.Protocol
		a[7] = r.Transport
		a[8] = r.Source
		a[9] = r.Destination
		a[10] = r.Direction
		a[11] = r.LogicalOffset
		a[12] = r.Length
		a[13] = r.Status
		a[14] = r.Summary
		a[15] = r.Error
		a[16] = r.DecodeError
		a[17] = r.Section
		a[18] = r.Interface
		a[19] = r.Encapsulation
		a[20] = r.Profile
		a[21] = r.Rule
		a[22] = r.Entry
		a[23] = r.Completeness
		a[24] = r.ExpertCode
		a[25] = r.TransactionID
		a[26] = r.ResponseTo
		a[27] = r.DataLength
		a[28] = r.CompletedInPacketID
		a[29] = nonNilBlob(r.Data)
		a[30] = nullableUint(r.SessionID)
		a[31] = nullableUint(r.StreamID)
		a[32] = string(r.FieldsJSON)
		a[33] = string(r.SessionJSON)
		a[34] = string(r.SourceBytesJSON)
	})
}

func insertMessagePacketsBatch(ctx context.Context, db *gorm.DB, rows []PCAPMessagePacket) error {
	if len(rows) == 0 {
		return nil
	}
	nowStr := time.Now().UTC().Format(sqliteTimestampFormat)
	const prefix = `INSERT INTO "message_packets" ("created_at","updated_at","message_id","packet_id") VALUES `
	const tuple = `(?,?,?,?)`
	return execBatchedRows(ctx, db, prefix, tuple, "", 4, len(rows), func(a []any, i int) {
		r := &rows[i]
		a[0] = nowStr
		a[1] = nowStr
		a[2] = r.MessageID
		a[3] = r.PacketID
	})
}
