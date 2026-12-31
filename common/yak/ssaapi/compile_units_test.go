package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// buildPlanForLanguage creates the language's Builder and runs the plan
// through it, mirroring how the engine drives partition + dependencies.
func buildPlanForLanguage(t *testing.T, lang ssaconfig.Language, fs filesys_interface.FileSystem, files []string) *UnitPlan {
	t.Helper()
	create, ok := LanguageBuilderCreater[lang]
	require.True(t, ok, "no builder registered for language %v", lang)
	return buildCompileUnitPlan(create(), lang, fs, files)
}

func TestCompileEmptyProjectWithoutLanguage(t *testing.T) {
	for _, legacy := range []string{"0", "1"} {
		t.Run("legacy="+legacy, func(t *testing.T) {
			t.Setenv(compileUnitLegacyEnv, legacy)
			fs := filesys.NewVirtualFs()
			fs.AddFile("empty.go", "")
			_, err := ParseProjectWithFS(fs, WithMemory())
			require.ErrorIs(t, err, ErrNoFoundCompiledFile)
		})
	}
}

func TestCompileUnitPlanJavaTopoOrder(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/a/A.java", "package a;\nimport b.B;\nclass A { B b; }\n")
	vf.AddFile("src/b/B.java", "package b;\nclass B {}\n")

	plan := buildPlanForLanguage(t, ssaconfig.JAVA, vf, []string{"src/a/A.java", "src/b/B.java"})

	require.Len(t, plan.Units, 2)
	require.Contains(t, plan.Units, "java:a")
	require.Contains(t, plan.Units, "java:b")
	require.Contains(t, plan.Edges, UnitRef{From: "java:a", To: "java:b", Kind: "import", Raw: "b.B"})
	require.Len(t, plan.Order, 2)
	require.Equal(t, "java:b", plan.Order[0][0].Key)
	require.Equal(t, "java:a", plan.Order[1][0].Key)
}

func TestCompileUnitPlanMergesCycles(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/a/A.java", "package a;\nimport b.B;\nclass A { B b; }\n")
	vf.AddFile("src/b/B.java", "package b;\nimport a.A;\nclass B { A a; }\n")

	plan := buildPlanForLanguage(t, ssaconfig.JAVA, vf, []string{"src/a/A.java", "src/b/B.java"})

	require.Len(t, plan.Order, 1)
	require.Len(t, plan.Order[0], 2)
	require.Equal(t, "java:a", plan.Order[0][0].Key)
	require.Equal(t, "java:b", plan.Order[0][1].Key)
}

func TestCompileUnitExecutionBatchesMergeSmallSCCs(t *testing.T) {
	t.Setenv(compileUnitBatchMinUnitsEnv, "1")
	order := [][]*CompileUnit{
		{testCompileUnit("unit:a", 2, 200)},
		{testCompileUnit("unit:b", 3, 300)},
		{testCompileUnit("unit:c", 10, 1000)},
	}

	batches := buildCompileUnitExecutionBatches(order, 5, 0)

	require.Len(t, batches, 2)
	require.Equal(t, []string{"unit:a", "unit:b"}, batches[0].unitKeys)
	require.Equal(t, 0, batches[0].startSCC)
	require.Equal(t, 1, batches[0].endSCC)
	require.Equal(t, 5, batches[0].files)
	require.Equal(t, int64(500), batches[0].bytes)
	require.Equal(t, []string{"unit:c"}, batches[1].unitKeys)
	require.Equal(t, 2, batches[1].startSCC)
	require.Equal(t, 2, batches[1].endSCC)
}

func TestSCCExecutionBatchesKeepsOneSCCPerBatch(t *testing.T) {
	order := [][]*CompileUnit{
		{testCompileUnit("unit:a", 2, 200), testCompileUnit("unit:b", 3, 300)},
		{testCompileUnit("unit:c", 10, 1000)},
	}

	batches := sccExecutionBatches(order)
	require.Len(t, batches, 2)
	require.Equal(t, []string{"unit:a", "unit:b"}, batches[0].unitKeys)
	require.Equal(t, 0, batches[0].startSCC)
	require.Equal(t, 0, batches[0].endSCC)
	require.Equal(t, []string{"unit:c"}, batches[1].unitKeys)
	require.Equal(t, 1, batches[1].startSCC)
	require.Equal(t, 1, batches[1].endSCC)
}

func TestFlattenCompileUnitsFollowsSCCOrder(t *testing.T) {
	plan := &UnitPlan{
		Units: map[string]*CompileUnit{
			"unit:a": testCompileUnit("unit:a", 1, 1),
			"unit:b": testCompileUnit("unit:b", 1, 1),
		},
		Order: [][]*CompileUnit{
			{testCompileUnit("unit:b", 1, 1)},
			{testCompileUnit("unit:a", 1, 1)},
		},
	}
	flat := flattenCompileUnits(plan)
	require.Len(t, flat, 2)
	require.Equal(t, "unit:b", flat[0].Key)
	require.Equal(t, "unit:a", flat[1].Key)
}

func TestCompileUnitExecutionBatchesCanKeepSCCGranularity(t *testing.T) {
	t.Setenv(compileUnitBatchMinUnitsEnv, "1")
	order := [][]*CompileUnit{
		{testCompileUnit("unit:a", 2, 200)},
		{testCompileUnit("unit:b", 3, 300)},
		{testCompileUnit("unit:c", 10, 1000)},
	}

	batches := buildCompileUnitExecutionBatches(order, 1, 0)

	require.Len(t, batches, 3)
	require.Equal(t, []string{"unit:a"}, batches[0].unitKeys)
	require.Equal(t, []string{"unit:b"}, batches[1].unitKeys)
	require.Equal(t, []string{"unit:c"}, batches[2].unitKeys)
}

func TestCompileUnitExecutionBatchesHoldUntilMinUnits(t *testing.T) {
	t.Setenv(compileUnitBatchMinUnitsEnv, "3")
	t.Setenv(compileUnitBatchMaxFilesEnv, "100")
	order := [][]*CompileUnit{
		{testCompileUnit("unit:a", 2, 200)},
		{testCompileUnit("unit:b", 2, 200)},
		{testCompileUnit("unit:c", 2, 200)},
		{testCompileUnit("unit:d", 2, 200)},
	}

	batches := buildCompileUnitExecutionBatches(order, 1, 0)

	require.Len(t, batches, 2)
	require.Equal(t, []string{"unit:a", "unit:b", "unit:c"}, batches[0].unitKeys)
	require.Equal(t, []string{"unit:d"}, batches[1].unitKeys)
}

func TestSSACompileAdaptiveGCPolicyDefaultsAndOverrides(t *testing.T) {
	t.Setenv("GOGC", "")
	t.Setenv("GOMEMLIMIT", "")
	t.Setenv(ssaCompileAdaptiveGCEnv, "")
	t.Setenv(ssaCompileGOGCEnv, "")
	t.Setenv(ssaCompileMemLimitEnv, "")

	gcPercent, setGC := ssaCompileGCPercent()
	memLimit, setMemLimit := ssaCompileMemoryLimit()
	require.False(t, setGC)
	require.Equal(t, defaultSSACompileGOGC, gcPercent)
	require.False(t, setMemLimit)
	require.Equal(t, int64(defaultSSACompileMemLimit), memLimit)
	require.Nil(t, startSSACompileAdaptiveGC(nil))

	t.Setenv(ssaCompileAdaptiveGCEnv, "1")
	stop := startSSACompileAdaptiveGC(nil)
	require.NotNil(t, stop)
	stop()

	t.Setenv(ssaCompileGOGCEnv, "120")
	t.Setenv(ssaCompileMemLimitEnv, "512MiB")
	gcPercent, setGC = ssaCompileGCPercent()
	memLimit, setMemLimit = ssaCompileMemoryLimit()
	require.True(t, setGC)
	require.Equal(t, 120, gcPercent)
	require.True(t, setMemLimit)
	require.Equal(t, int64(512*1024*1024), memLimit)

	t.Setenv(ssaCompileGOGCEnv, "off")
	t.Setenv(ssaCompileMemLimitEnv, "disabled")
	_, setGC = ssaCompileGCPercent()
	_, setMemLimit = ssaCompileMemoryLimit()
	require.False(t, setGC)
	require.False(t, setMemLimit)
}

func TestEnvFlagEnabledFalseSpellings(t *testing.T) {
	t.Setenv("YAK_TEST_FLAG", "no")
	require.False(t, envFlagEnabled("YAK_TEST_FLAG"))
	t.Setenv("YAK_TEST_FLAG", "disabled")
	require.False(t, envFlagEnabled("YAK_TEST_FLAG"))
	t.Setenv("YAK_TEST_FLAG", "1")
	require.True(t, envFlagEnabled("YAK_TEST_FLAG"))
}

func TestCompileUnitPlanJavaTemplateResourceMergesWithServletUnit(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/main/java/com/example/DemoServlet.java", `package com.example;
class DemoServlet {
    void doGet(javax.servlet.http.HttpServletRequest request) {
        request.getRequestDispatcher("/WEB-INF/jsp/demo.jsp").forward(request, null);
    }
}
`)
	vf.AddFile(`src\main\webapp\WEB-INF\jsp\demo.jsp`, `<html>${userInput}</html>`)

	plan := buildPlanForLanguage(t, ssaconfig.JAVA, vf, []string{
		"src/main/java/com/example/DemoServlet.java",
		`src\main\webapp\WEB-INF\jsp\demo.jsp`,
	})

	require.Contains(t, plan.Units, "java:com.example")
	require.Contains(t, plan.Units, "resource:src/main/webapp/WEB-INF/jsp")
	require.Contains(t, plan.Edges, UnitRef{From: "java:com.example", To: "resource:src/main/webapp/WEB-INF/jsp", Kind: "template", Raw: "/WEB-INF/jsp/demo.jsp"})
	require.Contains(t, plan.Edges, UnitRef{From: "resource:src/main/webapp/WEB-INF/jsp", To: "java:com.example", Kind: "template-owner", Raw: "/WEB-INF/jsp/demo.jsp"})
	require.Len(t, plan.Order, 1)
	require.Len(t, plan.Order[0], 2)
}

func TestCompileUnitPlanJavaDefaultPackageTemplateResourceMergesByBasename(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("XSSExampleServlet.java", `class XSSVulnerableServlet {
    void doPost(javax.servlet.http.HttpServletRequest request) {
        request.getRequestDispatcher("/xss-vulnerable.jsp").forward(request, null);
    }
}
`)
	vf.AddFile("src/main/webapp/jsp/xss-vulnerable.jsp", `<div>${requestScope.userInput}</div>`)

	plan := buildPlanForLanguage(t, ssaconfig.JAVA, vf, []string{
		"XSSExampleServlet.java",
		"src/main/webapp/jsp/xss-vulnerable.jsp",
	})

	require.Contains(t, plan.Units, "dir:.")
	require.Contains(t, plan.Units, "resource:src/main/webapp/jsp")
	require.Contains(t, plan.Edges, UnitRef{From: "dir:.", To: "resource:src/main/webapp/jsp", Kind: "template", Raw: "/xss-vulnerable.jsp"})
	require.Contains(t, plan.Edges, UnitRef{From: "resource:src/main/webapp/jsp", To: "dir:.", Kind: "template-owner", Raw: "/xss-vulnerable.jsp"})
	require.Len(t, plan.Order, 1)
	require.Len(t, plan.Order[0], 2)
}

func TestCompileUnitPlanJavaFreeMarkerViewNameMergesWithTemplateResource(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("controller.java", `import org.springframework.stereotype.Controller;
import org.springframework.ui.Model;

@Controller
public class GreetingController {
    public String submit(String input, Model model) {
        model.addAttribute("userInput", input);
        return "greeting";
    }
}
`)
	vf.AddFile("src/main/resource/greeting.ftl", `<h1>Hello, ${name}!</h1>`)

	plan := buildPlanForLanguage(t, ssaconfig.JAVA, vf, []string{
		"controller.java",
		"src/main/resource/greeting.ftl",
	})

	require.Contains(t, plan.Units, "dir:.")
	require.Contains(t, plan.Units, "resource:src/main/resource")
	require.Contains(t, plan.Edges, UnitRef{From: "dir:.", To: "resource:src/main/resource", Kind: "template", Raw: "greeting"})
	require.Contains(t, plan.Edges, UnitRef{From: "resource:src/main/resource", To: "dir:.", Kind: "template-owner", Raw: "greeting"})
	require.Len(t, plan.Order, 1)
	require.Len(t, plan.Order[0], 2)
}

func TestCompileUnitPlanDynamicLanguageStillBuildsDirectoryUnits(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("app/index.php", "<?php require './lib/a.php';")
	vf.AddFile("app/lib/a.php", "<?php function a() {}")

	plan := buildPlanForLanguage(t, ssaconfig.PHP, vf, []string{"app/index.php", "app/lib/a.php"})

	require.Len(t, plan.Units, 2)
	require.Contains(t, plan.Units, "dir:app")
	require.Contains(t, plan.Units, "dir:app/lib")
	require.Contains(t, plan.Edges, UnitRef{From: "dir:app", To: "dir:app/lib", Kind: "require", Raw: "./lib/a.php"})
}

func TestCompileUnitPlanPythonModuleFileImportTopoOrder(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("helper/__init__.py", "")
	vf.AddFile("helper/db_manager.py", "class DBManager:\n    pass\n")
	vf.AddFile("sqli_app.py", "from helper.db_manager import DBManager\nDBManager()\n")

	plan := buildPlanForLanguage(t, ssaconfig.PYTHON, vf, []string{
		"helper/__init__.py",
		"helper/db_manager.py",
		"sqli_app.py",
	})

	require.Contains(t, plan.Units, "dir:helper")
	require.Contains(t, plan.Units, "dir:.")
	require.Contains(t, plan.Edges, UnitRef{From: "dir:.", To: "dir:helper", Kind: "import", Raw: "helper.db_manager"})
	requireUnitBefore(t, plan, "dir:helper", "dir:.")
}

func TestCompileUnitPlanTypeScriptRelativeImportTopoOrder(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/interfaces/IService.ts", "export interface IService { getData(): string }\n")
	vf.AddFile("src/services/DataService.ts", "import { IService } from '../interfaces/IService';\nexport class DataService implements IService { getData() { return 'ok' } }\n")
	vf.AddFile("src/main.ts", "import { DataService } from './services/DataService';\nconsole.log(new DataService().getData())\n")

	plan := buildPlanForLanguage(t, ssaconfig.TS, vf, []string{
		"src/main.ts",
		"src/interfaces/IService.ts",
		"src/services/DataService.ts",
	})

	require.Contains(t, plan.Units, "dir:src")
	require.Contains(t, plan.Units, "dir:src/interfaces")
	require.Contains(t, plan.Units, "dir:src/services")
	require.Contains(t, plan.Edges, UnitRef{From: "dir:src", To: "dir:src/services", Kind: "import", Raw: "./services/DataService"})
	require.Contains(t, plan.Edges, UnitRef{From: "dir:src/services", To: "dir:src/interfaces", Kind: "import", Raw: "../interfaces/IService"})
	require.Len(t, plan.Order, 3)
	require.Equal(t, "dir:src/interfaces", plan.Order[0][0].Key)
	require.Equal(t, "dir:src/services", plan.Order[1][0].Key)
	require.Equal(t, "dir:src", plan.Order[2][0].Key)
}

type countingPlanFS struct {
	filesys_interface.FileSystem
	reads map[string]int
}

func (fs *countingPlanFS) ReadFile(file string) ([]byte, error) {
	fs.reads[file]++
	return fs.FileSystem.ReadFile(file)
}

func TestCompileUnitPlanGoReadsHeadersOnce(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("go.mod", "module example.org/app\n\ngo 1.22\n")
	vf.AddFile("cmd/main.go", "package main\nimport x \"example.org/app/lib\"\n")
	vf.AddFile("lib/x.go", "package impl\n")
	vf.AddFile("lib/x_test.go", "package impl_test\n")
	files := []string{"cmd/main.go", "lib/x_test.go", "go.mod", "lib/x.go"}
	fs := &countingPlanFS{FileSystem: vf, reads: make(map[string]int)}
	plan := buildPlanForLanguage(t, ssaconfig.GO, fs, files)
	require.Equal(t, map[string]int{"cmd/main.go": 1, "lib/x.go": 1, "lib/x_test.go": 1, "go.mod": 1}, fs.reads)
	require.Equal(t, []string{"impl", "impl_test"}, plan.Units["dir:lib"].LibraryNames)
	require.Equal(t, []UnitRef{{From: "dir:cmd", To: "dir:lib", Kind: "import", Raw: "example.org/app/lib"}}, plan.Edges)
	requireUnitBefore(t, plan, "dir:lib", "dir:cmd")

	clear(fs.reads)
	b := LanguageBuilderCreater[ssaconfig.GO]()
	ast := buildCompileUnitPlanEdges(b, ssaconfig.GO, fs, files, false)
	require.Empty(t, ast.Edges)
	require.Zero(t, fs.reads["go.mod"])
	require.Equal(t, plan.Units, ast.Units)
	// A full plan over the same builder still yields the same edges.
	fullAgain := buildCompileUnitPlanEdges(b, ssaconfig.GO, vf, files, true)
	require.Equal(t, plan.Edges, fullAgain.Edges)
}

func TestCompileUnitPlanGoModuleImportTopoOrder(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/main/go/go.mod", "module github.com/yaklang/yaklang\n\ngo 1.20\n")
	vf.AddFile("src/main/go/main.go", `package main

import "github.com/yaklang/yaklang/A"

var PI = A.PI
`)
	vf.AddFile("src/main/go/A/test.go", `package A

import "github.com/yaklang/yaklang/B"

var PI = B.PI
`)
	vf.AddFile("src/main/go/B/test.go", `package B

var PI = 3.1415926
`)

	plan := buildPlanForLanguage(t, ssaconfig.GO, vf, []string{
		"src/main/go/go.mod",
		"src/main/go/main.go",
		"src/main/go/A/test.go",
		"src/main/go/B/test.go",
	})

	require.Contains(t, plan.Edges, UnitRef{From: "dir:src/main/go", To: "dir:src/main/go/A", Kind: "import", Raw: "github.com/yaklang/yaklang/A"})
	require.Contains(t, plan.Edges, UnitRef{From: "dir:src/main/go/A", To: "dir:src/main/go/B", Kind: "import", Raw: "github.com/yaklang/yaklang/B"})
	requireUnitBefore(t, plan, "dir:src/main/go/B", "dir:src/main/go/A")
	requireUnitBefore(t, plan, "dir:src/main/go/A", "dir:src/main/go")
}

func TestCompileUnitGoDeclaredPackageOwner(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("named/a.go", "package actual\nfunc A() {}\n")
	vf.AddFile("mixed/a.go", "package first\n")
	vf.AddFile("mixed/b.go", "package second\n")
	plan := buildPlanForLanguage(t, ssaconfig.GO, vf, []string{"named/a.go", "mixed/a.go", "mixed/b.go"})
	require.Equal(t, "actual", plan.Units["dir:named"].LibraryName)
	require.Empty(t, plan.Units["dir:mixed"].LibraryName)
}

func TestCompileUnitPlanGoSourceRootAliasImportTopoOrder(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/main/go/go.mod", "module github.com/yaklang/yaklang\n\ngo 1.20\n")
	vf.AddFile("src/main/go/main.go", `package main

import "go0p/A"

var PI = A.PI
`)
	vf.AddFile("src/main/go/A/test.go", `package A

import "go0p/B"

var PI = B.PI
`)
	vf.AddFile("src/main/go/B/test.go", `package B

var PI = 3.1415926
`)

	plan := buildPlanForLanguage(t, ssaconfig.GO, vf, []string{
		"src/main/go/go.mod",
		"src/main/go/main.go",
		"src/main/go/A/test.go",
		"src/main/go/B/test.go",
	})

	require.Contains(t, plan.Edges, UnitRef{From: "dir:src/main/go", To: "dir:src/main/go/A", Kind: "import", Raw: "go0p/A"})
	require.Contains(t, plan.Edges, UnitRef{From: "dir:src/main/go/A", To: "dir:src/main/go/B", Kind: "import", Raw: "go0p/B"})
	requireUnitBefore(t, plan, "dir:src/main/go/B", "dir:src/main/go/A")
	requireUnitBefore(t, plan, "dir:src/main/go/A", "dir:src/main/go")
}

func requireUnitBefore(t *testing.T, plan *UnitPlan, before string, after string) {
	t.Helper()
	positions := make(map[string]int)
	for i, group := range plan.Order {
		for _, unit := range group {
			positions[unit.Key] = i
		}
	}
	beforeIndex, ok := positions[before]
	require.Truef(t, ok, "missing unit %s in order", before)
	afterIndex, ok := positions[after]
	require.Truef(t, ok, "missing unit %s in order", after)
	require.Less(t, beforeIndex, afterIndex)
}

func testCompileUnit(key string, fileCount int, bytes int64) *CompileUnit {
	files := make([]string, 0, fileCount)
	for i := 0; i < fileCount; i++ {
		files = append(files, key)
	}
	return &CompileUnit{
		Key:   key,
		Path:  key,
		Files: files,
		Bytes: bytes,
	}
}

// TestCompileUnitPlanGoImportBlock exercises a multi-line `import ( ... )` block
// with bare, aliased, and dot imports, and asserts `package main` does not
// produce a spurious import edge.
func TestCompileUnitPlanGoImportBlock(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/main/go/go.mod", "module github.com/yaklang/yaklang\n\ngo 1.20\n")
	vf.AddFile("src/main/go/main.go", `package main

import (
	"github.com/yaklang/yaklang/A"
	"github.com/yaklang/yaklang/B"

	myc "github.com/yaklang/yaklang/C"
	. "github.com/yaklang/yaklang/D"
)

var _ = A.PI
var _ = B.PI
var _ = myc.PI
var _ = PI
`)
	vf.AddFile("src/main/go/A/a.go", "package A\nvar PI = 1\n")
	vf.AddFile("src/main/go/B/b.go", "package B\nvar PI = 2\n")
	vf.AddFile("src/main/go/C/c.go", "package C\nvar PI = 3\n")
	vf.AddFile("src/main/go/D/d.go", "package D\nvar PI = 4\n")

	plan := buildPlanForLanguage(t, ssaconfig.GO, vf, []string{
		"src/main/go/go.mod", "src/main/go/main.go",
		"src/main/go/A/a.go", "src/main/go/B/b.go",
		"src/main/go/C/c.go", "src/main/go/D/d.go",
	})

	// `package main` must not be treated as an import path.
	for _, e := range plan.Edges {
		require.NotEqual(t, "main", e.Raw)
	}
	require.Contains(t, plan.Edges, UnitRef{From: "dir:src/main/go", To: "dir:src/main/go/A", Kind: "import", Raw: "github.com/yaklang/yaklang/A"})
	require.Contains(t, plan.Edges, UnitRef{From: "dir:src/main/go", To: "dir:src/main/go/B", Kind: "import", Raw: "github.com/yaklang/yaklang/B"})
	require.Contains(t, plan.Edges, UnitRef{From: "dir:src/main/go", To: "dir:src/main/go/C", Kind: "import", Raw: "github.com/yaklang/yaklang/C"})
	require.Contains(t, plan.Edges, UnitRef{From: "dir:src/main/go", To: "dir:src/main/go/D", Kind: "import", Raw: "github.com/yaklang/yaklang/D"})
}

// TestCompileUnitPlanJavaImportForms exercises multiple imports, a static
// import, and a wildcard import, plus a package declaration.
func TestCompileUnitPlanJavaImportForms(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/a/A.java", `package a;
import b.B;
import static c.C.method;
import d.*;
class A { B b; C c; }
`)
	vf.AddFile("src/b/B.java", "package b;\nclass B {}\n")
	vf.AddFile("src/c/C.java", "package c;\nclass C {}\n")
	vf.AddFile("src/d/D.java", "package d;\nclass D {}\n")

	plan := buildPlanForLanguage(t, ssaconfig.JAVA, vf, []string{
		"src/a/A.java", "src/b/B.java", "src/c/C.java", "src/d/D.java",
	})

	require.Contains(t, plan.Units, "java:a")
	require.Contains(t, plan.Edges, UnitRef{From: "java:a", To: "java:b", Kind: "import", Raw: "b.B"})
	require.Contains(t, plan.Edges, UnitRef{From: "java:a", To: "java:c", Kind: "import", Raw: "c.C.method"})
	require.Contains(t, plan.Edges, UnitRef{From: "java:a", To: "java:d", Kind: "import", Raw: "d"})
}

// TestCompileUnitPlanPythonMultiNameImport exercises `import a, b, c` and
// `import a as b, c as d` (multiple modules per statement, aliases stripped),
// plus `from x import ...`.
func TestCompileUnitPlanPythonMultiNameImport(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("helper/__init__.py", "")
	vf.AddFile("helper/db.py", "class DB: pass\n")
	vf.AddFile("helper/cache.py", "class Cache: pass\n")
	vf.AddFile("helper/util.py", "class Util: pass\n")
	vf.AddFile("app.py", "import helper.db, helper.cache\nimport helper.util as u\nfrom helper.db import DB\nDB()\n")

	plan := buildPlanForLanguage(t, ssaconfig.PYTHON, vf, []string{
		"helper/__init__.py", "helper/db.py", "helper/cache.py", "helper/util.py", "app.py",
	})

	require.Contains(t, plan.Units, "dir:helper")
	require.Contains(t, plan.Units, "dir:.")
	require.Contains(t, plan.Edges, UnitRef{From: "dir:.", To: "dir:helper", Kind: "import", Raw: "helper.db"})
	require.Contains(t, plan.Edges, UnitRef{From: "dir:.", To: "dir:helper", Kind: "import", Raw: "helper.cache"})
	require.Contains(t, plan.Edges, UnitRef{From: "dir:.", To: "dir:helper", Kind: "import", Raw: "helper.util"})
}

// TestCompileUnitPlanTypeScriptImportForms exercises a multi-line named import,
// a namespace import, `export * from`, `require()`, and dynamic `import()`.
func TestCompileUnitPlanTypeScriptImportForms(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/interfaces/I.ts", "export interface I {}\n")
	vf.AddFile("src/services/S.ts", "import {\n\tI,\n} from '../interfaces/I';\nexport class S {}\n")
	vf.AddFile("src/lib/util.ts", "export const u = 1\n")
	vf.AddFile("src/main.ts", "import * as S from './services/S';\nexport * from './lib/util';\nconst u = require('./lib/util');\nimport('./lib/util');\nS;\n")

	plan := buildPlanForLanguage(t, ssaconfig.TS, vf, []string{
		"src/interfaces/I.ts", "src/services/S.ts", "src/lib/util.ts", "src/main.ts",
	})

	require.Contains(t, plan.Edges, UnitRef{From: "dir:src/services", To: "dir:src/interfaces", Kind: "import", Raw: "../interfaces/I"})
	require.Contains(t, plan.Edges, UnitRef{From: "dir:src", To: "dir:src/services", Kind: "import", Raw: "./services/S"})
	require.Contains(t, plan.Edges, UnitRef{From: "dir:src", To: "dir:src/lib", Kind: "import", Raw: "./lib/util"})
}

// TestCompileUnitPlanCIncludes exercises multiple #include forms (angle,
// quoted, and `#  include` with spaces) resolving to their owning units.
func TestCompileUnitPlanCIncludes(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("a/a.h", "int a(void);\n")
	vf.AddFile("b/b.h", "int b(void);\n")
	vf.AddFile("c/c.h", "int c(void);\n")
	vf.AddFile("main.c", "#include <a/a.h>\n#include \"b/b.h\"\n#  include <c/c.h>\nint main(void){ return 0; }\n")

	plan := buildPlanForLanguage(t, ssaconfig.C, vf, []string{
		"main.c", "a/a.h", "b/b.h", "c/c.h",
	})

	require.Contains(t, plan.Edges, UnitRef{From: "dir:.", To: "dir:a", Kind: "include", Raw: "a/a.h"})
	require.Contains(t, plan.Edges, UnitRef{From: "dir:.", To: "dir:b", Kind: "include", Raw: "b/b.h"})
	require.Contains(t, plan.Edges, UnitRef{From: "dir:.", To: "dir:c", Kind: "include", Raw: "c/c.h"})
}

func TestCompileUnitSplitCycleDeclarations(t *testing.T) {
	t.Setenv(compileUnitBatchMaxFilesEnv, "1")
	vf := filesys.NewVirtualFs()
	files := []string{"a/A.scala", "b/B.scala", "c/C.scala", "d/D.scala"}
	vf.AddFile(files[1], "object B {def f():Int=C.f()+A.g()}")
	vf.AddFile(files[2], "object C {def f():Int=D.f()}")
	vf.AddFile(files[3], "object D {def f():Int=A.g()}")
	vf.AddFile(files[0], "object A {def f():Int=B.f();def g():Int=1}")
	plan := buildPlanForLanguage(t, ssaconfig.SCALA, vf, files)
	require.Len(t, plan.Order, 1)
	batches := buildCompileUnitExecutionBatches(plan.Order, 1, 1)
	require.Len(t, batches, 4)
	builder := LanguageBuilderCreater[ssaconfig.SCALA]()
	deps := splitCycleDeclarations(builder, plan, batches)
	require.Len(t, deps, 1)
	require.Len(t, deps[0], 1)
	require.Equal(t, []string{files[0]}, deps[0][0].Files)
	require.Empty(t, splitCycleDeclarations(builder, plan, []compileUnitExecutionBatch{buildSingleBatch(plan.Order)}))
	require.Empty(t, splitCycleDeclarations(LanguageBuilderCreater[ssaconfig.JAVA](), plan, batches))
}

func TestPredeclareSplitCyclesPreservesTarjanOrder(t *testing.T) {
	units := map[string]*CompileUnit{
		"unit:a": {Key: "unit:a"},
		"unit:b": {Key: "unit:b"},
	}
	edges := []ssa.UnitRef{
		{From: "unit:a", To: "unit:b"},
		{From: "unit:b", To: "unit:a"},
	}
	pre := topoCompileUnits(units, edges, true)
	plain := topoCompileUnits(units, edges, false)
	require.Len(t, pre.Order, 1)
	require.Len(t, plain.Order, 1)
	require.Equal(t, []string{"unit:b", "unit:a"}, []string{pre.Order[0][0].Key, pre.Order[0][1].Key},
		"predeclare mode must preserve Tarjan pop order")
	require.Equal(t, []string{"unit:a", "unit:b"}, []string{plain.Order[0][0].Key, plain.Order[0][1].Key},
		"non-predeclare mode must sort SCC members by key")
}

func TestCompileUnitGoRootAndNestedModules(t *testing.T) {
	for _, imports := range []string{
		"import alias \"site.local/lib/v2\"\nimport _ \"example.org/leaf\"\n",
		"import (alias `site.local/lib/v2`; _ \"example.org/leaf\")\n",
		"import (\n. \"site.local/lib/v2\"\n_ \"example.org/leaf\"\n)\n",
	} {
		vf := filesys.NewVirtualFs()
		files := map[string]string{
			"go.mod":        "module site.local/lib/v2\n",
			"root.go":       "package library\n",
			"x/go.mod":      "module \"example.org/leaf\" // independent\n",
			"x/lib.go":      "package leaf\n",
			"x/sub/part.go": "package part\n",
			"y/go.mod":      "// no module clause\n",
			"y/tmp.go":      "package tmp\n",
			"cmd/main.go":   "package main\n" + imports + "import _ \"site.local/lib/v2/x/sub\"\nvar names=[]string{\n\"example.org/leaf/sub\",\n}\n",
		}
		var paths []string
		for name, src := range files {
			vf.AddFile(name, src)
			paths = append(paths, name)
		}
		plan := buildPlanForLanguage(t, ssaconfig.GO, vf, paths)
		require.ElementsMatch(t, []UnitRef{
			{From: "dir:cmd", To: "dir:.", Kind: "import", Raw: "site.local/lib/v2"},
			{From: "dir:cmd", To: "dir:x", Kind: "import", Raw: "example.org/leaf"},
		}, plan.Edges)
	}
	exclude := ssaconfig.BuildCompileExcludeFunc(nil, "", true)
	require.False(t, exclude("go.mod"))
	require.False(t, exclude("nested/go.mod"))
	require.True(t, exclude("nested/go.sum"))
	require.True(t, ssaconfig.BuildCompileExcludeFunc([]string{"**/go.mod"}, "", true)("nested/go.mod"))
}

func TestCompileUnitPlanTypeScriptSingleReadAndASTOnly(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/util/index.ts", "export const u = 1\n")
	vf.AddFile("src/app/main.tsx", "import { u } from '../util';\nconsole.log(u)\n")
	vf.AddFile("src/legacy/a.jsx", "const b = require('./b')\n")
	vf.AddFile("src/legacy/b.js", "module.exports = 1\n")
	files := []string{"src/util/index.ts", "src/app/main.tsx", "src/legacy/a.jsx", "src/legacy/b.js"}
	counting := &countingPlanFS{FileSystem: vf, reads: make(map[string]int)}
	plan := buildCompileUnitPlanEdges(LanguageBuilderCreater[ssaconfig.TS](), ssaconfig.TS, counting, files, true)
	require.Equal(t, map[string]int{
		"src/util/index.ts": 1, "src/app/main.tsx": 1, "src/legacy/a.jsx": 1, "src/legacy/b.js": 1,
	}, counting.reads)
	require.Contains(t, plan.Edges, UnitRef{From: "dir:src/app", To: "dir:src/util", Kind: "import", Raw: "../util"})
	for _, edge := range plan.Edges {
		require.NotEqual(t, edge.From, edge.To, "self imports must not create edges")
	}
	clear(counting.reads)
	ast := buildCompileUnitPlanEdges(LanguageBuilderCreater[ssaconfig.TS](), ssaconfig.TS, counting, files, false)
	require.Empty(t, ast.Edges)
	require.Empty(t, counting.reads)
	require.Equal(t, planPartitionSignature(plan), planPartitionSignature(ast))
}

func TestCompileUnitPlanJavaMultilineAndWhitespaceDeclarations(t *testing.T) {
	cases := []struct {
		name   string
		helper string
		main   string
	}{
		{
			name:   "single-line-control",
			helper: "package lib;\npublic class Helper {}\n",
			main:   "package app;\nimport lib.Helper;\npublic class Main {}\n",
		},
		{
			name:   "lf-multiline",
			helper: "package\nlib;\npublic class Helper {}\n",
			main:   "package app;\nimport\nlib.Helper\n;\nimport\nstatic\nlib.Helper.value\n;\npublic class Main {}\n",
		},
		{
			name:   "crlf-multiline",
			helper: "package\r\nlib;\r\npublic class Helper {}\r\n",
			main:   "package app;\r\nimport\r\nlib.Helper\r\n;\r\npublic class Main {}\r\n",
		},
		{
			name:   "form-feed",
			helper: "package\flib;\fpublic class Helper {}\n",
			main:   "package\fapp;\fimport\flib.Helper\f;\fpublic class Main {}\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vf := filesys.NewVirtualFs()
			vf.AddFile("lib/Helper.java", tc.helper)
			vf.AddFile("app/Main.java", tc.main)
			plan := buildPlanForLanguage(t, ssaconfig.JAVA, vf, []string{"lib/Helper.java", "app/Main.java"})
			require.Contains(t, plan.Units, "java:lib")
			require.Contains(t, plan.Units, "java:app")
			require.NotContains(t, plan.Units, "dir:lib")
			require.Contains(t, plan.Edges, UnitRef{From: "java:app", To: "java:lib", Kind: "import", Raw: "lib.Helper"})
		})
	}

	t.Run("non-reserved multiline package", func(t *testing.T) {
		vf := filesys.NewVirtualFs()
		vf.AddFile("lib/Helper.java", "package\ndata;\npublic class Helper {}\n")
		for _, deps := range []bool{false, true} {
			plan := buildCompileUnitPlanEdges(LanguageBuilderCreater[ssaconfig.JAVA](), ssaconfig.JAVA, vf, []string{"lib/Helper.java"}, deps)
			require.Contains(t, plan.Units, "java:data", "IncludeDependencies=%v", deps)
			require.NotContains(t, plan.Units, "dir:lib", "IncludeDependencies=%v", deps)
		}
	})

	t.Run("comment and string negatives", func(t *testing.T) {
		vf := filesys.NewVirtualFs()
		vf.AddFile("lib/Noise.java", "// package\nfake;\n/* package\nfake; */\npublic class Noise {\n    String s = \"package\\nfake;\";\n}\n")
		plan := buildPlanForLanguage(t, ssaconfig.JAVA, vf, []string{"lib/Noise.java"})
		require.NotContains(t, plan.Units, "java:fake")
		for _, edge := range plan.Edges {
			require.NotEqual(t, "java:fake", edge.From)
			require.NotEqual(t, "java:fake", edge.To)
		}
	})
}
