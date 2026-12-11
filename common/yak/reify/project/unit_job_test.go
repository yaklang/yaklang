package project

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestUnitsAndShowDoNotParse(t *testing.T) {
	counter := &countingAnalyzer{}
	project := newTestProject(t, WithAnalyzer(counter))
	ctx := context.Background()

	page, err := project.Units(ctx, UnitQuery{Limit: 10})
	if err != nil {
		t.Fatalf("units: %v", err)
	}
	if len(page.Units) == 0 {
		t.Fatal("no units")
	}
	if page.TargetID != TargetID(project.ID()) {
		t.Fatalf("target id %q", page.TargetID)
	}
	unit := page.Units[0]
	if unit.Kind != "function" || unit.UnitID == "" || unit.Range.Kind != "address" {
		t.Fatalf("incomplete unit: %+v", unit)
	}
	address, name, ok := ParseFunctionUnitID(unit.UnitID)
	if !ok || address != uint64(mustParseHex(unit.Address)) {
		t.Fatalf("unit id round trip: %+v", unit)
	}
	if name == "" {
		t.Fatal("unit id has no name")
	}

	detail, err := project.ShowUnit(ctx, unit.UnitID)
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	if detail.Unit.UnitID != unit.UnitID || detail.Layout == nil {
		t.Fatalf("show did not return layout: %+v", detail)
	}
	if detail.XRefs.Status != "unavailable" || detail.XRefs.Reason == "" {
		t.Fatalf("xrefs must be explicit: %+v", detail.XRefs)
	}
	if detail.Unit.Cache.Assembly.State != "missing" {
		t.Fatalf("unexpected cache state: %+v", detail.Unit.Cache.Assembly)
	}
	if counter.Calls() != 0 {
		t.Fatalf("list/show parsed %d time(s)", counter.Calls())
	}
}

func mustParseHex(value string) int64 {
	var parsed uint64
	_, _ = fmt.Sscanf(value, "0x%x", &parsed)
	return int64(parsed)
}

func TestLiftColdThenCacheHit(t *testing.T) {
	counter := &countingAnalyzer{}
	project := newTestProject(t, WithAnalyzer(counter))
	ctx := context.Background()
	function := pickTestFunction(t, project, "TestLiftColdThenCacheHit")
	ref := fmt.Sprintf("0x%x", function.Address)

	first, err := project.Lift(ctx, ref, LiftLowIR)
	if err != nil {
		t.Fatalf("first lift: %v", err)
	}
	if first.CacheHit || first.LowIR == nil || first.Assembly == nil {
		t.Fatalf("first lift: %+v", first)
	}
	if first.ResultDigest == "" || first.JobID == "" {
		t.Fatalf("first lift has no result identity: %+v", first)
	}
	if counter.Calls() != 1 {
		t.Fatalf("first lift parsed %d time(s)", counter.Calls())
	}

	second, err := project.Lift(ctx, ref, LiftLowIR)
	if err != nil {
		t.Fatalf("second lift: %v", err)
	}
	if !second.CacheHit || second.ResultDigest != first.ResultDigest {
		t.Fatalf("second lift: hit=%v digest=%q want %q", second.CacheHit, second.ResultDigest, first.ResultDigest)
	}
	if counter.Calls() != 1 {
		t.Fatalf("cache hit parsed again: %d", counter.Calls())
	}
	if second.JobID == "" || second.Job == nil || second.Job.State != "succeeded" {
		t.Fatalf("cache hit handle is incomplete: %+v", second.Job)
	}

	detail, err := project.ShowUnit(ctx, FunctionUnitID(function))
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	if detail.Unit.Cache.LowIR.State != "cached" || !detail.Unit.Parsed.LowIR {
		t.Fatalf("show did not see the cache: %+v", detail.Unit.Cache)
	}
}

func TestStartLiftDeduplicatesActiveClaim(t *testing.T) {
	counter := &countingAnalyzer{delay: 100 * time.Millisecond}
	project := newTestProject(t, WithAnalyzer(counter))
	ctx := context.Background()
	function := pickTestFunction(t, project, "TestStartLiftDeduplicatesActiveClaim")
	ref := fmt.Sprintf("0x%x", function.Address)

	const workers = 6
	handles := make([]*JobHandle, workers)
	errs := make([]error, workers)
	var wait sync.WaitGroup
	for index := 0; index < workers; index++ {
		wait.Add(1)
		go func(slot int) {
			defer wait.Done()
			handles[slot], errs[slot] = project.StartLift(ctx, ref, LiftLowIR)
		}(index)
	}
	wait.Wait()
	for index := 0; index < workers; index++ {
		if errs[index] != nil {
			t.Fatalf("worker %d: %v", index, errs[index])
		}
		if handles[index].JobID != handles[0].JobID {
			t.Fatalf("worker %d got job %s, want %s", index, handles[index].JobID, handles[0].JobID)
		}
	}
	if err := project.RunJob(ctx, handles[0].JobID); err != nil {
		t.Fatalf("run job: %v", err)
	}
	job, err := project.Job(ctx, handles[0].JobID)
	if err != nil {
		t.Fatalf("job: %v", err)
	}
	if job.State != "succeeded" {
		t.Fatalf("job state %s", job.State)
	}
	if counter.Calls() != 1 {
		t.Fatalf("deduplicated start parsed %d time(s)", counter.Calls())
	}
}

func TestJobTimeoutLeavesNoArtifact(t *testing.T) {
	counter := &countingAnalyzer{delay: 2 * time.Second}
	project := newTestProject(t, WithAnalyzer(counter))
	ctx := context.Background()
	function := pickTestFunction(t, project, "TestJobTimeoutLeavesNoArtifact")
	handle, err := project.StartLift(ctx, fmt.Sprintf("0x%x", function.Address), LiftLowIR, WithLiftTimeout(20*time.Millisecond))
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	runErr := project.RunJob(ctx, handle.JobID)
	if runErr == nil {
		t.Fatal("timed out job reported success")
	}
	job, err := project.Job(ctx, handle.JobID)
	if err != nil {
		t.Fatalf("job: %v", err)
	}
	if job.State != "timeout" || job.Error == nil || job.Error.Code != "timeout" {
		t.Fatalf("job did not report timeout: %+v", job)
	}
	detail, err := project.ShowUnit(ctx, FunctionUnitID(function))
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	if detail.Unit.Cache.LowIR.State != "missing" {
		t.Fatalf("timeout stored an artifact: %+v", detail.Unit.Cache.LowIR)
	}
}

func TestJobFailureIsTerminalAndRetryable(t *testing.T) {
	project := newTestProject(t, WithAnalyzer(failingAnalyzer{err: errors.New("boom")}))
	ctx := context.Background()
	function := pickTestFunction(t, project, "TestJobFailureIsTerminalAndRetryable")
	handle, err := project.StartLift(ctx, fmt.Sprintf("0x%x", function.Address), LiftLowIR)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := project.RunJob(ctx, handle.JobID); err == nil {
		t.Fatal("failing analyzer returned no error")
	}
	job, err := project.Job(ctx, handle.JobID)
	if err != nil {
		t.Fatalf("job: %v", err)
	}
	if job.State != "failed" || job.Error == nil || job.Error.Code != "backend_failed" || !job.Error.Retryable {
		t.Fatalf("job did not report failure: %+v", job)
	}
	if _, err := project.JobResult(ctx, handle.JobID); err == nil {
		t.Fatal("failed job returned a result")
	} else {
		var stateErr *JobStateError
		if !errors.As(err, &stateErr) {
			t.Fatalf("unexpected error: %v", err)
		}
	}
}

func TestVersionUpgradeKeepsStaleRowReadableOnlyAsStale(t *testing.T) {
	dir, id := copyFixtureDatabase(t)
	ctx := context.Background()
	first := openFixtureProject(t, dir, id)
	function := pickTestFunction(t, first, "TestVersionUpgradeKeepsStaleRowReadableOnlyAsStale")
	if _, err := first.Lift(ctx, fmt.Sprintf("0x%x", function.Address), LiftLowIR); err != nil {
		t.Fatalf("lift: %v", err)
	}
	first.Close()

	upgraded := openFixtureProject(t, dir, id, WithReadOnly(), WithAnalyzerVersion("test-version-v2"))
	detail, err := upgraded.ShowUnit(ctx, FunctionUnitID(function))
	if err != nil {
		t.Fatalf("show on upgraded: %v", err)
	}
	if detail.Unit.Cache.LowIR.State != "stale" {
		t.Fatalf("expected stale row, got %+v", detail.Unit.Cache.LowIR)
	}
	if detail.Unit.Parsed.LowIR {
		t.Fatal("stale row reported as parsed")
	}
	stats, err := upgraded.Stats(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.LowIRArtifacts != 0 {
		t.Fatalf("stale rows counted as current: %d", stats.LowIRArtifacts)
	}
}

func TestWorkerOnceProcessesQueue(t *testing.T) {
	project := newTestProject(t)
	ctx := context.Background()
	function := pickTestFunction(t, project, "TestWorkerOnceProcessesQueue")
	handle, err := project.StartLift(ctx, fmt.Sprintf("0x%x", function.Address), LiftLowIR)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := project.RunWorker(ctx, true); err != nil {
		t.Fatalf("worker: %v", err)
	}
	job, err := project.Job(ctx, handle.JobID)
	if err != nil {
		t.Fatalf("job: %v", err)
	}
	if job.State != "succeeded" {
		t.Fatalf("worker left job %s", job.State)
	}
}

type failingAnalyzer struct{ err error }

func (f failingAnalyzer) Analyze(context.Context, AnalyzeRequest) (*AnalyzeResult, error) {
	return nil, f.err
}

func TestReadOnlyCacheHitDoesNotNeedWriter(t *testing.T) {
	dir, id := copyFixtureDatabase(t)
	writer := openFixtureProject(t, dir, id)
	fn := pickTestFunction(t, writer, "TestReadOnlyCacheHitDoesNotNeedWriter")
	if _, err := writer.Lift(context.Background(), FunctionUnitID(fn), LiftLowIR); err != nil {
		t.Fatalf("cold lift: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	reader := openFixtureProject(t, dir, id, WithReadOnly())
	result, err := reader.Lift(context.Background(), FunctionUnitID(fn), LiftLowIR)
	if err != nil {
		t.Fatalf("read-only cache hit: %v", err)
	}
	if !result.CacheHit || result.LowIR == nil {
		t.Fatalf("read-only result = %+v", result)
	}
}

func TestOverviewThenFunctionContentParsesOne(t *testing.T) {
	counter := &countingAnalyzer{}
	project := newTestProject(t, WithAnalyzer(counter))
	overview, err := project.Overview(context.Background())
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if counter.Calls() != 0 {
		t.Fatalf("overview parsed %d function(s)", counter.Calls())
	}
	if overview.Binary.SHA256 == "" || len(overview.Sections) == 0 || len(overview.Units) == 0 {
		t.Fatalf("overview is incomplete: %+v", overview)
	}
	content, err := project.FunctionContent(context.Background(), overview.Units[0].UnitID)
	if err != nil {
		t.Fatalf("function content: %v", err)
	}
	if counter.Calls() != 1 {
		t.Fatalf("function content parsed %d function(s), want 1", counter.Calls())
	}
	if content.Assembly == nil || content.LowIR == nil {
		t.Fatalf("content is incomplete: %+v", content)
	}
}
