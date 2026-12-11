package ssaapi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfdb"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

// structScanState holds compile-unit rule frames, budgets and timing. It is
// compiler state, not a second scan runtime: findings go to the scan callback.
type structScanState struct {
	enableBuiltin   bool
	extraDirs       []string
	extraRaw        []string
	rules           []*schema.SyntaxFlowRule
	rulesByLanguage map[ssaconfig.Language][]*schema.SyntaxFlowRule
	// language is the compile language used to narrow rules before the scan
	// starts; an empty value means the language is unknown.
	language ssaconfig.Language
	// ruleLanguages is the language allowlist the scan's rule filter selected
	// explicitly (for example the c and cpp groups). Empty means the filter
	// named no language; matching then falls back to the frontend's declared
	// rule languages (C++ declares C), which is what lets a C++ project include
	// C rules without ignoring language wholesale.
	ruleLanguages map[ssaconfig.Language]struct{}
	// ruleLoader is owned when ensureStructScan allocates it for a standalone
	// compile. WithStructRuleLoader replaces that pointer with the product
	// scan's preparation loader; the compile then borrows it.
	ruleLoader *sfvm.RuleLoader
	riskCB     func(*schema.SSARisk)
	// onRisk is the scan's callbacks. When set, each finding is handed to them
	// and this compile does not write the risk row.
	onRisk []func(*schema.SSARisk, ...func(*gorm.DB) error)
	// retainResults keeps each stored result's symbol table. A scan whose
	// result callback reads variables sets it; otherwise results detach per
	// unit so the compile does not pin one execution graph per rule and unit.
	retainResults bool
	taskID        string
	timeout       time.Duration
	workLimit     int64
	includeLimit  *int64
	budgets       map[*schema.SyntaxFlowRule]*structRuleBudget
	errs          []error
	mu            sync.Mutex
	results       []*SyntaxFlowResult
	saveReady     bool
	saveToDB      bool
	saves         sync.WaitGroup
	ranHashes     map[string]struct{}
	ruleStats     map[string]*structRuleStat
	skipped       bool
	skipReason    string
}

// WithStructIncludeWorkLimit forwards the scan's independent include limit
// through compile-only configuration.
func WithStructIncludeWorkLimit(limit int64) ssaconfig.Option {
	return ssaconfig.SetOption("ssa_compile/struct_include_work_limit", func(c *Config, value int64) {
		c.ensureStructScan().includeLimit = &value
	})(limit)
}

// Compile batches run struct queries serially. Each rule keeps its work
// allowance, while cancellation targets whichever unit is executing it.
type structRuleBudget struct {
	work   *sfvm.RuleWorkBudget
	cancel context.CancelCauseFunc
}

func (s *structScanState) budgetForRule(rule *schema.SyntaxFlowRule, includeLimit int64) *structRuleBudget {
	if budget := s.budgets[rule]; budget != nil {
		return budget
	}
	if s.budgets == nil {
		s.budgets = make(map[*schema.SyntaxFlowRule]*structRuleBudget)
	}
	budget := &structRuleBudget{}
	budget.work = sfvm.NewScanWorkBudget(s.workLimit, includeLimit, func() {
		budget.cancel(sfvm.ErrRuleWorkLimitExceeded)
	})
	s.budgets[rule] = budget
	return budget
}

// structRuleStat aggregates one struct-mode rule across compile units so
// 规则耗时 shows one row per rule instead of one row per package.
type structRuleStat struct {
	ruleName    string
	programName string
	startTime   int64
	endTime     int64
	riskCount   int64
	failed      bool
	err         string
}

// StructScanRuleStat is the per-rule timing ScanProject emits for 语义检测.
type StructScanRuleStat struct {
	RuleName    string
	ProgramName string
	StartTime   int64
	EndTime     int64
	RiskCount   int64
	Failed      bool
	Error       string
}

func (s *structScanState) enabled() bool {
	if s == nil || s.skipped {
		return false
	}
	return len(s.rules) > 0
}

func (s *structScanState) wantsScan() bool {
	if s == nil {
		return false
	}
	return s.enableBuiltin || len(s.extraDirs) > 0 || len(s.extraRaw) > 0 || hasExplicitStructRules(s)
}

func hasExplicitStructRules(s *structScanState) bool {
	if s == nil {
		return false
	}
	for _, rule := range s.rules {
		if rule != nil {
			return true
		}
	}
	return false
}

func (c *Config) prepareStructScan(plan *UnitPlan) error {
	if c == nil || c.structScan == nil {
		return nil
	}
	s := c.structScan
	if len(s.onRisk) == 0 {
		s.onRisk = c.onRisk
	}
	if s.riskCB != nil && !s.wantsScan() {
		return utils.Errorf("withStructRuleCallback requires withStructRule(true|rule) or withStructRuleDir/Raw")
	}
	if !s.wantsScan() {
		return nil
	}
	if strings.TrimSpace(c.GetProgramName()) == "" {
		return utils.Errorf("struct scan requires withProgramName")
	}
	if c.compileMode() != compileModeFull {
		s.skipped = true
		s.skipReason = "incremental compile"
		log.Warnf("[struct_scan] skipped: %s", s.skipReason)
		return nil
	}
	if plan != nil && len(plan.Units) == 1 {
		if _, ok := plan.Units["unit:all"]; ok {
			// Builtin whole-program fallback has no package boundary.
			// Explicit withStructRule(rule)/Raw still scans that single unit.
			if s.enableBuiltin && len(s.extraRaw) == 0 && len(s.extraDirs) == 0 && !hasExplicitStructRules(s) {
				s.skipped = true
				s.skipReason = "unit:all fallback"
				log.Warnf("[struct_scan] skipped: %s", s.skipReason)
				return nil
			}
		}
	}
	if err := s.resolveRules(); err != nil {
		return err
	}
	s.language = c.structScanLanguage()
	s.ruleLanguages = c.GetRuleFilterLanguageSet()
	var units []*ssa.CompileUnit
	if plan != nil {
		for _, unit := range plan.Units {
			units = append(units, unit)
		}
	}
	s.filterUnitLanguages(units, c.GetScanIgnoreLanguage())
	if len(s.rules) == 0 {
		log.Warnf("[struct_scan] no struct rules loaded")
	}
	return nil
}

// structScanLanguage is the compile's language for struct rule selection. An
// auto-detected project leaves BaseInfo.Language empty and only records the
// chosen frontend on the builder, so fall back to it; otherwise every struct
// rule runs against the program.
func (c *Config) structScanLanguage() ssaconfig.Language {
	if c == nil {
		return ""
	}
	if language := c.GetLanguage(); language != "" {
		return language
	}
	if c.LanguageBuilder != nil {
		return c.LanguageBuilder.GetLanguage()
	}
	return ""
}

// ruleLanguageSelected reports whether the rule's language is allowed for a
// program/unit compiled as language. An explicit filter selection wins; without
// one, the frontend's declared rule languages apply (C++ declares C), so a C++
// program runs C rules by default. The language argument is the unit language
// when the unit knows it, otherwise the program language.
func (s *structScanState) ruleLanguageSelected(rule *schema.SyntaxFlowRule, language ssaconfig.Language) bool {
	if s == nil || rule == nil {
		return false
	}
	allowed := s.ruleLanguages
	if len(allowed) == 0 {
		if language == "" {
			return false
		}
		allowed = RuleLanguagesFor(language)
	}
	ruleLanguage := ssaconfig.CanonicalLanguage(ssaconfig.Language(rule.Language))
	if ruleLanguage == "" {
		return false
	}
	_, ok := allowed[ruleLanguage]
	return ok
}

// Match the normal scan manager's language selection. Unknown/mixed-language
// programs retain all rules; source-mode filtering is handled separately.
func (s *structScanState) filterLanguage(language ssaconfig.Language, ignore bool) {
	s.rulesByLanguage = nil
	if ignore || language == "" || language == ssaconfig.General {
		return
	}
	rules := make([]*schema.SyntaxFlowRule, 0, len(s.rules))
	for _, rule := range s.rules {
		if rule != nil && (rule.Language == "" || rule.Language == ssaconfig.General ||
			s.ruleLanguageSelected(rule, language)) {
			rules = append(rules, rule)
		}
	}
	s.rules = rules
}

// A secondary frontend can own units inside the primary project. Keep
// their rules available until rulesForUnit selects the actual unit.
func (s *structScanState) filterUnitLanguages(units []*ssa.CompileUnit, ignore bool) {
	for _, unit := range units {
		if unit != nil && unit.Language != "" && !ssaconfig.SameLanguage(unit.Language, s.language) {
			s.rulesByLanguage = nil
			return
		}
	}
	s.filterLanguage(s.language, ignore)
}

// rulesForUnit narrows the scan's rules to the unit's language. A project
// compile can hold several languages (an application plus frontend-owned
// libraries), and the scan's config language is empty for an auto-detected
// project, so without this check every struct rule ran against every unit.
func (s *structScanState) rulesForUnit(unit *ssa.CompileUnit, programLanguage ssaconfig.Language, ignore bool) []*schema.SyntaxFlowRule {
	if s == nil {
		return nil
	}
	language := programLanguage
	if language == "" {
		language = s.language
	}
	if unit != nil && unit.Language != "" {
		language = unit.Language
	}
	if ignore || language == "" || language == ssaconfig.General {
		return s.rules
	}
	language = ssaconfig.CanonicalLanguage(language)
	s.mu.Lock()
	defer s.mu.Unlock()
	if rules, ok := s.rulesByLanguage[language]; ok {
		return rules
	}
	rules := make([]*schema.SyntaxFlowRule, 0, len(s.rules))
	for _, rule := range s.rules {
		if rule == nil {
			continue
		}
		if rule.Language == "" || rule.Language == ssaconfig.General || s.ruleLanguageSelected(rule, language) {
			rules = append(rules, rule)
		}
	}
	if s.rulesByLanguage == nil {
		s.rulesByLanguage = make(map[ssaconfig.Language][]*schema.SyntaxFlowRule)
	}
	s.rulesByLanguage[language] = rules
	return rules
}

func (c *Config) ensureStructScan() *structScanState {
	if c.structScan == nil {
		c.structScan = &structScanState{
			ruleLoader: &sfvm.RuleLoader{},
			taskID:     uuid.NewString(),
			workLimit:  ssaconfig.DefaultScanRuleWorkLimit,
		}
	}
	return c.structScan
}

func (s *structScanState) resolveRules() error {
	if s == nil {
		return nil
	}
	if len(s.rules) > 0 && !s.enableBuiltin && len(s.extraDirs) == 0 && len(s.extraRaw) == 0 {
		return s.validateRules()
	}
	var rules []*schema.SyntaxFlowRule
	if s.enableBuiltin {
		rules = append(rules, loadBuiltinStructRules()...)
	}
	for _, dir := range s.extraDirs {
		loaded, err := loadStructRulesFromDir(dir)
		if err != nil {
			return err
		}
		rules = append(rules, loaded...)
	}
	compiled, errs := sfvm.CompileRules(s.extraRaw)
	for i, rule := range compiled {
		if errs[i] != nil {
			return errs[i]
		}
		rule.NormalizeMode()
		if !rule.IsStructMode() {
			return utils.Errorf("rule mode %s is not struct", rule.Mode)
		}
		rules = append(rules, rule)
	}
	s.rules = append(s.rules, rules...)
	return s.validateRules()
}

func (s *structScanState) validateRules() error {
	for _, rule := range s.rules {
		if rule == nil {
			continue
		}
		if !rule.IsStructMode() {
			return utils.Errorf("non-struct rule %s (mode=%s) cannot be used with withStructRule*", rule.RuleName, schema.ValidRuleMode(rule.Mode))
		}
	}
	return nil
}

func loadBuiltinStructRules() []*schema.SyntaxFlowRule {
	db := consts.GetGormProfileDatabase()
	if db == nil {
		return nil
	}
	var rules []*schema.SyntaxFlowRule
	_ = yakit.ApplySyntaxFlowRuleModeFilter(db.Model(&schema.SyntaxFlowRule{}), []string{string(schema.SFR_MODE_STRUCT)}).
		Find(&rules).Error
	return rules
}

func loadStructRulesFromDir(dir string) ([]*schema.SyntaxFlowRule, error) {
	var paths, texts []string
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info == nil || info.IsDir() || !strings.HasSuffix(strings.ToLower(info.Name()), ".sf") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		paths, texts = append(paths, path), append(texts, string(raw))
		return nil
	})
	if err != nil {
		return nil, err
	}
	compiled, errs := sfvm.CompileRules(texts)
	var rules []*schema.SyntaxFlowRule
	for i, rule := range compiled {
		if errs[i] != nil {
			log.Warnf("[struct_scan] skip %s: %v", paths[i], errs[i])
			continue
		}
		rule.NormalizeMode()
		if !rule.IsStructMode() {
			log.Warnf("[struct_scan] skip non-struct rule %s", paths[i])
			continue
		}
		if rule.RuleName == "" {
			rule.RuleName = filepath.Base(paths[i])
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

func compileStructRuleContent(raw string) (*schema.SyntaxFlowRule, error) {
	frame, err := sfvm.NewSyntaxFlowVirtualMachine().Compile(raw)
	if err != nil {
		return nil, err
	}
	rule := frame.GetRule()
	if rule == nil {
		return nil, utils.Error("compiled struct rule has no schema")
	}
	rule.Content = raw
	rule.NormalizeMode()
	if !rule.IsStructMode() {
		return nil, utils.Errorf("rule mode %s is not struct", rule.Mode)
	}
	return rule, nil
}

func (s *structScanState) ScanStruct(progAPI *Program, unit *ssa.CompileUnit) {
	if progAPI == nil {
		return
	}
	s.scanStructWithOpcodeIndex(progAPI, unit, &structResidentOpcodeIndex{prog: progAPI.Program})
}

func (s *structScanState) scanStructWithOpcodeIndex(progAPI *Program, unit *ssa.CompileUnit, index *structResidentOpcodeIndex) {
	if s == nil || !s.enabled() || progAPI == nil || unit == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			err := utils.Errorf("struct scan panic on %s: %v", unit.Key, r)
			log.Errorf("%v", err)
			s.addErr(err)
			utils.PrintCurrentGoroutineRuntimeStack()
		}
	}()
	compileCtx := context.Background()
	if progAPI.config != nil && progAPI.config.ctx != nil {
		compileCtx = progAPI.config.ctx
	}
	rules := s.rulesForUnit(unit, progAPI.GetLanguage(), progAPI.config.GetScanIgnoreLanguage())
	if len(rules) == 0 {
		return
	}
	target := NewStructQueryTarget(progAPI, unit, nil)
	var found []*SyntaxFlowResult
	defer func() {
		// A result frame may retain its feed root. Do not let that keep the
		// batch-wide snapshot or this unit's opcode buckets alive afterwards.
		target.residentIndex = nil
		target.opcodeIndex = nil
	}()
	noResident := false
	if index != nil && !structScanUseDatabase(progAPI.Program) {
		noResident = !index.hasResidentForBound(target.bound)
		target.opcodeIndex = make(map[ssa.Opcode][]ssa.Instruction)
		target.residentIndex = index
	}
	includeLimit := progAPI.config.GetScanIncludeWorkLimit()
	if s.includeLimit != nil {
		includeLimit = *s.includeLimit
	}
	for _, rule := range rules {
		if rule == nil {
			continue
		}
		if budget := s.budgets[rule]; budget != nil && budget.work.Exceeded() {
			continue
		}
		frame, err := s.frameForRule(rule)
		if err != nil {
			s.addErr(err)
			continue
		}
		if noResident && index.canSkipResidentRule(frame.Codes) {
			continue
		}
		budget := s.budgetForRule(rule, includeLimit)
		ruleStartedAt := time.Now()
		start := ruleStartedAt.Unix()
		res, err := budget.query(compileCtx, s.timeout,
			QueryWithValue(target),
			QueryWithResultProgram(progAPI),
			QueryWithSSAConfig(progAPI.config.Config),
			QueryWithStruct(unit),
			QueryWithSFOption(sfvm.WithRuntimeOption(sfvm.ValueTraversalFilter(target.filterTraversal))),
			QueryWithFrame(frame),
			QueryWithMemory(),
			QueryWithNoFinalize(),
			QueryWithTaskID(s.taskID),
		)
		finishedAt := time.Now()
		end := finishedAt.Unix()
		ruleDuration := finishedAt.Sub(ruleStartedAt)
		programName := ""
		if progAPI != nil {
			programName = strings.TrimSpace(progAPI.GetProgramName())
		}
		if err != nil && !errors.Is(err, sfvm.ErrRuleWorkLimitExceeded) {
			s.noteRule(rule, programName, start, end, 0, err)
			s.addErr(utils.Wrapf(err, "struct scan %s rule %s", unit.Key, rule.RuleName))
			log.Warnf("[struct_scan-rule] unit=%q program=%q rule=%q status=failed duration=%s duration_ms=%d alerts=0 risks=0 error=%q",
				unit.Key, programName, rule.RuleName, ruleDuration, ruleDuration.Milliseconds(), err.Error())
			continue
		}
		if res != nil {
			s.publish(res)
			found = append(found, res)
		}
		if err != nil {
			var riskCount int64
			if res != nil {
				riskCount = int64(res.RiskCount())
			}
			s.noteRule(rule, programName, start, end, riskCount, err)
			log.Warnf("[struct_scan-rule] unit=%q program=%q rule=%q status=partial duration=%s duration_ms=%d risks=%d error=%q",
				unit.Key, programName, rule.RuleName, ruleDuration, ruleDuration.Milliseconds(), riskCount, err.Error())
		} else if res != nil {
			s.mu.Lock()
			if s.ranHashes == nil {
				s.ranHashes = make(map[string]struct{})
			}
			s.ranHashes[ruleContentHash(rule)] = struct{}{}
			s.mu.Unlock()
			riskCount := int64(res.RiskCount())
			s.noteRule(rule, programName, start, end, riskCount, nil)
			alerts := len(res.GetAlertVariables())
			// One line per rule is most of the scan log and never changes a
			// decision; failures stay at warning. Enable debug for the trace.
			log.Debugf("[struct_scan-rule] unit=%q program=%q rule=%q status=success duration=%s duration_ms=%d alerts=%d risks=%d",
				unit.Key, programName, rule.RuleName, ruleDuration, ruleDuration.Milliseconds(), alerts, riskCount)
		} else {
			log.Debugf("[struct_scan-rule] unit=%q program=%q rule=%q status=success duration=%s duration_ms=%d alerts=0 risks=0",
				unit.Key, programName, rule.RuleName, ruleDuration, ruleDuration.Milliseconds())
		}
		progAPI.ResetInterRuleState()
	}
	s.keepResults(found)
}

func (b *structRuleBudget) query(ctx context.Context, timeout time.Duration, opts ...QueryOption) (*SyntaxFlowResult, error) {
	if timeout > 0 {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, timeout)
		defer stop()
	}
	ctx, cancel := context.WithCancelCause(ctx)
	b.cancel = cancel
	defer func() {
		b.cancel = nil
		cancel(nil)
	}()
	return QuerySyntaxflow(append(opts, QueryWithContext(ctx), QueryWithWorkBudget(b.work))...)
}

// Only a positive opcode selection directly on the feed root can prove
// emptiness. File filters, variable lookups, natives, and additional roots
// require normal execution even when the unit has no local resident code.
func (i *structResidentOpcodeIndex) canSkipResidentRule(codes []*sfvm.SFI) bool {
	var ops []*sfvm.SFI
	for _, code := range codes {
		if code == nil {
			return false
		}
		switch code.OpCode {
		case sfvm.OpEnterStatement, sfvm.OpExitStatement, sfvm.OpAnchorScopeStart, sfvm.OpAnchorScopeEnd:
		default:
			ops = append(ops, code)
		}
	}
	if len(ops) == 6 && ops[4].OpCode == sfvm.OpPop {
		ops = append(ops[:4], ops[5])
	}
	if len(ops) != 5 || ops[0].OpCode != sfvm.OpCheckStackTop || ops[1].OpCode != sfvm.OpCompareOpcode ||
		ops[2].OpCode != sfvm.OpCondition || ops[3].OpCode != sfvm.OpUpdateRef ||
		ops[4].OpCode != sfvm.OpAlert || ops[3].UnaryStr != ops[4].UnaryStr || len(ops[1].Values) == 0 {
		return false
	}
	for _, name := range ops[1].Values {
		opcode, _ := sfvm.ParseSSAOpcodeFromSyntaxFlowName(name)
		switch opcode {
		case ssa.SSAOpcodeCall, ssa.SSAOpcodePhi, ssa.SSAOpcodeBinOp, ssa.SSAOpcodeUnOp,
			ssa.SSAOpcodeReturn, ssa.SSAOpcodeIf, ssa.SSAOpcodeLoop, ssa.SSAOpcodeSwitch:
			if len(i.extern[opcode]) != 0 || len(i.pathless[opcode]) != 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// publish builds a result once and forwards its findings to the scan. Direct
// compile saves can persist already-built risks, so they need no shadow path.
func (s *structScanState) publish(res *SyntaxFlowResult) {
	if s == nil || res == nil {
		return
	}
	res.onRisk = s.onRisk
	_ = res.CreateRisk()
	if s.riskCB != nil {
		for _, risk := range res.GetRisks() {
			s.riskCB(risk)
		}
	}
}

// frameForRule builds an execution frame from the rule. Sync stores compiled
// opcodes on the rule; Load uses those and does not parse. A rule that arrives
// without opcodes is compiled once and the opcodes are written back onto it.
func (s *structScanState) frameForRule(rule *schema.SyntaxFlowRule) (*sfvm.SFFrame, error) {
	if rule == nil {
		return nil, utils.Error("nil struct rule")
	}
	frame, resave, err := s.ruleLoader.Load(sfvm.NewSyntaxFlowVirtualMachine(), rule)
	if err == nil && resave && rule.ID > 0 {
		if saveErr := sfdb.MigrateSyntaxFlow("", rule); saveErr != nil {
			return nil, saveErr
		}
	}
	return frame, err
}

func ruleContentHash(rule *schema.SyntaxFlowRule) string {
	if rule == nil {
		return ""
	}
	if rule.Hash != "" {
		return rule.Hash
	}
	return utils.CalcSha256(rule.RuleName, rule.Content)
}

// prepareSave records once whether this compile writes struct results.
// Memory programs keep the result in memory. Database programs save it.
func (s *structScanState) prepareSave(prog *ssa.Program) {
	if s == nil || s.saveReady {
		return
	}
	s.saveReady = true
	s.saveToDB = prog != nil && prog.DatabaseKind != ssa.ProgramCacheMemory
}

// keepResults stores one unit's results. A scan already received the risks
// through its callback, so nothing is written here. A database compile that
// is not part of a scan still saves the result on the side.
func (s *structScanState) keepResults(found []*SyntaxFlowResult) {
	if s == nil || len(found) == 0 {
		return
	}
	if len(s.onRisk) == 0 {
		if !s.saveToDB {
			s.mu.Lock()
			s.results = append(s.results, found...)
			s.mu.Unlock()
			return
		}
		s.saves.Add(1)
		go func() {
			defer s.saves.Done()
			for _, res := range found {
				if res == nil {
					continue
				}
				if _, err := res.Save(schema.SFResultKindScan, s.taskID); err != nil {
					log.Warnf("[struct_scan] persist result failed: %v", err)
					s.addErr(err)
					continue
				}
				res.memResult = nil
				res.symbol = make(map[string]Values)
				res.unName = nil
			}
			s.mu.Lock()
			s.results = append(s.results, found...)
			s.mu.Unlock()
		}()
		return
	}

	if s.retainResults {
		// A result callback reads variables, not only their counts. Keep the
		// graph until emitStructResults has handed the result over; the scan
		// detaches it right after the callback returns.
		s.mu.Lock()
		s.results = append(s.results, found...)
		s.mu.Unlock()
		return
	}

	// The scan already streamed every risk, so the execution graph is dead
	// weight: one result per rule and unit pinned its frame, symbol table and
	// fed values for the rest of the compile. Detach every result, but keep it:
	// the scan result callback still reads the alert values, and a result that
	// matched nothing is cheap once its graph is gone.
	for _, res := range found {
		if res != nil {
			res.DetachExecutionGraph()
		}
	}
	s.mu.Lock()
	s.results = append(s.results, found...)
	s.mu.Unlock()
}

func (s *structScanState) addErr(err error) {
	if s == nil || err == nil {
		return
	}
	s.mu.Lock()
	s.errs = append(s.errs, err)
	s.mu.Unlock()
}

func (s *structScanState) WaitSaves() {
	if s == nil {
		return
	}
	s.saves.Wait()
}

func (p *Program) StructRulesAlreadyRan(rule *schema.SyntaxFlowRule) bool {
	if p == nil || p.config == nil || p.config.structScan == nil || rule == nil {
		return false
	}
	s := p.config.structScan
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ran := s.ranHashes[ruleContentHash(rule)]
	return ran
}

func (p *Program) StructScanErrors() []error {
	if p == nil || p.config == nil || p.config.structScan == nil {
		return nil
	}
	s := p.config.structScan
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]error(nil), s.errs...)
}

func (p *Program) StructScanResults() []*SyntaxFlowResult {
	if p == nil || p.config == nil || p.config.structScan == nil {
		return nil
	}
	s := p.config.structScan
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*SyntaxFlowResult(nil), s.results...)
}

// StructScanCounts is the number of struct-mode rules this compile actually
// loaded or ran, plus how many risks those rules produced. ScanProject uses
// this for the 语义检测 stage's rule_count/risk_count when the syntaxflow
// process monitor never saw those rules (they run inside compile, not
// StartScan). The second value must count alerts, not result objects: one rule
// execution always yields a result object, even when it matches nothing.
func (p *Program) StructScanCounts() (rules int, risks int) {
	if p == nil || p.config == nil || p.config.structScan == nil {
		return 0, 0
	}
	s := p.config.structScan
	s.mu.Lock()
	defer s.mu.Unlock()
	rules = len(s.rules)
	if rules == 0 {
		rules = len(s.ranHashes)
	}
	for _, res := range s.results {
		if res == nil {
			continue
		}
		risks += res.RiskCount()
	}
	return rules, risks
}

func (s *structScanState) noteRule(rule *schema.SyntaxFlowRule, programName string, start, end int64, riskCount int64, err error) {
	if s == nil || rule == nil {
		return
	}
	if s.ruleStats == nil {
		s.ruleStats = map[string]*structRuleStat{}
	}
	name := strings.TrimSpace(rule.RuleName)
	if name == "" {
		return
	}
	key := name + "@" + programName
	stat := s.ruleStats[key]
	if stat == nil {
		stat = &structRuleStat{ruleName: name, programName: programName, startTime: start}
		s.ruleStats[key] = stat
	}
	if start > 0 && (stat.startTime == 0 || start < stat.startTime) {
		stat.startTime = start
	}
	elapsed := end - start
	if elapsed < 0 {
		elapsed = 0
	}
	already := stat.endTime - stat.startTime
	if already < 0 {
		already = 0
	}
	stat.endTime = stat.startTime + already + elapsed
	if riskCount > 0 {
		stat.riskCount += riskCount
	}
	if err != nil {
		stat.failed = true
		stat.err = err.Error()
	}
}

func (p *Program) StructScanRuleStats() []StructScanRuleStat {
	if p == nil || p.config == nil || p.config.structScan == nil {
		return nil
	}
	stats := p.config.structScan.ruleStats
	if len(stats) == 0 {
		return nil
	}
	out := make([]StructScanRuleStat, 0, len(stats))
	for _, stat := range stats {
		if stat == nil {
			continue
		}
		out = append(out, StructScanRuleStat{
			RuleName:    stat.ruleName,
			ProgramName: stat.programName,
			StartTime:   stat.startTime,
			EndTime:     stat.endTime,
			RiskCount:   stat.riskCount,
			Failed:      stat.failed,
			Error:       stat.err,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].RuleName == out[j].RuleName {
			return out[i].ProgramName < out[j].ProgramName
		}
		return out[i].RuleName < out[j].RuleName
	})
	return out
}

func (p *Program) StructScanTaskID() string {
	if p == nil || p.config == nil || p.config.structScan == nil {
		return ""
	}
	return p.config.structScan.taskID
}

// ScanProgramStruct runs mode=struct rules on an already-compiled program.
// Each application/library is a separate unit: matches stay inside that
// program and do not cross into other applications or libraries.
func (p *Program) ScanProgramStruct(opts ...ssaconfig.Option) error {
	if p == nil || p.Program == nil {
		return utils.Error("nil program")
	}
	cfg := p.config
	if cfg == nil {
		cfg = &Config{}
		p.config = cfg
	}
	if cfg.Config == nil {
		sc, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName(p.GetProgramName()))
		if err != nil {
			return err
		}
		cfg.Config = sc
	}
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(cfg.Config); err != nil {
			return err
		}
	}
	ssaconfig.ApplyExtraOptions(cfg, cfg.Config)
	s := cfg.ensureStructScan()
	s.prepareSave(p.Program)
	if !s.wantsScan() {
		return nil
	}
	if err := s.resolveRules(); err != nil {
		return err
	}
	s.language = p.GetLanguage()
	s.ruleLanguages = cfg.GetRuleFilterLanguageSet()
	units := programStructUnits(p)
	s.filterUnitLanguages(units, cfg.GetScanIgnoreLanguage())
	if len(s.rules) == 0 {
		log.Warnf("[struct_scan] no struct rules loaded for program %s", p.GetProgramName())
		return nil
	}
	if len(units) == 0 {
		log.Warnf("[struct_scan] program %s has no application/library unit", p.GetProgramName())
		return nil
	}
	for _, unit := range units {
		if unit == nil {
			continue
		}
		s.ScanStruct(p, unit)
	}
	s.WaitSaves()
	return nil
}

func programStructUnits(prog *Program) []*ssa.CompileUnit {
	if prog == nil || prog.Program == nil {
		return nil
	}
	app := prog.Program.GetApplication()
	if app == nil {
		app = prog.Program
	}
	if len(app.CompileUnits) > 0 {
		return app.CompileUnits
	}
	var units []*ssa.CompileUnit
	if app.UpStream != nil {
		app.UpStream.ForEach(func(name string, lib *ssa.Program) bool {
			if lib == nil || lib.ProgramKind != ssa.Library {
				return true
			}
			files := libraryUnitFiles(app, name, lib)
			if len(files) == 0 {
				return true
			}
			units = append(units, &ssa.CompileUnit{
				Key:      "library:" + name,
				Files:    files,
				Language: lib.Language,
			})
			return true
		})
	}
	if len(units) > 0 {
		return units
	}
	files := fileListKeys(app)
	if len(files) == 0 {
		return nil
	}
	return []*ssa.CompileUnit{{
		Key:      "application:" + app.GetProgramName(),
		Files:    files,
		Language: app.Language,
	}}
}

func libraryUnitFiles(app *ssa.Program, name string, lib *ssa.Program) []string {
	if app != nil {
		if files := app.LibraryFiles(name); len(files) > 0 {
			sort.Strings(files)
			return files
		}
	}
	return fileListKeys(lib)
}

func fileListKeys(prog *ssa.Program) []string {
	if prog == nil || len(prog.FileList) == 0 {
		return nil
	}
	files := make([]string, 0, len(prog.FileList))
	for path := range prog.FileList {
		if strings.TrimSpace(path) == "" {
			continue
		}
		files = append(files, path)
	}
	sort.Strings(files)
	return files
}
