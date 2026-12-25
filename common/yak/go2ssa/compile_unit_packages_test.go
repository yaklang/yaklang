package go2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestGoUnitPackageNamesOrdersImplementationBeforeTest(t *testing.T) {
	fs := filesys.NewVirtualFs()
	fs.AddFile("a_test.go", "package foo_test\n")
	fs.AddFile("a.go", "package foo\n")
	names := goUnitPackageNames(fs, []string{"a_test.go", "a.go"})
	require.Equal(t, []string{"foo", "foo_test"}, names)
	require.Equal(t, "", goUnitPackageName(fs, []string{"a.go", "a_test.go"}))
	require.Equal(t, "foo", goUnitPackageName(fs, []string{"a.go"}))
}

func TestPartitionKeepsBothPackagesInOneDirectory(t *testing.T) {
	fs := filesys.NewVirtualFs()
	fs.AddFile("p/a.go", "package foo\nfunc A() {}\n")
	fs.AddFile("p/a_test.go", "package foo_test\nfunc TestA() {}\n")
	units, _ := (&SSABuilder{}).PlanCompileUnits(fs, []string{"p/a.go", "p/a_test.go"}, ssa.UnitPlanOptions{IncludeDependencies: true})
	require.Len(t, units, 1)
	require.Equal(t, []string{"foo", "foo_test"}, units[0].LibraryNames)
	require.Empty(t, units[0].LibraryName)
	require.True(t, units[0].DeclaredLibrary)
}

func TestGoScheduleRootPackageImports(t *testing.T) {
	for _, tc := range []struct {
		name, decl, extra, importSpec string
		before                        bool
	}{
		{"simple", "store", "", "\"example.local/lib/store\"", true},
		{"renamed", "store", "", "s \"example.local/store\"", true},
		{"including-tests", "store", "store_test.go", "_ \"example.local/store\"", true},
		{"other-path", "store", "", "\"example.local/util\"", false},
		{"module", "store", "go.mod", "\"example.local/store\"", false},
		{"ambiguous", "store", "more/impl.go", "\"example.local/store\"", false},
		{"executable", "main", "", "\"example.local/main\"", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fs := filesys.NewVirtualFs()
			fs.AddFile("lib.go", "package "+tc.decl+"\n")
			fs.AddFile("client/use.go", "package client\nimport "+tc.importSpec+"\n")
			files := []string{"client/use.go", "lib.go"}
			if tc.extra != "" {
				files = append(files, tc.extra)
				fs.AddFile(tc.extra, map[string]string{"go.mod": "module example.local/owned\n", "store_test.go": "package store_test\n", "more/impl.go": "package store\n"}[tc.extra])
			}
			builder := &SSABuilder{}
			_, edges := builder.PlanCompileUnits(fs, files, ssa.UnitPlanOptions{IncludeDependencies: true})
			if tc.before {
				require.Len(t, edges, 1)
				require.Equal(t, "dir:client", edges[0].From)
				require.Equal(t, "dir:.", edges[0].To)
			} else {
				require.Empty(t, edges)
			}
			require.Empty(t, builder.importedNames["example.local/store"])
		})
	}
}

func TestScheduleVendoredImportsByScope(t *testing.T) {
	for _, test := range []struct {
		name, client, extra, want string
	}{
		{"single", "cmd/tools/ui", "", "cmd/vendor/org.test/pkg/model"},
		{"same_basename", "cmd/tools/ui", "src/internal/model", "cmd/vendor/org.test/pkg/model"},
		{"deepest", "cmd/tools/ui", "cmd/tools/vendor/org.test/pkg/model", "cmd/tools/vendor/org.test/pkg/model"},
		{"from_dependency", "cmd/vendor/org.test/other/api", "lib/model", "cmd/vendor/org.test/pkg/model"},
		{"fallback", "lib/ui", "vendor/org.test/pkg/model", "vendor/org.test/pkg/model"},
		{"sibling_vendor_hidden", "app/client", "", ""},
		{"different_vendor_hidden", "lib/ui", "foo/vendor/org.test/pkg/model", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			fs := filesys.NewVirtualFs()
			files := []string{"cmd/vendor/org.test/pkg/model/t.go", test.client + "/use.go"}
			fs.AddFile(files[0], "package model\n")
			fs.AddFile(files[1], "package ui\nimport alt \"org.test/pkg/model\"\n")
			if test.extra != "" {
				f := test.extra + "/extra.go"
				fs.AddFile(f, "package model\n")
				files = append(files, f)
			}
			b := &SSABuilder{}
			_, edges := b.PlanCompileUnits(fs, files, ssa.UnitPlanOptions{IncludeDependencies: true})
			if test.want == "" {
				require.Empty(t, edges)
				return
			}
			require.Len(t, edges, 1)
			require.Equal(t, "dir:"+test.client, edges[0].From)
			require.Equal(t, "dir:"+test.want, edges[0].To)
		})
	}
}
