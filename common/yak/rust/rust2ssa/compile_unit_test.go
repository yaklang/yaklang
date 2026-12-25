package rust2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type rustCountingFS struct {
	filesys_interface.FileSystem
	reads map[string]int
}

func (f *rustCountingFS) ReadFile(path string) ([]byte, error) {
	f.reads[path]++
	return f.FileSystem.ReadFile(path)
}

func TestRustModuleCompileUnits(t *testing.T) {
	fs := filesys.NewVirtualFs()
	files := make([]string, 0)
	for file, source := range map[string]string{
		"src/lib.rs":              "mod a; mod b; mod locals; mod shared; mod unrelated;",
		"src/a/mod.rs":            "use std::cmp::max; pub(crate) fn value() {}",
		"src/b/mod.rs":            "use std::cmp::max; use shared::value;",
		"src/locals/mod.rs":       "pub mod inner;",
		"src/locals/inner/mod.rs": "use super::value;",
		"src/shared/mod.rs":       "pub fn value() {}",
		"src/unrelated/mod.rs":    "use third_party::util;",
		"src/other/main.rs":       "mod z;",
		"src/other/z/mod.rs":      "use crate::value;",
	} {
		fs.AddFile(file, source)
		files = append(files, file)
	}
	b := CreateBuilder().(*SSABuilder)
	units, edges := b.PlanCompileUnits(fs, files, ssa.UnitPlanOptions{IncludeDependencies: true})
	byKey := make(map[string][]string)
	var total int64
	for _, u := range units {
		byKey[u.Key] = u.Files
		total += u.Bytes
	}
	for _, f := range files {
		st, err := fs.Stat(f)
		require.NoError(t, err)
		total -= st.Size()
	}
	require.Zero(t, total)
	require.Contains(t, byKey, "dir:src")
	require.Contains(t, byKey, "dir:src/a")
	require.Contains(t, byKey, "dir:src/locals/inner")
	require.ElementsMatch(t, []ssa.UnitRef{
		{From: "dir:src", To: "dir:src/a", Kind: "mod", Raw: "a"},
		{From: "dir:src", To: "dir:src/b", Kind: "mod", Raw: "b"},
		{From: "dir:src", To: "dir:src/locals", Kind: "mod", Raw: "locals"},
		{From: "dir:src/locals", To: "dir:src/locals/inner", Kind: "mod", Raw: "inner"},
		{From: "dir:src/b", To: "dir:src/shared", Kind: "module", Raw: "shared"},
		{From: "dir:src/locals/inner", To: "dir:src", Kind: "module", Raw: "super"},
		{From: "dir:src", To: "dir:src/shared", Kind: "mod", Raw: "shared"},
		{From: "dir:src", To: "dir:src/unrelated", Kind: "mod", Raw: "unrelated"},
		{From: "dir:src/other", To: "dir:src/other/z", Kind: "mod", Raw: "z"},
		{From: "dir:src/other/z", To: "dir:src/other", Kind: "module", Raw: "crate"},
	}, edges)
	_ = edges
	require.False(t, b.CompileCapabilities().DependencyGraphComplete)
}

func TestRustCargoWorkspacePlan(t *testing.T) {
	vf := filesys.NewVirtualFs()
	for path, src := range map[string]string{
		"Cargo.toml":              "[workspace]\nmembers = [\"app\", \"core\"]\n",
		"app/Cargo.toml":          "[package]\nname = \"app\"\n[dependencies]\ncore = { path = \"../core\" }\n",
		"app/src/main.rs":         "mod helper;\nmod sub;\n#[path = \"gen/bindings.rs\"]\nmod bindings;\nuse core::run;\nfn main() { helper::h(); sub::s(); run(); }\n",
		"app/src/helper.rs":       "pub fn h() {}\n",
		"app/src/sub/mod.rs":      "pub fn s() {}\n",
		"app/src/gen/bindings.rs": "pub fn bind() {}\n",
		"core/Cargo.toml":         "[package]\nname = \"core\"\n",
		"core/src/lib.rs":         "pub fn run() {}\n",
	} {
		vf.AddFile(path, src)
	}
	files := []string{
		"Cargo.toml", "app/Cargo.toml", "app/src/main.rs", "app/src/helper.rs",
		"app/src/sub/mod.rs", "app/src/gen/bindings.rs", "core/Cargo.toml", "core/src/lib.rs",
	}
	count := &rustCountingFS{FileSystem: vf, reads: make(map[string]int)}
	b := CreateBuilder().(*SSABuilder)
	plan := func(opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
		return b.PlanCompileUnits(count, files, opts)
	}
	units, edges := plan(ssa.UnitPlanOptions{IncludeDependencies: true})
	byKey := map[string]*ssa.CompileUnit{}
	for _, u := range units {
		byKey[u.Key] = u
	}
	require.Contains(t, byKey, "resource:cargo")
	require.ElementsMatch(t, []string{"Cargo.toml", "app/Cargo.toml", "core/Cargo.toml"}, byKey["resource:cargo"].Files)
	require.Contains(t, byKey, "dir:app/src")
	require.Contains(t, byKey, "dir:app/src/sub")
	require.Contains(t, byKey, "dir:app/src/gen")
	require.Contains(t, byKey, "dir:core/src")
	require.Contains(t, edges, ssa.UnitRef{From: "dir:app/src", To: "dir:core/src", Kind: "crate-dep", Raw: "core"})
	require.Contains(t, edges, ssa.UnitRef{From: "dir:app/src", To: "dir:app/src/sub", Kind: "mod", Raw: "sub"})
	require.Contains(t, edges, ssa.UnitRef{From: "dir:app/src", To: "dir:app/src/gen", Kind: "mod", Raw: "bindings"})
	require.Equal(t, map[string]int{
		"Cargo.toml": 1, "app/Cargo.toml": 1, "core/Cargo.toml": 1,
		"app/src/main.rs": 1, "app/src/helper.rs": 1, "app/src/sub/mod.rs": 1,
		"app/src/gen/bindings.rs": 1, "core/src/lib.rs": 1,
	}, count.reads)
	// Units must be identical in AST-only mode, and Cargo.toml must not be read.
	clear(count.reads)
	astBuilder := CreateBuilder().(*SSABuilder)
	astUnits, astEdges := astBuilder.PlanCompileUnits(count, files, ssa.UnitPlanOptions{})
	require.Empty(t, astEdges)
	require.Equal(t, len(units), len(astUnits))
	require.Empty(t, count.reads)
	order := planOrderForRustTest(astUnits, edges, false)
	require.Less(t, indexOfRustKey(order, "dir:core/src"), indexOfRustKey(order, "dir:app/src"))
}

func TestRustDynamicIncludeEdge(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/main.rs", "include!(concat!(env!(\"OUT_DIR\"), \"/gen.rs\"));\nfn main() {}\n")
	b := CreateBuilder().(*SSABuilder)
	_, edges := b.PlanCompileUnits(vf, []string{"src/main.rs"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "dir:src", Kind: ssa.UnitRefKindDynamicAll, Raw: "src/main.rs"})
}

func planOrderForRustTest(units []*ssa.CompileUnit, edges []ssa.UnitRef, predeclare bool) []string {
	m := make(map[string]*ssa.CompileUnit)
	var keys []string
	for _, u := range units {
		if u == nil {
			continue
		}
		m[u.Key] = u
		keys = append(keys, u.Key)
	}
	// Local deterministic test helper: topological lay order by edges.
	indeg := make(map[string]int)
	for _, k := range keys {
		indeg[k] = 0
	}
	out := make(map[string][]string)
	for _, e := range edges {
		if _, ok := m[e.From]; !ok {
			continue
		}
		if _, ok := m[e.To]; !ok || e.From == e.To {
			continue
		}
		out[e.To] = append(out[e.To], e.From)
		indeg[e.From]++
	}
	var order []string
	for len(order) < len(keys) {
		progressed := false
		for _, k := range keys {
			if indeg[k] == 0 {
				order = append(order, k)
				indeg[k] = -1
				for _, nxt := range out[k] {
					indeg[nxt]--
				}
				progressed = true
				break
			}
		}
		if !progressed {
			for _, k := range keys {
				if indeg[k] != -1 {
					order = append(order, k)
					indeg[k] = -1
				}
			}
		}
	}
	_ = predeclare
	return order
}

func indexOfRustKey(keys []string, target string) int {
	for i, key := range keys {
		if key == target {
			return i
		}
	}
	return -1
}

func TestRustInlineModuleExternalDeclaration(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/main.rs", "mod outer { mod inner; }\n")
	vf.AddFile("src/outer/inner.rs", "pub fn inner() {}\n")
	_, edges := new(SSABuilder).PlanCompileUnits(vf, []string{"src/main.rs", "src/outer/inner.rs"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Contains(t, edges, ssa.UnitRef{From: "dir:src", To: "dir:src/outer", Kind: "mod", Raw: "inner"})
}
