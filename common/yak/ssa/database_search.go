package ssa

import (
	"context"
	"regexp"

	"github.com/gobwas/glob"
	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/utils/diagnostics"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"golang.org/x/exp/slices"
)

func MatchInstructionByOpcodes(ctx context.Context, prog *Program, opcodes ...Opcode) []Instruction {
	return MatchInstructionByOpcodesWithFileFilter(ctx, prog, nil, nil, opcodes...)
}

// MatchInstructionByOpcodesWithFileFilter matches opcodes then applies include/exclude file filters.
// Empty file path is kept (extern/lib). includeFiles takes precedence when non-empty.
func MatchInstructionByOpcodesWithFileFilter(
	ctx context.Context,
	prog *Program,
	includeFiles, excludeFiles []string,
	opcodes ...Opcode,
) []Instruction {
	return MatchInstructionByOpcodesWithFileFilterAccept(ctx, prog, includeFiles, excludeFiles, nil, opcodes...)
}

// MatchInstructionByOpcodesWithFileFilterAccept is
// MatchInstructionByOpcodesWithFileFilter with a per-instruction admission
// callback. It lets a program-wide opcode fanout (`*?{opcode: const}` etc.)
// charge the rule work budget before materializing each value; a rejected
// instruction stops the walk and the admitted prefix is returned.
func MatchInstructionByOpcodesWithFileFilterAccept(
	ctx context.Context,
	prog *Program,
	includeFiles, excludeFiles []string,
	accept func(int64) bool,
	opcodes ...Opcode,
) []Instruction {
	var insts []Instruction
	_ = diagnostics.TrackLow("ssa.MatchInstructionByOpcodes", func() error {
		insts = matchInstructionByOpcodes(ctx, prog, includeFiles, excludeFiles, accept, opcodes...)
		// SQL already dropped rows whose ir_sources hash the filter rejects, but
		// a row without a source hash (or without an ir_sources row) has no file
		// path in the database. Those are kept by the SQL pass and resolved
		// through the instruction's own editor here, exactly like the previous
		// in-memory-only path.
		if len(includeFiles) > 0 || len(excludeFiles) > 0 {
			insts = filterInstructionsByFiles(prog, insts, includeFiles, excludeFiles)
		}
		return nil
	})
	return insts
}

// MatchInstructionByOpcodesResident walks live IR only (no DB). Used by
// compile-time struct-mode scan on ProgramCacheDBWrite programs.
func MatchInstructionByOpcodesResident(prog *Program, opcodes ...Opcode) []Instruction {
	if prog == nil || prog.Cache == nil {
		return nil
	}
	var insts []Instruction
	for _, inst := range prog.Cache.residentInstructions() {
		if inst == nil {
			continue
		}
		if slices.Contains(opcodes, inst.GetOpcode()) {
			insts = append(insts, inst)
		}
	}
	return insts
}

// IndexResidentInstructionsByOpcode snapshots live IR for one read-only scan.
// The caller owns its lifetime and must discard it before building more IR.
func IndexResidentInstructionsByOpcode(prog *Program, allow func(Instruction) bool) map[Opcode][]Instruction {
	index := make(map[Opcode][]Instruction)
	if prog == nil || prog.Cache == nil || prog.Cache.instructions == nil {
		return index
	}
	for _, inst := range prog.Cache.instructions.snapshotResident() {
		if inst == nil || (allow != nil && !allow(inst)) {
			continue
		}
		opcode := inst.GetOpcode()
		index[opcode] = append(index[opcode], inst)
	}
	return index
}

// InstructionFilePath is the exported form of getInstructionFilePath.
func InstructionFilePath(inst Instruction) string {
	return getInstructionFilePath(inst)
}

func matchInstructionByOpcodes(ctx context.Context, prog *Program, includeFiles, excludeFiles []string, accept func(int64) bool, opcodes ...Opcode) []Instruction {
	var insts []Instruction
	allow := func(inst Instruction) bool {
		if inst == nil {
			return false
		}
		return accept == nil || accept(inst.GetId())
	}
	switch prog.DatabaseKind {
	case ProgramCacheMemory:
		store := prog.Cache.instructions
		store.opcodeMu.Lock()
		defer store.opcodeMu.Unlock()
		if store.opcodeIndex == nil {
			store.opcodeIndex = IndexResidentInstructionsByOpcode(prog, nil)
			store.hasOpcodeIndex.Store(true)
		}
		for i, op := range opcodes {
			if !slices.Contains(opcodes[:i], op) {
				for _, inst := range store.opcodeIndex[op] {
					if !allow(inst) {
						// Budget admission stopped the walk; keep what was admitted
						// and let the caller's ctx-bail path finish the rule.
						return filterInstructionsByFiles(prog, insts, includeFiles, excludeFiles)
					}
					insts = append(insts, inst)
				}
			}
		}
		// Resident instructions carry their editor, so the filter runs in
		// memory; there is no SQL pass to push it into.
		insts = filterInstructionsByFiles(prog, insts, includeFiles, excludeFiles)
	case ProgramCacheDBRead, ProgramCacheDBWrite:
		// The database applies include/exclude while plucking ids, so excluded
		// files are never read and no LazyInstruction is built for them.
		ch := ssadb.SearchIrCodeByOpcodesWithFileFilter(prog.Cache.db.New(), ctx,
			prog.Name,
			includeFiles, excludeFiles,
			lo.Map(opcodes, func(opcode Opcode, index int) int {
				return int(opcode)
			})...,
		)
		for ir := range ch {
			inst, err := instructionFromReadRow(ir, prog)
			if err != nil {
				log.Errorf("NewLazyInstructionFromIrCode failed: %v", err)
				continue
			}
			if !allow(inst) {
				break
			}
			insts = append(insts, inst)
		}
	}
	return insts
}

func filterInstructionsByFiles(prog *Program, insts []Instruction, includeFiles, excludeFiles []string) []Instruction {
	if len(insts) == 0 || (len(includeFiles) == 0 && len(excludeFiles) == 0) {
		return insts
	}
	progName := ""
	if prog != nil {
		progName = prog.Name
	}
	include := ssadb.NewFilePathMatcher(includeFiles, ssadb.FileFilterInclude, progName)
	exclude := ssadb.NewFilePathMatcher(excludeFiles, ssadb.FileFilterExclude, progName)
	// A lazy instruction carries its source hash and path in the IR row, so the
	// filter resolves the path without materializing the instruction. One
	// lookup per hash serves every instruction of that file; an unresolved hash
	// falls back to the range editor.
	type sourcePath struct {
		path     string
		resolved bool
	}
	pathCache := make(map[string]sourcePath)
	out := make([]Instruction, 0, len(insts))
	for _, inst := range insts {
		filePath := ""
		resolved := false
		if lazy, ok := inst.(interface {
			GetSourceFileHash() string
			GetSourceFilePath() (string, bool)
		}); ok {
			hash := lazy.GetSourceFileHash()
			if hash != "" {
				cached, found := pathCache[hash]
				if !found {
					cached.path, cached.resolved = lazy.GetSourceFilePath()
					pathCache[hash] = cached
				}
				filePath, resolved = cached.path, cached.resolved
			}
		}
		if !resolved {
			filePath = getInstructionFilePath(inst)
		}
		if !include.Allow(filePath) {
			continue
		}
		if !exclude.Allow(filePath) {
			continue
		}
		out = append(out, inst)
	}
	return out
}

func MatchInstructionsByVariable(
	ctx context.Context,
	prog *Program,
	compareMode ssadb.CompareMode,
	matchMode ssadb.MatchMode,
	name string,
) (res []Instruction) {
	return MatchInstructionsByVariableWithExcludeFiles(ctx, prog, compareMode, matchMode, name, nil)
}

// MatchInstructionsByVariableWithExcludeFiles 搜索变量，支持排除指定文件
// excludeFiles: 要排除的文件路径列表（规范化后的路径，如 "/test.go"）
func MatchInstructionsByVariableWithExcludeFiles(
	ctx context.Context,
	prog *Program,
	compareMode ssadb.CompareMode,
	matchMode ssadb.MatchMode,
	name string,
	excludeFiles []string,
) (res []Instruction) {
	return matchInstructionsByVariableWithFileFilter(ctx, prog, compareMode, matchMode, name, excludeFiles, nil, nil)
}

// MatchInstructionsByVariableWithExcludeFilesFilter is
// MatchInstructionsByVariableWithExcludeFiles with a per-id admission callback.
// A rejected id stops the scan; res holds the ids accepted before that.
func MatchInstructionsByVariableWithExcludeFilesFilter(
	ctx context.Context,
	prog *Program,
	compareMode ssadb.CompareMode,
	matchMode ssadb.MatchMode,
	name string,
	excludeFiles []string,
	accept func(int64) bool,
) (res []Instruction) {
	return matchInstructionsByVariableWithFileFilter(ctx, prog, compareMode, matchMode, name, excludeFiles, nil, accept)
}

// MatchInstructionsByVariableWithIncludeFiles 搜索变量，仅保留 includeFiles 中的结果
func MatchInstructionsByVariableWithIncludeFiles(
	ctx context.Context,
	prog *Program,
	compareMode ssadb.CompareMode,
	matchMode ssadb.MatchMode,
	name string,
	includeFiles []string,
) (res []Instruction) {
	return matchInstructionsByVariableWithFileFilter(ctx, prog, compareMode, matchMode, name, nil, includeFiles, nil)
}

// MatchInstructionsByVariableWithIncludeFilesFilter is
// MatchInstructionsByVariableWithIncludeFiles with a per-id admission callback.
func MatchInstructionsByVariableWithIncludeFilesFilter(
	ctx context.Context,
	prog *Program,
	compareMode ssadb.CompareMode,
	matchMode ssadb.MatchMode,
	name string,
	includeFiles []string,
	accept func(int64) bool,
) (res []Instruction) {
	return matchInstructionsByVariableWithFileFilter(ctx, prog, compareMode, matchMode, name, nil, includeFiles, accept)
}

func matchInstructionsByVariableWithFileFilter(
	ctx context.Context,
	prog *Program,
	compareMode ssadb.CompareMode,
	matchMode ssadb.MatchMode,
	name string,
	excludeFiles []string,
	includeFiles []string,
	accept func(int64) bool,
) (res []Instruction) {
	var ret []Instruction
	tmp := make(map[int64]struct{})
	addRes := func(insts ...Instruction) {
		for _, inst := range insts {
			if inst == nil {
				continue
			}
			if _, ok := tmp[inst.GetId()]; ok {
				continue
			}
			if accept != nil && !accept(inst.GetId()) {
				return
			}
			ret = append(ret, inst)
			tmp[inst.GetId()] = struct{}{}
		}
	}

	loadFromMemory := func() {
		var check func(string) bool
		switch compareMode {
		case ssadb.ExactCompare:
			check = func(s string) bool { return s == name }
		case ssadb.GlobCompare:
			matcher, err := glob.Compile(name)
			if err != nil {
				return
			}
			check = func(s string) bool { return matcher.Match(s) }
		case ssadb.RegexpCompare:
			matcher, err := regexp.Compile(name)
			if err != nil {
				return
			}
			check = func(s string) bool { return matcher.MatchString(s) }
		default:
			return
		}

		if compareMode == ssadb.ExactCompare {
			insts := prog.Cache.findByVariableName(matchMode, name)
			addRes(filterInstructionsByFiles(prog, insts, includeFiles, excludeFiles)...)
			return
		}

		insts := prog.Cache.findByVariableEx(matchMode, check)
		addRes(filterInstructionsByFiles(prog, insts, includeFiles, excludeFiles)...)
	}

	// all application in database, just use sql
	switch prog.DatabaseKind {
	case ProgramCacheMemory:
		loadFromMemory()
	case ProgramCacheDBWrite:
		// During compile, DBWrite is a live in-memory program with asynchronous spill.
		// Querying the DB here can immediately reload just-spilled instructions and
		// amplify save -> reload -> rewrite cost. Prefer the live in-memory indexes.
		loadFromMemory()
	case ProgramCacheDBRead:
		ctx = ssadb.WithDeferredSearchOffsets(ctx)
		var ch <-chan *ssadb.IrCode
		if len(includeFiles) > 0 {
			ch = ssadb.SearchVariableWithIncludeFilesFilter(prog.Cache.db.New(), ctx, prog.Name, prog.NameCache, compareMode, matchMode, name, includeFiles, accept)
		} else {
			ch = ssadb.SearchVariableWithExcludeFilesFilter(prog.Cache.db.New(), ctx, prog.Name, prog.NameCache, compareMode, matchMode, name, excludeFiles, accept)
		}
		for ir := range ch {
			var inst Instruction
			var err error
			inst, err = instructionFromReadRow(ir, prog)
			if err != nil {
				log.Errorf("NewLazyInstructionFromIrCode failed: %v", err)
				continue
			}
			addRes(inst)
		}
	}
	return ret
}

// getInstructionFilePath 获取指令的文件路径（不含 program-name 前缀，便于 exclude 对齐）
func getInstructionFilePath(inst Instruction) string {
	if inst == nil {
		return ""
	}
	if r := inst.GetRange(); r != nil {
		if editor := r.GetEditor(); editor != nil {
			// Prefer FilePath (no program name) so excludeFiles from overlay match.
			if fp := editor.GetFilePath(); fp != "" {
				return fp
			}
			return editor.GetUrl()
		}
	}
	return ""
}
