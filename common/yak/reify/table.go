package reify

import (
	"context"
	"encoding/binary"
	"fmt"
	"math/bits"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

const (
	maxTableRows  = 100_000
	maxTableBytes = 64 << 20
)

// TableField describes one decoded field inside a fixed-stride row.
type TableField struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Offset uint64 `json:"offset"`
	Size   uint64 `json:"size,omitempty"`
}

// TableTerminator names the all-zero row that stopped a table scan.
type TableTerminator struct {
	Row     int    `json:"row"`
	Address uint64 `json:"address"`
}

// TableOptions selects a fixed-stride array table decode.
type TableOptions struct {
	Address            uint64
	Stride             uint64
	Count              int
	Fields             []string
	ResolveRelocations bool
	DerefString        bool
	AllowZeroRows      bool
	// Table-prefixed aliases mirror the CLI service options.
	TableAddress            uint64
	TableStride             uint64
	TableCount              int
	TableFields             []string
	TableResolveRelocations bool
	TableDerefString        bool
	TableAllowZeroRows      bool
}

// TableResult is the decoded table.
type TableResult struct {
	Address        uint64           `json:"address"`
	Stride         uint64           `json:"stride"`
	Count          int              `json:"count"`
	RequestedCount int              `json:"requested_count,omitempty"`
	RowsScanned    int              `json:"rows_scanned,omitempty"`
	AvailableBytes uint64           `json:"available_bytes,omitempty"`
	Fields         []TableField     `json:"fields"`
	Rows           []map[string]any `json:"rows"`
	Resolved       int              `json:"resolved_relocations,omitempty"`
	Truncated      bool             `json:"truncated"`
	Terminated     bool             `json:"terminated"`
	Terminator     *TableTerminator `json:"terminator,omitempty"`
}

func normalizeTableOptions(opts TableOptions) TableOptions {
	if opts.Address == 0 && opts.TableAddress != 0 {
		opts.Address = opts.TableAddress
	}
	if opts.Stride == 0 && opts.TableStride != 0 {
		opts.Stride = opts.TableStride
	}
	if opts.Count == 0 && opts.TableCount != 0 {
		opts.Count = opts.TableCount
	}
	if len(opts.Fields) == 0 && len(opts.TableFields) > 0 {
		opts.Fields = opts.TableFields
	}
	opts.ResolveRelocations = opts.ResolveRelocations || opts.TableResolveRelocations
	opts.DerefString = opts.DerefString || opts.TableDerefString
	opts.AllowZeroRows = opts.AllowZeroRows || opts.TableAllowZeroRows
	return opts
}

// DecodeTable decodes a fixed-stride array into named fields. Relocations are
// applied when requested; .relr.dyn entries are already in Image.Relocations.
func DecodeTable(ctx context.Context, artifact *core.Artifact, opts TableOptions) (*TableResult, error) {
	opts = normalizeTableOptions(opts)
	fieldSpecs := opts.Fields
	if len(fieldSpecs) == 0 && opts.DerefString {
		fieldSpecs = []string{"value:ptr:cstr@0"}
	}
	if opts.Stride == 0 || opts.Count <= 0 || len(fieldSpecs) == 0 {
		return nil, fmt.Errorf("table requires stride, count and at least one field (or deref-string)")
	}
	if opts.Count > maxTableRows {
		return nil, fmt.Errorf("table count %d exceeds safety limit %d", opts.Count, maxTableRows)
	}
	if opts.Stride > maxTableBytes {
		return nil, fmt.Errorf("table stride %d exceeds safety limit %d bytes", opts.Stride, maxTableBytes)
	}
	hi, requestedBytes := bits.Mul64(opts.Stride, uint64(opts.Count))
	if hi != 0 || requestedBytes > maxTableBytes {
		return nil, fmt.Errorf("table stride %d * count %d exceeds safety limit %d bytes", opts.Stride, opts.Count, maxTableBytes)
	}
	for _, spec := range fieldSpecs {
		field, err := parseTableFieldWithPtrSize(spec, 4)
		if err != nil {
			return nil, err
		}
		if field.Offset >= opts.Stride || field.Size > opts.Stride-field.Offset {
			return nil, fmt.Errorf("field %q (offset=%d, size=%d) exceeds row stride %d", field.Name, field.Offset, field.Size, opts.Stride)
		}
	}
	if artifact == nil || artifact.Image == nil || artifact.Reader == nil {
		return nil, fmt.Errorf("table needs a section-backed image")
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	ptrSize := uint64(8)
	if artifact.Target.Bits == 32 {
		ptrSize = 4
	}
	fields := make([]TableField, 0, len(fieldSpecs))
	for _, spec := range fieldSpecs {
		field, err := parseTableFieldWithPtrSize(spec, ptrSize)
		if err != nil {
			return nil, err
		}
		if field.Offset >= opts.Stride || field.Size > opts.Stride-field.Offset {
			return nil, fmt.Errorf("field %q (offset=%d, size=%d) exceeds row stride %d", field.Name, field.Offset, field.Size, opts.Stride)
		}
		fields = append(fields, field)
	}
	section, ok := artifact.Image.SectionAt(opts.Address)
	if !ok {
		return nil, fmt.Errorf("address 0x%x is not in any section", opts.Address)
	}
	startOffset := section.FileOffset + (opts.Address - section.VirtualAddress)
	available := uint64(0)
	if section.FileSize > opts.Address-section.VirtualAddress {
		available = section.FileSize - (opts.Address - section.VirtualAddress)
	}
	requestedCount := opts.Count
	effectiveBytes := requestedBytes
	if effectiveBytes > available {
		effectiveBytes = available
	}
	effectiveCount := int(effectiveBytes / opts.Stride)
	if effectiveCount < 1 {
		return nil, fmt.Errorf("address 0x%x has %d usable bytes, fewer than one %d-byte row", opts.Address, available, opts.Stride)
	}
	data, err := artifact.Reader.Bytes(startOffset, uint64(effectiveCount)*opts.Stride)
	if err != nil {
		return nil, err
	}
	relocs := map[uint64]uint64{}
	for _, relocation := range artifact.Image.Relocations {
		relocs[relocation.Address] = relocation.Value
	}
	result := &TableResult{
		Address: opts.Address, Stride: opts.Stride, Count: 0,
		RequestedCount: requestedCount, AvailableBytes: available, Fields: fields,
		Truncated: effectiveCount < requestedCount,
	}
	for row := 0; row < effectiveCount; row++ {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		base := uint64(row) * opts.Stride
		result.RowsScanned++
		if !opts.AllowZeroRows && allZeroBytes(data[base:base+opts.Stride]) {
			result.Terminated = true
			result.Terminator = &TableTerminator{Row: row, Address: opts.Address + base}
			break
		}
		values := map[string]any{}
		for _, field := range fields {
			offset := base + field.Offset
			if offset > uint64(len(data)) || field.Size > uint64(len(data))-offset {
				values[field.Name] = nil
				continue
			}
			raw := data[offset : offset+field.Size]
			address := opts.Address + offset
			switch field.Type {
			case "string", "cstr", "ptr:cstr":
				pointer := readTableUint(raw, artifact.Target.ByteOrder)
				if resolved, ok := relocs[address]; ok {
					pointer = resolved
					result.Resolved++
				}
				if value, ok := artifact.StringAt(pointer, 512); ok {
					values[field.Name] = value
				} else {
					values[field.Name] = nil
				}
			case "ptr":
				value := readTableUint(raw, artifact.Target.ByteOrder)
				relocated := false
				if resolved, ok := relocs[address]; ok && opts.ResolveRelocations {
					value = resolved
					relocated = true
					result.Resolved++
				}
				if opts.DerefString || relocated {
					if text, ok := artifact.StringAt(value, 512); ok {
						values[field.Name] = text
						continue
					}
				}
				values[field.Name] = value
			default:
				values[field.Name] = tableNumber(field.Type, raw, artifact.Target.ByteOrder)
			}
		}
		result.Rows = append(result.Rows, values)
	}
	result.Count = len(result.Rows)
	return result, nil
}

func allZeroBytes(data []byte) bool {
	for _, value := range data {
		if value != 0 {
			return false
		}
	}
	return true
}

func parseTableField(spec string) (TableField, error) {
	return parseTableFieldWithPtrSize(spec, 8)
}

func parseTableFieldWithPtrSize(spec string, ptrSize uint64) (TableField, error) {
	if ptrSize != 4 && ptrSize != 8 {
		ptrSize = 8
	}
	at := strings.LastIndex(spec, "@")
	if at < 0 {
		return TableField{}, fmt.Errorf("field %q must be NAME:TYPE@OFFSET", spec)
	}
	left := strings.SplitN(spec[:at], ":", 2)
	if len(left) != 2 || strings.TrimSpace(left[0]) == "" {
		return TableField{}, fmt.Errorf("field %q must be NAME:TYPE@OFFSET", spec)
	}
	offset, err := strconv.ParseUint(strings.TrimSpace(spec[at+1:]), 0, 64)
	if err != nil {
		return TableField{}, fmt.Errorf("field %q offset: %w", spec, err)
	}
	kind := strings.ToLower(strings.TrimSpace(left[1]))
	size := map[string]uint64{
		"u8": 1, "i8": 1, "u16": 2, "i16": 2, "u32": 4, "i32": 4, "u64": 8, "i64": 8,
		"ptr": ptrSize, "ptr:cstr": ptrSize, "cstr": ptrSize, "string": ptrSize,
	}[kind]
	if size == 0 {
		return TableField{}, fmt.Errorf("field %q has unknown type %q", spec, kind)
	}
	return TableField{Name: strings.TrimSpace(left[0]), Type: kind, Offset: offset, Size: size}, nil
}

func readTableUint(raw []byte, order core.ByteOrder) uint64 {
	var enc binary.ByteOrder = binary.LittleEndian
	if order == core.BigEndian {
		enc = binary.BigEndian
	}
	switch len(raw) {
	case 8:
		return enc.Uint64(raw)
	case 4:
		return uint64(enc.Uint32(raw))
	case 2:
		return uint64(enc.Uint16(raw))
	case 1:
		return uint64(raw[0])
	}
	return 0
}

func tableNumber(kind string, raw []byte, order core.ByteOrder) any {
	value := readTableUint(raw, order)
	switch kind {
	case "i8":
		return int8(value)
	case "i16":
		return int16(value)
	case "i32":
		return int32(value)
	case "i64":
		return int64(value)
	}
	return value
}
