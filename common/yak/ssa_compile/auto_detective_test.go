package ssa_compile_test

import (
	"context"
	"fmt"
	"os"
	"path"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssa_compile"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
	"github.com/yaklang/yaklang/common/yak/yakscript"
	"github.com/yaklang/yaklang/common/yakgrpc"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

var initDB sync.Once

func TestSSAAutoDetective(t *testing.T) {
	initDB.Do(func() {
		yakit.InitialDatabase()
	})

	check := func(t *testing.T, input string) (*ssaconfig.Config, error) {
		res, err := ssa_compile.ParseProjectWithAutoDetective(context.Background(), &ssa_compile.SSADetectConfig{
			Target: input,
		})
		if res == nil || res.Info == nil {
			return nil, err
		}
		return res.Info.Config, err
	}

	t.Run("check compile jar", func(t *testing.T) {
		jarPath, err := ssatest.GetJarFile()
		require.NoError(t, err)
		config, err := check(t, jarPath)
		require.NoError(t, err)
		log.Infof("config: %v", config)
		require.Equal(t, string(config.GetLanguage()), "java")
		require.NotNil(t, config.CodeSource)
		require.Equal(t, string(config.GetCodeSourceKind()), "jar")
		require.Equal(t, config.GetCodeSourceLocalFile(), jarPath)
	})

	t.Run("check jar", func(t *testing.T) {
		jarPath, err := ssatest.GetJarFile()
		require.NoError(t, err)
		config, err := check(t, jarPath)
		require.NoError(t, err)
		log.Infof("config: %v", config)
		require.Equal(t, string(config.GetLanguage()), "java")
		require.NotNil(t, config.CodeSource)
		require.Equal(t, string(config.GetCodeSourceKind()), "jar")
		require.Equal(t, config.GetCodeSourceLocalFile(), jarPath)
	})

	t.Run("check zip", func(t *testing.T) {
		zipPath, err := ssatest.GetZipFile()
		require.NoError(t, err)
		config, err := check(t, zipPath)
		require.NoError(t, err)
		log.Infof("config: %v", config)
		require.Equal(t, string(config.GetLanguage()), "java")
		require.NotNil(t, config.CodeSource)
		require.Equal(t, string(config.GetCodeSourceKind()), "compression")
		require.Equal(t, config.GetCodeSourceLocalFile(), zipPath)
	})

	t.Run("check zip with .js only", func(t *testing.T) {
		zipPath, err := ssatest.GetZipWithJSFile()
		require.NoError(t, err)
		config, err := check(t, zipPath)
		require.NoError(t, err)
		log.Infof("config (zip with .js): %v", config)
		// JavaScript aliases normalize to TS when the config is decoded.
		require.Equal(t, ssaconfig.TS, config.GetLanguage(), "main.js must select the JavaScript/TypeScript frontend")
		require.NotNil(t, config.CodeSource)
		require.Equal(t, string(config.GetCodeSourceKind()), "compression")
		require.Equal(t, config.GetCodeSourceLocalFile(), zipPath)
	})

	t.Run("check zip with package.json and .js", func(t *testing.T) {
		zipPath, err := ssatest.GetZipWithPackageJSONAndJS()
		require.NoError(t, err)
		config, err := check(t, zipPath)
		require.NoError(t, err)
		log.Infof("config (zip with package.json+.js): %v", config)
		require.Equal(t, ssaconfig.TS, config.GetLanguage(), "package.json must not override the main.js frontend")
		require.NotNil(t, config.CodeSource)
		require.Equal(t, string(config.GetCodeSourceKind()), "compression")
	})

	t.Run("check error path", func(t *testing.T) {
		dir := os.TempDir()
		dir = path.Join(dir, uuid.NewString(), uuid.NewString())
		_, err := check(t, dir)
		require.Error(t, err)
		require.Contains(t, err.Error(), "file not found")
	})

	t.Run("check unsupported file ", func(t *testing.T) {
		dir := os.TempDir()
		file := path.Join(dir, "test.txt")
		err := os.WriteFile(file, []byte("test"), 0644)
		require.NoError(t, err)

		_, err = check(t, file)
		require.Error(t, err)
		require.Contains(t, err.Error(), "input file type")
	})

	t.Run("check git", func(t *testing.T) {
		url, err := ssatest.GetLocalGit()
		require.NoError(t, err)
		_, err = check(t, url)
		require.Error(t, err)
		require.Contains(t, err.Error(), "language need select")
	})

	t.Run("check un access url", func(t *testing.T) {
		_, err := check(t, "http://127.0.0.1:7777/1123/5"+uuid.NewString())
		require.Error(t, err)
		require.Contains(t, err.Error(), "connect fail")
	})

	t.Run("weighted detect go over docs js", func(t *testing.T) {
		tempDir, cleanup := setupTempDirWithFiles(t, map[string]string{
			"src/main.go": "package main\nfunc main() {}\n",
			"docs/a.js":   "console.log(1)\n",
			"docs/b.js":   "console.log(2)\n",
			"docs/c.js":   "console.log(3)\n",
			"docs/d.js":   "console.log(4)\n",
			"docs/e.js":   "console.log(5)\n",
		})
		defer cleanup()

		config, err := check(t, tempDir)
		require.NoError(t, err)
		require.Equal(t, "golang", string(config.GetLanguage()), "src/main.go should win over skipped docs/*.js")
	})

	t.Run("weighted detect java over vendor js", func(t *testing.T) {
		tempDir, cleanup := setupTempDirWithFiles(t, map[string]string{
			"src/Main.java":    "public class Main { public static void main(String[] args) {} }\n",
			"vendor/lib.js":    "module.exports = {}\n",
			"vendor/bundle.js": "console.log('vendor')\n",
			"vendor/app.js":    "console.log('app')\n",
		})
		defer cleanup()

		config, err := check(t, tempDir)
		require.NoError(t, err)
		require.Equal(t, "java", string(config.GetLanguage()), "src/*.java should win over skipped vendor/*.js")
	})

	// scoring: a clear java majority + pom.xml must beat a single stray
	// requirements.txt in a tooling dir (mirrors javacms/core, which used to
	// mis-detect as python because the requirements.txt marker short-circuited
	// setLanguage before pom.xml was seen).
	t.Run("scoring java majority beats stray python marker", func(t *testing.T) {
		tempDir, cleanup := setupTempDirWithFiles(t, map[string]string{
			"src/A.java":                        "public class A {}\n",
			"src/B.java":                        "public class B {}\n",
			"src/C.java":                        "public class C {}\n",
			"pom.xml":                           "<project></project>\n",
			".claude/skills/x/requirements.txt": "requests\n",
		})
		defer cleanup()
		config, err := check(t, tempDir)
		require.NoError(t, err)
		require.Equal(t, "java", string(config.GetLanguage()), "3 src/*.java + pom.xml must beat a stray requirements.txt")
	})

	// scoring: a manifest alone can pin a small/config-only project.
	t.Run("scoring manifest pins small project", func(t *testing.T) {
		cases := []struct {
			name  string
			want  string
			files map[string]string
		}{
			{"pom + 1 java", "java", map[string]string{"pom.xml": "<project></project>\n", "src/M.java": "public class M {}\n"}},
			{"composer + 1 php", "php", map[string]string{"composer.json": "{}\n", "index.php": "<?php\n"}},
			{"go.mod + 1 go", "golang", map[string]string{"go.mod": "module x\ngo 1.20\n", "main.go": "package main\nfunc main(){}\n"}},
			{"requirements + 1 py", "python", map[string]string{"requirements.txt": "requests\n", "app.py": "print(1)\n"}},
			{"cmake + 1 c", "c", map[string]string{"CMakeLists.txt": "cmake_minimum_required(VERSION 3.0)\nproject(x)\n", "main.c": "int main(){return 0;}\n"}},
			{"cmake + cpp source only", "cpp", map[string]string{"CMakeLists.txt": "project(x)\n", "main.cpp": "int main(){}\n"}},
			{"cmake + cpp and shared header", "cpp", map[string]string{"CMakeLists.txt": "project(x)\n", "main.cpp": "int main(){}\n", "shared.h": "void f();\n"}},
			{"cmake + mixed sources", "c", map[string]string{"CMakeLists.txt": "project(x)\n", "main.c": "int main(){}\n", "util.cc": "void f(){}\n"}},
			{"cmake + cpp header only", "cpp", map[string]string{"CMakeLists.txt": "project(x)\n", "util.hpp": "void f();\n"}},
			{"cmake + shared header only", "c", map[string]string{"CMakeLists.txt": "project(x)\n", "shared.h": "void f();\n"}},
			{"makefile + cpp source", "cpp", map[string]string{"Makefile": "all:\n", "main.cpp": "int main(){}\n"}},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				tempDir, cleanup := setupTempDirWithFiles(t, c.files)
				defer cleanup()
				config, err := check(t, tempDir)
				require.NoError(t, err)
				require.Equal(t, c.want, string(config.GetLanguage()))
			})
		}
	})

	// scoring: file majority outranks a single foreign manifest.
	t.Run("scoring file majority outranks foreign manifest", func(t *testing.T) {
		tempDir, cleanup := setupTempDirWithFiles(t, map[string]string{
			"requirements.txt": "requests\n",
			"app/a.py":         "print(1)\n",
			"app/b.py":         "print(2)\n",
			"app/c.py":         "print(3)\n",
			"app/d.py":         "print(4)\n",
			"app/e.py":         "print(5)\n",
			"pom.xml":          "<project></project>\n",
			"src/M.java":       "public class M {}\n",
			"src/N.java":       "public class N {}\n",
		})
		defer cleanup()
		config, err := check(t, tempDir)
		require.NoError(t, err)
		require.Equal(t, "python", string(config.GetLanguage()), "5 *.py + requirements.txt must beat pom.xml + 2 *.java")
	})

	// scoring: a java majority outranks a single foreign requirements.txt even
	// with fewer java files than the python-heavy case above.
	t.Run("scoring java majority outranks foreign python", func(t *testing.T) {
		tempDir, cleanup := setupTempDirWithFiles(t, map[string]string{
			"requirements.txt": "requests\n",
			"util/a.py":        "print(1)\n",
			"util/b.py":        "print(2)\n",
			"pom.xml":          "<project></project>\n",
			"src/A.java":       "public class A {}\n",
			"src/B.java":       "public class B {}\n",
			"src/C.java":       "public class C {}\n",
			"src/D.java":       "public class D {}\n",
		})
		defer cleanup()
		config, err := check(t, tempDir)
		require.NoError(t, err)
		require.Equal(t, "java", string(config.GetLanguage()), "4 src/*.java + pom.xml must beat requirements.txt + 2 *.py")
	})
	// C detection regression: previously C had no extension mapping and no
	// markers, so a pure-C project without CMakeLists.txt was never detected and
	// fell through to "language need select". Now .c/.h score, so a clear source
	// majority detects C with no manifest present.
	t.Run("scoring c detected by source files without manifest", func(t *testing.T) {
		tempDir, cleanup := setupTempDirWithFiles(t, map[string]string{
			"src/a.c": "int main(){return 0;}\n",
			"src/b.c": "int b;\n",
			"src/f.h": "void f();\n",
		})
		defer cleanup()
		config, err := check(t, tempDir)
		require.NoError(t, err)
		require.Equal(t, "c", string(config.GetLanguage()), "src/*.c + *.h should auto-detect as C without any manifest")
	})
}

func setupTempDirWithFiles(t *testing.T, files map[string]string) (string, func()) {
	t.Helper()
	tempDir := path.Join(os.TempDir(), uuid.NewString())
	require.NoError(t, os.MkdirAll(tempDir, 0755))
	for relPath, content := range files {
		fullPath := path.Join(tempDir, relPath)
		require.NoError(t, os.MkdirAll(path.Dir(fullPath), 0755))
		require.NoError(t, os.WriteFile(fullPath, []byte(content), 0644))
	}
	return tempDir, func() { _ = os.RemoveAll(tempDir) }
}

func setupTempDirWithJavaFile(t *testing.T, filename, code string) (string, func()) {
	tempDir := path.Join(os.TempDir(), uuid.NewString())
	err := os.MkdirAll(tempDir, 0755)
	require.NoError(t, err)

	javaFile := path.Join(tempDir, filename)
	err = os.WriteFile(javaFile, []byte(code), 0644)
	require.NoError(t, err)

	cleanup := func() {
		os.RemoveAll(tempDir)
	}
	return tempDir, cleanup
}

func createSSAProject(t *testing.T, config *ssaconfig.Config) (*ypb.SSAProject, func()) {
	configJSON, err := config.ToJSONString()
	require.NoError(t, err)
	log.Infof("Creating SSA project with config:\n%s", configJSON)

	client, err := yakgrpc.NewLocalClient()
	require.NoError(t, err)

	req := &ypb.CreateSSAProjectRequest{
		JSONStringConfig: configJSON,
	}

	resp, err := client.CreateSSAProject(context.Background(), req)
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.NotNil(t, resp.Project)

	project := resp.Project
	log.Infof("SSA Project created successfully:")
	log.Infof("  ID: %d", project.ID)
	log.Infof("  ProjectName: %s", project.ProjectName)
	log.Infof("  Language: %s", project.Language)
	log.Infof("  Description: %s", project.Description)

	cleanup := func() {
		deleteReq := &ypb.DeleteSSAProjectRequest{
			DeleteMode: string(yakit.SSAProjectDeleteAll),
			Filter: &ypb.SSAProjectFilter{
				IDs: []int64{project.ID},
			},
		}
		_, err := client.DeleteSSAProject(context.Background(), deleteReq)
		require.NoError(t, err)
	}
	return project, cleanup
}

func TestSSAProjectComprehensive(t *testing.T) {
	initDB.Do(func() {
		yakit.InitialDatabase()
	})

	t.Run("create SSA project via gRPC with params raw data", func(t *testing.T) {
		tempDir, cleanupDir := setupTempDirWithJavaFile(t, "Main.java",
			"public class Main { public static void main(String[] args) {} }")
		defer cleanupDir()

		res, err := ssa_compile.ParseProjectWithAutoDetective(context.Background(), &ssa_compile.SSADetectConfig{
			Target: tempDir,
		})
		require.NoError(t, err)
		info := res.Info
		prog := res.Program
		cleanup := res.Cleanup
		_ = cleanup
		require.Nil(t, prog)

		project, cleanupProject := createSSAProject(t, info.Config)
		defer cleanupProject()

		require.Equal(t, info.GetProjectName(), project.ProjectName)
		require.Equal(t, string(info.GetLanguage()), string(project.Language))
		require.Equal(t, info.GetProjectDescription(), project.Description)
	})

	t.Run("detective with compile_immediately flag", func(t *testing.T) {
		javaCode := `public class ImmediateTest {
    public static void main(String[] args) {
        System.out.println("Immediate Compile Test");
    }
}`
		tempDir, cleanupDir := setupTempDirWithJavaFile(t, "ImmediateTest.java", javaCode)
		defer cleanupDir()

		log.Infof("Starting SSA auto detective with compile_immediately=true...")
		res, err := ssa_compile.ParseProjectWithAutoDetective(context.Background(), &ssa_compile.SSADetectConfig{
			Target:             tempDir,
			Language:           "java",
			CompileImmediately: true,
		})
		require.NoError(t, err)
		info := res.Info
		prog := res.Program

		require.NotNil(t, prog, "compile_immediately=true 时应该返回编译后的程序")
		require.NotEmpty(t, info.GetProgramName(), "Program name should not be empty")
		require.NotEmpty(t, info.GetProjectName(), "Project name should not be empty")

		log.Infof("Immediate compile completed:")
		log.Infof("  ProgramName: %s", info.GetProgramName())
		log.Infof("  ProjectName: %s", info.GetProjectName())
		log.Infof("  Language: %s", info.GetLanguage())
		log.Infof("  CompileImmediately: %v", info.CompileImmediately)
		log.Infof("  Program: %v", prog)

		require.True(t, info.CompileImmediately, "CompileImmediately should be true")

		client, err := yakgrpc.NewLocalClient()
		require.NoError(t, err)

		queryReq := &ypb.QuerySSAProjectRequest{
			Filter: &ypb.SSAProjectFilter{
				ProjectNames: []string{info.GetProjectName()},
			},
		}
		queryResp, err := client.QuerySSAProject(context.Background(), queryReq)
		require.NoError(t, err)
		require.NotNil(t, queryResp)
		require.Len(t, queryResp.Projects, 0, "compile_immediately should not auto create SSAProject record")

		programs := ssaapi.LoadProgramRegexp("^" + regexp.QuoteMeta(info.GetProjectName()) + "(\\(|$)")
		require.NotEmpty(t, programs, "compile_immediately should compile program to database")
		require.Equal(t, uint64(0), programs[0].Program.ProjectID, "compile_immediately without existing SSA project should keep project_id=0")

		log.Infof("✅ Test passed: compile_immediately flag works correctly and program is compiled without SSAProject record")
	})

	t.Run("check project exists and use existing config", func(t *testing.T) {
		tempDir, cleanupDir := setupTempDirWithJavaFile(t, "ExistsTest.java", `
public class ExistsTest {
    public static void main(String[] args) {
        System.out.println("Project exists test");
    }
}
`)
		defer cleanupDir()

		log.Infof("First detection - project should not exist")
		res1, err := ssa_compile.ParseProjectWithAutoDetective(context.Background(), &ssa_compile.SSADetectConfig{
			Target:   tempDir,
			Language: "java",
		})
		require.NoError(t, err)
		info1 := res1.Info
		require.NotNil(t, info1)
		require.False(t, info1.ProjectExists, "First detection: project should not exist")

		firstConfig := info1.Config
		require.NotNil(t, firstConfig)
		firstProjectName := firstConfig.GetProjectName()
		log.Infof("First detection: project_name=%s, project_exists=%v", firstProjectName, info1.ProjectExists)

		log.Infof("Creating SSA project...")
		project, cleanupProj := createSSAProject(t, info1.Config)
		defer cleanupProj()
		log.Infof("Project created with ID: %d, Name: %s", project.ID, project.ProjectName)

		log.Infof("Second detection - project should exist and use existing config")
		res2, err := ssa_compile.ParseProjectWithAutoDetective(context.Background(), &ssa_compile.SSADetectConfig{
			Target:   tempDir,
			Language: "java",
		})
		require.NoError(t, err)
		info2 := res2.Info
		require.NotNil(t, info2)
		require.True(t, info2.ProjectExists, "Second detection: project should exist")

		secondConfig := info2.Config
		require.NotNil(t, secondConfig)
		require.Equal(t, project.ProjectName, secondConfig.GetProjectName(), "Should use existing project name")
		require.Equal(t, project.Language, string(secondConfig.GetLanguage()), "Should use existing project language")

		require.Equal(t, uint64(project.ID), secondConfig.GetProjectID(), "ProjectID should be set to existing project ID")

		log.Infof("✅ Test passed: project_exists flag works correctly and uses existing config")
		log.Infof("  First detection: project_exists=false, project_name=%s", firstProjectName)
		log.Infof("  Second detection: project_exists=true, project_id=%d, project_name=%s", secondConfig.GetProjectID(), secondConfig.GetProjectName())
	})

	t.Run("detective then compile and verify compile times", func(t *testing.T) {
		javaCode := `public class HelloWorld {
    public static void main(String[] args) {
        System.out.println("Hello World");
    }
}`
		tempDir, cleanupDir := setupTempDirWithJavaFile(t, "HelloWorld.java", javaCode)
		defer cleanupDir()

		ssaDB := consts.GetGormSSAProjectDataBase()

		log.Infof("Step 1: Starting SSA auto detective without compile...")
		res, err := ssa_compile.ParseProjectWithAutoDetective(context.Background(), &ssa_compile.SSADetectConfig{
			Target:   tempDir,
			Language: "java",
		})
		require.NoError(t, err)
		info := res.Info
		prog := res.Program
		cleanup := res.Cleanup
		_ = cleanup
		require.Nil(t, prog, "Program should not be compiled yet")
		require.NotEmpty(t, info.GetProgramName(), "Program name should not be empty")

		log.Infof("Detective completed:")
		log.Infof("  ProgramName: %s", info.GetProgramName())
		log.Infof("  ProjectName: %s", info.GetProjectName())
		log.Infof("  Language: %s", info.GetLanguage())

		log.Infof("Step 2: Creating SSA project...")
		project, cleanupProject := createSSAProject(t, info.Config)
		defer cleanupProject()

		log.Infof("Step 3: Compiling SSA project using compile script...")
		pluginName := "SSA 项目编译"

		configJSON := project.JSONStringConfig
		require.NotEmpty(t, configJSON, "Project JSON config should not be empty")

		compileParam := map[string]string{
			"config": configJSON,
		}

		for i := 1; i <= 3; i++ {
			log.Infof("Compiling project - attempt %d/3", i)
			err = yakscript.ExecScriptWithParam(context.Background(), pluginName, compileParam,
				"", func(exec *ypb.ExecResult) error {
					return nil
				},
			)
			require.NoError(t, err, "Compilation %d should succeed", i)
			time.Sleep(1 * time.Second)
			currentCompileTimes := yakit.QuerySSACompileTimesByProjectID(ssaDB, uint(project.ID))
			log.Infof("After compilation %d, CompileTimes: %d", i, currentCompileTimes)
			require.Equal(t, int64(i), currentCompileTimes, "CompileTimes should be %d after %d compilation(s)", i, i)
		}

		log.Infof("All 3 compilations completed successfully")

		irProgram, err := ssadb.GetProgramByProjectID(uint64(project.ID))
		require.NoError(t, err, "Should find the compiled IrProgram by projectID")

		log.Infof("Found IrProgram:")
		log.Infof("  ID: %d", irProgram.ID)
		log.Infof("  ProgramName: %s", irProgram.ProgramName)
		log.Infof("  Language: %s", irProgram.Language)
		log.Infof("  ProjectID: %d", irProgram.ProjectID)

		require.Equal(t, uint64(project.ID), irProgram.ProjectID, "ProjectID should match")
		require.Equal(t, string(info.GetLanguage()), string(irProgram.Language))
		require.Contains(t, irProgram.ProgramName, info.GetProjectName(), "ProgramName should contain projectName")

		finalCompileTimes := yakit.QuerySSACompileTimesByProjectID(ssaDB, uint(project.ID))
		log.Infof("Final CompileTimes: %d", finalCompileTimes)
		require.Equal(t, int64(3), finalCompileTimes, "CompileTimes should be 3 after three compilations")

		log.Infof("✅ Test passed: SSA project compiled successfully 3 times")
	})
}

func TestExcludeFile(t *testing.T) {
	initDB.Do(func() {
		yakit.InitialDatabase()
	})

	setup := func() string {
		tempDir := path.Join(os.TempDir(), uuid.NewString())
		require.NoError(t, os.MkdirAll(path.Join(tempDir, "a"), 0o755))
		require.NoError(t, os.MkdirAll(path.Join(tempDir, "b"), 0o755))

		writeFile := func(relPath, content string) {
			fullPath := path.Join(tempDir, relPath)
			require.NoError(t, os.WriteFile(fullPath, []byte(content), 0o644))
		}

		writeFile("a.java", "public class A{}")
		writeFile("a/a.java", "public class A1 {}")
		writeFile("a/b.java", "public class B1 {}")
		writeFile("b/a.java", "public class A2 {}")
		return tempDir
	}

	t.Run("exclude file", func(t *testing.T) {
		tempDir := setup()
		defer os.RemoveAll(tempDir)
		res, err := ssa_compile.ParseProjectWithAutoDetective(context.Background(), &ssa_compile.SSADetectConfig{
			Target:   tempDir,
			Language: "java",
			Options: []ssaconfig.Option{
				ssaconfig.WithCompileExcludeFiles("a.java"),
			},
			CompileImmediately: true,
		})
		require.NoError(t, err)
		info := res.Info
		require.NotNil(t, info)
		require.NotNil(t, info.Config)

		excludes := info.Config.GetCompileExcludeFiles()
		require.Contains(t, excludes, "a.java")

		prog := res.Program
		defer ssadb.DeleteProgram(ssadb.GetDB(), prog.GetProgramName())
		require.NotNil(t, prog)

		fileList := make([]string, 0, len(prog.Program.FileList))
		prog.Show().ForEachAllFile(func(s string, me *memedit.MemEditor) bool {
			s = strings.TrimPrefix(s, "/"+prog.GetProgramName())
			fileList = append(fileList, s)
			return true
		})

		log.Infof("FileList: %#v", fileList)

		require.Contains(t, fileList, "/a/a.java")
		require.Contains(t, fileList, "/a/b.java")
		require.Contains(t, fileList, "/b/a.java")
		require.NotContains(t, fileList, "/a.java")
	})

	t.Run("exclude folder", func(t *testing.T) {
		tempDir := setup()
		defer os.RemoveAll(tempDir)
		res, err := ssa_compile.ParseProjectWithAutoDetective(context.Background(), &ssa_compile.SSADetectConfig{
			Target:   tempDir,
			Language: "java",
			Options: []ssaconfig.Option{
				ssaconfig.WithCompileExcludeFiles("a,a/"),
			},
			CompileImmediately: true,
		})
		require.NoError(t, err)
		info := res.Info
		require.NotNil(t, info)
		require.NotNil(t, info.Config)

		excludes := info.Config.GetCompileExcludeFiles()
		require.Contains(t, excludes, "a")
		require.Contains(t, excludes, "a/")

		prog := res.Program
		defer ssadb.DeleteProgram(ssadb.GetDB(), prog.GetProgramName())
		require.NotNil(t, prog)

		fileList := make([]string, 0, len(prog.Program.FileList))
		prog.Show().ForEachAllFile(func(s string, me *memedit.MemEditor) bool {
			s = strings.TrimPrefix(s, "/"+prog.GetProgramName())
			fileList = append(fileList, s)
			return true
		})
		log.Infof("FileList: %#v", fileList)

		require.Contains(t, fileList, "/b/a.java")
		require.Contains(t, fileList, "/a.java")
		require.NotContains(t, fileList, "/a/a.java")
		require.NotContains(t, fileList, "/a/b.java")
	})
}

// A directory whose only readable inputs are archives still has a language:
// Java is the one builder that can expand a jar, so anything else would leave
// the whole classes tree invisible. This is the fallback, not the rule — the
// next tests prove an archive never outvotes real source.
func TestSSAAutoDetectiveUsesArchiveWhenNothingElseScores(t *testing.T) {
	initDB.Do(func() {
		yakit.InitialDatabase()
	})
	jarPath, err := ssatest.GetJarFile()
	require.NoError(t, err)
	jarBytes, err := os.ReadFile(jarPath)
	require.NoError(t, err)

	tempDir, cleanup := setupTempDirWithFiles(t, map[string]string{
		"lib/app.jar":  string(jarBytes),
		"lib/util.war": "PK\x05\x06\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00",
	})
	defer cleanup()

	res, err := ssa_compile.ParseProjectWithAutoDetective(context.Background(), &ssa_compile.SSADetectConfig{
		Target: tempDir,
	})
	require.NoError(t, err)
	require.NotNil(t, res.Info)
	require.Equal(t, "java", string(res.Info.Config.GetLanguage()),
		"an archive-only tree must read as Java")
}

// A webapp carries far more JavaScript than Java. The bundled .js must win the
// score: the archive fallback only applies when nothing scored at all.
func TestSSAAutoDetectiveLetsBundledJSOutvoteAnArchive(t *testing.T) {
	initDB.Do(func() {
		yakit.InitialDatabase()
	})
	jarPath, err := ssatest.GetJarFile()
	require.NoError(t, err)
	jarBytes, err := os.ReadFile(jarPath)
	require.NoError(t, err)

	files := map[string]string{"lib/app.jar": string(jarBytes)}
	for i := 0; i < 8; i++ {
		files[fmt.Sprintf("webapp/frontend/bundle%d.js", i)] = "console.log('x')\n"
	}
	tempDir, cleanup := setupTempDirWithFiles(t, files)
	defer cleanup()

	res, err := ssa_compile.ParseProjectWithAutoDetective(context.Background(), &ssa_compile.SSADetectConfig{
		Target: tempDir,
	})
	require.NoError(t, err)
	require.NotNil(t, res.Info)
	// The detector's JSON config normalizes JavaScript to the shared frontend.
	require.Equal(t, ssaconfig.TS, res.Info.Config.GetLanguage(),
		"an archive must not override a JavaScript source majority")
}
