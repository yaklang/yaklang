package syntaxflow_scan

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/sfreport"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestPreCanceledScanPersistsTerminalTask(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var lastStatus string
	var completion *ScanResult
	err := StartScan(ctx,
		WithSourceFiles("pre-canceled-"+uuid.NewString(), map[string]string{"sample.txt": "marker"}),
		ssaconfig.WithRuleInput(&ypb.SyntaxFlowRuleInput{Content: `desc(mode: "source")
${*}.pattern_regex(/marker/) as $hit
alert $hit`}),
		ssaconfig.WithNoSaveRisk(true),
		WithProcessCallback(func(_, status string, _ float64, _ *RuleProcessInfoList) { lastStatus = status }),
		WithScanResultCallback(func(result *ScanResult) { completion = result }),
	)
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, schema.SYNTAXFLOWSCAN_DONE, lastStatus)
	require.NotNil(t, completion)
	require.Equal(t, lastStatus, completion.Status)
	stored, err := schema.GetSyntaxFlowScanTaskById(ssadb.GetDB(), completion.TaskID)
	require.NoError(t, err)
	require.Equal(t, schema.SYNTAXFLOWSCAN_DONE, stored.Status)
	require.Equal(t, "client canceled", stored.Reason)
	require.Zero(t, stored.SuccessQuery+stored.FailedQuery+stored.SkipQuery)
}

type failingFlushReport struct {
	sfreport.IReport
	err error
}

func (r failingFlushReport) Flush() error { return r.err }

func TestCanceledScanReportsFlushFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	flushErr := errors.New("could not flush findings")
	var completion *ScanResult
	var lastStatus string
	err := StartScan(ctx,
		WithReporter(failingFlushReport{sfreport.NewReport(sfreport.IRifyReportType), flushErr}),
		ssaconfig.WithNoSaveRisk(true),
		WithProcessCallback(func(_, status string, _ float64, _ *RuleProcessInfoList) { lastStatus = status }),
		WithScanResultCallback(func(result *ScanResult) { completion = result }),
	)
	require.ErrorIs(t, err, context.Canceled)
	require.ErrorIs(t, err, flushErr)
	require.NotNil(t, completion)
	require.Equal(t, schema.SYNTAXFLOWSCAN_ERROR, lastStatus)
	require.Equal(t, lastStatus, completion.Status)
	stored, err := schema.GetSyntaxFlowScanTaskById(ssadb.GetDB(), completion.TaskID)
	require.NoError(t, err)
	require.Equal(t, lastStatus, stored.Status)
	require.Contains(t, stored.Reason, flushErr.Error())
}

func TestScanErrorPublishesPersistedStatus(t *testing.T) {
	var lastStatus string
	var completion *ScanResult
	var stored *schema.SyntaxFlowScanTask
	var loadErr error
	err := StartScan(context.Background(),
		ssaconfig.WithRuleInputRaw("value as $hit"),
		WithProcessCallback(func(id, status string, _ float64, _ *RuleProcessInfoList) {
			lastStatus = status
			if status == schema.SYNTAXFLOWSCAN_ERROR {
				stored, loadErr = schema.GetSyntaxFlowScanTaskById(ssadb.GetDB(), id)
			}
		}),
		WithScanResultCallback(func(result *ScanResult) { completion = result }),
	)
	require.ErrorContains(t, err, "programs is empty")
	require.Equal(t, schema.SYNTAXFLOWSCAN_ERROR, lastStatus)
	require.NoError(t, loadErr)
	require.NotNil(t, stored)
	require.Equal(t, lastStatus, stored.Status)
	require.Contains(t, stored.Reason, "programs is empty")
	require.NotNil(t, completion)
	require.Equal(t, lastStatus, completion.Status)
	require.Equal(t, stored.TaskId, completion.TaskID)
}

type waitingScanTarget struct {
	ssaapi.SyntaxFlowQueryInstance
	entered chan struct{}
	release chan struct{}
}

func (target *waitingScanTarget) SyntaxFlowRule(*schema.SyntaxFlowRule, ...ssaapi.QueryOption) (*ssaapi.SyntaxFlowResult, error) {
	close(target.entered)
	<-target.release
	return nil, context.Canceled
}

func TestCanceledScanWaitsForActiveQueryBeforeSaving(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	name := "canceled-in-flight-" + uuid.NewString()
	target := &waitingScanTarget{
		SyntaxFlowQueryInstance: ssaapi.NewSourceQueryTarget(name, nil),
		entered:                 make(chan struct{}),
		release:                 make(chan struct{}),
	}
	release := sync.OnceFunc(func() { close(target.release) })
	defer release()
	finished := make(chan error, 1)
	go func() {
		finished <- StartScan(ctx,
			WithQueryTargets(target),
			ssaconfig.WithRuleInput(&ypb.SyntaxFlowRuleInput{Content: `value as $hit`}),
			ssaconfig.WithScanIgnoreLanguage(true),
		)
	}()
	select {
	case <-target.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("query did not start")
	}
	cancel()
	select {
	case err := <-finished:
		t.Fatalf("scan returned before the query exited: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	release()
	select {
	case err := <-finished:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(5 * time.Second):
		t.Fatal("scan did not return after the query exited")
	}
	var stored schema.SyntaxFlowScanTask
	require.NoError(t, ssadb.GetDB().Where("programs = ?", name).First(&stored).Error)
	require.Equal(t, schema.SYNTAXFLOWSCAN_DONE, stored.Status)
	require.Equal(t, "client canceled", stored.Reason)
	require.EqualValues(t, 1, stored.FailedQuery, "final row must include the worker's last update")
}

func TestScanDoneProgressHasPersistedCompleteCounts(t *testing.T) {
	var doneSnapshots []*RuleProcessInfoList
	var stored *schema.SyntaxFlowScanTask
	var loadErr error
	source := map[string]string{"sample.txt": "one two three"}
	opts := []ssaconfig.Option{
		WithSourceFiles("terminal-"+uuid.NewString(), source),
		ssaconfig.WithScanConcurrency(1),
		ssaconfig.WithNoSaveRisk(true),
		WithProcessCallback(func(id, status string, _ float64, info *RuleProcessInfoList) {
			if status == schema.SYNTAXFLOWSCAN_DONE {
				doneSnapshots = append(doneSnapshots, info)
				stored, loadErr = schema.GetSyntaxFlowScanTaskById(ssadb.GetDB(), id)
			}
		}),
	}
	for _, marker := range []string{"one", "two", "three"} {
		opts = append(opts, ssaconfig.WithRuleInput(&ypb.SyntaxFlowRuleInput{
			Content: "desc(mode: \"source\")\n${*}.pattern_regex(/" + marker + "/) as $hit\nalert $hit",
		}))
	}
	require.NoError(t, StartScan(context.Background(), opts...))
	require.Len(t, doneSnapshots, 1)
	require.EqualValues(t, 3, doneSnapshots[0].TotalQuery)
	require.EqualValues(t, 3, doneSnapshots[0].FinishedQuery)
	require.Equal(t, 1.0, doneSnapshots[0].Progress)
	require.NoError(t, loadErr)
	require.NotNil(t, stored)
	require.Equal(t, schema.SYNTAXFLOWSCAN_DONE, stored.Status)
	require.EqualValues(t, 3, stored.SuccessQuery)
}

func TestTaskSnapshotLatestWriteWinsAndStaysQueued(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, db.AutoMigrate(&schema.SyntaxFlowScanTask{}).Error)
	saver := newTaskSnapshotSaver(func() *gorm.DB { return db }, 0)
	t.Cleanup(saver.stop)

	first := uuid.NewString()
	second := uuid.NewString()
	saver.Enqueue(&schema.SyntaxFlowScanTask{TaskId: first, Status: schema.SYNTAXFLOWSCAN_EXECUTING, SuccessQuery: 1})
	saver.Enqueue(&schema.SyntaxFlowScanTask{TaskId: first, Status: schema.SYNTAXFLOWSCAN_EXECUTING, SuccessQuery: 4})
	saver.Enqueue(&schema.SyntaxFlowScanTask{TaskId: second, Status: schema.SYNTAXFLOWSCAN_EXECUTING, SuccessQuery: 2})
	_, err = schema.GetSyntaxFlowScanTaskById(db, first)
	require.Error(t, err, "coalesced snapshots are not durable before an explicit flush")

	require.NoError(t, saver.Flush())
	stored, err := schema.GetSyntaxFlowScanTaskById(db, first)
	require.NoError(t, err)
	require.Equal(t, int64(4), stored.SuccessQuery)
	other, err := schema.GetSyntaxFlowScanTaskById(db, second)
	require.NoError(t, err)
	require.Equal(t, int64(2), other.SuccessQuery)

	require.NoError(t, saver.Save(&schema.SyntaxFlowScanTask{
		TaskId: first, Status: schema.SYNTAXFLOWSCAN_DONE, SuccessQuery: 9,
	}))
	stored, err = schema.GetSyntaxFlowScanTaskById(db, first)
	require.NoError(t, err)
	require.Equal(t, schema.SYNTAXFLOWSCAN_DONE, stored.Status)
	require.Equal(t, int64(9), stored.SuccessQuery)
	var rows int
	require.NoError(t, db.Model(&schema.SyntaxFlowScanTask{}).Where("task_id = ?", first).Count(&rows).Error)
	require.Equal(t, 1, rows, "task_id upsert must replace the row, not insert another")
}

func TestTaskSnapshotSaveErrorIsReturned(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.Close())
	saver := newTaskSnapshotSaver(func() *gorm.DB { return db }, 0)
	t.Cleanup(saver.stop)
	err = saver.Save(&schema.SyntaxFlowScanTask{TaskId: uuid.NewString(), Status: schema.SYNTAXFLOWSCAN_DONE})
	require.Error(t, err)

	task, err := createSyntaxflowTaskById(context.Background(), "", uuid.NewString(),
		mustScanConfig(t, ssaconfig.WithProgramNames("batch-save-error")),
	)
	require.NoError(t, err)
	task.snapshotSaver = saver
	task.markRuleSuccess(3)
	err = task.SaveTask()
	require.Error(t, err)
	_, err = schema.GetSyntaxFlowScanTaskById(ssadb.GetDB(), task.TaskId())
	require.Error(t, err, "a failed batch must not look saved through another database")
}

func TestTaskSnapshotConcurrentRulesPersistFinalCount(t *testing.T) {
	task, err := createSyntaxflowTaskById(context.Background(), "", uuid.NewString(),
		mustScanConfig(t, ssaconfig.WithProgramNames("batch-save-concurrent")),
	)
	require.NoError(t, err)
	const updates = 40
	var wg sync.WaitGroup
	for i := 0; i < updates; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			task.markRuleSuccess(1)
			task.queueTaskSnapshot()
		}()
	}
	wg.Wait()
	task.setStatus(schema.SYNTAXFLOWSCAN_DONE)
	require.NoError(t, task.SaveTask())
	stored, err := schema.GetSyntaxFlowScanTaskById(ssadb.GetDB(), task.TaskId())
	require.NoError(t, err)
	require.Equal(t, schema.SYNTAXFLOWSCAN_DONE, stored.Status)
	require.Equal(t, int64(updates), stored.SuccessQuery)
	require.Equal(t, task.GetRiskCount(), stored.RiskCount)
}

func TestTerminalCallbackSeesDurableTask(t *testing.T) {
	taskID := uuid.NewString()
	var saw string
	var sawSuccess int64
	task, err := createSyntaxflowTaskById(context.Background(), "", taskID,
		mustScanConfig(t,
			ssaconfig.WithProgramNames("batch-save-terminal"),
			WithScanResultCallback(func(result *ScanResult) {
				stored, loadErr := schema.GetSyntaxFlowScanTaskById(ssadb.GetDB(), taskID)
				require.NoError(t, loadErr)
				saw = stored.Status
				sawSuccess = stored.SuccessQuery
				require.Equal(t, taskID, result.TaskID)
				require.Equal(t, schema.SYNTAXFLOWSCAN_DONE, result.Status)
			}),
		),
	)
	require.NoError(t, err)
	task.markRuleSuccess(3)
	task.setStatus(schema.SYNTAXFLOWSCAN_DONE)
	require.NoError(t, task.SaveTask())
	task.notifyCompletion()
	require.Equal(t, schema.SYNTAXFLOWSCAN_DONE, saw)
	require.Equal(t, int64(3), sawSuccess)
}

func mustScanConfig(t *testing.T, opts ...ssaconfig.Option) *Config {
	t.Helper()
	cfg, err := NewConfig(opts...)
	require.NoError(t, err)
	return cfg
}
