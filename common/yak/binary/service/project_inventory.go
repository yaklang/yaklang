package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
	"github.com/yaklang/yaklang/common/yak/reify/project"
)

// ProjectList lists every binary project database in one store.
func ProjectList(ctx context.Context, o Options) *schema.Report {
	o = mergeCacheOptions(ctx, o)
	report := projectReport()
	store, err := project.OpenStore(o.ProjectStore)
	if err != nil {
		return projectFail(report, err)
	}
	summaries, err := store.List(ctx)
	if err != nil {
		return projectFail(report, err)
	}
	rows := make([]map[string]any, 0, len(summaries))
	var totalBytes int64
	for _, summary := range summaries {
		row := projectSummaryRow(summary)
		rows = append(rows, row)
		totalBytes += summary.DatabaseBytes
	}
	page := pageWindowRows(rows, o.ProjectOffset, o.ProjectLimit)
	report.Projects = make([]map[string]any, 0, len(page))
	for _, row := range page {
		report.Projects = append(report.Projects, row.(map[string]any))
	}
	report.Project = map[string]any{"store": store.Dir()}
	report.Stats.ProjectsTotal = len(rows)
	report.Stats.ProjectBytes = totalBytes
	report.Stats.Total = len(rows)
	report.Stats.Returned = len(page)
	report.Stats.Limit = pageLimit(o.ProjectLimit)
	if len(page) < len(rows) {
		report.MarkTruncated("projects")
	}
	if o.Deterministic {
		zeroProjectTiming(report.Projects)
	}
	return report
}

// ProjectStats reports one project when an id is given, and the whole store
// otherwise.
func ProjectStats(ctx context.Context, o Options) *schema.Report {
	o = mergeCacheOptions(ctx, o)
	if strings.TrimSpace(o.ProjectID) != "" {
		return projectStatsOne(ctx, o)
	}
	report := projectReport()
	store, err := project.OpenStore(o.ProjectStore)
	if err != nil {
		return projectFail(report, err)
	}
	summaries, err := store.List(ctx)
	if err != nil {
		return projectFail(report, err)
	}
	allRows := make([]map[string]any, 0, len(summaries))
	var totalBytes int64
	for _, summary := range summaries {
		allRows = append(allRows, projectSummaryRow(summary))
		totalBytes += summary.DatabaseBytes
	}
	page := pageWindowRows(allRows, o.ProjectOffset, o.ProjectLimit)
	binaries := make([]map[string]any, 0, len(page))
	for _, row := range page {
		binaries = append(binaries, row.(map[string]any))
	}
	report.Project = map[string]any{
		"store":           store.Dir(),
		"binary_count":    len(allRows),
		"report_count":    0,
		"report_bytes":    0,
		"project_bytes":   totalBytes,
		"total_bytes":     totalBytes,
		"legacy_binaries": 0,
		"legacy_entries":  0,
		"legacy_bytes":    0,
		"versions":        []any{},
		"binaries":        binaries,
	}
	report.Stats.ProjectsTotal = len(allRows)
	report.Stats.ProjectBytes = totalBytes
	report.Stats.Total = len(allRows)
	report.Stats.Returned = len(page)
	report.Stats.Limit = pageLimit(o.ProjectLimit)
	if len(page) < len(allRows) {
		report.MarkTruncated("binaries")
	}
	if o.Deterministic {
		zeroProjectTiming(report.Project)
	}
	return report
}

func projectSummaryRow(summary project.ProjectSummary) map[string]any {
	used := summary.CreatedAt.UnixMilli()
	if summary.Binary.ImportedAt.UnixMilli() > used {
		used = summary.Binary.ImportedAt.UnixMilli()
	}
	return map[string]any{
		"project_id":     summary.ProjectID,
		"binary":         projectValue(summary.Binary),
		"database_path":  summary.DatabasePath,
		"database_bytes": summary.DatabaseBytes,
		"project_bytes":  summary.DatabaseBytes,
		"total_bytes":    summary.DatabaseBytes,
		"report_entries": 0,
		"report_bytes":   0,
		"legacy_entries": 0,
		"legacy_bytes":   0,
		"path":           summary.Binary.SourcePath,
		"sha256":         summary.ProjectID,
		"used_millis":    used,
		"created_millis": summary.CreatedAt.UnixMilli(),
	}
}

func pageLimit(limit int) int {
	if limit <= 0 {
		return 50
	}
	return limit
}

func pageWindowRows(rows []map[string]any, offset, limit int) []any {
	if offset < 0 {
		offset = 0
	}
	if offset >= len(rows) {
		return []any{}
	}
	end := len(rows)
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	out := make([]any, 0, end-offset)
	for _, row := range rows[offset:end] {
		out = append(out, row)
	}
	return out
}

func parseByteSize(text string) (int64, error) {
	value := strings.TrimSpace(strings.ToUpper(text))
	if value == "" {
		return 0, nil
	}
	units := []struct {
		suffix     string
		multiplier int64
	}{
		{"KIB", 1 << 10}, {"MIB", 1 << 20}, {"GIB", 1 << 30}, {"TIB", 1 << 40},
		{"KB", 1 << 10}, {"MB", 1 << 20}, {"GB", 1 << 30}, {"TB", 1 << 40},
		{"K", 1 << 10}, {"M", 1 << 20}, {"G", 1 << 30}, {"T", 1 << 40},
		{"B", 1},
	}
	for _, unit := range units {
		if !strings.HasSuffix(value, unit.suffix) {
			continue
		}
		number := strings.TrimSpace(strings.TrimSuffix(value, unit.suffix))
		parsed, err := strconv.ParseFloat(number, 64)
		if err != nil || parsed < 0 {
			return 0, fmt.Errorf("invalid --max-size %q (want a byte count such as 2GB)", text)
		}
		return int64(parsed * float64(unit.multiplier)), nil
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil || parsed < 0 {
		return 0, fmt.Errorf("invalid --max-size %q (want a byte count such as 2GB)", text)
	}
	return parsed, nil
}

func parseAge(text string) (time.Duration, error) {
	value := strings.TrimSpace(strings.ToLower(text))
	if value == "" {
		return 0, nil
	}
	units := []struct {
		suffix     string
		multiplier time.Duration
	}{
		{"d", 24 * time.Hour},
		{"w", 7 * 24 * time.Hour},
	}
	for _, unit := range units {
		if !strings.HasSuffix(value, unit.suffix) {
			continue
		}
		number := strings.TrimSuffix(value, unit.suffix)
		parsed, err := strconv.ParseFloat(number, 64)
		if err != nil || parsed < 0 {
			return 0, fmt.Errorf("invalid --older-than %q (want 7d, 24h or 30m)", text)
		}
		return time.Duration(parsed * float64(unit.multiplier)), nil
	}
	duration, err := time.ParseDuration(value)
	if err != nil || duration < 0 {
		return 0, fmt.Errorf("invalid --older-than %q (want 7d, 24h or 30m)", text)
	}
	return duration, nil
}

type projectGCPlan struct {
	summary project.ProjectSummary
	reason  string
}

// ProjectGC removes project databases selected by age or by a size budget.
func ProjectGC(ctx context.Context, o Options) *schema.Report {
	o = mergeCacheOptions(ctx, o)
	report := projectReport()
	maxBytes, err := parseByteSize(o.ProjectMaxSize)
	if err != nil {
		return projectUsageFail(report, err)
	}
	olderThan, err := parseAge(o.ProjectOlderThan)
	if err != nil {
		return projectUsageFail(report, err)
	}
	store, err := project.OpenStore(o.ProjectStore)
	if err != nil {
		return projectFail(report, err)
	}
	summaries, err := store.List(ctx)
	if err != nil {
		return projectFail(report, err)
	}
	var plans []projectGCPlan
	if id := strings.TrimSpace(o.ProjectID); id != "" {
		found := false
		for _, summary := range summaries {
			if summary.ProjectID == id {
				plans = append(plans, projectGCPlan{summary: summary, reason: "selected"})
				found = true
				break
			}
		}
		if !found {
			return projectFail(report, fmt.Errorf("%w: %s", project.ErrProjectNotFound, id))
		}
	} else {
		now := time.Now()
		selected := map[string]bool{}
		var totalBytes int64
		for _, summary := range summaries {
			totalBytes += summary.DatabaseBytes
			if olderThan > 0 && now.Sub(projectSummaryUsed(summary)) > olderThan {
				plans = append(plans, projectGCPlan{summary: summary, reason: "expired"})
				selected[summary.ProjectID] = true
				totalBytes -= summary.DatabaseBytes
			}
		}
		if maxBytes > 0 {
			remaining := make([]project.ProjectSummary, 0, len(summaries))
			for _, summary := range summaries {
				if !selected[summary.ProjectID] {
					remaining = append(remaining, summary)
				}
			}
			sort.Slice(remaining, func(i, j int) bool {
				ti, tj := projectSummaryUsed(remaining[i]), projectSummaryUsed(remaining[j])
				if !ti.Equal(tj) {
					return ti.Before(tj)
				}
				return remaining[i].ProjectID < remaining[j].ProjectID
			})
			for _, summary := range remaining {
				if totalBytes <= maxBytes {
					break
				}
				plans = append(plans, projectGCPlan{summary: summary, reason: "max_size"})
				totalBytes -= summary.DatabaseBytes
			}
		}
	}
	apply := !o.ProjectDryRun
	removed := make([]map[string]any, 0, len(plans))
	var freed int64
	for _, plan := range plans {
		entry, size := removeProjectDatabase(store.Dir(), plan.summary.ProjectID, plan.reason, apply)
		removed = append(removed, entry)
		freed += size
	}
	remaining := len(summaries) - len(plans)
	var remainingBytes int64
	for _, summary := range summaries {
		remainingBytes += summary.DatabaseBytes
	}
	for _, plan := range plans {
		remainingBytes -= plan.summary.DatabaseBytes
	}
	if apply {
		if after, listErr := store.List(ctx); listErr == nil {
			remaining = len(after)
			remainingBytes = 0
			for _, summary := range after {
				remainingBytes += summary.DatabaseBytes
			}
		}
	}
	report.Project = map[string]any{
		"store":          store.Dir(),
		"dry_run":        o.ProjectDryRun,
		"max_size":       o.ProjectMaxSize,
		"max_bytes":      maxBytes,
		"older_than":     o.ProjectOlderThan,
		"older_than_ms":  olderThan.Milliseconds(),
		"removed":        removed,
		"projects":       remaining,
		"report_entries": 0,
		"report_bytes":   0,
		"project_bytes":  remainingBytes,
		"total_bytes":    remainingBytes,
		"freed_bytes":    freed,
	}
	report.Stats.ProjectsTotal = remaining
	report.Stats.ProjectBytes = remainingBytes
	report.Stats.Total = len(summaries)
	report.Stats.Returned = len(removed)
	report.Stats.Limit = pageLimit(o.ProjectLimit)
	if o.Deterministic {
		zeroProjectTiming(report.Project)
	}
	return report
}

func projectSummaryUsed(summary project.ProjectSummary) time.Time {
	used := summary.CreatedAt
	if summary.Binary.ImportedAt.After(used) {
		used = summary.Binary.ImportedAt
	}
	return used
}

func removeProjectDatabase(storeDir, id, reason string, apply bool) (map[string]any, int64) {
	entry := map[string]any{"project_id": id, "reason": reason, "bytes": int64(0), "removed": false}
	dbPath := filepath.Join(storeDir, id+".sqlite")
	var total int64
	for _, suffix := range []string{"", "-wal", "-shm", ".lock"} {
		path := dbPath + suffix
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			continue
		}
		if apply {
			if err := os.Remove(path); err != nil {
				continue
			}
		}
		total += info.Size()
	}
	entry["bytes"] = total
	entry["removed"] = apply && total > 0
	entry["path"] = dbPath
	return entry, total
}

func resolveProjectBinary(reference string) (string, error) {
	value := strings.TrimSpace(reference)
	if value == "" {
		return "", fmt.Errorf("project clear requires --binary <sha256|path>")
	}
	lower := strings.ToLower(value)
	if isSHA256Digest(lower) {
		return lower, nil
	}
	absolute, err := filepath.Abs(value)
	if err != nil {
		return "", fmt.Errorf("reify project: resolve --binary: %w", err)
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return "", fmt.Errorf("reify project: resolve --binary: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("reify project: --binary path %s is not a regular file", absolute)
	}
	digest, _, err := project.HashFile(absolute)
	if err != nil {
		return "", fmt.Errorf("reify project: hash --binary: %w", err)
	}
	return digest, nil
}

func isSHA256Digest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, char := range value {
		switch {
		case char >= '0' && char <= '9':
		case char >= 'a' && char <= 'f':
		default:
			return false
		}
	}
	return true
}

// ProjectClear deletes the project database of one binary.
func ProjectClear(ctx context.Context, o Options) *schema.Report {
	o = mergeCacheOptions(ctx, o)
	report := projectReport()
	digest, err := resolveProjectBinary(o.ProjectBinary)
	if err != nil {
		return projectFail(report, err)
	}
	if _, err := project.OpenStore(o.ProjectStore); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return projectFail(report, err)
		}
	}
	store, err := project.OpenStore(o.ProjectStore)
	if err != nil {
		return projectFail(report, err)
	}
	entry, freed := removeProjectDatabase(store.Dir(), digest, "clear", true)
	removed := []map[string]any{}
	if freed > 0 {
		removed = append(removed, entry)
	}
	report.Project = map[string]any{
		"store":       store.Dir(),
		"binary":      digest,
		"removed":     removed,
		"freed_bytes": freed,
		"found":       len(removed) > 0,
	}
	report.Stats.ProjectBytes = freed
	if o.Deterministic {
		zeroProjectTiming(report.Project)
	}
	return report
}

func projectUsageFail(report *schema.Report, err error) *schema.Report {
	report.Fail(schema.CodeUsage, err.Error())
	return report
}
