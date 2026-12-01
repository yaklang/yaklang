package syntaxflow_scan

import (
	"context"

	"github.com/google/uuid"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func Scan(ctx context.Context, option ...ssaconfig.Option) (retErr error) {
	if ctx == nil {
		ctx = context.Background()
	}
	defer func() {
		if e := recover(); e != nil {
			log.Errorf("syntaxflow scan panic: %v", e)
			utils.PrintCurrentGoroutineRuntimeStack()
			retErr = utils.Errorf("syntaxflow scan panic: %v", e)
		}
	}()

	config, err := NewConfig(option...)
	if err != nil {
		return err
	}

	// The call that creates the runtime owns its consumers. A nested stage
	// receives the runtime already and must not register a second report or
	// database saver.
	ownsRuntime := config.scanRuntime == nil
	rt := ensureScanRuntime(config)
	memory := config.GetSyntaxFlowMemory() ||
		config.GetSyntaxFlowResultKind() == ssaconfig.SFResultSaveMemory
	if ownsRuntime {
		rt.RegisterRiskUpdateHandler(config.Reporter)
		if !memory && !config.IsNoSaveRisk() {
			rt.RegisterRiskUpdateHandler(ssaapi.NewRiskDBSaver())
		}
	}

	// Wire up debug/pprof output when debug_dir is set.
	// Keep the shared Postgres SSA IR DB (redirectSSADB=false) for platform
	// two-job compile -> scan reuse; CLI --debug redirects SSADB separately.
	debugCleanup := ssaapi.SetupDebugDir(config.GetDebugDir(), false)
	defer debugCleanup()

	var taskId string
	var m *scanManager
	var canceled bool
	controlMode := ssaconfig.ControlMode(config.GetScanControlMode())

	runningID := uuid.NewString()
	defer func() {
		if m == nil {
			if ownsRuntime {
				retErr = utils.JoinErrors(retErr, rt.Close())
			}
			return
		}
		m.Stop(runningID)
		if controlMode == ssaconfig.ControlModeStatus {
			if ownsRuntime {
				retErr = utils.JoinErrors(retErr, rt.Close())
			}
			return
		}

		// Stop waited for every queued risk callback, so the pending batch is
		// complete. Write it before the task row so a caller that sees the
		// finished task can also read every finding.
		flushErr := rt.Flush()
		if ownsRuntime {
			flushErr = utils.JoinErrors(flushErr, rt.Close())
		}
		retErr = utils.JoinErrors(retErr, flushErr)
		m.saveReport()

		// Only the scan boundary can publish terminal states. Workers have
		// exited and their queued progress and results have been delivered.
		switch {
		case canceled && flushErr == nil:
			m.setStatus(schema.SYNTAXFLOWSCAN_DONE)
			m.taskRecorder.Reason = "client canceled"
		case retErr != nil:
			m.setStatus(schema.SYNTAXFLOWSCAN_ERROR)
			m.taskRecorder.Reason = retErr.Error()
		case m.getStatus() != schema.SYNTAXFLOWSCAN_PAUSED:
			m.SetFinishedQuery(m.GetTotalQuery())
			m.setStatus(schema.SYNTAXFLOWSCAN_DONE)
			m.taskRecorder.Reason = ""
		}

		if err := m.SaveTask(); err != nil {
			log.Errorf("save syntaxflow task failed: %v", err)
			retErr = utils.JoinErrors(retErr, err)
			return
		}
		m.processMonitor.reportSnapshot(m.processMonitor.snapshotInfoList(true))
		m.notifyCompletion()
	}()
	var run func() error
	switch controlMode {
	case ssaconfig.ControlModeStart:
		taskId = uuid.New().String()
		m, err = createSyntaxflowTaskById(ctx, runningID, taskId, config)
		if err != nil {
			return err
		}
		log.Info("start to create syntaxflow scan")
		run = m.ScanNewTask
	case ssaconfig.ControlModeStatus:
		taskId = config.GetScanResumeTaskId()
		m, err = LoadSyntaxflowTaskFromDB(ctx, runningID, config)
		if err != nil {
			return err
		}
		return nil
	case ssaconfig.ControlModeResume:
		taskId = config.GetScanResumeTaskId()
		m, err = LoadSyntaxflowTaskFromDB(ctx, runningID, config)
		if err != nil {
			return err
		}
		run = m.ResumeTask
	default:
		return utils.Error("invalid syntaxFlow scan mode")
	}
	RemoveSyntaxFlowTaskByID(taskId)

	// Query workers observe the caller context and are joined by run before
	// the monitor or task row is finalized.
	if ctx.Err() == nil {
		err = run()
	}
	if ctx.Err() != nil {
		canceled = true
		return utils.Wrap(ctx.Err(), "client canceled")
	}
	return err
}
