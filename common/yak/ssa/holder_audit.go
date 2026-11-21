package ssa

import (
	"fmt"
	"os"
	"sort"
	"strings"

	yaklog "github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
)

// AuditCompileHolders is a diagnostic: after a compile it forces GC and counts
// how many values each long-lived container still references. It answers "who
// keeps the 14M values alive" without guessing. Enabled with
// YAK_SSA_HOLDER_AUDIT=1; it does not change compile behaviour.
func AuditCompileHolders(prog *Program) {
	if prog == nil || os.Getenv("YAK_SSA_HOLDER_AUDIT") != "1" {
		return
	}
	counts := SnapshotHolders(prog)
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "%s=%d ", k, counts[k])
	}
	yaklog.Errorf("[HOLDER-AUDIT] %s", b.String())
}

// SnapshotHolders counts what the long-lived containers still reference. It is
// safe to call at a batch barrier: it only reads maps and counters.
func SnapshotHolders(prog *Program) map[string]int64 {
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	counts := map[string]int64{}
	add := func(k string, v int64) { counts[k] += v }

	seen := map[*Program]struct{}{}
	// Every sub-program shares the application's instruction store, so a
	// per-program count would multiply one resident map by the number of
	// libraries. Count each store once.
	seenCaches := map[*ProgramCache]struct{}{}
	// Per-program function counts. A builder keeps the whole version table of
	// its function, so naming the program with the most builders names the
	// holder once every shared store has been deduplicated.
	type programHolderStat struct {
		name                     string
		builders, funcs, members int64
	}
	var stats []programHolderStat
	var visit func(*Program)
	visit = func(p *Program) {
		if p == nil {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		add("programs", 1)

		if p.Cache != nil {
			if _, ok := seenCaches[p.Cache]; !ok {
				seenCaches[p.Cache] = struct{}{}
				add("cache_instructions", int64(p.Cache.CountInstruction()))
				if p.Cache.instructions != nil {
					add("cache_persisted", int64(p.Cache.InstructionPersistedCount()))
					if resident := p.Cache.instructions.GetAllResident(); resident != nil {
						add("cache_resident", int64(len(resident)))
						var boundary, plainWithVars, plainNoVars int64
						for _, inst := range resident {
							if shouldKeepCompileUnitBoundaryResident(inst) {
								boundary++
								continue
							}
							if v, ok := inst.(interface{ getAnValue() *anValue }); ok {
								if vars := v.getAnValue().getVariablesMap(); vars != nil && vars.Len() > 0 {
									plainWithVars++
								} else {
									plainNoVars++
								}
							} else {
								plainNoVars++
							}
						}
						add("resident_boundary", boundary)
						add("resident_plain_with_vars", plainWithVars)
						add("resident_plain_no_vars", plainNoVars)
					}
				}
			}
		}

		p.offsetMu.Lock()
		add("offset_items", int64(len(p.OffsetMap)))
		for _, item := range p.OffsetMap {
			if item != nil && !utils.IsNil(item.value) {
				add("offset_with_value", 1)
			}
		}
		p.offsetMu.Unlock()

		if p.Blueprint != nil {
			add("blueprint_entries", int64(len(p.Blueprint.Keys())))
		}
		if p.GlobalVariablesBlueprint != nil {
			if container := p.GlobalVariablesBlueprint.Container(); container != nil {
				if all, ok := ToValue(container); ok && all != nil {
					add("global_container_members", int64(len(all.GetAllMember())))
				}
			}
		}
		add("extern_values", int64(len(p.cacheExternInstance)))

		var funcs, params, members, frees, blocks, withBuilder int64
		p.forEachFunction(func(fn *Function) {
			funcs++
			params += int64(len(fn.Params))
			members += int64(len(fn.ParameterMembers))
			frees += int64(len(fn.FreeValues))
			blocks += int64(len(fn.Blocks))
			if fn.builder != nil {
				withBuilder++
			}
		})
		add("functions", funcs)
		add("func_params_ids", params)
		add("func_member_ids", members)
		add("func_free_ids", frees)
		add("func_block_ids", blocks)
		add("funcs_with_builder", withBuilder)
		stats = append(stats, programHolderStat{name: p.Name, builders: withBuilder, funcs: funcs, members: members})

		if p.UpStream != nil {
			p.UpStream.ForEach(func(_ string, child *Program) bool {
				visit(child)
				return true
			})
		}
	}
	visit(app)
	sort.SliceStable(stats, func(i, j int) bool { return stats[i].builders > stats[j].builders })
	for i := 0; i < len(stats) && i < 3; i++ {
		if stats[i].builders == 0 {
			break
		}
		add("prog_builders:"+stats[i].name, stats[i].builders)
		add("prog_funcs:"+stats[i].name, stats[i].funcs)
	}
	return counts
}
