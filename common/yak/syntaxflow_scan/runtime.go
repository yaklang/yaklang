package syntaxflow_scan

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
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
	"github.com/yaklang/yaklang/common/utils/memorybudget"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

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

	// Keep the Go GC goal below the cgroup/host capacity for the whole scan.
	// Without this, GOGC=100 can let the heap goal grow past the cgroup limit
	// and the kernel OOM-kills the process before the guard can react.
	releaseMemoryLimit := acquireScanMemoryLimit()
	defer releaseMemoryLimit()

	// Initialize before launching rule goroutines; the loader's entries are
	// concurrency-safe, but lazy assignment of the config pointer is not.
	m.Config.rulePreparationState()
	sourceRuntimes, closeSourceRuntimes := m.prepareSourceRuntimes()
	defer closeSourceRuntimes()

	// Runtime memory feedback: sample managed memory plus cgroup working set
	// while rules run, reclaim recomputable caches at the warning mark, cancel
	// the oldest active rule after confirmed critical pressure, and escalate to
	// cancelling every active rule and stopping admission if memory stays
	// critical.
	m.memoryGuard = scanMemoryGuardFactory()
	if m.memoryGuard != nil {
		m.memoryGuard.Start()
		defer m.memoryGuard.Stop()
	}

	var errs error
	var taskIndex atomic.Int64
	// An explicit concurrency always wins. Otherwise the pool is sized from a
	// memory budget instead of a constant: a rule keeps its own visited set and
	// anchors, and the marginal cost of one more lane is measurable, so the
	// budget decides how many lanes fit next to the live IR graph.
	var concurrency int
	if m.Config.HasScanConcurrency() {
		concurrency = int(m.Config.GetScanConcurrency())
	} else {
		concurrency = adaptiveScanConcurrency()
	}
	swg := utils.NewSizedWaitGroup(concurrency)
	defer swg.Wait()
dispatchLoop:
	for rule := range m.ruleChan {
		if m.IsPause() || m.IsStop() || m.memoryGuard.Escalated() {
			break
		}
		targets := m.Config.QueryTargets
		if len(targets) == 0 {
			for _, prog := range m.Config.Programs {
				if prog != nil {
					targets = append(targets, prog)
				}
			}
		}
		for _, target := range targets {
			if m.IsPause() || m.IsStop() || m.memoryGuard.Escalated() {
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
			// Add may block behind a full pool. If the guard escalates while
			// this goroutine waits, an active rule exits and frees the slot;
			// without this re-check the queued rule would start after
			// escalation and escape the guard's one-shot cancel path.
			if m.IsPause() || m.IsStop() || m.memoryGuard.Escalated() {
				swg.Done()
				break dispatchLoop
			}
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
	// so the existing ctx-bail path surfaces partial results. Zero (the default)
	// keeps the scan complete; a positive value is an explicit opt-in cap and
	// its partial results are counted as such.
	workLimit := max(int64(0), m.Config.GetScanRuleWorkLimit())
	ruleCtx, cancelWork := context.WithCancelCause(ruleCtx)
	defer cancelWork(nil)
	workBudget := sfvm.NewScanWorkBudget(workLimit, m.Config.GetScanIncludeWorkLimit(), func() { cancelWork(sfvm.ErrRuleWorkLimitExceeded) })
	if m.memoryGuard != nil {
		untrackRule := m.memoryGuard.Track(cancelWork, targetName, rule.RuleName)
		defer untrackRule()
	}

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
		bailedByMemory := errors.Is(context.Cause(ruleCtx), errScanMemoryPressure)
		bailedByWork := workBudget.Exceeded() || errors.Is(context.Cause(ruleCtx), sfvm.ErrRuleWorkLimitExceeded) ||
			(errors.Is(err, sfvm.ErrRuleWorkLimitExceeded) && !workBudget.IncludeTruncated())
		bailedByTimeout := ruleTimeout > 0 && errors.Is(context.Cause(ruleCtx), context.DeadlineExceeded)
		bailedByBudget := bailedByWork || bailedByTimeout || bailedByMemory
		bailReason := ""
		switch {
		case bailedByMemory:
			bailReason = "memory-pressure"
		case bailedByWork:
			bailReason = fmt.Sprintf("work-limit=%d visited=%d", workLimit, workBudget.Visited())
		case bailedByTimeout:
			bailReason = fmt.Sprintf("rule-timeout=%s", ruleTimeout)
		}
		includeTruncated := workBudget.IncludeTruncated()
		// A budget/memory bail or a truncated include keeps its findings but
		// did not cover the complete input. Count it as partial, never as a
		// complete success: SuccessQuery must mean full coverage.
		isPartial := bailedByBudget || (err == nil && includeTruncated)
		if isPartial && bailReason == "" {
			bailReason = "include-work-limit truncated"
		}

		if isPartial {
			if res != nil {
				m.StatusTask(res)
			}
			m.markRulePartial()
			m.processMonitor.UpdateRulePartial(targetName, rule.RuleName, bailReason)
			if res == nil {
				m.processMonitor.EmitEvent()
			}
			if bailedByBudget {
				m.callback.Error(m.taskID, m.getStatus(), "program %s exc rule %s hit per-rule budget (%s), bailed",
					targetName, rule.RuleName, bailReason)
			}
			log.Warnf("rule %s on program %s returned partial results (%s); kept findings, coverage incomplete",
				rule.RuleName, targetName, bailReason)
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
		case isPartial:
			resultStatus = "partial"
		case err != nil:
			resultStatus = "failed"
		}
		var riskCount int64
		if res != nil {
			riskCount = int64(res.RiskCount())
		}
		errorMessage := ""
		if isPartial {
			errorMessage = bailReason
		} else if err != nil {
			errorMessage = err.Error()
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
	summaryData := m.scanSummaryData(totalDuration)
	table := diagnostics.FormatSimpleTable("Scan Summary", summaryData)
	log.Info("\n" + table)
	if partial := m.processMonitor.PartialQuery.Load(); partial > 0 {
		log.Warnf("INCOMPLETE SCAN: %d of %d rules returned partial results; findings are incomplete",
			partial, m.processMonitor.TotalQuery.Load())
	}
}

func (m *scanManager) scanSummaryData(totalDuration time.Duration) map[string]string {
	return map[string]string{
		"Total Scan Time": totalDuration.String(),
		"Total Rules":     fmt.Sprintf("%d", m.processMonitor.TotalQuery.Load()),
		"Success Rules":   fmt.Sprintf("%d", m.processMonitor.SuccessQuery.Load()),
		"Partial Rules":   fmt.Sprintf("%d", m.processMonitor.PartialQuery.Load()),
		"Failed Rules":    fmt.Sprintf("%d", m.processMonitor.FailedQuery.Load()),
		"Skipped Rules":   fmt.Sprintf("%d", m.processMonitor.SkippedQuery.Load()),
		"Risk Count":      fmt.Sprintf("%d", m.processMonitor.RiskCount.Load()),
	}
}

// The rule worker pool is sized from memory. The two constants come from a
// serial analyze run on ekp (4,559,444 IR rows; see
// /mnt/data/work/scan-memory-route-a/VERIFY.md): one extra concurrent rule adds
// 189 MiB of RSS at p95, and the heaviest dataflow rule observed took 1.6 GiB,
// so the pool keeps one heavy-rule reserve on top of the lanes.
const (
	scanMemoryBudgetDefault     = int64(12) << 30
	scanRuleWorkingSetDefault   = int64(192) << 20
	scanRuleHeavyReserveDefault = int64(1536) << 20
)

// adaptiveScanConcurrency returns how many rules may run at once within the
// memory budget. Budget, per-lane working set and heavy-rule reserve are
// overridable so an operator can retune without a rebuild:
//
//	YAK_SCAN_MEMORY_BUDGET=12GiB
//	YAK_SCAN_RULE_WORKING_SET_MB=192
//	YAK_SCAN_RULE_RESERVE_MB=1536
func adaptiveScanConcurrency() int {
	cores := runtime.GOMAXPROCS(0)
	if cores < 1 {
		cores = 1
	}
	budget := scanMemoryBudgetDefault
	if usable := memorybudget.Usable(); usable > 0 {
		budget = usable
	}
	if raw := strings.TrimSpace(os.Getenv("YAK_SCAN_MEMORY_BUDGET")); raw != "" {
		if parsed, err := utils.ToBytes(raw); err == nil && parsed > 0 {
			budget = int64(parsed)
		}
	}
	lane := envMegabytes("YAK_SCAN_RULE_WORKING_SET_MB", scanRuleWorkingSetDefault)
	reserve := envMegabytes("YAK_SCAN_RULE_RESERVE_MB", scanRuleHeavyReserveDefault)

	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	live := int64(stats.HeapAlloc)
	workers := 1
	if usable := budget - live - reserve; usable > 0 && lane > 0 {
		workers = int(usable / lane)
	}
	if workers < 1 {
		workers = 1
	}
	if workers > cores {
		workers = cores
	}
	log.Infof("[code-scan] rule concurrency=%d (budget=%dMiB live-heap=%dMiB lane=%dMiB reserve=%dMiB cores=%d)",
		workers, budget>>20, live>>20, lane>>20, reserve>>20, cores)
	return workers
}

func envMegabytes(name string, fallback int64) int64 {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value <= 0 {
		return fallback
	}
	return value << 20
}
