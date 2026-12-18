package ssaapi

import (
	"context"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	goatomic "sync/atomic"
	"time"

	"github.com/shirou/gopsutil/v4/mem"
	"go.uber.org/atomic"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils/memedit"

	"github.com/samber/lo"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memorybudget"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssabudget"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type Program struct {
	// TODO: one program may have multiple program,
	// 	 	 only one Application and multiple Library
	Program   *ssa.Program
	irProgram *ssadb.IrProgram
	// DBCache *ssa.Cache
	config         *Config
	enableDatabase bool
	// come from database will affect search operation
	comeFromDatabase bool
	closed           goatomic.Bool
	//value cache
	nodeId2ValueCache *valueTTLCache
	id                *atomic.Int64
	overlay           *ProgramOverLay

	// interRuleStateThreshold is the nodeId2ValueCache entry count above which
	// ResetInterRuleState clears the cache (and nils out cached Values' analysis
	// accumulators) at rule boundaries. Below it the 8s TTL handles eviction,
	// trading some retained state for DB read reuse. Tuned for large projects
	// where one rule can materialize hundreds of thousands of Values.
	interRuleStateThreshold int64

	// interRuleResetCount is a test-only counter of how many times
	// ResetInterRuleState actually cleared the cache. Production code never
	// reads it; tests assert it moved between rules.
	InterRuleResetCount int64

	// structBoundCache keeps one immutable path filter per compile unit.
	// A struct query used to rebuild the unit's file-path set for every rule,
	// which made the same map live once per concurrent query.
	structBoundCache sync.Map

	// auditEdgeCacheOnce builds the per-result snapshot cache on first use.
	// Report generation walks several results and rules, so one slot would
	// reload whenever a later result revisits an earlier one. The cache keeps a
	// small window of results, bounded by capacity and TTL.
	auditEdgeCacheOnce  sync.Once
	auditEdgeCacheReady goatomic.Bool
	auditEdgeSnapshots  *utils.CacheExWithKey[uint, *auditEdgeSnapshot]
}

// resetInterRuleStateCacheThreshold is the default nodeId2ValueCache entry
// count that triggers ResetInterRuleState between rules. Calibrated against
// the javacms-core scan: heavy rules add ~tens of thousands of cached Values
// per rule; clearing above 50k keeps the heavy-rule case bounded without
// forcing DB re-reads on the common small-rule case.
const resetInterRuleStateCacheThreshold = 50000

// resetInterRuleStateCacheThresholdForMemory scales the reset threshold by the
// memory the machine can actually give this scan. A cached Value costs a few
// hundred bytes once a heavy rule built its Predecessors / EffectOn / DependOn,
// so the fixed 50k threshold let one rule hold tens of megabytes of
// analysis-local state on a machine that was already close to its limit.
// Below 24 GiB available the threshold drops in steps; above it the calibrated
// 50k value stays, because there a reset costs more DB re-reads than it saves.
func resetInterRuleStateCacheThresholdForMemory() int64 {
	// An explicit operator override wins over the memory-derived steps. A
	// lower value bounds the Value graph on a machine that cannot give the
	// scan its usual headroom; the only cost is DB re-reads at rule
	// boundaries.
	if raw := strings.TrimSpace(os.Getenv("YAK_SSA_INTER_RULE_CACHE_ENTRIES")); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
			return n
		}
	}
	// Use cgroup-constrained installed memory, not MemAvailable: the threshold
	// decides when the analysis drops cached Values, so deriving it from a value
	// that moves with whatever else the machine runs makes two scans of the same
	// project reset at different points and disagree by one structural finding.
	avail := memorybudget.Total()
	if avail <= 0 {
		avail = int64(totalMemoryBytes())
	}
	switch {
	case avail <= 0 || avail >= 24<<30:
		return resetInterRuleStateCacheThreshold
	case avail >= 16<<30:
		return 30000
	case avail >= 12<<30:
		return 15000
	default:
		return 8000
	}
}

// ResetInterRuleState clears analysis-local accumulators that the scan reuses
// the same *Value objects for across rules. After a heavy rule, a cached Value
// can carry the previous rule's Predecessors / EffectOn / DependOn / anchorBits
// (built lazily during getTopDefs/getBottomUses), which (a) inflates memory and
// (b) leaks rule N's analysis into rule N+1. Reset nils those fields and clears
// the nodeId2ValueCache so the next rule re-fetches clean Values from DB.
//
// Only the analysis-local accumulators are touched; IR text / overlay / compile
// state is untouched. The fields being released are NOT part of the ssadb risk
// model (save goes through AuditNode/AuditResult), so a concurrent result
// callback holding a *Value still has a valid object — only its analysis caches
// get dropped, which the next rule rebuilds lazily.
//
// guardThreshold: only does work when the cache exceeds the threshold; small
// rules leave the cache alone for DB-read reuse.
func (p *Program) ResetInterRuleState() {
	if p == nil || utils.IsNil(p) {
		return
	}
	if p.nodeId2ValueCache == nil {
		return
	}
	if int64(p.nodeId2ValueCache.Count()) < p.interRuleStateThreshold {
		return
	}
	// Detach and clear the cache first so concurrent callers do not observe a
	// half-niled Value mid-reset, and avoid allocating a combined key map.
	entries := p.nodeId2ValueCache.DrainValues()
	p.resetAuditEdgeSnapshot()
	goatomic.AddInt64(&p.InterRuleResetCount, 1)
	for _, v := range entries {
		if v == nil {
			continue
		}
		v.Predecessors = nil
		v.EffectOn = nil
		v.DependOn = nil
		v.anchorBits = nil
		v.users = nil
		v.operands = nil
	}
}

// SetInterRuleStateThreshold sets the nodeId2ValueCache entry-count threshold that
// triggers ResetInterRuleState. Exposed for tests to force the heavy-rule path
// on small synthetic inputs (the default 50k is calibrated for real projects,
// far above what a synthetic VirtualFs program materializes). Production code
// should not call this.
func (p *Program) SetInterRuleStateThreshold(n int64) {
	if p == nil {
		return
	}
	p.interRuleStateThreshold = n
}

type Programs []*Program

func (p *Program) IsFromDatabase() bool {
	return p.comeFromDatabase
}

// MemoryFactsCoverage reports whether the program carries the relational
// memory facts required by lifetime/OOB rules. A legacy database program is
// explicitly uncovered and must be recompiled.
func (p *Program) MemoryFactsCoverage() (bool, string) {
	if p == nil || p.Program == nil {
		return false, "program is nil"
	}
	return p.Program.MemoryFactsCoverage()
}

func (p *Program) GetProgramName() string {
	if p == nil || p.Program == nil {
		return ""
	}
	return p.Program.Name
}

// TotalLines returns source total lines for the compiled program.
// Exposed for Yak scripts to read task-level code line metrics.
func (p *Program) TotalLines() int {
	if p == nil {
		return 0
	}
	if p.Program != nil && p.Program.LineCount > 0 {
		return p.Program.LineCount
	}
	if p.irProgram != nil && p.irProgram.LineCount > 0 {
		return p.irProgram.LineCount
	}
	return 0
}

// IRCount returns the number of IR instructions retained for this program,
// resident plus persisted. It is the project-size input to the scan concurrency
// budget. A program loaded from the database without a cache returns zero and
// the caller falls back to lines×density.
func (p *Program) IRCount() int {
	if p == nil || p.Program == nil || p.Program.Cache == nil {
		return 0
	}
	resident := p.Program.Cache.CountInstruction()
	// Persisted instructions are normally a subset of the resident count. Only
	// after CleanBaseline is the resident store nil and the persisted count the
	// sole survivor, so take the larger value instead of summing (which would
	// double-count a live cache).
	if persisted := p.Program.Cache.InstructionPersistedCount(); persisted > resident {
		return persisted
	}
	return resident
}

// EstimatedIRCount returns the measured IR when available, otherwise
// lines×density for this program's language. Database-loaded programs have no
// resident cache but do have LineCount, so callers must not let them contribute
// zero to a multi-target scan budget.
func (p *Program) EstimatedIRCount() int {
	if ir := p.IRCount(); ir > 0 {
		return ir
	}
	lines := p.TotalLines()
	if lines <= 0 {
		return 0
	}
	language := ""
	if p.Program != nil && p.Program.Language != "" {
		language = string(p.Program.Language)
	} else if p.irProgram != nil {
		language = string(p.irProgram.Language)
	}
	return int(float64(lines) * ssabudget.Density(language))
}

func (p *Program) GetProgramKind() ssadb.ProgramKind {
	return p.Program.ProgramKind
}

func (p *Program) GetLanguage() ssaconfig.Language {
	return p.Program.Language
}

// GetOverlay 获取增量编译的 ProgramOverLay（如果存在）
func (p *Program) GetOverlay() *ProgramOverLay {
	return p.overlay
}

// AsSyntaxFlowQueryInstance returns the SF entrypoint for this program:
// the ProgramOverLay when this program is the overlay top layer, otherwise the Program itself.
// Callers that only need SyntaxFlow should prefer this (or NewProgramFromDB) over GetOverlay().
func (p *Program) AsSyntaxFlowQueryInstance() SyntaxFlowQueryInstance {
	if p == nil {
		return nil
	}
	if overlay := p.GetOverlay(); overlay != nil && overlay.IsTopLayerProgram(p) {
		return overlay
	}
	return p
}

// IsIncrementalCompile 判断这个 program 是否是增量编译的
// 如果 IsOverlay 为 true，或者有 BaseProgramName/FileHashMap，说明这个 program 属于增量编译流程的一部分
func (p *Program) IsIncrementalCompile() bool {
	if p == nil {
		return false
	}
	if p.irProgram != nil {
		// 增量类型的判定收口在 ssadb 的行谓词上（IsIncrementalKind）
		return p.irProgram.IsIncrementalKind()
	}
	// 如果没有 irProgram，检查是否有 BaseProgramName 或 FileHashMap（向后兼容）
	if p.Program != nil {
		return p.Program.BaseProgramName != "" || len(p.Program.FileHashMap) > 0
	}
	return false
}

// IsBaseProgram 判断这个增量编译的 program 是否是 base program（第一个全量编译的 program）
// base program 是增量编译流程中的第一个 program，它的 BaseProgramName 为空
func (p *Program) IsBaseProgram() bool {
	if !p.IsIncrementalCompile() {
		return false
	}
	// base program 是增量编译的，但 BaseProgramName 为空
	if p.irProgram != nil {
		return p.irProgram.IsBaseProgramKind()
	}
	if p.Program != nil {
		return p.Program.BaseProgramName == ""
	}
	return false
}

// GetBaseProgramName 获取基础程序名称（用于增量编译）
func (p *Program) GetBaseProgramName() string {
	if p == nil {
		return ""
	}
	if p.irProgram != nil && p.irProgram.BaseProgramName != "" {
		return p.irProgram.BaseProgramName
	}
	if p.Program != nil && p.Program.BaseProgramName != "" {
		return p.Program.BaseProgramName
	}
	return ""
}

func (p *Program) GetType(name string) *Type {
	typ := p.Program.GetType(name)
	if utils.IsNil(typ) {
		return nil
	}
	return NewType(typ)
}

func (p *Program) Hash() (string, bool) {
	if p.irProgram != nil {
		// Use the name and created_at to generate the hash,
		// So that the hash will be changed when the program is recompiled.
		hash := utils.CalcSha256(p.irProgram.ProgramName, p.irProgram.UpdatedAt.String())
		return hash, true
	} else if p.Program.Name != "" {
		return utils.CalcSha256(p.Program.Name), true
	} else {
		return "", false
	}
}

// GetConfig 获取编译配置（用于访问文件性能 recorder 等）
func (p *Program) GetConfig() *Config {
	if p == nil {
		return nil
	}
	return p.config
}

func NewProgram(prog *ssa.Program, config *Config) *Program {
	p := &Program{
		Program:                 prog,
		nodeId2ValueCache:       newValueTTLCache(8 * time.Second),
		id:                      atomic.NewInt64(0),
		interRuleStateThreshold: resetInterRuleStateCacheThresholdForMemory(),
	}
	if config != nil {
		p.config = config
		p.enableDatabase = config.databaseKind != ssa.ProgramCacheMemory
		prog.SetDiagnosticsRecorder(nil)
		// 设置增量编译信息（如果存在）
		if baseProgramName := config.GetBaseProgramName(); baseProgramName != "" {
			prog.BaseProgramName = baseProgramName
		}
		if config.fileHashMap != nil && len(config.fileHashMap) > 0 {
			prog.FileHashMap = config.fileHashMap
		}
	} else {
		prog.SetDiagnosticsRecorder(nil)
	}
	return p
}

func NewTmpProgram(name string) *Program {
	// Source hits create temporary programs even for individual constants.
	// They do not need an audit-node cache: each TTL cache starts two workers
	// which otherwise outlive the hit and accumulate throughout code-scan.
	p := &Program{
		Program:                 ssa.NewTmpProgram(name),
		config:                  &Config{},
		enableDatabase:          false,
		id:                      atomic.NewInt64(0),
		interRuleStateThreshold: resetInterRuleStateCacheThresholdForMemory(),
	}
	return p
}

// Close releases query caches and the pinned IR generation after queries finish.
func (p *Program) Close() error {
	if p == nil || !p.closed.CompareAndSwap(false, true) {
		return nil
	}
	if p.nodeId2ValueCache != nil {
		p.nodeId2ValueCache.Purge()
	}
	if p.auditEdgeCacheReady.Load() && p.auditEdgeSnapshots != nil {
		p.auditEdgeSnapshots.Close()
	}
	if p.Program != nil && p.Program.Cache != nil {
		p.Program.Cache.CloseWithoutSave()
	}
	return p.Program.Close()
}

func (p *Program) DBDebug() {
	if p == nil || p.Program == nil {
		return
	}
	if p.Program.Cache != nil {
		p.Program.Cache.DebugDB()
	}
}

func (p *Program) Show() *Program {
	p.Program.Show()
	return p
}

func (p Programs) Show() Programs {
	for _, prog := range p {
		prog.Show()
	}
	return p
}

func (p *Program) IsNil() bool {
	return utils.IsNil(p) || utils.IsNil(p.Program)
}

func (p *Program) GetErrors() ssa.SSAErrors {
	return p.Program.GetErrors()
}

func (p *Program) Ref(name string) Values {
	return p.refWithExcludeFiles(name, nil)
}

// refWithExcludeFiles 搜索变量，支持排除指定文件
// excludeFiles: 要排除的文件路径列表（规范化后的路径，如 "/test.go"）
func (p *Program) refWithExcludeFiles(name string, excludeFiles []string) Values {
	return lo.FilterMap(
		ssa.MatchInstructionsByVariableWithExcludeFiles(
			context.Background(), p.Program, ssadb.ExactCompare, ssadb.NameMatch, name, excludeFiles,
		),
		func(i ssa.Instruction, _ int) (*Value, bool) {
			if v, err := p.NewValue(i); err != nil {
				return nil, false
			} else {
				return v, true
			}
		},
	)
}

// refWithIncludeFiles 搜索变量，仅保留 includeFiles 中的结果
func (p *Program) refWithIncludeFiles(name string, includeFiles []string) Values {
	if len(includeFiles) == 0 {
		return nil
	}
	return lo.FilterMap(
		ssa.MatchInstructionsByVariableWithIncludeFiles(
			context.Background(), p.Program, ssadb.ExactCompare, ssadb.NameMatch, name, includeFiles,
		),
		func(i ssa.Instruction, _ int) (*Value, bool) {
			if v, err := p.NewValue(i); err != nil {
				return nil, false
			} else {
				return v, true
			}
		},
	)
}

func (p *Program) GetAllOffsetItemsBefore(offset int) []*ssa.OffsetItem {
	p.Program.OffsetRLock()
	defer p.Program.OffsetRUnlock()
	offsetSortedSlice := p.Program.OffsetSortedSlice
	index := sort.SearchInts(offsetSortedSlice, offset)
	if index < len(offsetSortedSlice) && offsetSortedSlice[index] > offset && index > 0 {
		index--
	}
	beforeSlice := offsetSortedSlice[:index]

	return lo.Filter(
		lo.Map(beforeSlice, func(offset int, _ int) *ssa.OffsetItem {
			return p.Program.OffsetMap[offset]
		}),
		func(v *ssa.OffsetItem, _ int) bool {
			return v.GetVariable() != nil
		},
	)
}

func (v *Value) NewConstValue(i any, rng ...*memedit.Range) *Value {
	return v.ParentProgram.NewConstValue(i, rng...)
}

func (p *Program) NewConstValue(i any, rng ...*memedit.Range) *Value {
	value := ssa.NewConst(i)
	if len(rng) > 0 {
		value.SetRange(rng[0])
	}
	v, err := p.NewValue(value)
	_ = err // ignore error
	return v
}

// normal from ssa value
func (v *Value) NewValue(value ssa.Instruction) *Value {
	if utils.IsNil(value) {
		// TODO(scan-log): caller should guard; common when GetValueById fails on FromDatabase program.
		log.Debugf("NewValue: skip nil instruction")
		return nil
	}
	var iv *Value
	var err error
	iv, err = v.ParentProgram.NewValue(value)
	if err != nil {
		log.Errorf("NewValue: new value failed: %v", err)
		return nil
	}
	return iv
}

func (p *Program) NewValue(inst ssa.Instruction) (*Value, error) {
	if utils.IsNil(inst) {
		// TODO(scan-log): split-compile + lazy IR reload can surface nil here during TopDef/BottomUse.
		return nil, utils.Errorf("instruction is nil")
	}
	// NewValue is called per instruction in hot dataflow paths, so the struct
	// allocation is pooled (A1). acquireValue returns a fully zeroed struct with a
	// brand-new identity: every Value here is independent even if its underlying
	// memory came from the pool. uid stays unique via p.id.Inc().
	v := acquireValue()
	v.ParentProgram = p
	v.uid = p.id.Inc()

	// if lazy, get the real inst
	checkInst := inst
	// if inst.IsLazy() {
	// 	checkInst = inst.Self()
	// }
	if n, ok := checkInst.(ssa.Value); ok {
		v.innerValue = n
	}
	if n, ok := checkInst.(ssa.User); ok {
		v.innerUser = n
	}
	if v.innerValue == nil && v.innerUser == nil {
		// The value was never observed by any caller, so it is safe to hand the
		// struct back to the pool instead of leaking it to the GC.
		releaseValue(v)
		return nil, utils.Errorf("instruction is not a value or user: %s", inst.String())
	}
	return v, nil
}

// from ssa id  (IrCode)
func (p *Program) GetValueById(id int64) (*Value, error) {
	val, ok := p.Program.GetInstructionById(id)
	if !ok || val == nil {
		return nil, utils.Errorf("instruction not found: %d", id)
	}
	v, err := p.NewValue(val)
	if err != nil {
		return nil, err
	}
	return v, nil
}

func (p *Program) GetValueByIdMust(id int64) *Value {
	v, err := p.GetValueById(id)
	if err != nil {
		log.Errorf("GetValueByIdMust: %v", err)
	}
	return v
}

func (p *Program) getValueByIdFromOverlay(id int64) (*Value, error) {
	if p == nil || p.overlay == nil {
		return nil, utils.Errorf("instruction not found: %d", id)
	}
	ov := p.overlay
	for i := len(ov.Diff) - 1; i >= 0; i-- {
		layer := ov.Diff[i]
		if layer == nil || layer.Program == nil || layer.Program == p {
			continue
		}
		v, err := layer.Program.GetValueById(id)
		if err == nil && v != nil {
			return v, nil
		}
	}
	if ov.Base != nil && ov.Base != p {
		v, err := ov.Base.GetValueById(id)
		if err == nil && v != nil {
			return v, nil
		}
	}
	return nil, utils.Errorf("instruction not found: %d", id)
}

// from audit node id
func (v *Value) NewValueFromAuditNode(nodeID string) *Value {
	value := v.ParentProgram.NewValueFromAuditNode(ssadb.GetDB(), nodeID)
	return value
}

func (p *Program) NewValueFromAuditNode(db *gorm.DB, nodeID string) *Value {
	if nodeID == "" {
		return nil
	}
	if db == nil {
		db = ssadb.GetDB()
	}

	// check cache
	if p.nodeId2ValueCache != nil {
		if val, ok := p.nodeId2ValueCache.Get(nodeID); ok {
			return val
		}
	}

	auditNode, err := ssadb.GetAuditNodeById(db, nodeID)
	if err != nil {
		log.Errorf("NewValueFromDB: audit node not found: %v", nodeID)
		return nil
	}
	// if auditNode is -1,check it.
	if auditNode.IRCodeID == -1 {
		var rangeIf *memedit.Range
		var memEditor *memedit.MemEditor
		if auditNode.TmpValueFileHash != "" {
			if editor, found := p.Program.GetEditorByHash(auditNode.TmpValueFileHash); !found {
				err = utils.Errorf("get editor by hash failed: %s", auditNode.TmpValueFileHash)
			} else {
				memEditor = editor
				err = nil
			}
			if err != nil {
				log.Errorf("NewValueFromDB: get ir source from hash failed: %v", err)
			} else {
				if auditNode.TmpStartOffset == -1 || auditNode.TmpEndOffset == -1 {
					rangeIf = memEditor.GetRangeOffset(0, memEditor.CodeLength())
				} else {
					rangeIf = memEditor.GetRangeOffset(auditNode.TmpStartOffset, auditNode.TmpEndOffset)
				}
			}
		}
		val := p.NewConstValue(auditNode.TmpValue, rangeIf)
		val.auditNode = auditNode
		return val
	}
	val, err := p.GetValueById(auditNode.IRCodeID)
	if err != nil {
		val, err = p.getValueByIdFromOverlay(auditNode.IRCodeID)
		if err != nil {
			log.Errorf("NewValueFromDB: get value by id failed: %v", err)
			return nil
		}
	}
	val.auditNode = auditNode

	// save cache
	if p.nodeId2ValueCache != nil {
		p.nodeId2ValueCache.Set(nodeID, val)
	}

	return val
}

func (p *Program) HasSavedDB() bool {
	return p.enableDatabase
}

// totalMemoryBytes reports installed memory, which is stable for the process.
func totalMemoryBytes() uint64 {
	vm, err := mem.VirtualMemory()
	if err != nil || vm == nil {
		return 0
	}
	return vm.Total
}

// availableMemoryBytes reports the memory the OS says is usable right now.
// It returns 0 when the platform cannot answer, and callers then keep the
// calibrated defaults instead of guessing.
func availableMemoryBytes() uint64 {
	vm, err := mem.VirtualMemory()
	if err != nil || vm == nil {
		return 0
	}
	return vm.Available
}
