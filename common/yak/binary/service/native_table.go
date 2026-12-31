package service

import (
	"context"
	"errors"
	"strings"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
	"github.com/yaklang/yaklang/common/yak/reify"
)

// nativeTable decodes a fixed-stride table through reify.DecodeTable.
func nativeTable(ctx context.Context, path string, o nativeOptions) (*schema.Report, error) {
	report := schema.New("table")
	report.Backend = schema.BackendYaklangReify
	artifact, release, err := inspectArtifact(ctx, path, o, false)
	if err != nil {
		return report, mapBackendError(err)
	}
	defer release()
	fillArtifactMeta(report, artifact)
	result, err := reify.DecodeTable(ctx, artifact, reify.TableOptions{
		Address:            o.TableAddress,
		Stride:             o.TableStride,
		Count:              o.TableCount,
		Fields:             o.TableFields,
		ResolveRelocations: o.TableResolveRelocations,
		DerefString:        o.TableDerefString,
		AllowZeroRows:      o.TableAllowZeroRows,
	})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return report, mapBackendError(err)
		}
		message := err.Error()
		if strings.Contains(message, "not in any section") || strings.Contains(message, "usable bytes") || strings.Contains(message, "section-backed") {
			report.Fail(schema.CodeAddrUnmapped, message)
			return report, nil
		}
		report.Fail(schema.CodeUsage, message)
		return report, nil
	}
	converted := &schema.TableResult{
		Address: result.Address, Stride: result.Stride, Count: result.Count,
		RequestedCount: result.RequestedCount, RowsScanned: result.RowsScanned,
		AvailableBytes: result.AvailableBytes, Rows: result.Rows,
		Resolved: result.Resolved, Truncated: result.Truncated,
		Terminated: result.Terminated,
	}
	for _, field := range result.Fields {
		converted.Fields = append(converted.Fields, schema.TableField{
			Name: field.Name, Type: field.Type, Offset: field.Offset, Size: field.Size,
		})
	}
	if result.Terminator != nil {
		converted.Terminator = &schema.TableTerminator{Row: result.Terminator.Row, Address: result.Terminator.Address}
	}
	if result.Truncated {
		report.MarkTruncated("table_rows")
	}
	report.Table = converted
	return report, nil
}
