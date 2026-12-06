package ssaapi

import (
	"context"

	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// StructQueryTarget is a SyntaxFlow feed root for mode=struct rules.
// It must not embed *Program: unimplemented ValueOperator methods would scan
// the whole program.
type StructQueryTarget struct {
	prog  *Program
	unit  *ssa.CompileUnit
	bound *structBound
	// Only populated for the immutable compile-time scan of a completed unit.
	opcodeIndex   map[ssa.Opcode][]ssa.Instruction
	residentIndex *structResidentOpcodeIndex
}

// A completed batch is immutable during its scans. Build its opcode buckets
// lazily once, then let each unit cache just its own matching instructions.
// This index must never survive the batch's scan/persist stage.
type structResidentOpcodeIndex struct {
	prog        *ssa.Program
	programName string
	index       map[ssa.Opcode][]ssa.Instruction
	byFile      map[string]map[ssa.Opcode][]ssa.Instruction
	byLibrary   map[*ssa.Program]map[ssa.Opcode][]ssa.Instruction
	extern      map[ssa.Opcode][]ssa.Instruction
	pathless    map[ssa.Opcode][]ssa.Instruction
	indexed     bool
	files       []string
	matches     map[structVariableQuery][]structVariableMatch
}

type structVariableQuery struct {
	compare ssadb.CompareMode
	mode    ssadb.MatchMode
	pattern string
}

type structVariableMatch struct {
	inst ssa.Instruction
	path string
}

func (i *structResidentOpcodeIndex) matchVariable(ctx context.Context, query structVariableQuery, bound *structBound) []ssa.Instruction {
	matches, found := i.matches[query]
	if !found {
		// Glob and regex lookups may reload spilled instructions before
		// applying the file filter. Resolve the candidates once per batch
		// and retain only the matches from files in the current batch.
		insts := ssa.MatchInstructionsByVariableWithIncludeFiles(ctx, i.prog, query.compare, query.mode, query.pattern, i.files)
		matches = make([]structVariableMatch, 0, len(insts))
		for _, inst := range insts {
			matches = append(matches, structVariableMatch{inst: inst, path: ssa.InstructionFilePath(inst)})
		}
		if i.matches == nil {
			i.matches = make(map[structVariableQuery][]structVariableMatch)
		}
		i.matches[query] = matches
	}
	var insts []ssa.Instruction
	for _, match := range matches {
		if ssadb.PathPassesFileFilter(match.path, bound.files, ssadb.FileFilterInclude, bound.programName) {
			insts = append(insts, match.inst)
		}
	}
	return insts
}

func (i *structResidentOpcodeIndex) ensureIndex() {
	if i == nil || i.indexed {
		return
	}
	i.indexed = true
	i.index = ssa.IndexResidentInstructionsByOpcode(i.prog, nil)
	i.byFile = make(map[string]map[ssa.Opcode][]ssa.Instruction)
	i.byLibrary = make(map[*ssa.Program]map[ssa.Opcode][]ssa.Instruction)
	i.extern = make(map[ssa.Opcode][]ssa.Instruction)
	i.pathless = make(map[ssa.Opcode][]ssa.Instruction)
	i.programName = i.prog.GetProgramName()
	for opcode, insts := range i.index {
		for _, inst := range insts {
			if inst.IsExtern() || opcode == ssa.SSAOpcodeExternLib {
				i.extern[opcode] = append(i.extern[opcode], inst)
				continue
			}
			if fp := ssa.InstructionFilePath(inst); fp != "" {
				path := ssadb.NormalizeFilePath(fp)
				appendStructOpcodeBucket(i.byFile, path, opcode, inst)
				if stripped := ssadb.NormalizeFilePath(utils.StripProgramNamePrefix(fp, i.programName)); stripped != "" && stripped != path {
					appendStructOpcodeBucket(i.byFile, stripped, opcode, inst)
				}
			} else {
				i.pathless[opcode] = append(i.pathless[opcode], inst)
			}
			if p := inst.GetProgram(); p != nil && p.ProgramKind == ssa.Library {
				appendStructOpcodeBucket(i.byLibrary, p, opcode, inst)
			}
		}
	}
}

func appendStructOpcodeBucket[K comparable](index map[K]map[ssa.Opcode][]ssa.Instruction, key K, opcode ssa.Opcode, inst ssa.Instruction) {
	bucket := index[key]
	if bucket == nil {
		bucket = make(map[ssa.Opcode][]ssa.Instruction)
		index[key] = bucket
	}
	bucket[opcode] = append(bucket[opcode], inst)
}

func (i *structResidentOpcodeIndex) get(opcode ssa.Opcode, bound *structBound) []ssa.Instruction {
	if i == nil {
		return nil
	}
	i.ensureIndex()
	if bound == nil {
		return i.index[opcode]
	}
	var out []ssa.Instruction
	seen := make(map[int64]struct{})
	add := func(insts []ssa.Instruction) {
		for _, inst := range insts {
			id := inst.GetId()
			if _, ok := seen[id]; !ok && bound.Allow(inst) {
				seen[id] = struct{}{}
				out = append(out, inst)
			}
		}
	}
	if bound.programName != i.programName {
		// Alias buckets were built for the indexed program name.
		add(i.index[opcode])
		return out
	}
	add(i.extern[opcode])
	if len(bound.files) != 0 {
		add(i.pathless[opcode])
		i.visitBoundFileBuckets(bound, func(bucket map[ssa.Opcode][]ssa.Instruction) bool {
			add(bucket[opcode])
			return false
		})
	}
	add(i.byLibrary[bound.lib][opcode])
	return out
}

// File buckets have normalized keys. PathInFileSet also accepts each key with
// its first slash removed, including for buckets whose key starts with //.
func (i *structResidentOpcodeIndex) visitBoundFileBuckets(bound *structBound, visit func(map[ssa.Opcode][]ssa.Instruction) bool) bool {
	for path := range bound.files {
		if bucket := i.byFile[path]; bucket != nil && visit(bucket) {
			return true
		}
		alias := "/" + path
		if _, exists := bound.files[alias]; !exists {
			if bucket := i.byFile[alias]; bucket != nil && visit(bucket) {
				return true
			}
		}
	}
	return false
}

// hasResidentForBound reports whether at least one non-extern resident
// instruction with a source path or library in the current batch belongs to
// the bound. Only proven resident-opcode queries may use it for pruning.
func (i *structResidentOpcodeIndex) hasResidentForBound(bound *structBound) bool {
	if i == nil || bound == nil || (len(bound.files) == 0 && bound.lib == nil) {
		return true
	}
	i.ensureIndex()
	if bound.programName != i.programName || len(i.byLibrary[bound.lib]) > 0 {
		return true
	}
	return i.visitBoundFileBuckets(bound, func(map[ssa.Opcode][]ssa.Instruction) bool { return true })
}

var _ sfvm.ValueOperator = (*StructQueryTarget)(nil)

func NewStructQueryTarget(prog *Program, unit *ssa.CompileUnit, bound *structBound) *StructQueryTarget {
	if bound == nil && unit != nil && prog != nil && prog.Program != nil {
		bound = prog.getStructBound(unit)
	}
	return &StructQueryTarget{prog: prog, unit: unit, bound: bound}
}

func (t *StructQueryTarget) ResultProgram() *Program {
	if t == nil {
		return nil
	}
	return t.prog
}

func (t *StructQueryTarget) Unit() *ssa.CompileUnit {
	if t == nil {
		return nil
	}
	return t.unit
}

func (t *StructQueryTarget) String() string {
	if t == nil || t.unit == nil {
		return "struct-query"
	}
	return "struct-query:" + t.unit.Key
}

func (t *StructQueryTarget) IsMap() bool  { return false }
func (t *StructQueryTarget) IsList() bool { return false }
func (t *StructQueryTarget) IsEmpty() bool {
	return t == nil || t.prog == nil || t.prog.Program == nil
}
func (t *StructQueryTarget) ShouldUseConditionCandidate() bool { return true }
func (t *StructQueryTarget) GetOpcode() string {
	return ssa.SSAOpcode2Name[ssa.SSAOpcodeUnKnow]
}
func (t *StructQueryTarget) GetBinaryOperator() string {
	return ssa.SSAOpcode2Name[ssa.SSAOpcodeUnKnow]
}
func (t *StructQueryTarget) GetUnaryOperator() string {
	return ssa.SSAOpcode2Name[ssa.SSAOpcodeUnKnow]
}
func (t *StructQueryTarget) GetCalled() (sfvm.Values, error) {
	return nil, utils.Error("struct query target is not supported called")
}
func (t *StructQueryTarget) GetCallActualParams(int, bool) (sfvm.Values, error) {
	return nil, utils.Error("struct query target is not supported call actual params")
}
func (t *StructQueryTarget) GetFields() (sfvm.Values, error) {
	return sfvm.NewEmptyValues(), nil
}
func (t *StructQueryTarget) GetSyntaxFlowUse() (sfvm.Values, error) {
	return nil, utils.Error("struct query target is not supported syntax flow use")
}
func (t *StructQueryTarget) GetSyntaxFlowDef() (sfvm.Values, error) {
	return nil, utils.Error("struct query target is not supported syntax flow def")
}
func (t *StructQueryTarget) GetSyntaxFlowTopDef(*sfvm.SFFrameResult, *sfvm.Config, ...*sfvm.RecursiveConfigItem) (sfvm.Values, error) {
	return nil, utils.Error("struct query target is not supported syntax flow top def")
}
func (t *StructQueryTarget) GetSyntaxFlowBottomUse(*sfvm.SFFrameResult, *sfvm.Config, ...*sfvm.RecursiveConfigItem) (sfvm.Values, error) {
	return nil, utils.Error("struct query target is not supported syntax flow bottom use")
}
func (t *StructQueryTarget) ListIndex(int) (sfvm.ValueOperator, error) {
	return nil, utils.Error("struct query target is not supported list index")
}
func (t *StructQueryTarget) AppendPredecessor(sfvm.ValueOperator, ...sfvm.AnalysisContextOption) error {
	return nil
}
func (t *StructQueryTarget) CompareConst(*sfvm.ConstComparator) bool { return false }
func (t *StructQueryTarget) NewConst(i any, rng ...*memedit.Range) sfvm.ValueOperator {
	if t == nil || t.prog == nil {
		return nil
	}
	return t.prog.NewConstValue(i, rng...)
}
func (t *StructQueryTarget) GetAnchorBitVector() *utils.BitVector { return nil }
func (t *StructQueryTarget) SetAnchorBitVector(*utils.BitVector)  {}

func (t *StructQueryTarget) Recursive(f func(sfvm.ValueOperator) error) error {
	if t == nil {
		return nil
	}
	return f(t)
}

func (t *StructQueryTarget) allowInstruction(inst ssa.Instruction) bool {
	if !t.bound.Allow(inst) {
		return false
	}
	index := t.residentIndex
	if index == nil || len(index.files) == 0 || index.prog.DatabaseKind != ssa.ProgramCacheDBWrite ||
		t.bound == nil || inst == nil || inst.GetId() <= 0 || inst.IsExtern() || inst.GetOpcode() == ssa.SSAOpcodeExternLib ||
		inst.GetProgram() == t.bound.lib || ssa.InstructionFilePath(inst) != "" {
		return true
	}
	// A traversal can reload a spilled instruction without its source range.
	// Its enclosing function can still identify the source of the earlier batch.
	if function := inst.GetFunc(); function != nil {
		path := ssa.InstructionFilePath(function)
		return ssadb.PathPassesFileFilter(path, t.bound.files, ssadb.FileFilterInclude, t.bound.programName)
	}
	return true
}

func (t *StructQueryTarget) filterTraversal(values sfvm.Values) sfvm.Values {
	var out []sfvm.ValueOperator
	_ = values.Recursive(func(operator sfvm.ValueOperator) error {
		if value, ok := operator.(*Value); !ok || value == nil || t.allowInstruction(value.getValue()) {
			out = append(out, operator)
		}
		return nil
	})
	return sfvm.NewValues(out)
}

func (t *StructQueryTarget) allowedInsts(insts []ssa.Instruction) Values {
	if t == nil || t.prog == nil {
		return nil
	}
	var out Values
	for _, inst := range insts {
		if inst == nil {
			continue
		}
		if !t.allowInstruction(inst) {
			continue
		}
		val, err := t.prog.NewValue(inst)
		if err != nil || val == nil {
			continue
		}
		out = append(out, val)
	}
	return out
}

func (t *StructQueryTarget) CompareOpcode(opcodeItems *sfvm.OpcodeComparator) (sfvm.Values, []bool) {
	if t == nil || t.prog == nil || t.prog.Program == nil || opcodeItems == nil {
		return sfvm.NewEmptyValues(), nil
	}
	insts := t.matchOpcodes(opcodeItems.Opcodes...)
	return ToSFVMValues(t.allowedInsts(insts)), nil
}

func (t *StructQueryTarget) matchOpcodes(opcodes ...ssa.Opcode) []ssa.Instruction {
	if t == nil || t.prog == nil || t.prog.Program == nil {
		return nil
	}
	prog := t.prog.Program
	if structScanUseDatabase(prog) {
		return ssa.MatchInstructionByOpcodesWithFileFilter(t.queryCtx(), prog, t.includeFiles(), nil, opcodes...)
	}
	if t.opcodeIndex != nil {
		var out []ssa.Instruction
		seen := make(map[ssa.Opcode]bool, len(opcodes))
		for _, opcode := range opcodes {
			if !seen[opcode] {
				if _, cached := t.opcodeIndex[opcode]; !cached && t.residentIndex != nil {
					t.opcodeIndex[opcode] = t.residentIndex.get(opcode, t.bound)
				}
				out = append(out, t.opcodeIndex[opcode]...)
				seen[opcode] = true
			}
		}
		return out
	}
	return ssa.MatchInstructionByOpcodesResident(prog, opcodes...)
}

func (t *StructQueryTarget) queryCtx() context.Context {
	if t != nil && t.prog != nil && t.prog.config != nil && t.prog.config.ctx != nil {
		return t.prog.config.ctx
	}
	return context.Background()
}

func structScanUseDatabase(prog *ssa.Program) bool {
	if prog == nil {
		return false
	}
	if prog.DatabaseKind == ssa.ProgramCacheDBRead {
		return true
	}
	if prog.Cache == nil {
		return false
	}
	return prog.Cache.IsClosed() || prog.Cache.IsCleaned()
}

func (t *StructQueryTarget) CompareString(comparator *sfvm.StringComparator) (sfvm.Values, []bool) {
	if t == nil || t.prog == nil {
		return sfvm.NewEmptyValues(), nil
	}
	var findCalls func() []ssa.Instruction
	if t.prog.Program != nil && !structScanUseDatabase(t.prog.Program) {
		// A compile-time unit can only match its resident calls. The program
		// opcode search would query the partial DB and miss the current unit.
		findCalls = func() []ssa.Instruction { return t.matchOpcodes(ssa.SSAOpcodeCall) }
	}
	vals, _ := t.prog.compareStringWithCalls(comparator, t.includeFiles(), nil, findCalls)
	return t.filterTraversal(vals), nil
}

func (t *StructQueryTarget) ExactMatch(ctx context.Context, mod ssadb.MatchMode, s string) (bool, sfvm.Values, error) {
	return t.matchVariable(ctx, ssadb.ExactCompare, mod, s)
}
func (t *StructQueryTarget) GlobMatch(ctx context.Context, mod ssadb.MatchMode, g string) (bool, sfvm.Values, error) {
	return t.matchVariable(ctx, ssadb.GlobCompare, mod, g)
}
func (t *StructQueryTarget) RegexpMatch(ctx context.Context, mod ssadb.MatchMode, re string) (bool, sfvm.Values, error) {
	return t.matchVariable(ctx, ssadb.RegexpCompare, mod, re)
}

func (t *StructQueryTarget) includeFiles() []string {
	if t == nil || t.unit == nil {
		return nil
	}
	return t.unit.Files
}

func (t *StructQueryTarget) matchVariable(ctx context.Context, compareMode ssadb.CompareMode, mod ssadb.MatchMode, pattern string) (bool, sfvm.Values, error) {
	if t == nil || t.prog == nil || t.prog.Program == nil {
		return false, sfvm.NewEmptyValues(), nil
	}
	var insts []ssa.Instruction
	if index := t.residentIndex; index != nil && index.prog.DatabaseKind == ssa.ProgramCacheDBWrite &&
		t.bound != nil && len(t.bound.files) > 0 && len(index.files) > 0 {
		insts = index.matchVariable(ctx, structVariableQuery{compareMode, mod, pattern}, t.bound)
	} else {
		insts = ssa.MatchInstructionsByVariableWithIncludeFiles(ctx, t.prog.Program, compareMode, mod, pattern, t.includeFiles())
	}
	vals := t.allowedInsts(insts)
	return len(vals) > 0, ToSFVMValues(vals), nil
}

func (t *StructQueryTarget) FileFilter(path string, match string, rule map[string]string, rule2 []string) (sfvm.Values, error) {
	if t == nil || t.prog == nil {
		return nil, nil
	}
	vals, err := t.prog.FileFilter(path, match, rule, rule2)
	if err != nil {
		return vals, err
	}
	return filterSFVMValuesByStructBound(t.bound, vals), nil
}

func (t *StructQueryTarget) SyntaxFlowWithError(i string, opts ...QueryOption) (*SyntaxFlowResult, error) {
	return t.syntaxFlow(opts, QueryWithRuleContent(i))
}

func (t *StructQueryTarget) SyntaxFlowRule(rule *schema.SyntaxFlowRule, opts ...QueryOption) (*SyntaxFlowResult, error) {
	if t == nil {
		return nil, utils.Error("nil StructQueryTarget")
	}
	if rule != nil && !rule.IsStructMode() {
		return nil, utils.Errorf(
			"struct target cannot execute non-struct rule %s (mode=%s)",
			rule.RuleName,
			schema.ValidRuleMode(rule.Mode),
		)
	}
	return t.syntaxFlow(opts, QueryWithRule(rule))
}

func (t *StructQueryTarget) syntaxFlow(opts []QueryOption, ruleOpt QueryOption) (*SyntaxFlowResult, error) {
	if t == nil || t.unit == nil {
		return nil, utils.Error("nil StructQueryTarget")
	}
	all := make([]QueryOption, 0, len(opts)+4)
	all = append(all, QueryWithValue(t), QueryWithResultProgram(t.prog), QueryWithStruct(t.unit), ruleOpt)
	all = append(all, opts...)
	return QuerySyntaxflow(all...)
}

func (t *StructQueryTarget) GetProgramName() string {
	if t == nil || t.prog == nil {
		return ""
	}
	return t.prog.GetProgramName()
}

func (t *StructQueryTarget) GetLanguage() ssaconfig.Language {
	if t == nil || t.prog == nil {
		return ssaconfig.General
	}
	return t.prog.GetLanguage()
}

func (t *StructQueryTarget) IsIncrementalCompile() bool {
	if t == nil || t.prog == nil {
		return false
	}
	return t.prog.IsIncrementalCompile()
}
func (t *StructQueryTarget) IsBaseProgram() bool {
	if t == nil || t.prog == nil {
		return true
	}
	return t.prog.IsBaseProgram()
}
func (t *StructQueryTarget) GetBaseProgramName() string {
	if t == nil || t.prog == nil {
		return ""
	}
	return t.prog.GetBaseProgramName()
}
func (t *StructQueryTarget) Recompile(inputOpt ...ssaconfig.Option) error {
	return nil
}

var _ SyntaxFlowQueryInstance = (*StructQueryTarget)(nil)
