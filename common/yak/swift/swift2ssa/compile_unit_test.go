package swift2ssa

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestSwiftPlanCompileUnitsImportForms(t *testing.T) {
	vf := filesys.NewVirtualFs()
	files := map[string]string{
		"App/Main.swift": "@testable import Feature\n" +
			"import struct Shared.Util\n" +
			"let s = \"import Fake\"\n" +
			"let r = #\"import Fake\"#\n",
		"Feature/Feature.swift":  "func feature() {}\n",
		"Shared/Util/Util.swift": "struct Util {}\n",
		"Fake/Fake.swift":        "func fake() {}\n",
	}
	paths := make([]string, 0, len(files))
	for name, body := range files {
		require.NoError(t, vf.WriteFile(name, []byte(body), 0o644))
		paths = append(paths, name)
	}
	builder := &SSABuilder{}
	_, edges := builder.PlanCompileUnits(vf, paths, ssa.UnitPlanOptions{IncludeDependencies: true})
	var got []string
	for _, edge := range edges {
		require.Equal(t, "import", edge.Kind)
		got = append(got, edge.Raw)
	}
	sort.Strings(got)
	require.Equal(t, []string{"Feature", "Shared.Util"}, got)

	_, astEdges := builder.PlanCompileUnits(vf, paths, ssa.UnitPlanOptions{IncludeDependencies: false})
	require.Empty(t, astEdges)
}
