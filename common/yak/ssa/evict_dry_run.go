package ssa

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"

	yaklog "github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
)

// AuditEvictableResident is the dry run for reachability-based eviction: it
// counts the resident values a sealed unit persisted that no container still
// references. It never removes anything. Enabled with
// YAK_SSA_EVICT_UNREACHABLE=dry.
func AuditEvictableResident(prog *Program) {
	if prog == nil || os.Getenv("YAK_SSA_EVICT_UNREACHABLE") != "dry" {
		return
	}
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	referenced := newDenseIDSet()
	seen := map[*Program]struct{}{}
	var totalResident, totalBoundary, noOwner int64
	var visit func(*Program)
	visit = func(p *Program) {
		if p == nil {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}

		p.forEachFunction(func(fn *Function) {
			for _, id := range fn.Params {
				referenced.add(id)
			}
			for _, id := range fn.FreeValues {
				referenced.add(id)
			}
			for _, id := range fn.Blocks {
				referenced.add(id)
				block, ok := fn.GetBasicBlockByID(id)
				if !ok || block == nil {
					continue
				}
				for _, instID := range block.Insts {
					referenced.add(instID)
				}
				for _, phiID := range block.Phis {
					referenced.add(phiID)
				}
				if block.ConditionInst > 0 {
					referenced.add(block.ConditionInst)
				}
				for _, condID := range block.ConditionValues {
					referenced.add(condID)
				}
			}
			for _, id := range fn.ParameterMembers {
				referenced.add(id)
			}
		})
		if p.Blueprint != nil {
			for _, name := range p.Blueprint.Keys() {
				if member, ok := p.Blueprint.Get(name); ok && member != nil {
					if val := member.Container(); val != nil {
						if anv, ok := val.(interface{ getAnValue() *anValue }); ok {
							if vars := anv.getAnValue().getVariablesMap(); vars != nil {
								for _, name := range vars.Keys() {
									if v, ok := vars.Get(name); ok && v != nil {
										if value := v.GetValue(); !utils.IsNil(value) {
											referenced.add(value.GetId())
										}
									}
								}
							}
						}
					}
				}
			}
		}
		p.offsetMu.Lock()
		for _, item := range p.OffsetMap {
			if item != nil && !utils.IsNil(item.value) {
				referenced.add(item.value.GetId())
			}
		}
		p.offsetMu.Unlock()
		for _, inst := range p.cacheExternInstance {
			if !utils.IsNil(inst) {
				referenced.add(inst.GetId())
			}
		}
		if p.UpStream != nil {
			p.UpStream.ForEach(func(_ string, child *Program) bool {
				visit(child)
				return true
			})
		}
	}
	visit(app)

	byOpcode := map[string]int64{}
	perProgram := map[string]int64{}
	allOpcodes := map[string]int64{}
	var candidates int64
	seenPrograms := map[*Program]struct{}{}
	seenStores := map[*instructionStore]struct{}{}
	var countIn func(*Program)
	countIn = func(p *Program) {
		if p == nil {
			return
		}
		if _, ok := seenPrograms[p]; ok {
			return
		}
		seenPrograms[p] = struct{}{}
		if p.Cache != nil && p.Cache.instructions != nil {
			store := p.Cache.instructions
			// All programs of a project share one instruction store; count it
			// once instead of once per program.
			if _, ok := seenStores[store]; ok {
				return
			}
			seenStores[store] = struct{}{}
			mode := "writer"
			if store.residentCache != nil {
				mode = "resident"
			}
			defer func(name, mode string) {
				if store.residentCache != nil {
					perProgram[name+"["+mode+"]"] = int64(store.residentCache.Count())
				} else if store.writer != nil {
					perProgram[name+"["+mode+"]"] = int64(store.writer.Count())
				}
			}(p.GetProgramName(), mode)
			visitResident := func(walk func(int64, Instruction) bool) {
				switch {
				case store.residentCache != nil:
					store.residentCache.ForEach(walk)
				case store.writer != nil:
					store.writer.ForEach(func(id int64, inst Instruction) bool {
						return walk(id, inst)
					})
				}
			}
			visitResident(func(id int64, inst Instruction) bool {
				totalResident++
				if utils.IsNil(inst) {
					return true
				}
				allOpcodes[inst.GetOpcode().String()]++
				if shouldKeepCompileUnitBoundaryResident(inst) {
					totalBoundary++
					return true
				}
				if !sealedValueOwner(inst) {
					noOwner++
					return true
				}
				// Undefined is the per-program placeholder that every failed
				// lookup returns; rules and builders compare it by identity, so
				// it can never become a candidate.
				if inst.GetOpcode() == SSAOpcodeUndefined || inst.IsExtern() {
					return true
				}
				if !store.isPersisted(id) || referenced.has(id) {
					return true
				}
				candidates++
				byOpcode[inst.GetOpcode().String()]++
				return true
			})
		}
		if p.UpStream != nil {
			p.UpStream.ForEach(func(_ string, child *Program) bool {
				countIn(child)
				return true
			})
		}
	}
	countIn(app)

	type kv struct {
		opcode string
		count  int64
	}
	list := make([]kv, 0, len(byOpcode))
	for k, v := range byOpcode {
		list = append(list, kv{k, v})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].count > list[j].count })
	var b strings.Builder
	for i, item := range list {
		if i >= 12 {
			break
		}
		fmt.Fprintf(&b, "%s=%d ", item.opcode, item.count)
	}
	progList := make([]kv, 0, len(perProgram))
	for k, v := range perProgram {
		progList = append(progList, kv{k, v})
	}
	sort.Slice(progList, func(i, j int) bool { return progList[i].count > progList[j].count })
	var pb strings.Builder
	for i, item := range progList {
		if i >= 5 {
			break
		}
		fmt.Fprintf(&pb, "%s=%d ", item.opcode, item.count)
	}
	allList := make([]kv, 0, len(allOpcodes))
	for k, v := range allOpcodes {
		allList = append(allList, kv{k, v})
	}
	sort.Slice(allList, func(i, j int) bool { return allList[i].count > allList[j].count })
	var ab strings.Builder
	for i, item := range allList {
		if i >= 12 {
			break
		}
		fmt.Fprintf(&ab, "%s=%d ", item.opcode, item.count)
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	yaklog.Errorf("[EVICT-DRY] resident=%d boundary=%d open_unit=%d referenced_or_unsaved=%d candidates=%d heap=%.1fMB top={%s} all={%s} programs={%s}",
		totalResident, totalBoundary, noOwner, totalResident-totalBoundary-noOwner-candidates, candidates,
		float64(ms.HeapAlloc)/(1<<20), strings.TrimSpace(b.String()), strings.TrimSpace(ab.String()), strings.TrimSpace(pb.String()))
}
