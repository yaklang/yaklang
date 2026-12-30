package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type planscanFalsePositiveFixture struct {
	files map[string]string
}

func TestCompileUnitMinirehsNoFalsePositivesFromCommentsAndStrings(t *testing.T) {
	fixtures := map[ssaconfig.Language]planscanFalsePositiveFixture{
		ssaconfig.GO: {
			files: map[string]string{
				"go.mod": "module example.local/m\n\ngo 1.21\n",
				"main.go": "package main\n" +
					"// import \"example.local/m/fake\"\n" +
					"/* import \"example.local/m/fake\" */\n" +
					"var raw = `\nimport \"example.local/m/fake\"\n`\n" +
					"func main() {}\n",
				"fake/fake.go": "package fake\n",
			},
		},
		ssaconfig.JAVA: {
			files: map[string]string{
				"app/Main.java": "package app;\n" +
					"// import fake.Fake;\n" +
					"/* import fake.Fake; */\n" +
					"class Main {\n" +
					"  String a = \"import fake.Fake;\";\n" +
					"  String b = \"\"\"\nimport fake.Fake;\nnew fake.Fake();\n\"\"\";\n" +
					"}\n",
				"fake/Fake.java": "package fake;\nclass Fake {}\n",
			},
		},
		ssaconfig.KOTLIN: {
			files: map[string]string{
				"src/app/Main.kt": "package com.app\n" +
					"// import com.fake.Fake\n" +
					"/* import com.fake.Fake /* nested */ still comment */\n" +
					"val a = \"import com.fake.Fake\"\n" +
					"val b = \"\"\"\nimport com.fake.Fake\ncom.fake.Fake()\n\"\"\"\n",
				"src/fake/Fake.kt": "package com.fake\nclass Fake\n",
			},
		},
		ssaconfig.CSHARP: {
			files: map[string]string{
				"app/Main.cs": "namespace App {\n" +
					"// namespace Fake { using Fake; }\n" +
					"/* global using Fake; */\n" +
					"class C {\n" +
					"  string a = \"namespace Fake { }\";\n" +
					"  string b = @\"global using Fake;\nnamespace Fake { }\";\n" +
					"#if false\nusing Fake;\nnamespace Fake { }\n#endif\n" +
					"  void M() { using var h = Open(); }\n" +
					"}\n" +
					"}\n",
				"fake/Fake.cs": "namespace Fake { class Fake {} }\n",
			},
		},
		ssaconfig.PYTHON: {
			files: map[string]string{
				"app/main.py": "# import fake\n" +
					"\"\"\"\nimport fake\nfrom fake import x\nrequire = 1\n\"\"\"\n" +
					"'''\nimport fake\n__import__(\"fake\")\n'''\n" +
					"s = \"import fake; __import__('fake')\"\n",
				"fake.py": "x = 1\n",
			},
		},
		ssaconfig.TS: {
			files: map[string]string{
				"src/main.ts": "// import \"../lib/fake\"\n" +
					"/* require(\"../lib/fake\") */\n" +
					"const a = \"import '../lib/fake'\";\n" +
					"const b = `import(\"../lib/fake\")`;\n",
				"lib/fake.ts": "export const x = 1;\n",
			},
		},
		ssaconfig.PHP: {
			files: map[string]string{
				"app/index.php": "<?php\n" +
					"// require \"../lib/fake.php\";\n" +
					"# include \"../lib/fake.php\";\n" +
					"/* require_once \"../lib/fake.php\"; */\n" +
					"$s = 'require \"../lib/fake.php\";';\n" +
					"$t = \"include \\\"../lib/fake.php\\\";\";\n",
				"lib/fake.php": "<?php\n",
			},
		},
		ssaconfig.LUA: {
			files: map[string]string{
				"app/main.lua": "-- require(\"lib.fake\")\n" +
					"--[=[ require(\"lib.fake\") ]=]\n" +
					"local a = \"require('lib.fake')\"\n" +
					"local b = [[ require(\"lib.fake\") ]]\n" +
					"local c = 1\n",
				"lib/fake.lua": "return {}\n",
			},
		},
		ssaconfig.Yak: {
			files: map[string]string{
				"app/main.yak": "// include \"../lib/fake.yak\"\n" +
					"/* include \"../lib/fake.yak\" */\n" +
					"s = \"include \\\"../lib/fake.yak\\\"\"\n" +
					"t = `include \"../lib/fake.yak\"`\n",
				"lib/fake.yak": "x = 1\n",
			},
		},
		ssaconfig.BASH: {
			files: map[string]string{
				"app/main.sh": "# source ../lib/fake.sh\n" +
					"echo \"source ../lib/fake.sh\"\n" +
					"cat <<EOF\nsource ../lib/fake.sh\n. \"../lib/fake.sh\"\nEOF\n",
				"lib/fake.sh": "echo ok\n",
			},
		},
		ssaconfig.RUST: {
			files: map[string]string{
				"app/src/main.rs": "// #[path = \"sub/fake.rs\"] mod fake;\n" +
					"/* /* mod fake; */ use fake::x; */\n" +
					"const S: &str = r##\"\n#[path = \"sub/fake.rs\"] mod fake;\nuse fake::x;\ninclude!(\"fake.rs\");\n\"##;\n" +
					"fn f<'a>(x: &'a str) -> &'a str { x }\n",
				"app/src/sub/fake.rs": "pub fn x() {}\n",
			},
		},
		ssaconfig.SCALA: {
			files: map[string]string{
				"src/app/Main.scala": "package com.app\n" +
					"// import com.fake.Fake\n" +
					"/* /* import com.fake.Fake */ */\n" +
					"val a = \"\"\"\nimport com.fake.Fake\nnew com.fake.Fake()\n\"\"\"\n" +
					"object Main\n",
				"src/fake/Fake.scala": "package com.fake\nclass Fake\n",
			},
		},
		ssaconfig.C: {
			files: map[string]string{
				"a/main.c": "/* #include \"../b/fake.h\" */\n" +
					"// #include \"../b/fake.h\"\n" +
					"const char *s = \"#include \\\"../b/fake.h\\\"\";\n",
				"b/fake.h": "int fake(void);\n",
			},
		},
		ssaconfig.CPP: {
			files: map[string]string{
				"a/main.cpp": "const char *s = R\"(\n#include \"../b/fake.hpp\"\n)\";\n",
				"b/fake.hpp": "int fake();\n",
			},
		},
		ssaconfig.OBJC: {
			files: map[string]string{
				"App/main.m": "// #import \"../lib/fake.h\"\n" +
					"/* @import Fake; */\n" +
					"const char *s = \"@import Fake;\";\n",
				"lib/fake.h": "int fake(void);\n",
			},
		},
		ssaconfig.SWIFT: {
			files: map[string]string{
				"src/main.swift": "// import Fake\n" +
					"let a = \"import Fake\"\n" +
					"let b = #\"import Fake\"#\n" +
					"let c = #\"\"\"\nimport Fake\n\"\"\"#\n",
				"Fake/Fake.swift": "func fake() {}\n",
			},
		},
		ssaconfig.PERL: {
			files: map[string]string{
				"app/main.pl": "# use Fake;\n# require \"../lib/fake.pm\";\n" +
					"my $s = \"require '../lib/fake.pm';\";\n" +
					"do { my $x = 1; };\n" +
					"1;\n",
				"lib/fake.pm": "package Fake;\n1;\n",
			},
		},
		ssaconfig.RUBY: {
			files: map[string]string{
				"app/main.rb": "# require_relative \"../lib/fake\"\n" +
					"YAML.load(str)\n" +
					"def load(x); x; end\n" +
					"s = \"require 'fake'\"\n" +
					"obj.require(x)\n",
				"lib/fake.rb": "class Fake; end\n",
			},
		},
		ssaconfig.ERLANG: {
			files: map[string]string{
				"src/main.erl": "-module(main).\n" +
					"% -include(\"../include/fake.hrl\").\n" +
					"f() -> $%, \" -import(fake, [run/1]).\".\n" +
					"g() -> 'x-include(\"../include/fake.hrl\").'.\n",
				"include/fake.hrl": "-define(X, 1).\n",
			},
		},
		ssaconfig.R: {
			files: map[string]string{
				"app/main.R": "# source(\"../lib/fake.R\")\n" +
					"s <- \"source('../lib/fake.R')\"\n" +
					"obj$source(x)\n" +
					"obj@source(x)\n",
				"lib/fake.R": "f <- function() 1\n",
			},
		},
		ssaconfig.FORTRAN: {
			files: map[string]string{
				"src/main.f": "C     USE fake_mod\n" +
					"*     INCLUDE \"fake.inc\"\n" +
					"!     include \"fake.inc\"\n" +
					"      s = 'don''t USE fake_mod'\n",
				"src/fake.f90": "module fake_mod\nend module\n",
			},
		},
	}
	require.Len(t, fixtures, 21)
	for language, fixture := range fixtures {
		t.Run(string(language), func(t *testing.T) {
			vf := filesys.NewVirtualFs()
			for name, body := range fixture.files {
				vf.AddFile(name, body)
			}
			builder := LanguageBuilderCreater[language]()
			require.NotNil(t, builder)
			units, edges := builder.PlanCompileUnits(vf, fixtureFiles(fixture.files), ssa.UnitPlanOptions{IncludeDependencies: true})
			require.NotEmpty(t, units)
			require.Emptyf(t, edges, "unexpected dependency edges from comments/strings: %+v", edges)
		})
	}
}

func planEdgesForTest(t *testing.T, language ssaconfig.Language, files map[string]string) []ssa.UnitRef {
	t.Helper()
	vf := filesys.NewVirtualFs()
	for name, body := range files {
		vf.AddFile(name, body)
	}
	builder := LanguageBuilderCreater[language]()
	require.NotNil(t, builder)
	_, edges := builder.PlanCompileUnits(vf, fixtureFiles(files), ssa.UnitPlanOptions{IncludeDependencies: true})
	return edges
}

func TestCompileUnitMinirehsScannerEdgeCases(t *testing.T) {
	t.Run("scala-multiline-brace-import", func(t *testing.T) {
		edges := planEdgesForTest(t, ssaconfig.SCALA, map[string]string{
			"src/app/Main.scala":  "package com.app\nimport com.lib.{\n  A,\n  B => B2\n}\nobject Main\n",
			"src/lib/Types.scala": "package com.lib\nclass A\nclass B\n",
		})
		require.Contains(t, edges, ssa.UnitRef{From: "scala:com.app", To: "scala:com.lib", Kind: "import", Raw: "com.lib.A"})
		require.Contains(t, edges, ssa.UnitRef{From: "scala:com.app", To: "scala:com.lib", Kind: "import", Raw: "com.lib.B"})
	})

	t.Run("scala-qualified-reference", func(t *testing.T) {
		edges := planEdgesForTest(t, ssaconfig.SCALA, map[string]string{
			"src/app/Main.scala":  "package com.app\nobject Main { val x = com.lib.Types.A }\n",
			"src/lib/Types.scala": "package com.lib\nclass Types { object A }\n",
		})
		require.Contains(t, edges, ssa.UnitRef{From: "scala:com.app", To: "scala:com.lib", Kind: "qualified", Raw: "com.lib.Types.A"})
	})

	t.Run("bash-dot-tab", func(t *testing.T) {
		edges := planEdgesForTest(t, ssaconfig.BASH, map[string]string{
			"main.sh":     ".\tlib/util.sh\n",
			"lib/util.sh": "echo ok\n",
		})
		require.Contains(t, edges, ssa.UnitRef{From: "bash:main.sh", To: "bash:lib/util.sh", Kind: "source", Raw: "lib/util.sh"})
	})

	t.Run("php-hash-comment-and-real-include", func(t *testing.T) {
		edges := planEdgesForTest(t, ssaconfig.PHP, map[string]string{
			"app/index.php": "<?php\n# include \"../lib/fake.php\";\nrequire \"../lib/real.php\";\n",
			"lib/fake.php":  "<?php\n",
			"lib/real.php":  "<?php\n",
		})
		require.Contains(t, edges, ssa.UnitRef{From: "dir:app", To: "dir:lib", Kind: "require", Raw: "../lib/real.php"})
		for _, edge := range edges {
			require.NotContains(t, edge.Raw, "fake")
		}
	})

	t.Run("scala-ast-only-multi-package-partition", func(t *testing.T) {
		files := map[string]string{
			"parallel/Main.scala": "package p { object P }\npackage q { object Q }\n",
			"braced/Braced.scala": "package a { package b { object X } }\n",
			"chain/Chain.scala":   "package x\npackage y\nobject Y\n",
		}
		vf := filesys.NewVirtualFs()
		for name, body := range files {
			vf.AddFile(name, body)
		}
		names := fixtureFiles(files)
		full := buildCompileUnitPlanEdges(LanguageBuilderCreater[ssaconfig.SCALA](), ssaconfig.SCALA, vf, names, true)
		ast := buildCompileUnitPlanEdges(LanguageBuilderCreater[ssaconfig.SCALA](), ssaconfig.SCALA, vf, names, false)
		require.Equal(t, planPartitionSignature(full), planPartitionSignature(ast))
	})

	t.Run("bash-parameter-expansion-and-here-string", func(t *testing.T) {
		edges := planEdgesForTest(t, ssaconfig.BASH, map[string]string{
			"main.sh":      "n=${#arr[@]}; source lib/util.sh\ncat <<< \"source ./fake.sh\"\nsource lib/util2.sh\n",
			"lib/util.sh":  "echo a\n",
			"lib/util2.sh": "echo b\n",
		})
		require.Contains(t, edges, ssa.UnitRef{From: "bash:main.sh", To: "bash:lib/util.sh", Kind: "source", Raw: "lib/util.sh"})
		require.Contains(t, edges, ssa.UnitRef{From: "bash:main.sh", To: "bash:lib/util2.sh", Kind: "source", Raw: "lib/util2.sh"})
		for _, edge := range edges {
			require.NotContains(t, edge.To, "fake")
		}
	})

	t.Run("csharp-inactive-preprocessor-and-global-using", func(t *testing.T) {
		edges := planEdgesForTest(t, ssaconfig.CSHARP, map[string]string{
			"app/Main.cs":  "global\nusing Real;\n#if false\nglobal using Fake;\n#endif\nnamespace App { class C {} }\n",
			"real/Real.cs": "namespace Real { class R {} }\n",
			"fake/Fake.cs": "namespace Fake { class F {} }\n",
		})
		require.Contains(t, edges, ssa.UnitRef{From: "csharp:App", To: "csharp:Real", Kind: "global-using-target", Raw: "Real"})
		for _, edge := range edges {
			require.NotContains(t, edge.Raw, "Fake")
			require.NotContains(t, edge.To, "Fake")
		}
	})
}
