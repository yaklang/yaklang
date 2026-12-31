package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify/project"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
)

// projectReport is the shared envelope for every project subcommand. The store
// owns the payload; the schema only exposes it under one stable key.
func projectReport() *schema.Report {
	report := schema.New("project")
	report.Backend = schema.BackendYaklangReify
	return report
}

// projectOptions pins the same build versions the default commands use, so the
// project subcommands and the report cache share one project database.
func projectOptions() []project.Option {
	return []project.Option{
		project.WithAnalyzerVersion(AnalyzerVersion()),
		project.WithLoaderVersion(LoaderVersion()),
	}
}

// projectFail maps a store error to the report error codes the CLI exit code
// depends on.
func projectFail(report *schema.Report, err error) *schema.Report {
	code := schema.CodeBackendFailed
	var query *project.QueryError
	switch {
	case errors.As(err, &query):
		code = schema.CodeUsage
	case errors.Is(err, project.ErrInvalidProjectID), errors.Is(err, project.ErrNoFunction),
		errors.Is(err, project.ErrReadOnly), errors.Is(err, project.ErrInputChanged):
		code = schema.CodeUsage
	case errors.Is(err, project.ErrProjectNotFound), errors.Is(err, os.ErrNotExist):
		code = schema.CodeInputNotFound
	case errors.Is(err, project.ErrSourceUnavailable):
		code = schema.CodeUsage
	}
	report.Fail(code, err.Error())
	return report
}

// projectValue converts a store struct to the JSON shape the envelope carries.
// Numbers stay json.Number so --hex and jq see exact uint64 values.
func projectValue(value any) any {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var decoded any
	if err := decoder.Decode(&decoded); err != nil {
		return nil
	}
	return decoded
}

func projectMap(value any) map[string]any {
	object, _ := projectValue(value).(map[string]any)
	return object
}

// zeroProjectTiming clears volatile fields so --deterministic output from the
// CLI and MCP compares byte for byte.
func zeroProjectTiming(value any) {
	switch typed := value.(type) {
	case map[string]any:
		for key, item := range typed {
			switch key {
			case "elapsed_ms", "import_millis", "parse_millis", "persist_millis",
				"started_at", "finished_at", "deadline_at", "heartbeat_at",
				"created_at", "updated_at", "imported_at", "last_used_at",
				"last_hit_at", "first_seen_at":
				if _, ok := item.(string); ok {
					typed[key] = ""
				} else {
					typed[key] = 0
				}
			default:
				zeroProjectTiming(item)
			}
		}
	case []any:
		for _, item := range typed {
			zeroProjectTiming(item)
		}
	}
}

func projectRef(reference string) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(reference), "@"))
}

// ProjectCreate imports a binary and reports its identity and stored volumes.
func ProjectCreate(ctx context.Context, o Options) *schema.Report {
	o = mergeCacheOptions(ctx, o)
	report := projectReport()
	store, err := project.OpenStore(o.ProjectStore)
	if err != nil {
		return projectFail(report, err)
	}
	runCtx, cancel := withTimeout(ctx, o.Timeout, 5*time.Minute)
	defer cancel()
	started := time.Now()
	handle, err := store.Import(runCtx, o.ProjectBinary, projectOptions()...)
	if err != nil {
		return projectFail(report, err)
	}
	defer handle.Close()
	stats, err := handle.Stats(runCtx)
	if err != nil {
		return projectFail(report, err)
	}
	report.Project = map[string]any{
		"store":          store.Dir(),
		"project_id":     handle.ID(),
		"database_path":  handle.DatabasePath(),
		"database_bytes": stats.DatabaseBytes,
		"binary":         projectValue(handle.Binary()),
		"stats":          projectValue(stats),
		"elapsed_ms":     time.Since(started).Milliseconds(),
	}
	report.Stats.ProjectBytes = stats.DatabaseBytes
	if o.Deterministic {
		zeroProjectTiming(report.Project)
	}
	return report
}

// projectStatsOne reports the stored volumes and materialisation counts of one
// explicit project database.
func projectStatsOne(ctx context.Context, o Options) *schema.Report {
	o = mergeCacheOptions(ctx, o)
	report := projectReport()
	store, err := project.OpenStore(o.ProjectStore)
	if err != nil {
		return projectFail(report, err)
	}
	handle, err := store.OpenID(ctx, o.ProjectID, append(projectOptions(), project.WithReadOnly())...)
	if err != nil {
		return projectFail(report, err)
	}
	defer handle.Close()
	stats, err := handle.Stats(ctx)
	if err != nil {
		return projectFail(report, err)
	}
	report.Project = map[string]any{
		"project_id":     handle.ID(),
		"database_path":  handle.DatabasePath(),
		"database_bytes": stats.DatabaseBytes,
		"binary":         projectValue(handle.Binary()),
		"stats":          projectValue(stats),
	}
	report.Stats.ProjectBytes = stats.DatabaseBytes
	report.Stats.ProjectsTotal = 1
	if o.Deterministic {
		zeroProjectTiming(report.Project)
	}
	return report
}

// projectAnalyzeTargets resolves the function set. --all pages the function
// table; --func resolves one name or address.
func projectAnalyzeTargets(ctx context.Context, handle *project.Project, o Options) ([]project.Function, error) {
	if !o.ProjectAll {
		reference := projectRef(o.ProjectFunction)
		if reference == "" {
			return nil, errors.New("project analyze requires --func NAME|0xADDR or --all")
		}
		function, err := handle.ResolveFunction(ctx, reference)
		if err != nil {
			return nil, err
		}
		return []project.Function{*function}, nil
	}
	var targets []project.Function
	cursor := ""
	skipped := 0
	for {
		page, err := handle.Functions(ctx, project.FunctionQuery{Limit: 1000, Cursor: cursor})
		if err != nil {
			return nil, err
		}
		for _, function := range page.Items {
			if skipped < o.ProjectOffset {
				skipped++
				continue
			}
			targets = append(targets, function)
			if o.ProjectLimit > 0 && len(targets) >= o.ProjectLimit {
				return targets, nil
			}
		}
		if page.NextCursor == "" || len(page.Items) == 0 {
			return targets, nil
		}
		cursor = page.NextCursor
	}
}

// ProjectAnalyze persists the LowIR, pseudo-source and SSAIR text of one
// function, or of every function in the project. Cached layers are skipped, so
// an interrupted run resumes where it stopped.
func ProjectAnalyze(ctx context.Context, o Options) *schema.Report {
	o = mergeCacheOptions(ctx, o)
	if o.Refresh {
		o.ProjectForce = true
	}
	report := projectReport()
	store, err := project.OpenStore(o.ProjectStore)
	if err != nil {
		return projectFail(report, err)
	}
	handle, err := store.OpenID(ctx, o.ProjectID, projectOptions()...)
	if err != nil {
		return projectFail(report, err)
	}
	defer handle.Close()
	targets, err := projectAnalyzeTargets(ctx, handle, o)
	if err != nil {
		return projectFail(report, err)
	}
	runCtx, cancel := withTimeout(ctx, o.Timeout, 30*time.Minute)
	defer cancel()
	started := time.Now()
	entries := make([]map[string]any, 0, len(targets))
	analyzed, cached, failed := 0, 0, 0
	liftOptions := make([]project.LiftOption, 0, 1)
	if o.ProjectForce {
		liftOptions = append(liftOptions, project.WithLiftForce())
	}
	if o.Timeout > 0 {
		liftOptions = append(liftOptions, project.WithLiftTimeout(o.Timeout))
	}
	for _, function := range targets {
		reference := fmt.Sprintf("0x%x", function.Address)
		entry := map[string]any{"function": projectValue(function), "mode": "all"}
		lift, err := handle.Lift(runCtx, reference, project.LiftAll, liftOptions...)
		if err != nil {
			failed++
			entry["error"] = err.Error()
			entries = append(entries, entry)
			report.AddDiagnostic("error", "project_analyze_failed", fmt.Sprintf("%s: %v", function.Name, err))
			if runCtx.Err() != nil {
				break
			}
			continue
		}
		entry["cache_hit"] = lift.CacheHit
		entry["coverage"] = lift.Coverage
		entry["result_digest"] = lift.ResultDigest
		entry["result_size"] = lift.ResultSize
		entry["stats"] = projectValue(lift.Stats)
		entry["diagnostics"] = lift.Diagnostics
		if lift.CacheHit {
			cached++
		} else {
			analyzed++
		}
		ssairJob, jobErr := handle.SSAIRJob(runCtx, reference)
		switch {
		case jobErr != nil:
			entry["ssair_error"] = jobErr.Error()
			report.AddDiagnostic("warning", "project_ssair_state", fmt.Sprintf("%s: %v", function.Name, jobErr))
		case ssairJob != nil && !o.ProjectForce:
			entry["ssair"] = map[string]any{
				"cache_hit":     true,
				"result_digest": ssairJob.ResultDigest,
				"result_size":   ssairJob.ResultSize,
				"stats":         map[string]any{},
			}
		default:
			ssair, err := handle.Lift(runCtx, reference, project.LiftSSAIR, liftOptions...)
			if err != nil {
				entry["ssair_error"] = err.Error()
				report.AddDiagnostic("warning", "project_ssair_failed", fmt.Sprintf("%s: %v", function.Name, err))
				break
			}
			entry["ssair"] = map[string]any{
				"cache_hit":     false,
				"result_digest": ssair.ResultDigest,
				"result_size":   ssair.ResultSize,
				"stats":         projectValue(ssair.Stats),
			}
		}
		entries = append(entries, entry)
	}
	report.Project = map[string]any{
		"project_id":    handle.ID(),
		"database_path": handle.DatabasePath(),
		"mode":          "all",
		"functions":     projectValue(entries),
		"analyzed":      analyzed,
		"cached":        cached,
		"failed":        failed,
		"elapsed_ms":    time.Since(started).Milliseconds(),
	}
	report.Stats.Total = len(targets)
	report.Stats.Returned = len(entries)
	if failed > 0 && analyzed+cached == 0 {
		report.Fail(schema.CodeBackendFailed, "every function failed to analyze")
	}
	if o.Deterministic {
		zeroProjectTiming(report.Project)
	}
	return report
}

// ProjectRead returns the stored pseudo-source or SSAIR of one function. It
// never parses the binary: source is a cached view, SSAIR is the payload of the
// latest successful analyze job.
func ProjectRead(ctx context.Context, o Options) *schema.Report {
	o = mergeCacheOptions(ctx, o)
	report := projectReport()
	store, err := project.OpenStore(o.ProjectStore)
	if err != nil {
		return projectFail(report, err)
	}
	handle, err := store.OpenID(ctx, o.ProjectID, append(projectOptions(), project.WithReadOnly())...)
	if err != nil {
		return projectFail(report, err)
	}
	defer handle.Close()
	reference := projectRef(o.ProjectFunction)
	if reference == "" {
		return projectFail(report, errors.New("project read requires --func NAME|0xADDR"))
	}
	mode := strings.ToLower(strings.TrimSpace(o.ProjectMode))
	if mode == "" {
		mode = "source"
	}
	var view *project.TextView
	switch mode {
	case "source":
		view, err = handle.Source(ctx, reference)
		if errors.Is(err, project.ErrReadOnly) {
			name := reference
			if function, resolveErr := handle.ResolveFunction(ctx, reference); resolveErr == nil {
				name = function.Name
			}
			return report.Fail(schema.CodeUsage, fmt.Sprintf("source view for %s is not cached; run reify project analyze %s --func %s first",
				name, handle.ID(), name))
		}
	case "ssair":
		view, err = handle.SSAIRView(ctx, reference)
	default:
		err = fmt.Errorf("unknown --mode %q (want source or ssair)", o.ProjectMode)
	}
	if err != nil {
		return projectFail(report, err)
	}
	report.Project = map[string]any{
		"project_id":    handle.ID(),
		"database_path": handle.DatabasePath(),
		"function":      projectValue(view.Function),
		"mode":          view.View,
		"cache_hit":     view.CacheHit,
		"parse_millis":  view.ParseMillis,
		"text":          view.Text,
	}
	if o.Deterministic {
		zeroProjectTiming(report.Project)
	}
	return report
}
