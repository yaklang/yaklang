package ssa

import (
	"fmt"
	"runtime"

	"github.com/yaklang/yaklang/common/utils"
)

// valueCensus counts how many value references each long-lived owner holds.
// It exists to answer one question with numbers: when the resident instruction
// count is far below the live Value count, which store still keeps those
// values alive. Census runs only when the batch barrier asks for it; it takes
// the same locks the release path takes and never reloads from the database.
type valueCensus struct {
	Resident   int
	OffsetAll  int
	OffsetLive int
	Blueprints int
	BPMembers  int
	BPMethods  int
	Types      int
	Funcs      int
	Editors    int
	HeapInuse  uint64
}

func (c valueCensus) String() string {
	return fmt.Sprintf("resident=%d offset=%d/%d blueprints=%d bp_members=%d bp_methods=%d types=%d funcs=%d editors=%d heap_inuse=%dMB",
		c.Resident, c.OffsetLive, c.OffsetAll, c.Blueprints, c.BPMembers, c.BPMethods,
		c.Types, c.Funcs, c.Editors, c.HeapInuse/(1024*1024))
}

// CountValueOwners takes the census for this program. The application walks
// every upstream library, so the numbers cover the whole compile.
func (prog *Program) CountValueOwners() valueCensus {
	var out valueCensus
	if prog == nil {
		return out
	}
	app := prog.GetApplication()
	if app == nil {
		app = prog
	}
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	out.HeapInuse = stats.HeapInuse
	seen := map[*Program]struct{}{}
	var visit func(*Program)
	visit = func(p *Program) {
		if p == nil {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		out.Funcs += p.Funcs.Len()
		out.Blueprints += p.Blueprint.Len()
		p.Blueprint.ForEach(func(_ string, bp *Blueprint) bool {
			if bp == nil {
				return true
			}
			out.BPMethods += len(bp.NormalMethod) + len(bp.StaticMethod)
			count := func(m *blueprintMemberMap) {
				if m == nil {
					return
				}
				m.ForEach(func(_ string, values []Value) bool {
					out.BPMembers += len(values)
					return true
				})
			}
			count(bp.NormalMember)
			count(bp.StaticMember)
			count(bp.ConstValue)
			return true
		})
		p.offsetMu.RLock()
		out.OffsetAll += len(p.OffsetMap)
		for _, item := range p.OffsetMap {
			if item != nil && !utils.IsNil(item.value) {
				out.OffsetLive++
			}
		}
		p.offsetMu.RUnlock()
		if p.Cache != nil {
			out.Resident += p.Cache.CountInstruction()
			if p.Cache.types != nil && p.Cache.types.resident != nil {
				out.Types += p.Cache.types.resident.Count()
			}
			if p.Cache.sources != nil {
				p.Cache.sources.mu.Lock()
				out.Editors += len(p.Cache.sources.editors)
				p.Cache.sources.mu.Unlock()
			}
		}
		if p.UpStream == nil {
			return
		}
		p.UpStream.ForEach(func(_ string, child *Program) bool {
			visit(child)
			return true
		})
	}
	visit(app)
	return out
}
