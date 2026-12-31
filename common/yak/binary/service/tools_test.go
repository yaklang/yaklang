package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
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
	filterCases := []struct {
		name   string
		params InspectParams
		check  func(rows []any)
	}{
		{
			name: "address+limit",
			params: InspectParams{
				Path: path, View: "sections", Address: "0x" + strconvHex(textAddr), Limit: 5, Detail: "full",
			},
			check: func(rows []any) {
				for _, row := range rows {
					item, _ := row.(map[string]any)
					start := toolNumber(t, item["vaddr"])
					size := toolNumber(t, item["size"])
					if textAddr < start || textAddr-start >= size {
						t.Fatalf("section %v does not contain 0x%x", item, textAddr)
					}
				}
			},
		},
		{
			name: "filter+limit",
			params: InspectParams{
				Path: path, View: "sections", Filter: ".text", Limit: 5, Detail: "full",
			},
			check: func(rows []any) {
				for _, row := range rows {
					item, _ := row.(map[string]any)
					if item["name"] != ".text" {
						t.Fatalf("filtered section name = %v, want .text", item["name"])
					}
				}
			},
		},
		{
			name: "exec_only+limit",
			params: InspectParams{
				Path: path, View: "sections", ExecOnly: true, Limit: 5, Detail: "full",
			},
			check: func(rows []any) {
				for _, row := range rows {
					item, _ := row.(map[string]any)
					if executable, _ := item["executable"].(bool); !executable {
						t.Fatalf("exec_only returned non-executable section: %v", item)
					}
				}
			},
		},
	}
	for _, tc := range filterCases {
		output, outReport, outErr := RunInspect(context.Background(), tc.params)
		if outErr != nil || outReport == nil || !outReport.OK {
			t.Fatalf("%s: err=%v report=%+v", tc.name, outErr, outReport)
		}
		rows, _ := output["sections"].([]any)
		if len(rows) == 0 {
			t.Fatalf("%s returned no sections: %+v", tc.name, output)
		}
		tc.check(rows)
		stats, _ := output["stats"].(map[string]any)
		if stats == nil {
			t.Fatalf("%s missing stats: %+v", tc.name, output)
		}
		total := toolNumber(t, stats["sections"])
		statsTotal := toolNumber(t, stats["total"])
		returned := toolNumber(t, stats["returned"])
		if total != statsTotal || total < returned || int(returned) != len(rows) {
			t.Fatalf("%s stats inconsistent: sections=%d total=%d returned=%d len=%d", tc.name, total, statsTotal, returned, len(rows))
		}
		if outReport.Stats == nil || uint64(outReport.Stats.Sections) != total || uint64(outReport.Stats.Total) != statsTotal || outReport.Stats.Returned != len(rows) {
			t.Fatalf("%s report stats = %+v", tc.name, outReport.Stats)
		}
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

func compileToolC(t *testing.T, source string, extraArgs ...string) string {
	t.Helper()
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc not available")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "sample.c")
	if err := os.WriteFile(src, []byte(source), 0o644); err != nil {
		t.Fatalf("write C source: %v", err)
	}
	bin := filepath.Join(dir, "sample")
	args := []string{"-O0", "-fno-inline", "-fno-optimize-sibling-calls", "-g"}
	args = append(args, extraArgs...)
	args = append(args, "-o", bin, src)
	if out, err := exec.Command(gcc, args...).CombinedOutput(); err != nil {
		t.Fatalf("compile C sample: %v\n%s", err, out)
	}
	return bin
}

func TestRunAnalyzeCallsDepthZero(t *testing.T) {
	path := compileToolC(t, `
__attribute__((noinline)) int hop3(int x) { return x + 3; }
__attribute__((noinline)) int hop2(int x) { return hop3(x) + 2; }
__attribute__((noinline)) int hop1(int x) { return hop2(x) + 1; }
int main(void) { return hop1(1); }
`)
	run := func(depth int) (int, int, map[string]bool) {
		raw := fmt.Sprintf(`{"path":%q,"action":"calls","function":"main","depth":%d,"detail":"full","deterministic":true}`, path, depth)
		var params AnalyzeParams
		if err := json.Unmarshal([]byte(raw), &params); err != nil {
			t.Fatalf("unmarshal params: %v", err)
		}
		output, report, err := RunAnalyze(context.Background(), params)
		if err != nil || report == nil || !report.OK {
			t.Fatalf("calls depth=%d: err=%v report=%+v", depth, err, report)
		}
		rows, _ := output["calls"].([]any)
		names := map[string]bool{}
		maxDepth := 0
		for _, row := range rows {
			item, _ := row.(map[string]any)
			if name, _ := item["callee_name"].(string); name != "" {
				names[name] = true
			}
			if value, ok := item["depth"]; ok {
				edgeDepth := int(toolNumber(t, value))
				if edgeDepth > maxDepth {
					maxDepth = edgeDepth
				}
			}
		}
		return len(rows), maxDepth, names
	}
	count, maxDepth, names := run(1)
	if count != 1 || maxDepth != 1 || !names["hop1"] || names["hop2"] || names["hop3"] {
		t.Fatalf("depth=1 calls = count=%d max_depth=%d names=%v", count, maxDepth, names)
	}
	count, maxDepth, names = run(0)
	if count != 3 || maxDepth != 3 || !names["hop1"] || !names["hop2"] || !names["hop3"] {
		t.Fatalf("depth=0 calls = count=%d max_depth=%d names=%v", count, maxDepth, names)
	}
}

func TestRunInspectDebugFileDoesNotPolluteArtifactCache(t *testing.T) {
	objcopy, objcopyErr := exec.LookPath("objcopy")
	strip, stripErr := exec.LookPath("strip")
	if objcopyErr != nil || stripErr != nil {
		t.Skip("objcopy or strip not available")
	}
	path := compileToolC(t, `
__attribute__((noinline)) int debug_probe_symbol(int x) { return x + 7; }
int main(void) { return debug_probe_symbol(1); }
`)
	debugPath := path + ".debug"
	if out, err := exec.Command(objcopy, "--only-keep-debug", path, debugPath).CombinedOutput(); err != nil {
		t.Fatalf("objcopy debug: %v\n%s", err, out)
	}
	if out, err := exec.Command(strip, "--strip-all", path).CombinedOutput(); err != nil {
		t.Fatalf("strip binary: %v\n%s", err, out)
	}
	ctx, release := reify.WithArtifactCache(context.Background())
	defer release()
	hasProbe := func(params InspectParams) bool {
		output, report, err := RunInspect(ctx, params)
		if err != nil || report == nil || !report.OK {
			t.Fatalf("inspect symbols: err=%v report=%+v", err, report)
		}
		rows, _ := output["symbols"].([]any)
		for _, row := range rows {
			item, _ := row.(map[string]any)
			if item["name"] == "debug_probe_symbol" {
				return true
			}
		}
		return false
	}
	base := InspectParams{Path: path, View: "symbols", Detail: "full", Deterministic: true}
	if hasProbe(base) {
		t.Fatal("stripped binary unexpectedly has debug_probe_symbol before debug_file")
	}
	withDebug := base
	withDebug.DebugFile = debugPath
	if !hasProbe(withDebug) {
		t.Fatal("debug_file did not add debug_probe_symbol")
	}
	if hasProbe(base) {
		t.Fatal("debug_file polluted the shared cached artifact")
	}
}
