package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func toolTestELF(t *testing.T) string {
	t.Helper()
	if _, err := os.Stat("/bin/true"); err != nil {
		t.Skip("/bin/true not available")
	}
	return "/bin/true"
}

func toolNumber(t *testing.T, value any) uint64 {
	t.Helper()
	switch typed := value.(type) {
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil {
			t.Fatalf("number %v: %v", value, err)
		}
		return uint64(parsed)
	case float64:
		return uint64(typed)
	case int:
		return uint64(typed)
	}
	t.Fatalf("unexpected number type %T", value)
	return 0
}

func TestRunInspectSectionsAddressFilter(t *testing.T) {
	path := toolTestELF(t)
	sections, report, err := RunInspect(context.Background(), InspectParams{Path: path, View: "sections", Detail: "full"})
	if err != nil || report == nil || !report.OK {
		t.Fatalf("sections: err=%v report=%+v", err, report)
	}
	var textAddr uint64
	rows, _ := sections["sections"].([]any)
	for _, row := range rows {
		item, _ := row.(map[string]any)
		if item["name"] == ".text" {
			textAddr = toolNumber(t, item["vaddr"])
			break
		}
	}
	if textAddr == 0 {
		t.Fatalf("missing .text section in %+v", sections["sections"])
	}
	filteredReport := report
	filtered, filteredReport, err := RunInspect(context.Background(), InspectParams{
		Path: path, View: "sections", Address: "0x40", Detail: "full",
	})
	if err == nil {
		// 0x40 is usually inside the ELF header, not a section; use .text next.
		_ = filtered
		_ = filteredReport
	}
	filtered, filteredReport, err = RunInspect(context.Background(), InspectParams{
		Path: path, View: "sections", Address: "0x" + strconvHex(textAddr), Detail: "full",
	})
	if err != nil || filteredReport == nil || !filteredReport.OK {
		t.Fatalf("filtered sections: err=%v report=%+v", err, filteredReport)
	}
	filteredRows, _ := filtered["sections"].([]any)
	if len(filteredRows) == 0 {
		t.Fatalf("address filter returned no sections: %+v", filtered)
	}
	for _, row := range filteredRows {
		item, _ := row.(map[string]any)
		start := toolNumber(t, item["vaddr"])
		size := toolNumber(t, item["size"])
		if textAddr < start || textAddr-start >= size {
			t.Fatalf("section %v does not contain 0x%x", item, textAddr)
		}
	}
	stats, _ := filtered["stats"].(map[string]any)
	if stats == nil || toolNumber(t, stats["sections"]) != uint64(len(filteredRows)) {
		t.Fatalf("stats.sections = %v, want %d", stats["sections"], len(filteredRows))
	}
	if filteredReport.Stats == nil || filteredReport.Stats.Sections != len(filteredRows) {
		t.Fatalf("report stats sections = %+v", filteredReport.Stats)
	}
	if _, _, err := RunInspect(context.Background(), InspectParams{Path: path, View: "sections", Address: "not-an-address"}); err == nil {
		t.Fatal("invalid address should return an error")
	}
}

func strconvHex(value uint64) string {
	const digits = "0123456789abcdef"
	if value == 0 {
		return "0"
	}
	var buf [16]byte
	pos := len(buf)
	for value > 0 {
		pos--
		buf[pos] = digits[value&0xf]
		value >>= 4
	}
	return string(buf[pos:])
}

func TestRunAnalyzeDisasmAllAndValidation(t *testing.T) {
	path := toolTestELF(t)
	output, report, err := RunAnalyze(context.Background(), AnalyzeParams{
		Path: path, Action: "disasm", All: true, Limit: 5, Detail: "full",
	})
	if err != nil || report == nil || !report.OK {
		t.Fatalf("disasm all: err=%v report=%+v", err, report)
	}
	instructions, _ := output["instructions"].([]any)
	if len(instructions) == 0 || len(instructions) > 5 {
		t.Fatalf("instructions page = %d, want 1..5", len(instructions))
	}
	if report.Stats == nil || report.Stats.Instructions == 0 {
		t.Fatalf("disasm stats = %+v", report.Stats)
	}

	invalid := []AnalyzeParams{
		{Path: path, Action: "disasm", Range: "0x1000:0x2000", Address: "0x1000"},
		{Path: path, Action: "disasm", Range: "0x1000:0x2000", Size: "0x10"},
		{Path: path, Action: "disasm", Function: "main", All: true},
		{Path: path, Action: "disasm", Function: "main", Address: "0x1000"},
		{Path: path, Action: "disasm", Functions: "main,foo", Address: "0x1000"},
		{Path: path, Action: "disasm", TimeoutSeconds: 0.5},
		{Path: path, Action: "disasm", TimeoutSeconds: 601},
		{Path: path, Action: "disasm", Address: "bogus"},
		{Path: path, Action: "unknown"},
	}
	for _, params := range invalid {
		if _, _, err := RunAnalyze(context.Background(), params); err == nil {
			t.Fatalf("expected validation error for %+v", params)
		}
	}

	missing := filepath.Join(t.TempDir(), "missing.bin")
	output, report, err = RunAnalyze(context.Background(), AnalyzeParams{Path: missing, Action: "disasm", All: true})
	if err != nil {
		t.Fatalf("missing file should be a structured report, got error %v", err)
	}
	if report == nil || report.OK || output["ok"] != false {
		t.Fatalf("missing file report = %+v output=%+v", report, output)
	}
	errObj, _ := output["error"].(map[string]any)
	if errObj["code"] != "input_not_found" {
		t.Fatalf("error code = %v", errObj["code"])
	}
}

func TestRunAnalyzeCanceledContext(t *testing.T) {
	path := toolTestELF(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, report, err := RunAnalyze(ctx, AnalyzeParams{Path: path, Action: "disasm", All: true})
	if err != nil {
		t.Fatalf("canceled context should return structured report, got %v", err)
	}
	if report == nil || report.OK {
		t.Fatalf("canceled report = %+v", report)
	}
}

func TestRunSearchStringsAndDump(t *testing.T) {
	path := toolTestELF(t)
	output, report, err := RunSearch(context.Background(), SearchParams{
		Path: path, Action: "strings", MinLen: 4, Limit: 5, Detail: "full",
	})
	if err != nil || report == nil || !report.OK {
		t.Fatalf("strings: err=%v report=%+v", err, report)
	}
	if output["ok"] != true {
		t.Fatalf("strings output not ok: %+v", output)
	}
	if _, _, err := RunSearch(context.Background(), SearchParams{Path: path, Action: "search"}); err == nil {
		t.Fatal("search without value should return an error")
	}
	if _, _, err := RunSearch(context.Background(), SearchParams{Path: path, Action: "table", Address: "bad"}); err == nil {
		t.Fatal("table invalid address should return an error")
	}
}

func TestRunProjectLifecycle(t *testing.T) {
	path := toolTestELF(t)
	store := filepath.Join(t.TempDir(), "store")
	output, report, err := RunProject(context.Background(), ProjectParams{Op: "create", Path: path, Store: store, Deterministic: true})
	if err != nil || report == nil || !report.OK {
		t.Fatalf("project create: err=%v report=%+v", err, report)
	}
	projectObj, _ := output["project"].(map[string]any)
	projectID, _ := projectObj["project_id"].(string)
	if projectID == "" {
		t.Fatalf("missing project_id in %+v", output)
	}
	if _, report, err = RunProject(context.Background(), ProjectParams{Op: "stats", Store: store, ProjectID: projectID, Deterministic: true}); err != nil || report == nil || !report.OK {
		t.Fatalf("project stats: err=%v report=%+v", err, report)
	}
	if _, report, err = RunProject(context.Background(), ProjectParams{Op: "list", Store: store, Deterministic: true}); err != nil || report == nil || !report.OK {
		t.Fatalf("project list: err=%v report=%+v", err, report)
	}
	if _, report, err = RunProject(context.Background(), ProjectParams{Op: "analyze", Store: store, ProjectID: projectID, All: true, MaxFunctions: 1}); err != nil || report == nil || !report.OK {
		t.Fatalf("project analyze: err=%v report=%+v", err, report)
	}
	if _, _, err = RunProject(context.Background(), ProjectParams{Op: "analyze", Store: store, ProjectID: projectID, Function: "main", All: true}); err == nil {
		t.Fatal("project analyze with function and all should return an error")
	}
	dryRun := true
	if _, report, err = RunProject(context.Background(), ProjectParams{Op: "gc", Store: store, DryRun: &dryRun, Deterministic: true}); err != nil || report == nil || !report.OK {
		t.Fatalf("project gc: err=%v report=%+v", err, report)
	}
}
