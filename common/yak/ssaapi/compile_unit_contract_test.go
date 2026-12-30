package ssaapi

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type contractCountingFS struct {
	filesys_interface.FileSystem
	reads map[string]int
}

func (f *contractCountingFS) ReadFile(path string) ([]byte, error) {
	f.reads[path]++
	return f.FileSystem.ReadFile(path)
}

func (f *contractCountingFS) ReadFileRaw(path string) ([]byte, error) {
	f.reads[path]++
	return filesys.ReadFileRaw(f.FileSystem, path)
}

func (f *contractCountingFS) resetReads() {
	clear(f.reads)
}

type contractUnitSpec struct {
	path            string
	files           []string
	libraryName     string
	libraryNames    []string
	declaredLibrary bool
}

type languagePlanFixture struct {
	files           map[string]string
	units           map[string]contractUnitSpec
	edges           []ssa.UnitRef
	astReadFiles    []string // source files read during AST-only planning
	strictEdgeOrder bool
}

func fixtureFiles(files map[string]string) []string {
	return sortedStringKeys(files)
}

func sortedStringKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func collectPlanFixtureFiles(t *testing.T, files map[string]string) (*filesys.VirtualFS, *contractCountingFS, []string) {
	t.Helper()
	vf := filesys.NewVirtualFs()
	for name, body := range files {
		vf.AddFile(name, body)
	}
	counting := &contractCountingFS{FileSystem: vf, reads: make(map[string]int)}
	return vf, counting, fixtureFiles(files)
}

func unitSCCIndex(plan *UnitPlan) map[string]int {
	idx := make(map[string]int)
	for i, scc := range plan.Order {
		for _, unit := range scc {
			idx[unit.Key] = i
		}
	}
	return idx
}

func assertExpectedUnits(t *testing.T, language ssaconfig.Language, plan *UnitPlan, expected map[string]contractUnitSpec) {
	t.Helper()
	require.Len(t, plan.Units, len(expected), "unexpected unit set: %v", sortedUnitKeys(plan))
	for key, spec := range expected {
		unit, ok := plan.Units[key]
		require.Truef(t, ok, "missing unit %s (got %v)", key, sortedUnitKeys(plan))
		require.Equalf(t, ssaconfig.Language(language), unit.Language, "unit %s language", key)
		require.Equalf(t, spec.path, unit.Path, "unit %s path", key)
		require.Equalf(t, append([]string(nil), spec.files...), unit.Files, "unit %s files", key)
		require.Equalf(t, spec.libraryName, unit.LibraryName, "unit %s LibraryName", key)
		require.Equalf(t, spec.libraryNames, unit.LibraryNames, "unit %s LibraryNames", key)
		require.Equalf(t, spec.declaredLibrary, unit.DeclaredLibrary, "unit %s DeclaredLibrary", key)
	}
}

func sortedUnitKeys(plan *UnitPlan) []string {
	out := make([]string, 0, len(plan.Units))
	for key := range plan.Units {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func planPartitionSignature(plan *UnitPlan) map[string]string {
	sig := make(map[string]string, len(plan.Units))
	for key, unit := range plan.Units {
		sig[key] = fmt.Sprintf("%s|%v|%s|%v|%t|%s|%d",
			unit.Path, unit.Files, unit.LibraryName, unit.LibraryNames,
			unit.DeclaredLibrary, unit.Language, unit.Bytes)
	}
	return sig
}

func languagePlanFixtures() map[ssaconfig.Language]languagePlanFixture {
	return map[ssaconfig.Language]languagePlanFixture{
		ssaconfig.GO: {
			files: map[string]string{
				"go.mod":          "module example.local/m\n\ngo 1.22\n",
				"lib/lib.go":      "package lib\nfunc F() {}\n",
				"lib/lib_test.go": "package lib_test\n",
				"cmd/main.go":     "package main\nimport \"example.local/m/lib\"\nfunc main() { lib.F() }\n",
			},
			units: map[string]contractUnitSpec{
				"resource:go.mod": {path: ".", files: []string{"go.mod"}},
				"dir:lib":         {path: "lib", files: []string{"lib/lib.go", "lib/lib_test.go"}, libraryNames: []string{"lib", "lib_test"}, declaredLibrary: true},
				"dir:cmd":         {path: "cmd", files: []string{"cmd/main.go"}, libraryName: "main", declaredLibrary: true},
			},
			edges: []ssa.UnitRef{
				{From: "dir:cmd", To: "dir:lib", Kind: "import", Raw: "example.local/m/lib"},
			},
			astReadFiles:    []string{"cmd/main.go", "lib/lib.go", "lib/lib_test.go"},
			strictEdgeOrder: true,
		},
		ssaconfig.JAVA: {
			files: map[string]string{
				"src/a/A.java": "package a;\nimport b.B;\nclass A { B b; }\n",
				"src/b/B.java": "package b;\nclass B {}\n",
			},
			units: map[string]contractUnitSpec{
				"java:a": {path: "a", files: []string{"src/a/A.java"}},
				"java:b": {path: "b", files: []string{"src/b/B.java"}},
			},
			edges: []ssa.UnitRef{
				{From: "java:a", To: "java:b", Kind: "import", Raw: "b.B"},
			},
			astReadFiles:    []string{"src/a/A.java", "src/b/B.java"},
			strictEdgeOrder: true,
		},
		ssaconfig.PYTHON: {
			files: map[string]string{
				"lib/__init__.py": "",
				"lib/util.py":     "def f():\n    return 1\n",
				"app.py":          "import lib.util\n",
			},
			units: map[string]contractUnitSpec{
				"dir:.":   {path: ".", files: []string{"app.py"}},
				"dir:lib": {path: "lib", files: []string{"lib/__init__.py", "lib/util.py"}},
			},
			edges: []ssa.UnitRef{
				{From: "dir:.", To: "dir:lib", Kind: "import", Raw: "lib.util"},
			},
			strictEdgeOrder: true,
		},
		ssaconfig.TS: {
			files: map[string]string{
				"lib/util.ts": "export const x = 1\n",
				"src/main.ts": "import { x } from '../lib/util';\nconsole.log(x)\n",
			},
			units: map[string]contractUnitSpec{
				"dir:lib": {path: "lib", files: []string{"lib/util.ts"}},
				"dir:src": {path: "src", files: []string{"src/main.ts"}},
			},
			edges: []ssa.UnitRef{
				{From: "dir:src", To: "dir:lib", Kind: "import", Raw: "../lib/util"},
			},
			strictEdgeOrder: true,
		},
		ssaconfig.PHP: {
			files: map[string]string{
				"app/index.php":    "<?php require __DIR__ . \"/lib/util.php\";",
				"app/lib/util.php": "<?php function util() {}",
			},
			units: map[string]contractUnitSpec{
				"dir:app":     {path: "app", files: []string{"app/index.php"}},
				"dir:app/lib": {path: "app/lib", files: []string{"app/lib/util.php"}},
			},
			edges: []ssa.UnitRef{
				{From: "dir:app", To: "dir:app/lib", Kind: "require", Raw: "/lib/util.php"},
			},
			strictEdgeOrder: true,
		},
		ssaconfig.CSHARP: {
			files: map[string]string{
				"a/A.cs": "using B;\nnamespace A { public class A {} }\n",
				"b/B.cs": "namespace B { public class B {} }\n",
			},
			units: map[string]contractUnitSpec{
				"csharp:A": {path: "A", files: []string{"a/A.cs"}},
				"csharp:B": {path: "B", files: []string{"b/B.cs"}},
			},
			edges: []ssa.UnitRef{
				{From: "csharp:A", To: "csharp:B", Kind: "using", Raw: "B"},
			},
			astReadFiles:    []string{"a/A.cs", "b/B.cs"},
			strictEdgeOrder: true,
		},
		ssaconfig.C: {
			files: map[string]string{
				"a/main.c": "#include \"../b/util.h\"\nint main(void){return 0;}\n",
				"b/util.h": "int util(void);\n",
			},
			units: map[string]contractUnitSpec{
				"dir:a": {path: "a", files: []string{"a/main.c"}},
				"dir:b": {path: "b", files: []string{"b/util.h"}},
			},
			edges: []ssa.UnitRef{
				{From: "dir:a", To: "dir:b", Kind: "include", Raw: "../b/util.h"},
			},
			strictEdgeOrder: true,
		},
		ssaconfig.CPP: {
			files: map[string]string{
				"src/main.cpp":     "#include \"../include/util.hpp\"\nint main(){return 0;}\n",
				"include/util.hpp": "#include \"base.hpp\"\n",
				"include/base.hpp": "int base();\n",
				"extra/unused.cpp": "int unused(){return 0;}\n",
			},
			units: map[string]contractUnitSpec{
				"dir:src":     {path: "src", files: []string{"src/main.cpp"}},
				"dir:include": {path: "include", files: []string{"include/base.hpp", "include/util.hpp"}},
				"dir:extra":   {path: "extra", files: []string{"extra/unused.cpp"}},
			},
			edges: []ssa.UnitRef{
				{From: "dir:src", To: "dir:include", Kind: "include", Raw: "../include/util.hpp"},
			},
			strictEdgeOrder: true,
		},
		ssaconfig.OBJC: {
			files: map[string]string{
				"app/main.m": "#import \"../lib/util.h\"\n",
				"lib/util.h": "int util(void);\n",
			},
			units: map[string]contractUnitSpec{
				"dir:app": {path: "app", files: []string{"app/main.m"}},
				"dir:lib": {path: "lib", files: []string{"lib/util.h"}},
			},
			edges: []ssa.UnitRef{
				{From: "dir:app", To: "dir:lib", Kind: "include", Raw: "../lib/util.h"},
			},
			strictEdgeOrder: true,
		},
		ssaconfig.SWIFT: {
			files: map[string]string{
				"App/Main.swift":     "import Feature\nfunc main() { feature() }\n",
				"Feature/Util.swift": "func feature() {}\n",
			},
			units: map[string]contractUnitSpec{
				"dir:App":     {path: "App", files: []string{"App/Main.swift"}},
				"dir:Feature": {path: "Feature", files: []string{"Feature/Util.swift"}},
			},
			edges: []ssa.UnitRef{
				{From: "dir:App", To: "dir:Feature", Kind: "import", Raw: "Feature"},
			},
			strictEdgeOrder: true,
		},
		ssaconfig.KOTLIN: {
			files: map[string]string{
				"src/app/Main.kt":    "package com.app\nimport com.core.Helper as H\nimport com.util.*\nfun main() {}\n",
				"src/core/Helper.kt": "package com.core\nval x = com.base.Base.id()\n",
				"src/util/Tools.kt":  "package com.util\n",
				"src/base/Base.kt":   "package com.base\n",
				"scripts/run.kts":    "println(1)\n",
			},
			units: map[string]contractUnitSpec{
				"kotlin:com.app":  {path: "com/app", files: []string{"src/app/Main.kt"}},
				"kotlin:com.core": {path: "com/core", files: []string{"src/core/Helper.kt"}},
				"kotlin:com.util": {path: "com/util", files: []string{"src/util/Tools.kt"}},
				"kotlin:com.base": {path: "com/base", files: []string{"src/base/Base.kt"}},
				"dir:scripts":     {path: "scripts", files: []string{"scripts/run.kts"}},
			},
			edges: []ssa.UnitRef{
				{From: "kotlin:com.app", To: "kotlin:com.core", Kind: "import", Raw: "com.core.Helper"},
				{From: "kotlin:com.app", To: "kotlin:com.util", Kind: "import", Raw: "com.util"},
				{From: "kotlin:com.core", To: "kotlin:com.base", Kind: "qualified", Raw: "com.base.Base.id"},
			},
			astReadFiles:    []string{"src/app/Main.kt", "src/core/Helper.kt", "src/util/Tools.kt", "src/base/Base.kt"},
			strictEdgeOrder: true,
		},
		ssaconfig.SCALA: {
			files: map[string]string{
				"src/app/Main.scala":  "package com.app\nimport com.lib.{A, B => B2}\n",
				"src/lib/Types.scala": "package com.lib\nclass A; class B\n",
				"src/sub/Child.scala": "package com.lib.sub\nobject Child { val a = new A }\n",
			},
			units: map[string]contractUnitSpec{
				"scala:com.app":     {path: "com/app", files: []string{"src/app/Main.scala"}},
				"scala:com.lib":     {path: "com/lib", files: []string{"src/lib/Types.scala"}},
				"scala:com.lib.sub": {path: "com/lib/sub", files: []string{"src/sub/Child.scala"}},
			},
			edges: []ssa.UnitRef{
				{From: "scala:com.app", To: "scala:com.lib", Kind: "import", Raw: "com.lib.A"},
				{From: "scala:com.app", To: "scala:com.lib", Kind: "import", Raw: "com.lib.B"},
				{From: "scala:com.lib.sub", To: "scala:com.lib", Kind: "enclosing-package", Raw: "com.lib"},
			},
			astReadFiles:    []string{"src/app/Main.scala", "src/lib/Types.scala", "src/sub/Child.scala"},
			strictEdgeOrder: true,
		},
		ssaconfig.RUST: {
			files: map[string]string{
				"Cargo.toml":        "[workspace]\nmembers = [\"app\", \"core\"]\n",
				"app/Cargo.toml":    "[package]\nname = \"app\"\n[dependencies]\ncore = { path = \"../core\" }\n",
				"app/src/main.rs":   "mod helper;\nuse core::run;\nfn main() { helper::h(); run(); }\n",
				"app/src/helper.rs": "pub fn h() {}\n",
				"core/Cargo.toml":   "[package]\nname = \"core\"\n",
				"core/src/lib.rs":   "pub fn run() {}\n",
			},
			units: map[string]contractUnitSpec{
				"resource:cargo": {path: ".", files: []string{"Cargo.toml", "app/Cargo.toml", "core/Cargo.toml"}},
				"dir:app/src":    {path: "app/src", files: []string{"app/src/helper.rs", "app/src/main.rs"}},
				"dir:core/src":   {path: "core/src", files: []string{"core/src/lib.rs"}},
			},
			edges: []ssa.UnitRef{
				{From: "dir:app/src", To: "dir:core/src", Kind: "crate-dep", Raw: "core"},
			},
			strictEdgeOrder: true,
		},
		ssaconfig.LUA: {
			files: map[string]string{
				"main.lua":  "local a = require(\"lib.a\")\ndofile(\"ext/b.lua\")\n",
				"lib/a.lua": "return {}\n",
				"ext/b.lua": "return {}\n",
				"dead.lua":  "return {}\n",
			},
			units: map[string]contractUnitSpec{
				"lua:main.lua":  {path: ".", files: []string{"main.lua"}, declaredLibrary: true},
				"lua:lib/a.lua": {path: "lib", files: []string{"lib/a.lua"}, declaredLibrary: true},
				"lua:ext/b.lua": {path: "ext", files: []string{"ext/b.lua"}, declaredLibrary: true},
				"lua:dead.lua":  {path: ".", files: []string{"dead.lua"}, declaredLibrary: true},
			},
			edges: []ssa.UnitRef{
				{From: "lua:main.lua", To: "lua:lib/a.lua", Kind: "require", Raw: "lib.a"},
				{From: "lua:main.lua", To: "lua:ext/b.lua", Kind: "dofile", Raw: "ext/b.lua"},
			},
			strictEdgeOrder: true,
		},
		ssaconfig.BASH: {
			files: map[string]string{
				"main.sh":         "source ./lib/util.sh\n",
				"lib/util.sh":     ". \"$(dirname \"$0\")/core.sh\"\n",
				"lib/core.sh":     "f() { echo 1; }\n",
				"other/unused.sh": "echo 0\n",
			},
			units: map[string]contractUnitSpec{
				"bash:main.sh":         {path: ".", files: []string{"main.sh"}, declaredLibrary: true},
				"bash:lib/util.sh":     {path: "lib", files: []string{"lib/util.sh"}, declaredLibrary: true},
				"bash:lib/core.sh":     {path: "lib", files: []string{"lib/core.sh"}, declaredLibrary: true},
				"bash:other/unused.sh": {path: "other", files: []string{"other/unused.sh"}, declaredLibrary: true},
			},
			edges: []ssa.UnitRef{
				{From: "bash:main.sh", To: "bash:lib/util.sh", Kind: "source", Raw: "./lib/util.sh"},
				{From: "bash:lib/util.sh", To: "bash:lib/core.sh", Kind: "source", Raw: "core.sh"},
			},
			strictEdgeOrder: true,
		},
		ssaconfig.Yak: {
			files: map[string]string{
				"app/main.yak":   "include \"../lib/util.yak\"\n",
				"lib/util.yak":   "fn = () => 1\n",
				"other/dead.yak": "x = 1\n",
			},
			units: map[string]contractUnitSpec{
				"dir:app":   {path: "app", files: []string{"app/main.yak"}},
				"dir:lib":   {path: "lib", files: []string{"lib/util.yak"}},
				"dir:other": {path: "other", files: []string{"other/dead.yak"}},
			},
			edges: []ssa.UnitRef{
				{From: "dir:app", To: "dir:lib", Kind: "include", Raw: "../lib/util.yak"},
			},
			strictEdgeOrder: true,
		},
		ssaconfig.PERL: {
			files: map[string]string{
				"app/main.pl":       "use My::Service;\n",
				"lib/My/Service.pm": "package My::Service;\n1;\n",
			},
			units: map[string]contractUnitSpec{
				"dir:app":    {path: "app", files: []string{"app/main.pl"}},
				"dir:lib/My": {path: "lib/My", files: []string{"lib/My/Service.pm"}},
			},
			edges: []ssa.UnitRef{
				{From: "dir:app", To: "dir:lib/My", Kind: "use", Raw: "My::Service"},
			},
			astReadFiles:    []string{"app/main.pl", "lib/My/Service.pm"},
			strictEdgeOrder: true,
		},
		ssaconfig.RUBY: {
			files: map[string]string{
				"app/main.rb":    "require_relative \"../lib/service\"\n",
				"lib/service.rb": "class Service; end\n",
			},
			units: map[string]contractUnitSpec{
				"ruby:app/main.rb":    {path: "app", files: []string{"app/main.rb"}, declaredLibrary: true},
				"ruby:lib/service.rb": {path: "lib", files: []string{"lib/service.rb"}, declaredLibrary: true},
			},
			edges: []ssa.UnitRef{
				{From: "ruby:app/main.rb", To: "ruby:lib/service.rb", Kind: "require_relative", Raw: "../lib/service"},
			},
			strictEdgeOrder: true,
		},
		ssaconfig.ERLANG: {
			files: map[string]string{
				"src/app.erl":      "-module(app).\n-include(\"../include/defs.hrl\").\n-import(util, [run/1]).\n",
				"src/util.erl":     "-module(util).\n",
				"include/defs.hrl": "-define(X, 1).\n",
			},
			units: map[string]contractUnitSpec{
				"erlang:src/app.erl":      {path: "src", files: []string{"src/app.erl"}, declaredLibrary: true},
				"erlang:src/util.erl":     {path: "src", files: []string{"src/util.erl"}, declaredLibrary: true},
				"erlang:include/defs.hrl": {path: "include", files: []string{"include/defs.hrl"}, declaredLibrary: true},
			},
			edges: []ssa.UnitRef{
				{From: "erlang:src/app.erl", To: "erlang:include/defs.hrl", Kind: "include", Raw: "../include/defs.hrl"},
				{From: "erlang:src/app.erl", To: "erlang:src/util.erl", Kind: "import", Raw: "util"},
			},
			astReadFiles:    []string{"src/app.erl", "src/util.erl", "include/defs.hrl"},
			strictEdgeOrder: true,
		},
		ssaconfig.R: {
			files: map[string]string{
				"app/main.R": "source(\"../lib/util.R\")\n",
				"lib/util.R": "f <- function() 1\n",
			},
			units: map[string]contractUnitSpec{
				"r:app/main.R": {path: "app", files: []string{"app/main.R"}, declaredLibrary: true},
				"r:lib/util.R": {path: "lib", files: []string{"lib/util.R"}, declaredLibrary: true},
			},
			edges: []ssa.UnitRef{
				{From: "r:app/main.R", To: "r:lib/util.R", Kind: "source", Raw: "../lib/util.R"},
			},
			strictEdgeOrder: true,
		},
		ssaconfig.FORTRAN: {
			files: map[string]string{
				"src/main.f90": "PROGRAM main\nUSE math_mod\nEND PROGRAM\n",
				"src/math.f90": "MODULE math_mod\nEND MODULE\n",
			},
			units: map[string]contractUnitSpec{
				"fortran:src/main.f90": {path: "src", files: []string{"src/main.f90"}, declaredLibrary: true},
				"fortran:src/math.f90": {path: "src", files: []string{"src/math.f90"}, declaredLibrary: true},
			},
			edges: []ssa.UnitRef{
				{From: "fortran:src/main.f90", To: "fortran:src/math.f90", Kind: "use", Raw: "math_mod"},
			},
			astReadFiles:    []string{"src/main.f90", "src/math.f90"},
			strictEdgeOrder: true,
		},
	}
}

func TestCompileUnitPlanAllLanguagesContract(t *testing.T) {
	fixtures := languagePlanFixtures()
	require.Len(t, fixtures, 21)
	for _, language := range sortedLanguages(LanguageBuilderCreater) {
		fixture, ok := fixtures[language]
		require.Truef(t, ok, "missing contract fixture for %v", language)
		t.Run(string(language), func(t *testing.T) {
			_, counting, files := collectPlanFixtureFiles(t, fixture.files)
			builder := LanguageBuilderCreater[language]()
			full := buildCompileUnitPlanEdges(builder, language, counting, files, true)
			assertExpectedUnits(t, language, full, fixture.units)
			for _, expected := range fixture.edges {
				require.Containsf(t, full.Edges, expected, "missing edge %+v in %+v", expected, full.Edges)
			}
			seen := map[ssa.UnitRef]bool{}
			order := unitSCCIndex(full)
			for _, edge := range full.Edges {
				require.NotEqualf(t, edge.From, edge.To, "self edge %+v", edge)
				require.Falsef(t, seen[edge], "duplicate edge %+v", edge)
				seen[edge] = true
				_, fromOK := full.Units[edge.From]
				require.Truef(t, fromOK, "edge source %q has no unit", edge.From)
				if edge.To != "" {
					_, toOK := full.Units[edge.To]
					require.Truef(t, toOK, "edge target %q has no unit", edge.To)
					require.LessOrEqualf(t, order[edge.To], order[edge.From],
						"dependency %s must not come after importer %s", edge.To, edge.From)
				}
			}
			for _, expected := range fixture.edges {
				if fixture.strictEdgeOrder {
					require.Lessf(t, order[expected.To], order[expected.From],
						"%s must strictly precede %s", expected.To, expected.From)
				}
			}
			for _, file := range files {
				require.Equalf(t, 1, counting.reads[file], "full plan read count for %s: %v", file, counting.reads)
			}
			require.Len(t, counting.reads, len(files), "full plan read unexpected files: %v", counting.reads)

			counting.resetReads()
			astBuilder := LanguageBuilderCreater[language]()
			ast := buildCompileUnitPlanEdges(astBuilder, language, counting, files, false)
			require.Emptyf(t, ast.Edges, "AST-only plan must not emit edges: %+v", ast.Edges)
			require.Equalf(t, planPartitionSignature(full), planPartitionSignature(ast),
				"AST-only partition differs from full plan")
			for _, file := range fixture.astReadFiles {
				require.Equalf(t, 1, counting.reads[file], "AST-only read count for %s: %v", file, counting.reads)
			}
			expectedReadSet := map[string]int{}
			for _, file := range fixture.astReadFiles {
				expectedReadSet[file] = 1
			}
			require.Equalf(t, expectedReadSet, counting.reads, "AST-only read set")
		})
	}
}

type cycleFixture struct {
	files map[string]string
	from  string
	to    string
}

func languageCycleFixtures() map[ssaconfig.Language]cycleFixture {
	return map[ssaconfig.Language]cycleFixture{
		ssaconfig.GO: {
			files: map[string]string{
				"go.mod": "module m\n",
				"a/a.go": "package a\nimport \"m/b\"\nvar _ = b.X\n",
				"b/b.go": "package b\nimport \"m/a\"\nvar _ = a.X\n",
			},
			from: "dir:a", to: "dir:b",
		},
		ssaconfig.JAVA: {
			files: map[string]string{
				"a/A.java": "package a;\nimport b.B;\nclass A { B b; }\n",
				"b/B.java": "package b;\nimport a.A;\nclass B { A a; }\n",
			},
			from: "java:a", to: "java:b",
		},
		ssaconfig.PYTHON: {
			files: map[string]string{
				"a/a.py": "import b.b\n",
				"b/b.py": "import a.a\n",
			},
			from: "dir:a", to: "dir:b",
		},
		ssaconfig.TS: {
			files: map[string]string{
				"a/a.ts": "import '../b/b'\n",
				"b/b.ts": "import '../a/a'\n",
			},
			from: "dir:a", to: "dir:b",
		},
		ssaconfig.PHP: {
			files: map[string]string{
				"a/a.php": "<?php require __DIR__ . \"/../b/b.php\";",
				"b/b.php": "<?php require __DIR__ . \"/../a/a.php\";",
			},
			from: "dir:a", to: "dir:b",
		},
		ssaconfig.CSHARP: {
			files: map[string]string{
				"a/A.cs": "using B;\nnamespace A { class A {} }\n",
				"b/B.cs": "using A;\nnamespace B { class B {} }\n",
			},
			from: "csharp:A", to: "csharp:B",
		},
		ssaconfig.C: {
			files: map[string]string{
				"a/a.c": "#include \"../b/b.h\"\n",
				"a/a.h": "int a(void);\n",
				"b/b.h": "#include \"../a/a.h\"\n",
			},
			from: "dir:a", to: "dir:b",
		},
		ssaconfig.CPP: {
			files: map[string]string{
				"a/a.cpp": "#include \"../b/b.hpp\"\n",
				"a/a.hpp": "int a();\n",
				"b/b.hpp": "#include \"../a/a.hpp\"\n",
			},
			from: "dir:a", to: "dir:b",
		},
		ssaconfig.OBJC: {
			files: map[string]string{
				"a/a.m": "#import \"../b/b.h\"\n",
				"a/a.h": "int a(void);\n",
				"b/b.h": "#import \"../a/a.h\"\n",
			},
			from: "dir:a", to: "dir:b",
		},
		ssaconfig.KOTLIN: {
			files: map[string]string{
				"a/A.kt": "package a\nimport b.B\n",
				"b/B.kt": "package b\nimport a.A\n",
			},
			from: "kotlin:a", to: "kotlin:b",
		},
		ssaconfig.SCALA: {
			files: map[string]string{
				"a/A.scala": "package a\nimport b.B\n",
				"b/B.scala": "package b\nimport a.A\n",
			},
			from: "scala:a", to: "scala:b",
		},
		ssaconfig.RUST: {
			files: map[string]string{
				"Cargo.toml":      "[workspace]\nmembers = [\"app\", \"core\"]\n",
				"app/Cargo.toml":  "[package]\nname = \"app\"\n[dependencies]\ncore = { path = \"../core\" }\n",
				"core/Cargo.toml": "[package]\nname = \"core\"\n[dependencies]\napp = { path = \"../app\" }\n",
				"app/src/main.rs": "use core::run;\nfn main() {}\n",
				"core/src/lib.rs": "use app::main;\npub fn run() {}\n",
			},
			from: "dir:app/src", to: "dir:core/src",
		},
		ssaconfig.LUA: {
			files: map[string]string{
				"a.lua": "require(\"b\")\n",
				"b.lua": "require(\"a\")\n",
			},
			from: "lua:a.lua", to: "lua:b.lua",
		},
		ssaconfig.BASH: {
			files: map[string]string{
				"a.sh":     "source ./sub/b.sh\n",
				"sub/b.sh": "source ../a.sh\n",
			},
			from: "bash:a.sh", to: "bash:sub/b.sh",
		},
		ssaconfig.Yak: {
			files: map[string]string{
				"a/a.yak": "include \"../b/b.yak\"\n",
				"b/b.yak": "include \"../a/a.yak\"\n",
			},
			from: "dir:a", to: "dir:b",
		},
		ssaconfig.PERL: {
			files: map[string]string{
				"a/A.pm": "package A;\nuse B;\n",
				"b/B.pm": "package B;\nuse A;\n",
			},
			from: "dir:a", to: "dir:b",
		},
		ssaconfig.RUBY: {
			files: map[string]string{
				"a/a.rb": "require_relative \"../b/b\"\n",
				"b/b.rb": "require_relative \"../a/a\"\n",
			},
			from: "ruby:a/a.rb", to: "ruby:b/b.rb",
		},
		ssaconfig.R: {
			files: map[string]string{
				"a/a.R": "source(\"../b/b.R\")\n",
				"b/b.R": "source(\"../a/a.R\")\n",
			},
			from: "r:a/a.R", to: "r:b/b.R",
		},
		ssaconfig.FORTRAN: {
			files: map[string]string{
				"a/a.f90": "module a\nuse b\nend module\n",
				"b/b.f90": "module b\nuse a\nend module\n",
			},
			from: "fortran:a/a.f90", to: "fortran:b/b.f90",
		},
	}
}

func TestCompileUnitPlanAllLanguagesCycle(t *testing.T) {
	cycles := languageCycleFixtures()
	require.Len(t, cycles, 19)
	for _, language := range sortedLanguages(LanguageBuilderCreater) {
		fixture, ok := cycles[language]
		if !ok {
			require.Falsef(t, LanguageBuilderCreater[language]().CompileCapabilities().DependencyGraphComplete,
				"missing cycle fixture for graph-complete %v", language)
			continue
		}
		t.Run(string(language), func(t *testing.T) {
			vf := filesys.NewVirtualFs()
			for name, body := range fixture.files {
				vf.AddFile(name, body)
			}
			plan := buildPlanForLanguage(t, language, vf, fixtureFiles(fixture.files))
			require.NotEmptyf(t, findEdgesBetween(plan, fixture.from, fixture.to),
				"missing forward cycle edge: %v", plan.Edges)
			require.NotEmptyf(t, findEdgesBetween(plan, fixture.to, fixture.from),
				"missing reverse cycle edge: %v", plan.Edges)
			index := unitSCCIndex(plan)
			require.Equalf(t, index[fixture.from], index[fixture.to], "cycle pair must share an SCC: %v", plan.Order)
		})
	}
}

func findEdgesBetween(plan *UnitPlan, from, to string) []ssa.UnitRef {
	var out []ssa.UnitRef
	for _, edge := range plan.Edges {
		if edge.From == from && edge.To == to {
			out = append(out, edge)
		}
	}
	return out
}

func TestCompileUnitPlanBuilderReuseIsolation(t *testing.T) {
	fixtures := languagePlanFixtures()
	secondFiles := map[ssaconfig.Language]map[string]string{
		ssaconfig.GO:      {"zeta/zeta.go": "package zeta\n"},
		ssaconfig.JAVA:    {"zeta/Zeta.java": "package zeta; class Zeta {}\n"},
		ssaconfig.PYTHON:  {"zeta/zeta.py": "x = 1\n"},
		ssaconfig.TS:      {"zeta/zeta.ts": "export const zeta = 1\n"},
		ssaconfig.PHP:     {"zeta/zeta.php": "<?php function zeta() {}\n"},
		ssaconfig.CSHARP:  {"zeta/Zeta.cs": "namespace Zeta { class Zeta {} }\n"},
		ssaconfig.C:       {"zeta/zeta.c": "int zeta(void){return 0;}\n"},
		ssaconfig.OBJC:    {"zeta/zeta.m": "int zeta(void){return 0;}\n"},
		ssaconfig.CPP:     {"zeta/zeta.cpp": "int zeta(){return 0;}\n"},
		ssaconfig.KOTLIN:  {"zeta/Zeta.kt": "package zeta\n"},
		ssaconfig.SCALA:   {"zeta/Zeta.scala": "package zeta\nobject Zeta\n"},
		ssaconfig.RUST:    {"zeta/src/lib.rs": "pub fn zeta() {}\n"},
		ssaconfig.SWIFT:   {"zeta/Zeta.swift": "func zeta() {}\n"},
		ssaconfig.LUA:     {"zeta/zeta.lua": "return {}\n"},
		ssaconfig.BASH:    {"zeta/zeta.sh": "echo zeta\n"},
		ssaconfig.Yak:     {"zeta/zeta.yak": "x = 1\n"},
		ssaconfig.PERL:    {"zeta/zeta.pm": "package Zeta;\n1;\n"},
		ssaconfig.RUBY:    {"zeta/zeta.rb": "class Zeta; end\n"},
		ssaconfig.ERLANG:  {"zeta/zeta.erl": "-module(zeta).\n"},
		ssaconfig.R:       {"zeta/zeta.R": "z <- 1\n"},
		ssaconfig.FORTRAN: {"zeta/zeta.f90": "module zeta\nend module\n"},
	}
	require.Len(t, secondFiles, 21)
	for _, language := range sortedLanguages(LanguageBuilderCreater) {
		fixture := fixtures[language]
		t.Run(string(language), func(t *testing.T) {
			builder := LanguageBuilderCreater[language]()
			vf1, _, files1 := collectPlanFixtureFiles(t, fixture.files)
			first := buildCompileUnitPlanEdges(builder, language, vf1, files1, true)
			require.NotEmpty(t, first.Units)

			vf2 := filesys.NewVirtualFs()
			for name, body := range secondFiles[language] {
				vf2.AddFile(name, body)
			}
			files2 := fixtureFiles(secondFiles[language])
			second := buildCompileUnitPlanEdges(builder, language, vf2, files2, true)
			require.NotEmpty(t, second.Units)
			for key, unit := range second.Units {
				require.Falsef(t, strings.Contains(key, "alpha") || strings.HasPrefix(unit.Path, "src/a"),
					"stale unit from first project in second plan: %s", key)
				for _, file := range unit.Files {
					require.Truef(t, strings.HasPrefix(file, "zeta/"), "stale file path %q in second project", file)
				}
			}
			for _, edge := range second.Edges {
				require.Containsf(t, second.Units, edge.From, "edge %+v references stale unit", edge)
				if edge.To != "" {
					require.Containsf(t, second.Units, edge.To, "edge %+v references stale unit", edge)
				}
			}
			for oldKey := range first.Units {
				if strings.HasPrefix(oldKey, "resource:") {
					require.NotContainsf(t, second.Units, oldKey, "resource unit leaked from first project")
					continue
				}
				require.NotEqualf(t, oldKey, "dir:zeta", "test fixture collision")
			}
		})
	}
}
