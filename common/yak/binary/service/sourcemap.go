package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
)

// Byte-level traceability has two entry points:
//
//   - `source --sourcemap` attaches the engine sourcemap to the rendered source;
//   - `trace` answers one address or one source line.
//
// The yaklang reify engine owns the mapping (LowIR instruction ID, address,
// size, file offset and bytes). This file only converts it to the stable
// envelope and decides what "unavailable" means: a cached source rendered before
// the sourcemap layer existed never comes back as an empty list.

// FinalizeSourceMap normalizes the sourcemap block of one `source` report. It
// is a no-op when the map is present; otherwise it records a reason and a
// diagnostic so the caller can explain the miss instead of returning silence.
func FinalizeSourceMap(report *schema.Report) {
	if report == nil || !report.OK || report.Error != nil {
		return
	}
	if report.SourceMap == nil {
		reason := "engine_empty"
		message := "sourcemap unavailable: the engine returned no line map for this function"
		if report.Cache != nil && report.Cache.Hit {
			reason = "cache_missing"
			message = "sourcemap unavailable: the cached source predates the sourcemap layer; run reify source --refresh --sourcemap"
		}
		report.SourceMap = &schema.SourceMapInfo{Available: false, Reason: reason, Lines: []schema.SourceMapLine{}}
		report.AddDiagnostic("warning", "sourcemap_unavailable", message)
		return
	}
	if report.SourceMap.Available && len(report.SourceMap.Lines) > 0 {
		return
	}
	if report.SourceMap.Reason == "" {
		report.SourceMap.Reason = "engine_empty"
	}
	report.SourceMap.Available = false
	if report.SourceMap.Lines == nil {
		report.SourceMap.Lines = []schema.SourceMapLine{}
	}
	report.AddDiagnostic("warning", "sourcemap_unavailable", "sourcemap unavailable: "+report.SourceMap.Reason)
}

// TraceAddress answers `trace --addr A`: the instruction encoding, the owning
// function and the containing section.
func TraceAddress(ctx context.Context, path string, o Options) *schema.Report {
	runCtx, cancel := withTimeout(ctx, o.Timeout, time.Minute)
	defer cancel()
	return cachedReport(runCtx, "trace", path, o, func(callCtx context.Context, snap *inputSnapshot) *schema.Report {
		input, _ := describe(snap.Path)
		report, err := nativeTraceAddress(callCtx, snap.Path, nativeOptions{
			Format: o.Format, Address: o.Address, DebugFile: o.DebugFile,
		})
		if err != nil {
			return fail(report, classify(err), err)
		}
		report.Input = input
		return deterministic(report, o)
	})
}

// TraceLine answers `trace --func F --line N` from the cached source render.
// It reuses the `source --sourcemap` report: a hit is fast, and a report cached
// before the sourcemap layer existed is a hard unavailable answer with
// reason=cache_missing, never an empty instruction list.
func TraceLine(ctx context.Context, path string, o Options) *schema.Report {
	function := strings.TrimSpace(o.Func)
	if function == "" {
		report := schema.New("trace")
		report.Backend = schema.BackendYaklangReify
		report.Input, _ = describe(path)
		return fail(report, schema.CodeUsage, fmt.Errorf("trace --line needs --func NAME|0xADDR"))
	}
	if o.TraceLine <= 0 {
		report := schema.New("trace")
		report.Backend = schema.BackendYaklangReify
		report.Input, _ = describe(path)
		return fail(report, schema.CodeUsage, fmt.Errorf("trace --line needs a positive line number"))
	}
	o.Mode = "source"
	o.SourceMap = true
	rendered := cachedReport(ctx, "lift", path, o, func(callCtx context.Context, snap *inputSnapshot) *schema.Report {
		return LiftUncached(callCtx, snap.Path, o)
	})
	// A caller with a line number from the code-only form must not need an
	// undocumented flag. If the plain render cannot supply the line, render
	// the code-only form and use its map instead.
	if !sourceLineUsable(rendered, o.TraceLine) {
		retry := o
		retry.CodeOnly = true
		alternate := cachedReport(ctx, "lift", path, retry, func(callCtx context.Context, snap *inputSnapshot) *schema.Report {
			return LiftUncached(callCtx, snap.Path, retry)
		})
		if sourceLineUsable(alternate, o.TraceLine) {
			rendered = alternate
			o = retry
		}
	}
	cacheStatus := mergeCacheOptions(ctx, o).CacheStatus
	report := traceReport(rendered, cacheStatus)
	if rendered.Error != nil || !rendered.OK {
		return report
	}
	info := rendered.SourceMap
	if info == nil || !info.Available || len(info.Lines) == 0 {
		reason := "engine_empty"
		if info != nil && info.Reason != "" {
			reason = info.Reason
		}
		if rendered.Cache != nil && rendered.Cache.Hit {
			reason = "cache_missing"
		}
		message := fmt.Sprintf("sourcemap unavailable: %s for %s", reason, function)
		if reason == "cache_missing" {
			message += "; run reify source --refresh --sourcemap"
		}
		report.Trace = &schema.TraceInfo{Function: &schema.TraceFunction{Name: function}}
		report.Fail(schema.CodeSourceMapUnavailable, message)
		report.AddDiagnostic("warning", "sourcemap_unavailable", message)
		return report
	}
	var match *schema.SourceMapLine
	for index := range info.Lines {
		if info.Lines[index].Line == o.TraceLine {
			match = &info.Lines[index]
			break
		}
	}
	if match == nil {
		return fail(report, schema.CodeUsage, fmt.Errorf(
			"line %d is not in the sourcemap of %s (%d emitted lines); the map only covers statements the renderer emitted",
			o.TraceLine, function, len(info.Lines)))
	}
	if len(match.Instructions) == 0 && isCodeLabel(match.Text) {
		// A label or blank line has no machine instructions of its own. The
		// next emitting line is the statement the caller meant; a declaration
		// still reports sourcemap_unavailable rather than guessing.
		for index := range info.Lines {
			if info.Lines[index].Line > o.TraceLine && len(info.Lines[index].Instructions) > 0 {
				match = &info.Lines[index]
				break
			}
		}
	}
	if len(match.Instructions) == 0 {
		return fail(report, schema.CodeSourceMapUnavailable, fmt.Errorf(
			"sourcemap_unavailable: line %d of %s has no machine instructions (a declaration or comment line)",
			o.TraceLine, function))
	}
	traced := &schema.TraceFunction{Name: function}
	if info.Function != nil {
		traced.Name, traced.Address = info.Function.Name, info.Function.Address
	}
	if rendered.Function != nil {
		if rendered.Function.Name != "" {
			traced.Name = rendered.Function.Name
		}
		traced.Size, traced.Source = rendered.Function.Size, rendered.Function.Source
	}
	report.Trace = &schema.TraceInfo{
		Line: match.Line, SourceText: match.Text, Function: traced,
		Instructions: append([]schema.SourceInstruction(nil), match.Instructions...),
	}
	report.Stats.Total = len(info.Lines)
	report.Stats.Returned = 1
	report.Stats.Limit = 1
	return report
}

// traceReport copies the image identity of a source render into a trace
// envelope. The source payload (pseudo-C, functions, symbols, data files) stays
// behind: a trace answers one line or one address, not the whole program.
func sourceLineUsable(report *schema.Report, line int) bool {
	if report == nil || report.Error != nil || !report.OK || report.SourceMap == nil || !report.SourceMap.Available {
		return false
	}
	for _, item := range report.SourceMap.Lines {
		if item.Line != line {
			continue
		}
		return len(item.Instructions) > 0 || isCodeLabel(item.Text)
	}
	return false
}

func isCodeLabel(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return true
	}
	return strings.HasPrefix(trimmed, "L_") && strings.HasSuffix(trimmed, ": ;")
}

func traceReport(rendered *schema.Report, cacheStatus bool) *schema.Report {
	report := schema.New("trace")
	report.Backend = schema.BackendYaklangReify
	report.Input = rendered.Input
	report.Kind, report.Format = rendered.Kind, rendered.Format
	report.Arch, report.Bits, report.OS = rendered.Arch, rendered.Bits, rendered.OS
	report.ByteOrder, report.Language, report.Runtime = rendered.ByteOrder, rendered.Language, rendered.Runtime
	report.Diagnostics = append([]schema.Diagnostic(nil), rendered.Diagnostics...)
	report.Stats.ElapsedMS = rendered.Stats.ElapsedMS
	if cacheStatus {
		report.Cache = rendered.Cache
	}
	if rendered.Error != nil {
		report.Fail(rendered.Error.Code, rendered.Error.Message)
	}
	return report
}
