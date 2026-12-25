package java2ssa

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/utils/memedit"
	jspparser "github.com/yaklang/yaklang/common/yak/java/jsp/parser"
	tj "github.com/yaklang/yaklang/common/yak/java/template2java"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestPreparedJSPBuildsMethodsInResourceBatch(t *testing.T) {
	for _, page := range []string{"web/public/index.jsp", "index.jspx"} {
		t.Run(page, func(t *testing.T) {
			prog := newJavaUnitTestProgram(t, "jsp-batch")
			prog.SetConcurrentUnitBuild(true)
			frontend := CreateBuilder().(*SSABuilder)
			vf := filesys.NewVirtualFs()
			info, err := tj.ConvertTemplateToJava(tj.JSP, "<html>page</html>", page)
			require.NoError(t, err)
			vf.AddFile(page, info.GetContent())
			prog.CompileUnits, _ = frontend.PlanCompileUnits(vf, []string{page}, ssa.UnitPlanOptions{})
			require.Len(t, prog.CompileUnits, 1)
			key := prog.CompileUnits[0].Key
			require.True(t, strings.HasPrefix(key, "resource:"))
			require.Same(t, prog, prog.EnsureLibraryForCompileUnit(key))

			name := info.GetPkgName()
			lib := prog.NewLibrary(name, strings.Split(name, "."))
			built := 0
			lib.NewFunction(info.GetTemplateServerName()).AddLazyBuilder(func() { built++ })
			for _, owner := range prog.ProgramsForCompileUnit(key) {
				owner.LazyBuildCurrentProgram()
			}
			require.Equal(t, 1, built, "the resource batch must drain the generated package")
		})
	}
}

func TestPreparedJSPWithSharedBasenameBuildsJavaOnce(t *testing.T) {
	prog := newJavaUnitTestProgram(t, "jsp-project")
	fb := prog.GetAndCreateFunctionBuilder("", string(ssa.MainFunctionName))
	frontend := CreateBuilder().(*SSABuilder)
	vf := filesys.NewVirtualFs()
	for _, path := range []string{"a/index.jsp", "b/index.jsp"} {
		info, err := tj.ConvertTemplateToJava(tj.JSP, "<html>"+path+"</html>", path)
		require.NoError(t, err)
		prog.SetTemplate(path, info)
	}
	page := "b/index.jsp"
	editor := prog.CreateEditor([]byte(prog.GetTemplate(page).GetContent()), page)
	require.NotEqual(t, page, editor.GetUrl())
	var built *memedit.MemEditor
	prog.Build = func(_ ssa.FrontAST, src *memedit.MemEditor, _ *ssa.FunctionBuilder) error {
		built = src
		return nil
	}
	require.NoError(t, frontend.PreHandlerProject(vf, nil, fb, editor))
	require.Same(t, editor, built, "the generated servlet must not be converted as another JSP")
}

// TestPrepareReleasesJSPRuntimeBeforePrehandler is the memory boundary: JSP
// prediction state is scratch for generating the source tree. Once that Java
// is stored, the shared DFA must be empty before prehandler starts.
func TestPrepareReleasesJSPRuntimeBeforePrehandler(t *testing.T) {
	jspparser.ResetJSPRuntimeCaches()
	lexer := jspparser.NewJSPLexer(antlr.NewInputStream(`<html><body>seed</body></html>`))
	parser := jspparser.NewJSPParser(antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel))
	parser.RemoveErrorListeners()
	_ = parser.JspDocuments()
	require.Greater(t, jspparser.JSPRuntimeDFAStates(), 0)

	vf := filesys.NewVirtualFs()
	vf.AddFile("webapp/index.jsp", `<html><body>hello</body></html>`)
	builder, ok := CreateBuilder().(*SSABuilder)
	require.True(t, ok)
	wrapped := builder.WrapWithPreprocessedFS(vf, true)

	sources := newPreparedSources(nil, 0, "")
	defer sources.Close()
	sources.prepare(wrapped, ssa.ProjectPrepareOptions{Root: ".", Concurrency: 2})

	require.Zero(t, jspparser.JSPRuntimeDFAStates())
}

// TestPreparedSourceParsesWithJava2SSA is the source-stage contract: whatever
// Prepare leaves behind for the compile must be Java that java2ssa's ANTLR
// frontend accepts. It covers both halves — a class decompiled out of an
// archive and a JSP page turned into a servlet.
func TestPreparedSourceParsesWithJava2SSA(t *testing.T) {
	jarBytes, err := os.ReadFile("../../ssaapi/test/ssatest/testfile/test.jar")
	require.NoError(t, err)

	vf := filesys.NewVirtualFs()
	// Named without "test": the default compile excludes drop *test*.jar.
	vf.AddFile("WEB-INF/lib/sample.jar", string(jarBytes))
	vf.AddFile("webapp/index.jsp", `<html><body>${fn:escapeXml(param.name)}</body></html>`)
	vf.AddFile("webapp/legacy.jsp", `<%@ page pageEncoding="GBK" %><c:if test="${!empty param.uid}">uid</c:if>`)

	builder, ok := CreateBuilder().(*SSABuilder)
	require.True(t, ok)
	wrapped := builder.WrapWithPreprocessedFS(vf, true)

	sources := newPreparedSources(nil, 0, "")
	defer sources.Close()
	fsys := sources.Wrap(wrapped)
	sources.prepare(fsys, ssa.ProjectPrepareOptions{Root: ".", Concurrency: 4})

	stats := sources.Stats()
	require.Greater(t, stats.Paths, int64(0), "prepare materialized nothing")
	// Walk what the prepare stage actually served. Both the decompiled class
	// and the generated servlet must be parseable Java.
	var checkedJava, checkedJSP int
	var failures []string
	err = filesys.Recursive(".",
		filesys.WithFileSystem(fsys),
		filesys.WithFileStat(func(path string, info os.FileInfo) error {
			if info == nil || info.IsDir() {
				return nil
			}
			lower := strings.ToLower(path)
			if !strings.HasSuffix(lower, ".java") && !strings.HasSuffix(lower, ".jsp") {
				return nil
			}
			src, err := fsys.ReadFile(path)
			if err != nil {
				failures = append(failures, path+": read: "+err.Error())
				return nil
			}
			if strings.HasSuffix(lower, ".jsp") {
				if !strings.Contains(string(src), "void _JavaTemplateService(") {
					failures = append(failures, path+": jsp was not converted to java")
					return nil
				}
				checkedJSP++
			} else {
				checkedJava++
			}
			if _, err := Frontend(string(src)); err != nil {
				msg := err.Error()
				if len(msg) > 200 {
					msg = msg[:200]
				}
				failures = append(failures, path+": java: "+msg)
			}
			return nil
		}),
	)
	require.NoError(t, err)
	require.Greater(t, checkedJava, 0, "the jar class must be decompiled into a .java source")
	require.Greater(t, checkedJSP, 0, "the jsp pages must be converted")
	require.Empty(t, failures, "prepared sources must parse with java2ssa")
	t.Logf("prepared: %d java, %d jsp, %s", checkedJava, checkedJSP, stats)
}

// TestPrepareMaterializeOutWritesUsableJava checks the tree mirror: classes
// become .java files, pages become page.jsp.java and never collide.
func TestPrepareMaterializeOutWritesUsableJava(t *testing.T) {
	dir := t.TempDir()
	vf := filesys.NewVirtualFs()
	vf.AddFile("pkg/A.class", "class A {}")
	vf.AddFile("web/index.jsp", `<html>${1}</html>`)

	sources := newPreparedSources(nil, 0, "")
	defer sources.Close()
	sources.SetMaterializeOut(dir)
	// The publisher writes whatever the cache stores; this test seeds the two
	// shapes directly because real class decompilation is covered above.
	sources.cache.Put("pkg/A.class", []byte("class A {}"))
	sources.cache.Put("web/index.jsp", []byte("class Index {}"))

	javaBytes, err := os.ReadFile(dir + "/pkg/A.java")
	require.NoError(t, err)
	require.Equal(t, "class A {}", string(javaBytes))
	jspBytes, err := os.ReadFile(dir + "/web/index.jsp.java")
	require.NoError(t, err)
	require.Equal(t, "class Index {}", string(jspBytes))

	rel, err := treeRel("../../etc/passwd.java")
	require.NoError(t, err)
	require.NotContains(t, rel, "..", "treeRel must not escape the output root")
}

func TestPrepareSourceCacheLimitCapsCompileBudget(t *testing.T) {
	require.Equal(t, prepareCacheMemoryLimitDefault, prepareSourceCacheLimit(int64(8)<<30),
		"a heap-sized budget must not become the source-cache budget")
	require.Equal(t, int64(64)<<20, prepareSourceCacheLimit(int64(64)<<20),
		"a budget below the ceiling is respected")
	require.Equal(t, prepareCacheMemoryLimitDefault, prepareSourceCacheLimit(0),
		"no budget means the ceiling")

	t.Setenv("YAK_SSA_PREPARE_CACHE_LIMIT", "2GiB")
	require.Equal(t, int64(2)<<30, prepareSourceCacheLimit(int64(8)<<30),
		"the env override wins over the ceiling")
}
