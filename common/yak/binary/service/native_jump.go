package service

import (
	"context"

	"github.com/yaklang/yaklang/common/yak/binary/schema"
	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// mergeLowIRJumpTables supplements assembly-pattern jump table recovery with
// the shared reify LowIR-level resolver.
func mergeLowIRJumpTables(ctx context.Context, report *schema.Report, artifact *core.Artifact, o nativeOptions) {
	if report == nil || artifact == nil || artifact.Parser == nil {
		return
	}
	hasUnresolved := false
	resolvedBySite := make(map[uint64]int, len(report.JumpTables))
	for i, jt := range report.JumpTables {
		if jt.Resolved && len(jt.Targets) >= 2 {
			resolvedBySite[jt.Site] = i
		} else {
			hasUnresolved = true
		}
	}
	if len(resolvedBySite) > 0 && !hasUnresolved {
		return
	}
	var names []string
	if o.Function != "" {
		names = []string{o.Function}
	}
	lowTables, err := reify.JumpTables(ctx, artifact, names...)
	if err != nil || len(lowTables) == 0 {
		return
	}
	for _, lt := range lowTables {
		if len(lt.Entries) < 2 {
			continue
		}
		if _, already := resolvedBySite[lt.Site]; already {
			continue
		}
		converted := schema.JumpTable{
			Site:         lt.Site,
			TableAddress: lt.Base,
			EntrySize:    lt.EntrySize,
			Count:        len(lt.Entries),
			Targets:      lt.Entries,
			Resolved:     true,
			Note:         lt.Note,
		}
		replaced := false
		for i := range report.JumpTables {
			if report.JumpTables[i].Site == lt.Site {
				report.JumpTables[i] = converted
				replaced = true
				break
			}
		}
		if !replaced {
			report.JumpTables = append(report.JumpTables, converted)
		}
		resolvedBySite[lt.Site] = len(report.JumpTables) - 1
	}
}
