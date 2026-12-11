package syntaxflow_scan

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfdb"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/diagnostics"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssabudget"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

type scanManager struct {
	// *Config
	Config *Config

	// task info
	taskID       string
	statusMu     sync.RWMutex
	status       string
	ctx          context.Context
	resumeSignal *sync.Cond
	cancel       context.CancelFunc

	// record {{
	// task record
	lock           sync.Mutex
	taskRecorder   *schema.SyntaxFlowScanTask
	snapshotSaver  *taskSnapshotSaver
	taskConfigJSON []byte

	// config {{
	kind schema.SyntaxflowResultKind
	// }}

	// runtime {{
	// rules
	ruleChan   chan *schema.SyntaxFlowRule
	rulesCount int64
	// ruleCosts prices the rule set for the scan concurrency budget. Built once
	// from rule_name/mode before the scan starts, so the resolver never loads
	// rule content or opcodes.
	ruleCosts []ssabudget.RuleCost

	// program
	// programs []string
	// concurrency uint32
	//}}

	// process
	processMonitor *processMonitor
	callback       *ScanTaskCallbacks

	// 规则级别的性能统计
	ruleProfiler *diagnostics.Recorder

	// 扫描耗时（在 StartQuerySF 结束时记录，在 Stop 之后输出）
	scanDuration time.Duration

	// autoScaleLogged deduplicates the per-program auto-scale log line so a
	// 269-rule scan does not repeat it hundreds of times.
	autoScaleLogged sync.Map
}

// var syntaxFlowScanManagerMap = omap.NewEmptyOrderedMap[string, *scanManager]()

func LoadSyntaxflowTaskFromDB(ctx context.Context, runningID string, config *Config) (*scanManager, error) {
	taskId := config.GetScanResumeTaskId()
	var manager *scanManager
	// var ok bool
	// if manager, ok = syntaxFlowScanManagerMap.Get(taskId); ok {
	// 	ctx, cancel := context.WithCancel(ctx)
	// 	manager.ctx = ctx
	// 	manager.cancel = cancel
	// } else {
	var err error
	manager, err = createEmptySyntaxFlowTaskByID(ctx, runningID, taskId, config)
	if err != nil {
		return nil, err
	}
	// }
	manager.callback.Set(runningID, config.ScanTaskCallback)
	if err := manager.RestoreTask(); err != nil {
		manager.cancel()
		return nil, err
	}
	manager.processMonitor.StartMonitor()
	return manager, nil
}
func RemoveSyntaxFlowTaskByID(id string) {
	// _, ok := syntaxFlowScanManagerMap.Get(id)
	// if !ok {
	// 	return
	// }
	// syntaxFlowScanManagerMap.Delete(id)
}

func createEmptySyntaxFlowTaskByID(
	ctx context.Context,
	runningID, taskId string,
	config *Config,
) (*scanManager, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	var rootctx, cancel = context.WithCancel(ctx)
	m := &scanManager{
		taskID:       taskId,
		ctx:          rootctx,
		status:       schema.SYNTAXFLOWSCAN_EXECUTING,
		resumeSignal: sync.NewCond(&sync.Mutex{}),
		cancel:       cancel,
		callback:     NewScanTaskCallbacks(),
		ruleProfiler: diagnostics.NewRecorder(),
	}
	m.callback.Set(runningID, config.ScanTaskCallback)
	// syntaxFlowScanManagerMap.Set(taskId, m)
	m.Config = config
	// 设置进度回调
	eventWithRule := false
	if config != nil && config.ScanTaskCallback != nil {
		eventWithRule = config.ScanTaskCallback.ProcessWithRule
	}
	// Keep consuming queued events until Scan joins the query workers and closes
	// the monitor. The query itself still uses the caller's cancelable context.
	m.processMonitor = newProcessMonitor(context.WithoutCancel(ctx), 3*time.Second, func(progress float64, info *RuleProcessInfoList) {
		m.callback.Process(m.taskID, info.taskStatus, progress, info)
	}, m.notifyResult, eventWithRule)
	m.processMonitor.taskStatus = m.getStatus
	return m, nil
}

func createSyntaxflowTaskById(
	ctx context.Context,
	runningID, taskId string,
	config *Config,
) (*scanManager, error) {
	m, err := createEmptySyntaxFlowTaskByID(ctx, runningID, taskId, config)
	if err != nil {
		return nil, err
	}
	if err := m.initByConfig(); err != nil {
		m.cancel()
		return nil, err
	}
	m.setScanBatch()
	m.processMonitor.StartMonitor()

	return m, nil
}

func (m *scanManager) GetConcurrency() uint32 {
	return m.Config.GetScanConcurrency()
}

func (m *scanManager) getStatus() string {
	m.statusMu.RLock()
	defer m.statusMu.RUnlock()
	return m.status
}

func (m *scanManager) setStatus(status string) {
	m.statusMu.Lock()
	defer m.statusMu.Unlock()
	m.status = status
}

// setScanBatch 设置扫描批次号
//
// The batch number only names the task row. If the SSA database is
// unavailable the lookup reports an error and the scan keeps running with
// batch 1 instead of aborting before its first rule.
func (m *scanManager) setScanBatch() {
	if m.taskRecorder == nil {
		m.taskRecorder = &schema.SyntaxFlowScanTask{}
	}

	maxBatch, err := yakit.GetMaxScanBatch(ssadb.GetDB(), m.Config.GetProgramNames())
	if err != nil {
		m.taskRecorder.ScanBatch = 1
	} else {
		m.taskRecorder.ScanBatch = maxBatch + 1
	}
}

// SaveTask persists the latest task snapshot before returning. Rule completion
// uses queueTaskSnapshot instead; this is the stage, pause, error, and finish
// boundary, so the row is durable when it returns.
func (m *scanManager) SaveTask() error {
	snapshot := m.captureTaskSnapshot(true)
	if snapshot == nil {
		return nil
	}
	return m.taskSnapshots().Save(snapshot)
}

// queueTaskSnapshot records the latest progress without waiting for SQLite.
// The scan-level SaveTask flushes it. Calling this after that flush can publish
// a stale status, so rule goroutines queue before releasing the wait group.
func (m *scanManager) queueTaskSnapshot() {
	snapshot := m.captureTaskSnapshot(false)
	if snapshot == nil {
		return
	}
	m.taskSnapshots().Enqueue(snapshot)
}

func (m *scanManager) taskSnapshots() *taskSnapshotSaver {
	if m != nil && m.snapshotSaver != nil {
		return m.snapshotSaver
	}
	return defaultTaskSnapshotSaver
}

func (m *scanManager) captureTaskSnapshot(withLevelCounts bool) *schema.SyntaxFlowScanTask {
	if m == nil {
		return nil
	}
	m.lock.Lock()
	defer m.lock.Unlock()

	if m.taskRecorder == nil {
		m.taskRecorder = &schema.SyntaxFlowScanTask{}
	}
	m.taskRecorder.Programs = strings.Join(m.Config.GetProgramNames(), schema.SYNTAXFLOWSCAN_PROGRAM_SPLIT)
	m.taskRecorder.TaskId = m.taskID
	m.taskRecorder.Status = m.getStatus()
	m.taskRecorder.SuccessQuery = m.GetSuccessQuery()
	m.taskRecorder.FailedQuery = m.GetFailedQuery()
	m.taskRecorder.SkipQuery = m.GetSkippedQuery()
	m.taskRecorder.RiskCount = m.GetRiskCount()
	m.taskRecorder.TotalQuery = m.GetTotalQuery()
	m.taskRecorder.Kind = m.kind

	// The scan config is fixed once execution starts. Re-encoding it on every
	// progress write dominated the task-row update for rule-heavy scans.
	if len(m.taskConfigJSON) == 0 {
		m.taskConfigJSON, _ = json.Marshal(m.Config)
	}
	m.taskRecorder.Config = m.taskConfigJSON
	m.taskRecorder.ProjectId = m.Config.GetProjectID()
	if withLevelCounts && (m.taskRecorder.Status == schema.SYNTAXFLOWSCAN_DONE || m.taskRecorder.Status == schema.SYNTAXFLOWSCAN_PAUSED) {
		levelCounts, errLC := yakit.GetSSARiskLevelCount(ssadb.GetDB(), &ypb.SSARisksFilter{
			RuntimeID: []string{m.TaskId()},
		})
		if errLC == nil {
			var riskTotal int64
			for _, c := range levelCounts {
				riskTotal += c.Count
				switch c.Severity {
				case string(schema.SFR_SEVERITY_INFO):
					m.taskRecorder.InfoCount = c.Count
				case string(schema.SFR_SEVERITY_WARNING):
					m.taskRecorder.WarningCount = c.Count
				case string(schema.SFR_SEVERITY_CRITICAL):
					m.taskRecorder.CriticalCount = c.Count
				case string(schema.SFR_SEVERITY_HIGH):
					m.taskRecorder.HighCount = c.Count
				case string(schema.SFR_SEVERITY_LOW):
					m.taskRecorder.LowCount = c.Count
				}
			}
			// A result stream can intentionally keep risks in memory. Preserve its
			// count when the database has no matching rows; otherwise the persisted
			// rows remain authoritative for ordinary database-backed scans.
			if riskTotal > 0 || m.taskRecorder.RiskCount == 0 {
				m.taskRecorder.RiskCount = riskTotal
			}
		}
	}
	return cloneSyntaxFlowScanTask(m.taskRecorder)
}

func (m *scanManager) RestoreTask() error {
	// load info
	db := ssadb.GetDB()
	if db == nil {
		return utils.Errorf("Resume SyntaxFlow task by [%s] is failed: database is nil", m.TaskId())
	}
	task, err := schema.GetSyntaxFlowScanTaskById(db, m.TaskId())
	if err != nil {
		return utils.Wrapf(err, "Resume SyntaxFlow task by [%s] is failed", m.TaskId())
	}
	m.taskRecorder = task
	m.setStatus(task.Status)
	// m.programs = strings.Split(task.Programs, schema.SYNTAXFLOWSCAN_PROGRAM_SPLIT)

	// load config
	var config = &Config{}
	log.Errorf("task config : %v", string(task.Config))
	if len(task.Config) == 0 {
		return utils.Errorf("Config is empty")
	}
	if err = json.Unmarshal(task.Config, config); err != nil {
		return utils.Wrapf(err, "Unmarshal SyntaxFlowScan Config: %v", task.Config)
	}

	m.Config.Config = config.Config
	m.taskConfigJSON = nil
	if err != nil {
		return utils.Wrapf(err, "NewConfig from raw config failed")
	}

	// init rule
	if err := m.initByConfig(); err != nil {
		return utils.Wrapf(err, "initByConfig failed")
	}

	// restore process
	m.SetSuccessQuery(task.SuccessQuery)
	m.SetFailedQuery(task.FailedQuery)
	m.SetSkippedQuery(task.SkipQuery)
	log.Errorf("restore task, success: %d; failed: %d; skip: %d", task.SuccessQuery, task.FailedQuery, task.SkipQuery)
	m.SetFinishedQuery(task.SuccessQuery + task.FailedQuery + task.SkipQuery)
	m.setRiskCount(task.RiskCount)
	m.setTotalQuery(task.TotalQuery)
	m.kind = task.Kind
	return nil
}

func (m *scanManager) initByConfig() error {
	config := m.Config
	if config == nil {
		return utils.Errorf("config is nil")
	}

	if len(config.Programs) > 0 {
		if len(config.QueryTargets) == 0 {
			config.Programs, config.QueryTargets = ssaapi.PrepareSyntaxFlowQueryTargets(config.Programs)
		}
	} else if len(config.GetProgramNames()) > 0 {
		for _, name := range config.GetProgramNames() {
			prog, err := ssaapi.FromDatabase(name)
			if err != nil {
				log.Errorf("SyntaxFlow Scan Init Program By Names Failed: SSA Program [%s] not found in database or cache", name)
				continue
			}
			config.Programs = append(config.Programs, prog)
		}
		existingTargets := config.QueryTargets
		config.Programs, config.QueryTargets = ssaapi.PrepareSyntaxFlowQueryTargets(config.Programs)
		if len(existingTargets) > 0 {
			config.QueryTargets = append(existingTargets, config.QueryTargets...)
		}
	} else if config.GetProjectID() != 0 {
		// 前端如果没传programName扫描功能默认选择最新的programName进行扫描
		name, err := yakit.QueryLatestSSAProgramNameByProjectId(consts.GetGormSSAProjectDataBase(), config.GetProjectID())
		if err != nil {
			return utils.Errorf("SyntaxFlow Scan Failed: query latest SSA Program Name by Project ID failed: %s", err)
		}
		prog, err := ssaapi.FromDatabase(name)
		if err != nil {
			log.Errorf("SyntaxFlow Scan Init Program By ProjectId By %d Failed", config.GetProjectID())
		}
		config.Programs = append(config.Programs, prog)
		existingTargets := config.QueryTargets
		config.Programs, config.QueryTargets = ssaapi.PrepareSyntaxFlowQueryTargets(config.Programs)
		if len(existingTargets) > 0 {
			config.QueryTargets = append(existingTargets, config.QueryTargets...)
		}
		// 同步更新 BaseInfo.ProgramNames，确保保存时 programs 字段不为空
		if config.Config != nil {
			config.Config.SetProgramName(name)
		}
	}

	if config.CompiledSource {
		attachCompiledSourceTargets(config)
	}

	// Source query targets never populate BaseInfo.ProgramNames, but task
	// persistence and progress reporting use program names. Keep them aligned
	// so SaveTask does not record an empty program for a completed source scan.
	if len(config.QueryTargets) > 0 && len(config.GetProgramNames()) == 0 {
		names := make([]string, 0, len(config.QueryTargets))
		for _, target := range config.QueryTargets {
			if target == nil {
				continue
			}
			if name := target.GetProgramName(); name != "" {
				names = append(names, name)
			}
		}
		if len(names) > 0 && config.Config != nil {
			config.Config.SetProgramName(names[0])
		}
	}

	setRuleChan := func(filter *ypb.SyntaxFlowRuleFilter) error {
		db := consts.GetGormProfileDatabase()
		db = yakit.FilterSyntaxFlowRule(db, filter)
		db = yakit.ApplySyntaxFlowRuleModeFilter(db, ruleFilterModes(config))
		// Price the rule set from name/mode only. Loading Content or OpCodes
		// here would materialize every rule before the scan starts.
		rows, err := db.Select([]string{"rule_name", "mode"}).Rows()
		if err != nil {
			return utils.Errorf("count rules failed: %s", err)
		}
		costs := make([]ssabudget.RuleCost, 0, 64)
		for rows.Next() {
			var ruleName, mode string
			if err := rows.Scan(&ruleName, &mode); err != nil {
				_ = rows.Close()
				return utils.Errorf("count rules failed: %s", err)
			}
			costs = append(costs, ssabudget.CostForRule(ruleName, mode))
		}
		scanErr := rows.Err()
		_ = rows.Close()
		if scanErr != nil {
			return utils.Errorf("count rules failed: %s", scanErr)
		}
		m.ruleCosts = costs
		m.ruleChan = sfdb.YieldSyntaxFlowRules(db, m.ctx)
		m.rulesCount = int64(len(costs))
		m.kind = schema.SFResultKindScan
		return nil
	}

	// log.Errorf("config: %v", config.Config.GetRuleInput())
	if config.IsTaskLocalRuleInput() {
		parsedRules, libraries, err := config.preparedRuleInputs()
		if err != nil {
			return err
		}
		parsedRules = filterTaskLocalSyntaxFlowRulesByMode(parsedRules, ruleFilterModes(config))
		parsedRules = filterTaskLocalSyntaxFlowRulesByNames(parsedRules, config.SyntaxFlowRule)
		ruleCh := make(chan *schema.SyntaxFlowRule, len(parsedRules))
		for _, rule := range parsedRules {
			ruleCh <- rule
		}
		close(ruleCh)
		m.ruleChan = ruleCh
		m.rulesCount = int64(len(parsedRules))
		m.ruleCosts = ruleCostsFromRules(parsedRules)
		m.kind = ruleInputResultKind(true)
		m.ctx = ssaapi.WithTaskLocalSyntaxFlowRuleLibraries(m.ctx, libraries)
	} else if len(config.GetRuleInput()) != 0 {
		// Nested stages reuse the product scan's parallel preparation.
		rules, _, err := config.preparedRuleInputs()
		if err != nil {
			return err
		}
		rules = filterTaskLocalSyntaxFlowRulesByMode(rules, ruleFilterModes(config))
		ruleCh := make(chan *schema.SyntaxFlowRule, len(rules))
		for _, r := range rules {
			ruleCh <- r
		}
		close(ruleCh)
		m.ruleChan = ruleCh
		m.rulesCount = int64(len(rules))
		m.ruleCosts = ruleCostsFromRules(rules)
		m.kind = ruleInputResultKind(false)
	} else if config.GetRuleFilter() != nil {
		if err := setRuleChan(config.GetRuleFilter()); err != nil {
			return err
		}
	} else {
		if err := setRuleChan(nil); err != nil {
			return err
		}
	}

	programCount := len(config.QueryTargets)
	if programCount == 0 {
		programCount = len(config.Programs)
	}
	log.Infof("rulecount %d ; total query: %v", m.rulesCount, m.rulesCount*int64(programCount))
	m.setTotalQuery(m.rulesCount * int64(programCount))
	return nil
}

func (m *scanManager) TaskId() string {
	return m.taskID
}

func attachCompiledSourceTargets(config *Config) {
	if config == nil || len(config.Programs) == 0 {
		return
	}
	have := map[string]bool{}
	for _, target := range config.QueryTargets {
		if src, ok := target.(*ssaapi.SourceQueryTarget); ok && src != nil {
			have[src.GetProgramName()] = true
		}
	}
	for _, prog := range config.Programs {
		if prog == nil {
			continue
		}
		name := prog.GetProgramName()
		if have[name] {
			continue
		}
		src := ssaapi.NewSourceQueryTargetFromProgram(prog)
		if src == nil || len(src.Paths()) == 0 {
			continue
		}
		config.QueryTargets = append(config.QueryTargets, src)
		have[name] = true
	}
}

// ruleFilterModes returns the caller-set mode filter, or infers one from the
// query targets. A Program is a multi-mode target, so it accepts both the SSA
// and the struct rules; a raw source target only accepts source rules.
func ruleFilterModes(config *Config) []string {
	if config == nil {
		return nil
	}
	if modes := config.GetRuleFilterMode(); len(modes) > 0 {
		return modes
	}
	var source, structMode, ssa bool
	for _, target := range config.QueryTargets {
		switch target.(type) {
		case *ssaapi.SourceQueryTarget:
			source = true
		case *ssaapi.StructQueryTarget:
			structMode = true
		default:
			if target != nil {
				ssa = true
			}
		}
	}
	if len(config.Programs) > 0 {
		// Program.Query dispatches each rule by its own mode and runs a struct
		// rule per compile unit, so a program stage carries both modes.
		ssa = true
		structMode = true
	}
	var modes []string
	if source {
		modes = append(modes, string(schema.SFR_MODE_SOURCE))
	}
	if structMode {
		modes = append(modes, string(schema.SFR_MODE_STRUCT))
	}
	if ssa {
		modes = append(modes, string(schema.SFR_MODE_SSA))
	}
	return modes
}

func (m *scanManager) Stop(runningID string) {
	if m == nil {
		return
	}
	m.cancel()
	m.processMonitor.Close()

	// 在 processMonitor.Close() 之后输出 Scan Summary
	// 此时所有 callback 都已完成，数据是准确的
	enableRulePerf := m.Config.IsEnableRulePerformanceLog()
	m.logScanPerformance(m.scanDuration, enableRulePerf)
}

func (m *scanManager) IsStop() bool {
	select {
	case <-m.ctx.Done():
		return true
	default:
		return false
	}
}

func (m *scanManager) IsPause() bool {
	pause := m.callback.Pause()
	if pause {
		m.setStatus(schema.SYNTAXFLOWSCAN_PAUSED)
	}
	return pause
}

func (m *scanManager) CurrentTaskIndex() int64 {
	return m.GetFinishedQuery()
}

func (m *scanManager) ScanNewTask() error {
	if m.Config == nil {
		return utils.Errorf("Start SyntaxFlow Scan Failed:config is nil")
	}
	if len(m.Config.Programs) == 0 && len(m.Config.QueryTargets) == 0 {
		return utils.Errorf("Start SyntaxFlow Scan Failed:programs is empty")
	}
	return m.StartQuerySF()
}

func (m *scanManager) ResumeTask() error {
	taskIndex := m.CurrentTaskIndex()
	log.Errorf("resume task %s from index %d", m.taskID, taskIndex)
	log.Errorf("total query: %d; finish query: %d", m.GetTotalQuery(), m.GetFinishedQuery())
	m.setStatus(schema.SYNTAXFLOWSCAN_EXECUTING)
	if taskIndex > m.GetTotalQuery() {
		return nil
	}
	return m.StartQuerySF(taskIndex)
}

func (m *scanManager) StatusTask(res ...*ssaapi.SyntaxFlowResult) {
	if m == nil {
		return
	}
	var ret *ssaapi.SyntaxFlowResult = nil
	if len(res) > 0 {
		ret = res[0]
	}
	m.processMonitor.PublishResult(ret)
	m.processMonitor.EmitEvent()
}

// ruleCostsFromRules prices task-local rules without touching their content.
func ruleCostsFromRules(rules []*schema.SyntaxFlowRule) []ssabudget.RuleCost {
	costs := make([]ssabudget.RuleCost, 0, len(rules))
	for _, rule := range rules {
		if rule == nil {
			continue
		}
		// Task-local/raw rules may not carry a database RuleName. Their title
		// still identifies the same rule family, so use it before falling back
		// to the class default.
		name := rule.RuleName
		if name == "" {
			name = rule.Title
		}
		if name == "" {
			name = rule.TitleZh
		}
		costs = append(costs, ssabudget.CostForRule(name, string(rule.Mode)))
	}
	return costs
}
