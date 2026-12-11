package syntaxflow_scan

import (
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// rulePreparation belongs to one product scan, not to the process/profile DB.
// Its nested stages share parsed rules and immutable bytecode; task-local
// metadata/libraries never leak into another scan or into the profile DB.
type rulePreparation struct {
	project    *Config
	once       sync.Once
	rules      []*schema.SyntaxFlowRule
	libraries  map[string]*schema.SyntaxFlowRule
	err        error
	stageRules sync.Map // *Config -> []*schema.SyntaxFlowRule, task-local stage selections
	// loader is owned by this preparation. Source, struct and SSA stages of
	// one product scan borrow its address; they do not allocate another cache.
	loader sfvm.RuleLoader
}

func (c *Config) rulePreparationState() *rulePreparation {
	if c.rulePreparation == nil {
		c.rulePreparation = &rulePreparation{project: c}
	}
	return c.rulePreparation
}

func (c *Config) hasExplicitRuleInputs() bool {
	return c.IsTaskLocalRuleInput() || len(c.GetRuleInput()) > 0
}

func (c *Config) preparedRuleInputs() ([]*schema.SyntaxFlowRule, map[string]*schema.SyntaxFlowRule, error) {
	p := c.rulePreparationState()
	p.once.Do(func() {
		if c.IsTaskLocalRuleInput() {
			p.rules, p.libraries, p.err = loadTaskLocalSyntaxFlowRules(c.SyntaxFlowRule)
			return
		}
		inputs := c.GetRuleInput()
		texts := make([]string, len(inputs))
		for i, input := range inputs {
			texts[i] = input.GetContent()
		}
		compiled, errs := sfvm.CompileRules(texts)
		for i, input := range inputs {
			if errs[i] != nil {
				log.Warnf("compile scan rule input %d: %v", i, errs[i])
				continue
			}
			rule, err := yakit.ApplySyntaxFlowRuleInput(input, compiled[i])
			if err != nil {
				log.Warnf("prepare scan rule input %d: %v", i, err)
				continue
			}
			p.rules = append(p.rules, rule)
		}
	})
	if rules, ok := p.stageRules.Load(c); ok {
		return rules.([]*schema.SyntaxFlowRule), p.libraries, p.err
	}
	return p.rules, p.libraries, p.err
}

func withRulePreparation(p *rulePreparation) ssaconfig.Option {
	return ssaconfig.SetOption("syntaxflow-scan/rulePreparation", func(c *Config, value *rulePreparation) {
		// Extra options run in map order, so the rule filter, language and
		// targets this decision reads may not be installed yet. Record the
		// preparation here and prune in finalizeRulePreparation once every
		// option has been applied.
		c.rulePreparation = value
	})(p)
}

// finalizeRulePreparation fixes the stage rule set after all extra options have
// been applied. Pruning reads the rule filter, the language and the query
// targets, which the option map installs in an unspecified order.
func (c *Config) finalizeRulePreparation() {
	if c == nil || c.rulePreparation == nil {
		return
	}
	c.rulePreparation.selectStageRules(c)
}

// A product stage fixes its rule set before task indices and resume counts are
// assigned. Only narrow single-target stages whose input is available
// here. Inline rule inputs and overlay scans retain their normal selection.
func (p *rulePreparation) selectStageRules(c *Config) {
	project := p.project
	modes := c.GetRuleFilterMode()
	if project == nil || project == c || project.ScanTaskCallback == nil ||
		(!c.IsTaskLocalRuleInput() && len(c.GetRuleInput()) != 0) || len(modes) != 1 || len(project.QueryTargets) > 1 {
		return
	}
	var src *ssaapi.SourceQueryTarget
	if len(project.QueryTargets) == 1 {
		src, _ = project.QueryTargets[0].(*ssaapi.SourceQueryTarget)
		if src == nil {
			return
		}
	}
	var absent func([]*sfvm.SFI) bool
	language := c.GetLanguage()
	if project.allLanguages == ssaapi.LanguageKindSource || project.allLanguages == ssaapi.LanguageKindAll {
		language = ""
	}
	switch modes[0] {
	case string(schema.SFR_MODE_SOURCE):
		// A loaded program uses its compiled source snapshot.
		if src == nil || len(project.Programs) != 0 || localSourceDir(project) == "" {
			return
		}
		extensions := make(map[string]struct{})
		for _, path := range src.Paths() {
			extensions[filepath.Ext(path)] = struct{}{}
		}
		absent = func(codes []*sfvm.SFI) bool {
			c := statementOps(codes)
			if !hasOps(c, sfvm.OpCheckStackTop, sfvm.OpFileFilterReg, sfvm.OpUpdateRef, sfvm.OpPop, sfvm.OpAlert) || len(c) != 5 || c[2].UnaryStr != c[4].UnaryStr {
				return false
			}
			return !sourceSelectorPresent(c[1].UnaryStr, extensions)
		}
	case string(schema.SFR_MODE_SSA):
		if len(project.Programs) != 1 {
			return
		}
		prog := project.Programs[0]
		if prog == nil || prog.Program == nil || prog.IsIncrementalCompile() {
			return
		}
		language = prog.GetLanguage()
		missing := make(map[string]bool)
		mayHaveMapper := sync.OnceValue(prog.MayHaveMyBatisMapper)
		absent = func(codes []*sfvm.SFI) bool {
			name := requiredCallName(statementOps(codes))
			if name == "" {
				return alertsRequireMapper(codes) && !mayHaveMapper()
			}
			if v, ok := missing[name]; ok {
				return v
			}
			switch prog.Program.DatabaseKind {
			case ssa.ProgramCacheMemory:
				found, _, err := prog.ExactMatch(c.GetContext(), ssadb.NameMatch|ssadb.KeyMatch, name)
				missing[name] = !found && err == nil && c.GetContext().Err() == nil
			case ssa.ProgramCacheDBRead:
				// Resolve names in the program's pinned generation. Both the
				// variable and field index read this pool. ssadb.GetDBInProgram
				// re-resolves the catalog by name, so after a same-name recompile
				// it answers for the newer generation; a name that exists only in
				// the loaded program then reads as sql.ErrNoRows and would prune a
				// rule that still matches.
				db := prog.Program.Cache.DB()
				if db == nil {
					missing[name] = false
					return false
				}
				var id int64
				err := db.Model(&ssadb.IrNamePool{}).Where("name = ?", name).Select("name_id").Limit(1).Row().Scan(&id)
				missing[name] = errors.Is(err, sql.ErrNoRows)
			}
			return missing[name]
		}
	default:
		return
	}
	var allowed map[ssaconfig.Language]struct{}
	if modes[0] != string(schema.SFR_MODE_SOURCE) {
		allowed = ruleLanguageAllowlist(c.GetRuleFilterLanguageSet(), language)
	}
	if c.IsTaskLocalRuleInput() {
		rules, _, err := project.preparedRuleInputs()
		if err != nil {
			return
		}
		rules = filterTaskLocalSyntaxFlowRulesByNames(rules, c.SyntaxFlowRule)
		selected := make([]*schema.SyntaxFlowRule, 0, len(rules))
		for _, rule := range rules {
			if string(schema.ValidRuleMode(rule.Mode)) == modes[0] &&
				scanRuleMatchesLanguage(rule.Language, language, allowed, c.GetScanIgnoreLanguage()) &&
				!compiledRuleAbsent(rule.OpCodes, absent) {
				selected = append(selected, rule)
			}
		}
		p.stageRules.Store(c, selected)
		return
	}
	db := yakit.ApplySyntaxFlowRuleModeFilter(yakit.FilterSyntaxFlowRule(consts.GetGormProfileDatabase(), c.GetRuleFilter()), modes)
	rows, err := db.Select("syntax_flow_rules.id, syntax_flow_rules.language, syntax_flow_rules.op_codes").Rows()
	if err != nil {
		return
	}
	defer rows.Close()
	ids := make([]uint64, 0)
	excluded := false
	for rows.Next() {
		var id uint64
		var declared, raw sql.NullString
		if err := rows.Scan(&id, &declared, &raw); err != nil {
			return
		}
		ruleLanguage := ssaconfig.Language(declared.String)
		if !scanRuleMatchesLanguage(ruleLanguage, language, allowed, c.GetScanIgnoreLanguage()) {
			excluded = true
			continue
		}
		if compiledRuleAbsent(raw.String, absent) {
			excluded = true
			continue
		}
		ids = append(ids, id)
	}
	if rows.Err() == nil && excluded && len(ids) < 999 {
		// A nonempty ID list is required to express an empty selection in GORM.
		if len(ids) == 0 {
			ids = append(ids, 0)
		}
		c.SetRuleFilter(&ypb.SyntaxFlowRuleFilter{Ids: ids})
	}
}

func scanRuleMatchesLanguage(rule, target ssaconfig.Language, allowed map[ssaconfig.Language]struct{}, ignore bool) bool {
	rule = ssaconfig.CanonicalLanguage(rule)
	if ignore || target == "" || rule == "" || rule == ssaconfig.General {
		return true
	}
	if allowed == nil {
		return ssaconfig.SameLanguage(rule, target)
	}
	_, ok := allowed[rule]
	return ok
}

func compiledRuleAbsent(raw string, absent func([]*sfvm.SFI) bool) bool {
	if strings.HasPrefix(strings.TrimSpace(raw), "{") {
		if parsed, ok := sfvm.ToOpCodes(raw); ok {
			return absent(parsed.Opcode)
		}
	}
	return false
}

func statementOps(codes []*sfvm.SFI) []*sfvm.SFI {
	ops := make([]*sfvm.SFI, 0, len(codes))
	for _, c := range codes {
		if c == nil {
			return nil
		}
		switch c.OpCode {
		case sfvm.OpEnterStatement, sfvm.OpExitStatement, sfvm.OpAnchorScopeStart, sfvm.OpAnchorScopeEnd:
		default:
			ops = append(ops, c)
		}
	}
	return ops
}

func hasOps(codes []*sfvm.SFI, ops ...sfvm.SFVMOpCode) bool {
	if len(codes) < len(ops) {
		return false
	}
	for i, op := range ops {
		if codes[i].OpCode != op {
			return false
		}
	}
	return true
}

// Recognize an independent source filter followed by an exact call argument
// binding and a single alert on a filtered subset of that argument. No other
// root, assignment, union, or alert may contribute a finding.
func requiredCallName(c []*sfvm.SFI) string {
	if !hasOps(c, sfvm.OpCheckStackTop, sfvm.OpCompareOpcode, sfvm.OpCondition, sfvm.OpCompareString, sfvm.OpCondition, sfvm.OpUpdateRef,
		sfvm.OpCheckStackTop, sfvm.OpPushSearchExact, sfvm.OpGetCall) || c[7].UnaryInt != int(ssadb.NameMatch) {
		return ""
	}
	source, name := c[5].UnaryStr, c[7].UnaryStr
	c = c[9:]
	for hasOps(c, sfvm.OpGetCallArgs, sfvm.OpCheckStackTop, sfvm.OpPop) {
		c = c[3:]
	}
	if !hasOps(c, sfvm.OpGetCallArgs, sfvm.OpCheckStackTop, sfvm.OpUpdateRef, sfvm.OpCheckStackTop, sfvm.OpPop, sfvm.OpNewRef) {
		return ""
	}
	arg := c[2].UnaryStr
	if arg == "" || arg == source || c[5].UnaryStr != arg || strings.HasPrefix(arg, "__") {
		return ""
	}
	c = c[6:]
	for {
		switch {
		case hasOps(c, sfvm.OpCompareOpcode, sfvm.OpCondition), hasOps(c, sfvm.OpCompareString, sfvm.OpCondition):
			c = c[2:]
		case hasOps(c, sfvm.OpCompareString, sfvm.OpLogicBang, sfvm.OpCondition):
			c = c[3:]
		case hasOps(c, sfvm.OpDuplicate, sfvm.OpNativeCall, sfvm.OpGetTopDefs, sfvm.OpFilter, sfvm.OpCondition) && c[1].UnaryStr == "self":
			c = c[5:]
		default:
			if len(c) == 2 && hasOps(c, sfvm.OpUpdateRef, sfvm.OpAlert) && c[0].UnaryStr == c[1].UnaryStr && c[0].UnaryStr != "" && c[0].UnaryStr != source && c[0].UnaryStr != arg && !strings.HasPrefix(c[0].UnaryStr, "__") {
				return name
			}
			return ""
		}
	}
}

// Track empty bindings across straight-line statements when <mybatisSink>
// returns nothing. Includes can produce arbitrary values. Only downstream
// operations preserving an empty input may feed an alert.
func alertsRequireMapper(codes []*sfvm.SFI) bool {
	if !slices.ContainsFunc(codes, func(i *sfvm.SFI) bool {
		return i != nil && i.OpCode == sfvm.OpNativeCall && i.UnaryStr == ssaapi.NativeCall_MyBatisSink
	}) {
		return false
	}
	codes = statementOps(codes)
	empty := make(map[string]bool)
	sawAlert := false
	for len(codes) > 0 {
		// Every accepted expression terminates in exactly one assignment or alert.
		end := slices.IndexFunc(codes, func(i *sfvm.SFI) bool { return i.OpCode == sfvm.OpUpdateRef || i.OpCode == sfvm.OpAlert })
		if end < 0 {
			return false
		}
		c := codes[:end+1]
		codes = codes[end+1:]
		if len(c) == 1 && c[0].OpCode == sfvm.OpAlert {
			if !empty[c[0].UnaryStr] {
				return false
			}
			sawAlert = true
			continue
		}
		if c[len(c)-1].OpCode != sfvm.OpUpdateRef {
			return false
		}
		dest := c[len(c)-1].UnaryStr
		if _, seen := empty[dest]; seen || dest == "" || strings.HasPrefix(dest, "__") {
			return false
		}
		c = c[:len(c)-1]
		var noValues bool
		switch {
		case hasOps(c, sfvm.OpCheckStackTop, sfvm.OpNativeCall):
			switch c[1].UnaryStr {
			case ssaapi.NativeCall_MyBatisSink:
				if len(c) != 2 {
					return false
				}
				noValues = true
			case "include":
				if len(c) != 2 && !(len(c) == 4 && hasOps(c[2:], sfvm.OpGetCall, sfvm.OpCheckStackTop)) {
					return false
				}
			default:
				return false
			}
		case hasOps(c, sfvm.OpNewRef) && empty[c[0].UnaryStr]:
			tail := c[1:]
			switch {
			case len(tail) == 1 && (tail[0].OpCode == sfvm.OpGetTopDefs || tail[0].OpCode == sfvm.OpRemoveRef):
			case len(tail) == 1 && tail[0].OpCode == sfvm.OpNativeCall && tail[0].UnaryStr == "dataflow":
			case len(tail) == 7 && hasOps(tail, sfvm.OpDuplicate, sfvm.OpNativeCall, sfvm.OpCompareString, sfvm.OpLogicBang, sfvm.OpCondition, sfvm.OpFilter, sfvm.OpCondition) && tail[1].UnaryStr == "typeName":
			default:
				return false
			}
			noValues = true
		default:
			return false
		}
		empty[dest] = noValues
	}
	return sawAlert
}
