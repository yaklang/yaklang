package syntaxflow_scan

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils/diagnostics"

	"github.com/yaklang/yaklang/common/schema"
	sfvm "github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssabudget"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const (
	// autoScaleWorkLimitLineThreshold is the source-line threshold at which the
	// CLI default per-rule work limit is auto-scaled. On Hadoop-scale repos
	// (2-3M lines) the 200k budget bails ~21 rules that would otherwise need a
	// larger fanout budget; a 5M-instruction graph is simply more work than the
	// small-project default.
	autoScaleWorkLimitLineThreshold = 500_000
	// maxAutoScaledRuleWorkLimit caps the auto-scale so a pathological rule
	// cannot grow the budget without bound. The per-rule wall-clock budget still
	// applies as the hard backstop.
	maxAutoScaledRuleWorkLimit = 1_000_000
)

// effectiveRuleWorkLimit returns the per-rule work budget for a program. The
// auto-scale applies only when the caller used the CLI default (200k): non-
// default explicit limits (including 0=disabled) are never modified.
func effectiveRuleWorkLimit(configured int64, totalLines int) int64 {
	if configured != ssaconfig.DefaultScanRuleWorkLimit || totalLines < autoScaleWorkLimitLineThreshold {
		return configured
	}
	scaled := configured * (int64(totalLines)/autoScaleWorkLimitLineThreshold + 1)
	if scaled > maxAutoScaledRuleWorkLimit {
		scaled = maxAutoScaledRuleWorkLimit
	}
	return scaled
}

func (m *scanManager) StartQuerySF(startIndex ...int64) (retErr error) {
	scanStart := time.Now()
	defer func() {
		// 记录扫描耗时，但不在这里输出 Scan Summary
		// Scan Summary 应该在 processMonitor.Close() 之后输出，以确保所有 callback 都已完成
		m.scanDuration = time.Since(scanStart)

		if err := recover(); err != nil {
			log.Errorf("error: panic: %v", err)
			utils.PrintCurrentGoroutineRuntimeStack()
			retErr = fmt.Errorf("syntaxflow scan panic: %v", err)
		}
	}()

	var start int64
	if len(startIndex) == 0 {
		start = 0
	} else {
		start = startIndex[0]
	}
	if start > m.processMonitor.TotalQuery.Load() || start < 0 {
		return utils.Errorf("SyntaxFlow scan start with a wrong task index")
	}

	// Initialize before launching rule goroutines; the loader's entries are
	// concurrency-safe, but lazy assignment of the config pointer is not.
	m.Config.rulePreparationState()
	sourceRuntimes, closeSourceRuntimes := m.prepareSourceRuntimes()
	defer closeSourceRuntimes()

	var errs error
	var taskIndex atomic.Int64
	targets := m.Config.QueryTargets
	if len(targets) == 0 {
		for _, prog := range m.Config.Programs {
			if prog != nil {
				targets = append(targets, prog)
			}
		}
	}

	decision := m.resolveScanConcurrency(targets)
	concurrency := decision.Concurrency
	override := m.explicitScanConcurrency()
	if override > 0 {
		log.Infof(
			"[ssa-budget] stage=scan concurrency=%d formula=%d reason=%s override=%d ir=%d lines=%d rules=%d tasks=%d mem_budget=%s heap_budget=%s gomemlimit=%s ir_bytes=%s slot=%s headroom=%.2f policy=%d",
			override, decision.Concurrency, decision.Reason, override,
			decision.IRCount, decision.Lines, len(m.ruleCosts), decision.Tasks,
			utils.ByteSize(uint64(decision.MemoryBytes)), utils.ByteSize(uint64(decision.HeapBudgetBytes)),
			utils.ByteSize(uint64(decision.MemoryLimitBytes)), utils.ByteSize(uint64(decision.IRBytes)),
			utils.ByteSize(uint64(decision.SlotBytes)), decision.Headroom, decision.PolicyVersion,
		)
		concurrency = override
	} else {
		log.Infof(
			"[ssa-budget] stage=scan concurrency=%d reason=%s ir=%d lines=%d rules=%d tasks=%d mem_budget=%s heap_budget=%s gomemlimit=%s ir_bytes=%s slot=%s headroom=%.2f policy=%d",
			decision.Concurrency, decision.Reason,
			decision.IRCount, decision.Lines, len(m.ruleCosts), decision.Tasks,
			utils.ByteSize(uint64(decision.MemoryBytes)), utils.ByteSize(uint64(decision.HeapBudgetBytes)),
			utils.ByteSize(uint64(decision.MemoryLimitBytes)), utils.ByteSize(uint64(decision.IRBytes)),
			utils.ByteSize(uint64(decision.SlotBytes)), decision.Headroom, decision.PolicyVersion,
		)
	}

	swg := utils.NewSizedWaitGroup(concurrency)
	defer swg.Wait()
	for rule := range m.ruleChan {
		if m.IsPause() || m.IsStop() {
			break
		}
		for _, target := range targets {
			if m.IsPause() || m.IsStop() {
				break
			}

			taskIndex.Add(1)
			if taskIndex.Load() <= start {
				continue
			}
			// Mode and language mismatches are known before the rule starts. Count
			// them in the same task index, but do not spend a worker or a task-row
			// write on each one. The scan's terminal SaveTask persists the totals.
			if reason, skip := m.deterministicRuleSkip(rule, target); skip {
				m.skipRule(queryTargetName(target), rule.RuleName, reason)
				continue
			}

			swg.Add()
			go func(rule *schema.SyntaxFlowRule, target ssaapi.SyntaxFlowQueryInstance) {
				// Done runs last, so Wait cannot return while this snapshot is still
				// being queued. The scan boundary then flushes a newer snapshot.
				defer swg.Done()
				defer m.queueTaskSnapshot()
				if utils.IsNil(target) {
					log.Errorf("SyntaxFlow Scan Failed:the query target is nil")
					return
				}
				var options []ssaapi.QueryOption
				if rule.IsSourceMode() && sourceRuntimes[target] != nil {
					options = append(options, ssaapi.QueryWithSourceScanRuntime(sourceRuntimes[target]))
				}
				m.Query(rule, target, options...)
			}(rule, target)
		}
	}
	swg.Wait()
	for _, runtime := range sourceRuntimes {
		if err := runtime.Wait(m.ctx); err != nil {
			errs = errors.Join(errs, err)
		}
	}
	return errs
}

func queryTargetName(target ssaapi.SyntaxFlowQueryInstance) string {
	if target == nil {
		return ""
	}
	return target.GetProgramName()
}

func (m *scanManager) skipRule(program, rule, reason string) {
	m.markRuleSkipped()
	log.Infof("[code-scan-rule] program=%q rule=%q status=skipped duration=0s duration_ms=0 reason=%q", program, rule, reason)
	if m.processMonitor == nil {
		return
	}
	m.processMonitor.UpdateRuleSkipped(program, rule, reason)
	m.processMonitor.EmitEvent()
}

// ruleMatchesQueryTarget decides whether a rule runs on a target on its own.
// A Program is a multi-mode target (its Query dispatches by the rule mode), so
// it accepts every mode; the single-mode targets accept only their own mode,
// and an SSA rule never runs on a raw source target.
func ruleMatchesQueryTarget(rule *schema.SyntaxFlowRule, target ssaapi.SyntaxFlowQueryInstance) bool {
	if rule == nil || target == nil {
		return false
	}
	if _, ok := target.(*ssaapi.Program); ok {
		return true
	}
	switch schema.ValidRuleMode(rule.Mode) {
	case schema.SFR_MODE_SOURCE:
		_, ok := target.(*ssaapi.SourceQueryTarget)
		return ok
	case schema.SFR_MODE_STRUCT:
		_, ok := target.(*ssaapi.StructQueryTarget)
		return ok
	default:
		if _, ok := target.(*ssaapi.SourceQueryTarget); ok {
			return false
		}
		if _, ok := target.(*ssaapi.StructQueryTarget); ok {
			return false
		}
		return true
	}
}

func (m *scanManager) deterministicRuleSkip(rule *schema.SyntaxFlowRule, target ssaapi.SyntaxFlowQueryInstance) (string, bool) {
	var sourceLanguage ssaconfig.Language
	if !m.Config.allLanguages {
		sourceLanguage = m.Config.GetLanguage()
	}
	return deterministicRuleSkip(m.Config.GetScanIgnoreLanguage(), sourceLanguage, m.selectedRuleLanguages(), rule, target)
}

// selectedRuleLanguages is the language allowlist named by the scan's rule
// filter. It lets an explicit C/C++ group selection run those rules regardless
// of the compiled program's own language.
func (m *scanManager) selectedRuleLanguages() map[ssaconfig.Language]struct{} {
	if m == nil || m.Config == nil {
		return nil
	}
	// Stage pruning can replace the DB filter with a list of rule IDs.
	if prep := m.Config.rulePreparation; prep != nil && prep.project != nil {
		return prep.project.GetRuleFilterLanguageSet()
	}
	return m.Config.GetRuleFilterLanguageSet()
}

// deterministicRuleSkip reports mismatches that do not depend on other rules
// having already run. Struct-already-ran stays in Query so a rule can observe
// work finished by an earlier worker.
func deterministicRuleSkip(ignoreLanguage bool, sourceLanguage ssaconfig.Language, selected map[ssaconfig.Language]struct{}, rule *schema.SyntaxFlowRule, target ssaapi.SyntaxFlowQueryInstance) (string, bool) {
	if rule == nil || target == nil {
		return "", false
	}
	if !ruleMatchesQueryTarget(rule, target) {
		return "skipped: target-mode mismatch", true
	}
	language := target.GetLanguage()
	var allowed map[ssaconfig.Language]struct{}
	if rule.IsSourceMode() {
		language = sourceLanguage
	} else {
		allowed = ruleLanguageAllowlist(selected, language)
	}
	if !scanRuleMatchesLanguage(rule.Language, language, allowed, ignoreLanguage) {
		return "skipped: language mismatch", true
	}
	return "", false
}

// ruleLanguageAllowlist is the explicit rule-filter selection when it named a
// language. Otherwise it is the target frontend's declared rule languages
// (C++ declares C), which is what makes the C/C++ split work without a filter.
func ruleLanguageAllowlist(selected map[ssaconfig.Language]struct{}, target ssaconfig.Language) map[ssaconfig.Language]struct{} {
	if len(selected) > 0 {
		return selected
	}
	return ssaapi.RuleLanguagesFor(target)
}

func (m *scanManager) Query(rule *schema.SyntaxFlowRule, target ssaapi.SyntaxFlowQueryInstance, queryOptions ...ssaapi.QueryOption) {
	targetName := queryTargetName(target)
	if reason, skip := m.deterministicRuleSkip(rule, target); skip {
		m.skipRule(targetName, rule.RuleName, reason)
		return
	}
	if rule.IsStructMode() {
		if prog, ok := target.(*ssaapi.Program); ok && prog.StructRulesAlreadyRan(rule) {
			m.skipRule(targetName, rule.RuleName, "skipped: struct already ran")
			return
		}
	}

	// 检查是否启用规则级别的详细性能监控
	enableRulePerf := m.Config.IsEnableRulePerformanceLog()

	// Per-rule wall-clock budget: derive a deadline context so a pathological
	// rule (e.g. dataflow(include=...) matching tens of thousands of sources on
	// a large project) is bailed at the budget instead of hanging the scan. The
	// deadline propagates via QueryWithContext -> OperationConfig.ctx ->
	// AnalyalyzeContext, which checks ctx.Done() at every recursive dataflow
	// step (analyze_context.go). 0 means no budget (legacy behavior).
	ruleTimeout := m.Config.GetScanRuleTimeout()
	ruleCtx := m.ctx
	if ruleTimeout > 0 {
		var cancelTimeout context.CancelFunc
		ruleCtx, cancelTimeout = context.WithTimeout(ruleCtx, ruleTimeout)
		defer cancelTimeout()
	}

	// Per-rule total-work budget: bounds cumulative fanout work (per
	// <typeName>/<getReturns>/.../dataflow source element) across the rule's
	// opcodes so a heavy rule bails at N operations instead of doing tens of
	// millions of per-element MergeAnchor(Clone)+AppendPredecessor ops that hang
	// for hours even within the wall-clock budget. Exceeding it cancels ruleCtx
	// so the existing ctx-bail path surfaces partial results. Zero disables the
	// rule work cap while preserving usage telemetry and optional library caps.
	baseWorkLimit := max(int64(0), m.Config.GetScanRuleWorkLimit())
	totalLines := 0
	if lineCounter, ok := target.(interface{ TotalLines() int }); ok {
		totalLines = lineCounter.TotalLines()
	}
	workLimit := effectiveRuleWorkLimit(baseWorkLimit, totalLines)
	if workLimit != baseWorkLimit {
		if _, loaded := m.autoScaleLogged.LoadOrStore(targetName, struct{}{}); !loaded {
			log.Infof("rule work limit auto-scaled for program %s: %d -> %d (source lines=%d)",
				targetName, baseWorkLimit, workLimit, totalLines)
		}
	}
	ruleCtx, cancelWork := context.WithCancelCause(ruleCtx)
	defer cancelWork(nil)
	workBudget := sfvm.NewScanWorkBudget(workLimit, m.Config.GetScanIncludeWorkLimit(), func() { cancelWork(sfvm.ErrRuleWorkLimitExceeded) })

	// 将查询逻辑包装到函数中
	ruleStartedAt := time.Now()
	f := func() error {
		var ruleRecorder *diagnostics.Recorder
		option := []ssaapi.QueryOption{}
		option = append(option,
			ssaapi.QueryWithSSAConfig(m.Config.Config),
			ssaapi.QueryWithRuleLoader(&m.Config.rulePreparationState().loader),
			ssaapi.QueryWithContext(ruleCtx),
			ssaapi.QueryWithTaskID(m.taskID),
			ssaapi.QueryWithProcessCallback(func(f float64, info string) {
				m.processMonitor.UpdateRuleStatus(targetName, rule.RuleName, f, info)
			}),
			ssaapi.QueryWithSourceResultCallback(func(batch *ssaapi.SyntaxFlowResult) {
				// The monitor dispatches result callbacks for both source batches and completed queries.
				m.processMonitor.PublishResult(batch)
			}),
			ssaapi.QueryWithProjectId(m.Config.GetProjectID()),
		)
		option = append(option, queryOptions...)
		if m.Config != nil && m.Config.scanRuntime != nil {
			rt := m.Config.scanRuntime
			option = append(option, ssaapi.QueryWithOnRisk(func(risk *schema.SSARisk, audits ...func(*gorm.DB) error) {
				rt.SubmitRisk(risk, audits...)
			}))
		}
		option = append(option, ssaapi.QueryWithWorkBudget(workBudget))
		if m.Config != nil && (m.Config.GetSyntaxFlowMemory() ||
			m.Config.GetSyntaxFlowResultKind() == ssaconfig.SFResultSaveMemory) {
			option = append(option, ssaapi.QueryWithMemory())
		} else {
			option = append(option, ssaapi.QueryWithSave(m.kind))
		}
		if enableRulePerf {
			ruleRecorder = diagnostics.NewRecorder()
			option = append(option, ssaapi.QueryWithRuleDiagnosticsRecorder(ruleRecorder))
		}

		// QueryTargets already selected Program or ProgramOverLay — no overlay branch.
		res, err := target.SyntaxFlowRule(rule, option...)

		// Detect a per-rule budget bail. A parent scan cancellation is not a
		// rule-timeout event, so check the cancellation cause instead of treating
		// every non-nil ruleCtx.Err() as a timeout.
		bailedByWork := workBudget.Exceeded() || errors.Is(context.Cause(ruleCtx), sfvm.ErrRuleWorkLimitExceeded) ||
			(errors.Is(err, sfvm.ErrRuleWorkLimitExceeded) && !workBudget.IncludeTruncated())
		bailedByTimeout := ruleTimeout > 0 && errors.Is(context.Cause(ruleCtx), context.DeadlineExceeded)
		bailedByBudget := bailedByWork || bailedByTimeout
		bailReason := ""
		switch {
		case bailedByWork:
			bailReason = fmt.Sprintf("work-limit=%d visited=%d", workLimit, workBudget.Visited())
		case bailedByTimeout:
			bailReason = fmt.Sprintf("rule-timeout=%s", ruleTimeout)
		}

		if bailedByBudget {
			if res != nil {
				m.StatusTask(res)
			}
			// The rule stopped at its budget and kept the findings it already
			// produced. That is still a finished rule: marking it failed makes
			// a scan that found results look like it did not run.
			m.markRuleSuccess()
			log.Warnf("rule %s on program %s hit per-rule budget (%s), returned partial results",
				rule.RuleName, targetName, bailReason)
			m.processMonitor.UpdateRuleStatus(targetName, rule.RuleName, 1,
				fmt.Sprintf("partial result: per-rule budget (%s)", bailReason))
			m.callback.Error(m.taskID, m.getStatus(), "program %s exc rule %s hit per-rule budget (%s), bailed",
				targetName, rule.RuleName, bailReason)
		} else if err == nil {
			m.StatusTask(res)
			m.markRuleSuccess()
			// A finished rule must enter the process monitor's status table.
			// Fast rules never fire an in-flight progress callback, so without
			// this terminal update they stay invisible to every rule-detail
			// snapshot (only the finished counter moves).
			m.processMonitor.UpdateRuleStatus(targetName, rule.RuleName, 1, "")
		} else {
			m.processMonitor.UpdateRuleError(targetName, rule.RuleName, err)
			m.StatusTask(nil)
			m.markRuleFailed()
			m.errorCallback("program %s exc rule %s failed: %s",
				targetName, rule.RuleName, err)
		}

		resultStatus := "success"
		switch {
		case bailedByBudget:
			resultStatus = "partial"
		case err != nil:
			resultStatus = "failed"
		case workBudget.IncludeTruncated():
			resultStatus = "partial"
		}
		var riskCount int64
		if res != nil {
			riskCount = int64(res.RiskCount())
		}
		errorMessage := ""
		if err != nil {
			errorMessage = err.Error()
		} else if bailedByBudget {
			errorMessage = bailReason
		}
		ruleDuration := time.Since(ruleStartedAt)
		log.Infof("[code-scan-rule] program=%q rule=%q status=%s duration=%s duration_ms=%d risks=%d work_limit=%d work_visited=%d error=%q include_work_limit=%d include_work_visited=%d include_cold=%d include_hits=%d include_truncated=%t",
			targetName, rule.RuleName, resultStatus, ruleDuration, ruleDuration.Milliseconds(), riskCount,
			workLimit, workBudget.Visited(), errorMessage, workBudget.IncludeWorkLimit(), workBudget.IncludeWorkVisited(),
			workBudget.IncludeColdCount(), workBudget.IncludeCacheHits(), workBudget.IncludeTruncated())

		if enableRulePerf && ruleRecorder != nil {
			snapshots := ruleRecorder.Snapshot()
			if len(snapshots) > 0 {
				log.Info("========================================")
				log.Infof("Rule Performance: %s", rule.RuleName)
				log.Info("========================================")
				for i := range snapshots {
					log.Info(snapshots[i].String())
				}
				log.Info("========================================")
			} else {
				log.Debugf("Rule Performance: %s - no performance data recorded", rule.RuleName)
			}
		}

		// Explicit cleanup: release rule-local references to help GC reclaim
		// SyntaxFlowResult, recorder, and work budget immediately after the
		// rule completes (success, failure, or budget bail). This is defensive
		// nil'ing — the variables would go out of scope when f() returns, but
		// explicit nil'ing helps the GC reclaim large result objects before
		// the next rule starts allocating.
		res = nil
		ruleRecorder = nil
		workBudget = nil

		// Release this rule's analysis-local accumulators before the next rule
		// reuses the program. ResetInterRuleState is a no-op unless the cache
		// exceeds its threshold (heavy rules), so small rules keep DB-read reuse
		// while heavy rules' Values don't carry Predecessors/anchorBits into the
		// next rule and don't bloat retained memory. See Program.ResetInterRuleState.
		if resetter, ok := target.(interface{ ResetInterRuleState() }); ok {
			resetter.ResetInterRuleState()
		}
		return nil
	}

	// 根据配置决定是否记录规则级别的详细性能
	if enableRulePerf && m.ruleProfiler != nil {
		// 构建 profile 名称：只使用规则名
		profileName := rule.RuleName
		m.ruleProfiler.Track(profileName, f)
	} else {
		// 不启用性能监控时，直接执行
		f()
	}
}

func (m *scanManager) notifyResult(res *ssaapi.SyntaxFlowResult) {
	// Risks reach the report through the scan callback. This only keeps the
	// stage metrics and the caller's result callback.
	m.processMonitor.RiskCount.Add(int64(res.RiskCount()))
	if m.Config.resultCallback != nil {
		m.Config.resultCallback(&ScanResult{
			TaskID: m.taskID,
			Status: m.getStatus(),
			Result: res,
		})
	}
}

// notifyCompletion publishes the final status after the task and its results
// are available to clients.
func (m *scanManager) notifyCompletion() {
	if m == nil || m.Config == nil || m.Config.resultCallback == nil {
		return
	}
	m.Config.resultCallback(&ScanResult{
		TaskID: m.taskID,
		Status: m.getStatus(),
	})
}

// saveReport writes the findings collected so far.
//
// Risks arrive through ApplyRiskUpdate as the scan accepts them, so the
// document is already current here. Saving at each stage boundary keeps a
// complete snapshot even when a later stage fails. The report rewrites its
// output, so the final save (see ScanProject) supersedes the intermediate ones.
func (m *scanManager) saveReport() {
	if m == nil || m.Config == nil || m.Config.Reporter == nil {
		return
	}
	if err := m.Config.Reporter.Save(); err != nil {
		log.Errorf("save report failed: %v", err)
	}
}

func (m *scanManager) errorCallback(format string, a ...interface{}) {
	m.callback.Error(m.taskID, m.getStatus(), format, a...)
	log.Errorf(format, a...)
}

// logScanPerformance 记录扫描性能统计报告
func (m *scanManager) logScanPerformance(totalDuration time.Duration, enableRulePerf bool) {
	// 使用 log.Info 确保性能日志总是输出
	log.Info("=== Scan Total ===")
	log.Infof("Time: %v", totalDuration)
	log.Info("==================")
	if os.Getenv("YAK_SSA_FAST_MATCH_DEBUG") != "" {
		hits, fallbacks := ssaapi.FastPathMatchStats()
		log.Infof("fast-path match stats: hits=%d fallbacks=%d", hits, fallbacks)
	}

	if enableRulePerf && m.ruleProfiler != nil {
		snapshots := m.ruleProfiler.Snapshot()
		if len(snapshots) > 0 {
			// 生成并输出性能汇总表格
			table := diagnostics.FormatPerformanceTable("Scan Performance Summary", snapshots)
			log.Info("\n" + table)
		} else {
			log.Infof("Rule Performance (scan): no data recorded")
		}
	}
	// 总是输出扫描汇总表格
	summaryData := map[string]string{
		"Total Scan Time": totalDuration.String(),
		"Total Rules":     fmt.Sprintf("%d", m.processMonitor.TotalQuery.Load()),
		"Success Rules":   fmt.Sprintf("%d", m.processMonitor.SuccessQuery.Load()),
		"Failed Rules":    fmt.Sprintf("%d", m.processMonitor.FailedQuery.Load()),
		"Risk Count":      fmt.Sprintf("%d", m.processMonitor.RiskCount.Load()),
	}
	table := diagnostics.FormatSimpleTable("Scan Summary", summaryData)
	log.Info("\n" + table)
}

// irCounter is implemented by compiled programs and overlays. It stays a local
// optional interface so stub targets and older implementations keep compiling.
type irCounter interface {
	IRCount() int
}

type lineCounter interface {
	TotalLines() int
}

// irEstimator is implemented by compiled programs and overlays. It returns a
// per-target IR estimate (lines×language density) when the exact cache is gone,
// so one small target with a count cannot hide a large database-loaded target.
type irEstimator interface {
	EstimatedIRCount() int
}

// resolveScanConcurrency sums project size across every target and prices the
// rule set once. The result is a scalar worker count; it deliberately does not
// sample runtime memory.
func (m *scanManager) resolveScanConcurrency(targets []ssaapi.SyntaxFlowQueryInstance) ssabudget.Decision {
	return ssabudget.Resolve(ssabudget.Current(), m.scanWorkload(targets))
}

// scanWorkload aggregates project size and rule cost. Tests call it directly
// with a deterministic machine instead of depending on host memory.
func (m *scanManager) scanWorkload(targets []ssaapi.SyntaxFlowQueryInstance) ssabudget.Workload {
	workload := ssabudget.Workload{
		Stage: ssabudget.StageScan,
		Rules: m.ruleCosts,
	}
	if m.processMonitor != nil {
		workload.TaskCount = int(m.processMonitor.TotalQuery.Load())
	}
	if workload.TaskCount <= 0 && m.rulesCount > 0 {
		workload.TaskCount = int(m.rulesCount) * len(targets)
	}
	for _, target := range targets {
		if utils.IsNil(target) {
			continue
		}
		if estimator, ok := target.(irEstimator); ok {
			// Impute per target, using that target's own language, before
			// summing. Source-only targets do not implement this interface and
			// therefore never reserve resident IR.
			workload.IRCount += int64(estimator.EstimatedIRCount())
			if counter, ok := target.(lineCounter); ok {
				workload.Lines += int64(counter.TotalLines())
			}
		} else if counter, ok := target.(irCounter); ok {
			workload.IRCount += int64(counter.IRCount())
		}
		if workload.Language == "" {
			workload.Language = string(target.GetLanguage())
		}
	}
	if workload.Language == "" && m.Config != nil && m.Config.Config != nil {
		workload.Language = string(m.Config.GetLanguage())
	}
	return workload
}

// explicitScanConcurrency returns a caller override. Precedence is the explicit
// config value, then YAK_SSA_SCAN_CONCURRENCY; zero means "use the formula".
func (m *scanManager) explicitScanConcurrency() int {
	if m.Config != nil && m.Config.Config != nil && m.Config.HasScanConcurrency() {
		return int(m.Config.GetScanConcurrency())
	}
	raw := strings.TrimSpace(os.Getenv("YAK_SSA_SCAN_CONCURRENCY"))
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		log.Warnf("ignore invalid YAK_SSA_SCAN_CONCURRENCY=%q", raw)
		return 0
	}
	return n
}
