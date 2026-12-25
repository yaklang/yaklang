package syntaxflow_scan

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils/omap"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
)

type RuleProcessCallback func(progress float64, info *RuleProcessInfoList)

type processMonitor struct {
	ctx      context.Context
	Status   *omap.OrderedMap[string, *RuleProcessInfo] `json:"status"`
	statusMu sync.Mutex

	// query execute
	FailedQuery  atomic.Int64 // query failed
	SkippedQuery atomic.Int64 // language not match, skip this rule
	SuccessQuery atomic.Int64 // complete rules only
	// PartialQuery counts finished rules that returned findings from a truncated
	// or memory-interrupted run. A partial rule is deliberately not counted as
	// a success, so SuccessQuery always means complete coverage.
	PartialQuery  atomic.Int64
	FinishedQuery atomic.Int64 // total finished queries (success + partial + failed + skip)
	RiskCount     atomic.Int64 // total risk found
	// query process
	TotalQuery atomic.Int64

	processCallBack RuleProcessCallback
	resultCallback  RuleResultCallback
	monitorTTL      time.Duration
	eventMu         sync.Mutex // orders snapshots with their publication
	eventCh         chan *RuleProcessInfoList
	resultCh        chan *ssaapi.SyntaxFlowResult
	waitGroup       sync.WaitGroup
	closed          atomic.Bool
	eventWithRule   bool
	taskStatus      func() string
}

type RuleResultCallback func(*ssaapi.SyntaxFlowResult)

type RuleProcessInfoList struct {
	taskStatus    string
	Progress      float64            `json:"progress"`
	Time          int64              `json:"time"`
	Rules         []*RuleProcessInfo `json:"rules"`
	FailedQuery   int64              `json:"failed_query"`
	SkippedQuery  int64              `json:"skipped_query"`
	SuccessQuery  int64              `json:"success_query"`
	PartialQuery  int64              `json:"partial_query"`
	FinishedQuery int64              `json:"finished_query"`
	TotalQuery    int64              `json:"total_query"`
	RiskCount     int64              `json:"risk_count"`
	// Compile-scale / source-size fields. Collect and review stages carry
	// these so the platform can show 代码行 / 文件 / 体积 without a chained
	// compile job.
	TotalFiles      int64 `json:"total_files,omitempty"`
	HandlerFiles    int64 `json:"handler_files,omitempty"`
	PrehandlerFiles int64 `json:"prehandler_files,omitempty"`
	TotalBytes      int64 `json:"total_bytes,omitempty"`
	TotalLines      int64 `json:"total_lines,omitempty"`
}

type RuleProcessInfo struct {
	// rule running identity
	RuleName    string `json:"rule_name"`
	ProgramName string `json:"program_name"`

	// time info `json:"rule_name"`
	StartTime  int64 `json:"start_time"`
	UpdateTime int64 `json:"update_time"`
	EndTime    int64 `json:"end_time"`

	// rule Progress `json:""`
	Progress float64 `json:"progress"`
	Info     string  `json:"info"`

	// running status `json:""`
	Finished      bool   `json:"finished"`
	Skipped       bool   `json:"skipped"`
	Partial       bool   `json:"partial,omitempty"`
	PartialReason string `json:"partial_reason,omitempty"`
	Error         error  `json:"error"`
	RiskCount     int64  `json:"risk_count"`

	Report bool `json:"-"`
}

func (r *RuleProcessInfo) String() string {
	// json  marshal
	raw, _ := json.Marshal(r)
	return string(raw)
}

func (r RuleProcessInfoList) String() string {
	// json  marshal
	raw, _ := json.MarshalIndent(r, "", "  ")
	return string(raw)
}

func (r *RuleProcessInfo) Key() string {
	return r.RuleName + "@" + r.ProgramName
}

func (pm *processMonitor) Close() {
	if !pm.closed.CompareAndSwap(false, true) {
		// log.Errorf("process monitor closed wait swap fail!!!!")
		pm.waitGroup.Wait()
		return
	}

	log.Infof("process monitor closed wait !!!!")
	pm.eventMu.Lock()
	close(pm.eventCh)
	pm.eventMu.Unlock()
	close(pm.resultCh)
	pm.waitGroup.Wait()
}

func newProcessMonitor(ctx context.Context, ttl time.Duration, callback RuleProcessCallback, resultCallback RuleResultCallback, eventWithRule bool) *processMonitor {
	pm := &processMonitor{
		ctx:             ctx,
		Status:          omap.NewEmptyOrderedMap[string, *RuleProcessInfo](),
		processCallBack: callback,
		resultCallback:  resultCallback,
		monitorTTL:      ttl,
		eventCh:         make(chan *RuleProcessInfoList, 128),
		resultCh:        make(chan *ssaapi.SyntaxFlowResult, 128),
		eventWithRule:   eventWithRule,
	}
	return pm
}
func (pm *processMonitor) StartMonitor() {
	pm.Status = omap.NewEmptyOrderedMap[string, *RuleProcessInfo]()
	pm.eventCh = make(chan *RuleProcessInfoList, 128)
	pm.resultCh = make(chan *ssaapi.SyntaxFlowResult, 128)
	pm.closed.Store(false)

	pm.waitGroup = sync.WaitGroup{}
	pm.waitGroup.Add(1)
	go func() {
		defer pm.waitGroup.Done()
		ticker := time.NewTicker(pm.monitorTTL)
		defer ticker.Stop()

		defer pm.reportProcess(true) // final event
		defer pm.drainResults()
		defer pm.drainProgress()

		for {
			select {
			case <-pm.ctx.Done():
				return
			case snapshot, ok := <-pm.eventCh:
				if !ok {
					return
				}
				pm.reportSnapshot(snapshot)
			case res, ok := <-pm.resultCh:
				if !ok {
					return
				}
				pm.handleResult(res)
			case <-ticker.C:
				pm.reportProcess(true)
			}
		}
	}()
}

func (pm *processMonitor) handleResult(res *ssaapi.SyntaxFlowResult) {
	if res == nil {
		return
	}
	if pm.resultCallback != nil {
		// log.Errorf("call resultCallback")
		pm.resultCallback(res)
	}
}

func (pm *processMonitor) drainResults() {
	for pm.resultCh != nil {
		select {
		case res, ok := <-pm.resultCh:
			if !ok {
				pm.resultCh = nil
				return
			}
			pm.handleResult(res)
		default:
			return
		}
	}
}

// Flush older observations before a timer/final live snapshot. Capture and
// enqueue are serialized, but callbacks run without the publication lock so a
// callback can itself emit an event without blocking the monitor.
func (p *processMonitor) reportProcess(withRule bool) {
	if p.processCallBack == nil {
		return
	}
	p.eventMu.Lock()
	var pending []*RuleProcessInfoList
drain:
	for {
		select {
		case snapshot, ok := <-p.eventCh:
			if !ok {
				break drain
			}
			pending = append(pending, snapshot)
		default:
			break drain
		}
	}
	current := p.snapshotInfoList(withRule)
	p.eventMu.Unlock()
	for _, snapshot := range pending {
		p.reportSnapshot(snapshot)
	}
	p.reportSnapshot(current)
}

func (p *processMonitor) EmitEvent() {
	p.eventMu.Lock()
	defer p.eventMu.Unlock()
	if p.closed.Load() {
		return
	}
	// A full queue must not mark finished rules as reported when no observer
	// will receive that snapshot. Only this lock's owner can enqueue, while
	// the monitor can only make more room by receiving an event.
	if len(p.eventCh) == cap(p.eventCh) {
		return
	}
	snapshot := p.snapshotInfoList(p.eventWithRule)
	p.eventCh <- snapshot
}

func (p *processMonitor) PublishResult(res *ssaapi.SyntaxFlowResult) {
	if p.closed.Load() {
		return
	}
	defer func() {
		if e := recover(); e != nil {
			log.Errorf("err: %v", e)
		}
	}()
	// log.Errorf("write to resultCh")
	select {
	case <-p.ctx.Done():
	case p.resultCh <- res:
	}
}

func (p *processMonitor) snapshotInfoList(withRule bool) *RuleProcessInfoList {
	ret := &RuleProcessInfoList{
		Time:          time.Now().UnixMicro(),
		FailedQuery:   p.FailedQuery.Load(),
		SkippedQuery:  p.SkippedQuery.Load(),
		SuccessQuery:  p.SuccessQuery.Load(),
		PartialQuery:  p.PartialQuery.Load(),
		FinishedQuery: p.FinishedQuery.Load(),
		TotalQuery:    p.TotalQuery.Load(),
		RiskCount:     p.RiskCount.Load(),
	}
	if p.taskStatus != nil {
		ret.taskStatus = p.taskStatus()
	}
	// progress
	if ret.taskStatus == schema.SYNTAXFLOWSCAN_DONE && ret.FinishedQuery == ret.TotalQuery {
		ret.Progress = 1
	} else if total := ret.TotalQuery; total == 0 {
		ret.Progress = 0
	} else {
		ret.Progress = float64(ret.FinishedQuery) / float64(total)
	}
	// rule
	if !withRule {
		// not include rule details
		return ret
	}

	p.statusMu.Lock()
	defer p.statusMu.Unlock()
	ret.Rules = make([]*RuleProcessInfo, 0, p.Status.Len())
	p.Status.ForEach(func(i string, rpi *RuleProcessInfo) bool {
		if rpi.Finished && rpi.Report {
			// already reported, skip
			return true
		}

		if rpi.Finished {
			rpi.Report = true // mark as reported
		}
		// Callbacks keep snapshots while queries continue updating Status.
		// Publishing the live pointer makes past progress change underneath them.
		copy := *rpi
		ret.Rules = append(ret.Rules, &copy)
		return true
	})
	return ret
}

func (p *processMonitor) UpdateRuleError(program, rule string, err error) {
	p.statusMu.Lock()
	defer p.statusMu.Unlock()
	key := rule + "@" + program
	ruleInfo, ok := p.Status.Get(key)
	if !ok {
		// Fast failures never fire an in-flight progress callback, so the
		// success-path gap also applies here: create the row so the next
		// with-rule snapshot can report the name and error.
		ruleInfo = &RuleProcessInfo{
			RuleName:    rule,
			ProgramName: program,
			StartTime:   time.Now().Unix(),
		}
	}

	now := time.Now().Unix()
	ruleInfo.UpdateTime = now
	ruleInfo.Progress = 1
	ruleInfo.Finished = true
	ruleInfo.Error = err
	ruleInfo.EndTime = now
	p.Status.Set(key, ruleInfo)
}

func (p *processMonitor) UpdateRuleSkipped(program, rule, reason string) {
	p.UpdateRuleStatus(program, rule, 1, reason)
	p.statusMu.Lock()
	defer p.statusMu.Unlock()
	key := rule + "@" + program
	ruleInfo, ok := p.Status.Get(key)
	if !ok {
		return
	}
	ruleInfo.Skipped = true
	ruleInfo.Finished = true
	p.Status.Set(key, ruleInfo)
}

// UpdateRulePartial records a rule that finished with usable findings but did
// not cover its complete input (per-rule budget, truncated include, or memory
// pressure). It must be paired with markRulePartial, not markRuleSuccess.
func (p *processMonitor) UpdateRulePartial(program, rule, reason string) {
	p.statusMu.Lock()
	defer p.statusMu.Unlock()
	key := rule + "@" + program
	ruleInfo, ok := p.Status.Get(key)
	if !ok {
		ruleInfo = &RuleProcessInfo{
			RuleName:    rule,
			ProgramName: program,
			StartTime:   time.Now().Unix(),
		}
	}
	now := time.Now().Unix()
	ruleInfo.UpdateTime = now
	ruleInfo.Progress = 1
	ruleInfo.Finished = true
	ruleInfo.Partial = true
	ruleInfo.PartialReason = reason
	ruleInfo.Info = "partial result: " + reason
	ruleInfo.EndTime = now
	ruleInfo.Error = nil
	p.Status.Set(key, ruleInfo)
}

func (p *processMonitor) UpdateRuleStatus(program, rule string, progress float64, info string) {
	p.statusMu.Lock()
	defer p.statusMu.Unlock()
	key := rule + "@" + program
	statusMap := p.Status

	ruleInfo, ok := statusMap.Get(key)
	if !ok {
		ruleInfo = &RuleProcessInfo{
			RuleName:    rule,
			ProgramName: program,
			StartTime:   time.Now().Unix(),
		}
	}

	ruleInfo.UpdateTime = time.Now().Unix()
	// A multi-unit rule can start another VM frame; that frame's local
	// progress must not move the scan's per-rule progress backwards.
	if progress > ruleInfo.Progress {
		ruleInfo.Progress = progress
	}
	ruleInfo.Info = info

	if progress >= 1.0 {
		ruleInfo.Finished = true
		ruleInfo.EndTime = time.Now().Unix()
	}
	p.Status.Set(key, ruleInfo)
}

// 规则执行成功
func (m *scanManager) markRuleSuccess(num ...int64) {
	count := int64(1)
	if len(num) > 0 {
		count = (num[0])
	}
	m.processMonitor.SuccessQuery.Add(count)
	m.AddFinishedQuery(count)
}

func (m *scanManager) SetSuccessQuery(num int64) {
	m.processMonitor.SuccessQuery.Store(num)
}

func (m *scanManager) GetSuccessQuery() int64 {
	return m.processMonitor.SuccessQuery.Load()
}

// 规则返回部分结果（预算/内存保护导致未完整覆盖），不算成功
func (m *scanManager) markRulePartial(num ...int64) {
	count := int64(1)
	if len(num) > 0 {
		count = num[0]
	}
	m.processMonitor.PartialQuery.Add(count)
	m.AddFinishedQuery(count)
}

func (m *scanManager) SetPartialQuery(num int64) {
	m.processMonitor.PartialQuery.Store(num)
}

func (m *scanManager) GetPartialQuery() int64 {
	return m.processMonitor.PartialQuery.Load()
}

// 规则执行失败
func (m *scanManager) markRuleFailed(num ...int64) {
	count := int64(1)
	if len(num) > 0 {
		count = num[0]
	}
	m.processMonitor.FailedQuery.Add(count)
	m.AddFinishedQuery(count)
}

func (m *scanManager) SetFailedQuery(num int64) {
	m.processMonitor.FailedQuery.Store(num)
}

func (m *scanManager) GetFailedQuery() int64 {
	return m.processMonitor.FailedQuery.Load()
}

// 规则跳过
func (m *scanManager) markRuleSkipped(num ...int64) {
	count := int64(1)
	if len(num) > 0 {
		count = num[0]
	}
	m.processMonitor.SkippedQuery.Add(count)
	m.AddFinishedQuery(count)
}

func (m *scanManager) SetSkippedQuery(num int64) {
	m.processMonitor.SkippedQuery.Store(num)
}

func (m *scanManager) GetSkippedQuery() int64 {
	return m.processMonitor.SkippedQuery.Load()
}

func (m *scanManager) setTotalQuery(num int64) {
	m.processMonitor.TotalQuery.Store(num)
}
func (m *scanManager) GetTotalQuery() int64 {
	return m.processMonitor.TotalQuery.Load()
}

func (m *scanManager) setRiskCount(num int64) {
	m.processMonitor.RiskCount.Store(num)
}

func (m *scanManager) GetRiskCount() int64 {
	return m.processMonitor.RiskCount.Load()
}

func (m *scanManager) AddFinishedQuery(num int64) {
	m.processMonitor.FinishedQuery.Add(num)
}

func (m *scanManager) SetFinishedQuery(num int64) {
	m.processMonitor.FinishedQuery.Store(num)
}

func (m *scanManager) GetFinishedQuery() int64 {
	return m.processMonitor.FinishedQuery.Load()
}

// An event represents the work observed when it was emitted. A fast scan can
// finish several rules before this observer runs; reading live counters here
// would turn every queued intermediate event into the final progress value.
func (p *processMonitor) reportSnapshot(snapshot *RuleProcessInfoList) {
	if p.processCallBack != nil && snapshot != nil {
		p.processCallBack(snapshot.Progress, snapshot)
	}
}

// Either closed channel can win the select during shutdown. Drain queued
// progress as well as results before publishing the final live snapshot.
func (p *processMonitor) drainProgress() {
	for p.eventCh != nil {
		select {
		case snapshot, ok := <-p.eventCh:
			if !ok {
				return
			}
			p.reportSnapshot(snapshot)
		default:
			return
		}
	}
}
