package rust2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
)

func TestRustModuleCompileUnits(t *testing.T) {
	fs := filesys.NewVirtualFs()
	var files []string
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
	units := b.PartitionCompileUnits(fs, files)
	byPath := make(map[string][]string)
	var total int64
	for _, u := range units {
		byPath[u.Path] = u.Files
		total += u.Bytes
	}
	require.Len(t, units, 5)
	require.Equal(t, []string{"src/b/mod.rs", "src/lib.rs", "src/locals/inner/mod.rs", "src/locals/mod.rs"}, byPath["src"])
	require.Equal(t, []string{"src/other/main.rs", "src/other/z/mod.rs"}, byPath["src/other"])
	for _, f := range files {
		st, err := fs.Stat(f)
		require.NoError(t, err)
		total -= st.Size()
	}
	require.Zero(t, total)
	var targets []string
	for _, ref := range b.CompileUnitDependencies(fs, units) {
		require.Equal(t, "dir:src", ref.From)
		targets = append(targets, ref.To)
	}
	require.ElementsMatch(t, []string{"dir:src/a", "dir:src/shared", "dir:src/unrelated"}, targets)
	require.False(t, b.CompileUnitDependencyGraphComplete())
}
