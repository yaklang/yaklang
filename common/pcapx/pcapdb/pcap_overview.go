package pcapdb

import (
	"database/sql"
	"fmt"
	"sort"
)

const (
	maxOverviewProtocols  = 256
	maxOverviewStatuses   = 32
	maxOverviewTransports = 32
)

type ProtocolOverviewCount struct {
	Protocol string `json:"protocol"`
	Count    int64  `json:"count"`
}

type ProtocolStatusOverviewCount struct {
	Status string `json:"status"`
	Count  int64  `json:"count"`
}

type TransportOverviewCount struct {
	Transport string `json:"transport"`
	Count     int64  `json:"count"`
}

// CaptureOverview is an exact, bounded inventory of the ready capture. The
// manifest remains the source of total counters; this structure only exposes
// the distributions needed to choose a drill-down query.
type CaptureOverview struct {
	FirstTimestampNS    *int64                        `json:"first_timestamp_ns,omitempty"`
	LastTimestampNS     *int64                        `json:"last_timestamp_ns,omitempty"`
	ProtocolKindCount   int64                         `json:"protocol_kind_count"`
	Protocols           []ProtocolOverviewCount       `json:"protocols"`
	Statuses            []ProtocolStatusOverviewCount `json:"statuses"`
	Transports          []TransportOverviewCount      `json:"transports"`
	LinkTypes           []int                         `json:"link_types"`
	SectionCount        int64                         `json:"section_count"`
	InterfaceCount      int64                         `json:"interface_count"`
	ProtocolsTruncated  bool                          `json:"protocols_truncated"`
	StatusesTruncated   bool                          `json:"statuses_truncated"`
	TransportsTruncated bool                          `json:"transports_truncated"`
}

type overviewCountRow struct {
	Name  string
	Count int64
}

func parseOverviewQuery(options []QueryOption) (*queryConfig, error) {
	c, err := parseQuery(options, false)
	if err != nil {
		return nil, err
	}
	if c.transport != "" || c.protocol != "" || c.sourceIP != "" || c.destinationIP != "" ||
		c.sourceMAC != "" || c.sourcePort != nil || c.destinationPort != nil ||
		c.flow != nil || c.session != nil || c.stream != nil || c.start != nil ||
		len(c.fields) > 0 {
		return nil, fmt.Errorf("pcapdb: capture overview accepts only context/output options")
	}
	return c, nil
}

func rankOverviewCounts(counts map[string]int64, limit int) ([]overviewCountRow, bool) {
	items := make([]overviewCountRow, 0, len(counts))
	for name, count := range counts {
		items = append(items, overviewCountRow{Name: name, Count: count})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Count != items[j].Count {
			return items[i].Count > items[j].Count
		}
		return items[i].Name < items[j].Name
	})
	truncated := len(items) > limit
	if truncated {
		items = items[:limit]
	}
	return items, truncated
}

func overviewLabel(value, unknown string) string {
	if value == "" {
		return unknown
	}
	return value
}

// CaptureOverview computes exact protocol/status/transport distributions from
// the indexed protocol messages. It never returns message rows or raw payloads.
func (d *Database) CaptureOverview(options ...QueryOption) (*CaptureOverview, error) {
	c, err := parseOverviewQuery(options)
	if err != nil {
		return nil, err
	}
	ctx, cancel := c.operationContext(d.manager)
	defer cancel()
	if err = d.lockRead(ctx); err != nil {
		return nil, err
	}
	defer d.mu.RUnlock()
	if d.closed {
		return nil, ErrClosed
	}
	tx, meta, err := d.readSnapshot(ctx, false, false)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result := &CaptureOverview{
		Protocols:  make([]ProtocolOverviewCount, 0),
		Statuses:   make([]ProtocolStatusOverviewCount, 0),
		Transports: make([]TransportOverviewCount, 0),
		LinkTypes:  make([]int, 0),
	}
	scoped := indexWithContext(ctx, tx)
	// Use two O(log N) edge seeks on packets_time(timestamp_ns, id) instead of
	// a combined MIN/MAX full table scan across raw packet BLOBs.
	var first, last sql.NullInt64
	if err = scoped.Raw(
		`SELECT (SELECT timestamp_ns FROM packets WHERE deleted_at IS NULL AND timestamp_ns IS NOT NULL ORDER BY timestamp_ns ASC LIMIT 1),`+
			`(SELECT timestamp_ns FROM packets WHERE deleted_at IS NULL AND timestamp_ns IS NOT NULL ORDER BY timestamp_ns DESC LIMIT 1)`,
	).Row().Scan(&first, &last); err != nil {
		return nil, err
	}
	if first.Valid {
		result.FirstTimestampNS = &first.Int64
	}
	if last.Valid {
		result.LastTimestampNS = &last.Int64
	}
	linkRows, err := scoped.Table("capture_interfaces").
		Select("DISTINCT link_type").
		Where("deleted_at IS NULL").
		Order("link_type").
		Rows()
	if err != nil {
		return nil, err
	}
	for linkRows.Next() {
		var linkType int
		if err = linkRows.Scan(&linkType); err != nil {
			linkRows.Close()
			return nil, err
		}
		result.LinkTypes = append(result.LinkTypes, linkType)
	}
	if err = linkRows.Err(); err != nil {
		linkRows.Close()
		return nil, err
	}
	if err = linkRows.Close(); err != nil {
		return nil, err
	}
	if err = scoped.Model(&PCAPCaptureInterface{}).
		Count(&result.InterfaceCount).Error; err != nil {
		return nil, err
	}
	if err = scoped.Table("capture_interfaces").
		Select("COUNT(DISTINCT section)").
		Where("deleted_at IS NULL").
		Row().Scan(&result.SectionCount); err != nil {
		return nil, err
	}
	if !meta.ProtocolsIndexed {
		return result, nil
	}
	// Aggregate protocol, status, and transport distributions in a single pass
	// over protocol_messages rather than three separate full table scans.
	rows, err := scoped.Raw(
		`SELECT protocol, status, transport, COUNT(*) FROM protocol_messages WHERE deleted_at IS NULL GROUP BY protocol, status, transport`,
	).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	protoMap := make(map[string]int64, 32)
	statusMap := make(map[string]int64, 8)
	transportMap := make(map[string]int64, 8)
	for rows.Next() {
		var proto, status, transport string
		var cnt int64
		if err = rows.Scan(&proto, &status, &transport, &cnt); err != nil {
			return nil, err
		}
		protoMap[proto] += cnt
		statusMap[status] += cnt
		transportMap[transport] += cnt
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	protocols, protocolsTruncated := rankOverviewCounts(protoMap, maxOverviewProtocols)
	for _, item := range protocols {
		result.Protocols = append(result.Protocols, ProtocolOverviewCount{
			Protocol: overviewLabel(item.Name, "(unparsed)"),
			Count:    item.Count,
		})
	}
	result.ProtocolsTruncated = protocolsTruncated
	result.ProtocolKindCount = int64(len(protoMap))

	statuses, statusesTruncated := rankOverviewCounts(statusMap, maxOverviewStatuses)
	for _, item := range statuses {
		result.Statuses = append(result.Statuses, ProtocolStatusOverviewCount{
			Status: overviewLabel(item.Name, "(unknown)"),
			Count:  item.Count,
		})
	}
	result.StatusesTruncated = statusesTruncated

	transports, transportsTruncated := rankOverviewCounts(transportMap, maxOverviewTransports)
	for _, item := range transports {
		result.Transports = append(result.Transports, TransportOverviewCount{
			Transport: overviewLabel(item.Name, "(unknown)"),
			Count:     item.Count,
		})
	}
	result.TransportsTruncated = transportsTruncated
	return result, nil
}
