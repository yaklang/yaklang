package test

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/objc/objc2ssa"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestObjCModuleDependencyGraph(t *testing.T) {
	vf := filesys.NewVirtualFs()
	files := map[string]string{
		"App/App.m":            "#import \"Feature/Util.h\"\n@import Feature;\n@import Shared.Utils;\n@import ExternalKit;\nconst char *s = \"@import Fake;\";\n/* @import Commented; */\n",
		"App/Other/Other.m":    "int other(void) { return 0; }\n",
		"Feature/Feature.m":    "@interface Feature\n@end\n",
		"Feature/Util.h":       "int feature_util(void);\n",
		"Shared/Utils/Utils.m": "@implementation Utils\n@end\n",
	}
	for name, body := range files {
		require.NoError(t, vf.WriteFile(name, []byte(body), 0o644))
	}
	builder := objc2ssa.CreateBuilder()
	require.True(t, builder.CompileCapabilities().DependencyGraphComplete)
	paths := make([]string, 0, len(files))
	for name := range files {
		paths = append(paths, name)
	}
	units, edges := builder.PlanCompileUnits(vf, paths, ssa.UnitPlanOptions{IncludeDependencies: true})
	var moduleEdges []ssa.UnitRef
	for _, edge := range edges {
		if edge.Kind == "module" {
			moduleEdges = append(moduleEdges, edge)
		}
	}
	sort.Slice(moduleEdges, func(i, j int) bool { return moduleEdges[i].Raw < moduleEdges[j].Raw })
	require.Len(t, moduleEdges, 2, "Feature and Shared.Utils must resolve; ExternalKit, Fake and Commented must not")
	featureUnit := ""
	for _, unit := range units {
		if unit.Path == "Feature" {
			featureUnit = unit.Key
		}
	}
	require.NotEmpty(t, featureUnit)
	require.Equal(t, "Feature", moduleEdges[0].Raw)
	require.Equal(t, featureUnit, moduleEdges[0].To)
	require.Equal(t, "Shared.Utils", moduleEdges[1].Raw)
	require.True(t, len(moduleEdges[1].To) > 0)
	foundInclude := false
	for _, edge := range edges {
		if edge.Kind == "include" && edge.Raw == "Feature/Util.h" && edge.To == featureUnit {
			foundInclude = true
		}
	}
	require.True(t, foundInclude, "expected #import include edge to Feature unit: %+v", edges)
	for _, edge := range edges {
		require.NotEqual(t, "ExternalKit", edge.Raw)
		require.NotEqual(t, "Fake", edge.Raw)
		require.NotEqual(t, "Commented", edge.Raw)
	}
}

func TestObjCCaseRangeModelsBothBounds(t *testing.T) {
	progs := compileObjCProject(t, map[string]string{
		"range.m": `
int MatchRange(int value) {
    switch (value) {
    case 1 ... 5:
        return 10;
    case '0' ... '9':
        return 20;
    default:
        return 0;
    }
}
`,
	})
	fn := findObjCFunction(t, progs[0], "MatchRange")
	var got []int64
	for _, blockID := range fn.Blocks {
		block, ok := fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, instID := range block.Insts {
			inst, ok := fn.GetInstructionById(instID)
			if !ok {
				continue
			}
			sw, ok := ssa.ToSwitchInstruction(inst)
			if !ok || sw == nil {
				continue
			}
			for _, label := range sw.Label {
				if v, ok := fn.GetValueById(label.Value); ok && v != nil {
					if c, ok := v.(*ssa.ConstInst); ok {
						switch raw := c.GetRawValue().(type) {
						case int64:
							got = append(got, raw)
						case int32:
							got = append(got, int64(raw))
						case int:
							got = append(got, int64(raw))
						}
					}
				}
			}
		}
	}
	sort.Slice(got, func(i, j int) bool { return got[i] < got[j] })
	require.Equal(t, []int64{1, 5, 48, 57}, got)
}
