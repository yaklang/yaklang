package ssaconfig

import (
	"strconv"
	"strings"
	"testing"

	"github.com/gobwas/glob"
	"github.com/stretchr/testify/require"
)

func TestDefaultCompileExcludePatterns(t *testing.T) {
	patterns := DefaultCompileExcludePatterns()
	require.Contains(t, patterns, ".git")
	require.Contains(t, patterns, ".git/**")
	require.Contains(t, patterns, "**/.git")
	require.Contains(t, patterns, "**/.git/**")
	require.Contains(t, patterns, "node_modules/**")
	require.Contains(t, patterns, ".github/**")
	require.Contains(t, patterns, ".mvn/**")
	require.Contains(t, patterns, "docs/**")
	require.Contains(t, patterns, "eclipse/**")
	require.Contains(t, patterns, "target/**")
	require.Contains(t, patterns, "**/test")
	require.Contains(t, patterns, "**/test/**")
	require.Contains(t, patterns, "**/testdata")
	require.Contains(t, patterns, "**/testdata/**")
	require.Contains(t, patterns, "**/vendor/**")

	// Aggregated language-specific defaults: directory names.
	require.Contains(t, patterns, "__pycache__/**")
	require.Contains(t, patterns, "**/CMakeFiles/**")
	require.Contains(t, patterns, "obj/**")
	require.Contains(t, patterns, "**/tests/**")
	require.Contains(t, patterns, "**/fixtures/**")
	require.Contains(t, patterns, "yakit-projects/**")

	// macOS archive metadata: the "__MACOSX" tree and its "._name" sidecars.
	require.Contains(t, patterns, "__MACOSX/**")
	require.Contains(t, patterns, "**/__MACOSX/**")
	require.Contains(t, patterns, "._*")
	require.Contains(t, patterns, "**/._*")

	// Aggregated language-specific defaults: file globs.
	require.Contains(t, patterns, "**/*_test.go")
	require.Contains(t, patterns, "**/*.min.js")
	require.Contains(t, patterns, "**/*.css")
	require.Contains(t, patterns, "*.css")
	// Non-code assets are dropped whole; decompilable JVM archives stay.
	require.Contains(t, patterns, "**/*.mp4")
	require.Contains(t, patterns, "**/*.docx")
	require.Contains(t, patterns, "**/*.pptx")
	require.Contains(t, patterns, "**/*.png")
	require.Contains(t, patterns, "**/*.zip")
	require.Contains(t, patterns, "**/gradle/wrapper/**")
	require.Contains(t, patterns, "**/composer.lock")
	require.Contains(t, patterns, "**/*.nupkg")

	// Documentation trees are excluded whole; documentation entry files are
	// matched by name in IsDocumentationFilePath instead of a *.md glob, so
	// SKILL.md and other markdown keep reaching the rules that read them.
	require.Contains(t, patterns, "docs/**")
	require.Contains(t, patterns, "**/docs/**")
	require.Contains(t, patterns, "doc/**")
	require.Contains(t, patterns, "**/documentation/**")
	require.NotContains(t, patterns, "**/*.md")

	// Root forms are generated for every nested glob: gobwas glob's "**/x"
	// never matches a root-level "x", so the root form must exist too.
	require.Contains(t, patterns, "*_test.go")
	require.Contains(t, patterns, "*.min.js")
	require.Contains(t, patterns, "composer.lock")

	// Blanket archive exclusions must never appear in defaults: bundled
	// runtime/dependency archives can be legitimate scan targets. Only
	// test-related archives are excluded, by name or by test directory.
	require.NotContains(t, patterns, "**/*.jar")
	require.NotContains(t, patterns, "**/*.war")
	require.NotContains(t, patterns, "**/*.ear")
	require.NotContains(t, patterns, "**/*.class")
}

func TestBuildCompileExcludeFunc(t *testing.T) {
	t.Run("Go package source and dependency trees", func(t *testing.T) {
		exclude := BuildCompileExcludeFunc(nil, "", true)
		require.False(t, exclude("pkg"))
		require.False(t, exclude("/pkg/service/handler.go"))
		require.False(t, exclude("internal/pkg/service/handler.go"))
		require.True(t, exclude("/go/pkg/mod"))
		require.True(t, exclude("tools/go/pkg/mod/example.org/module@v1.0.0/handler.go"))
		require.True(t, exclude("vendor/example.org/module/handler.go"))
		require.True(t, exclude("node_modules/pkg/handler.go"))
	})
	t.Run("user pattern", func(t *testing.T) {
		exclude := BuildCompileExcludeFunc([]string{"vendor"}, "", true)
		require.True(t, exclude("vendor"))
	})

	t.Run("user testdata", func(t *testing.T) {
		exclude := BuildCompileExcludeFunc([]string{"**/testdata/"}, "", true)
		require.True(t, exclude("src/cmd/compile/internal/syntax/testdata"))
		require.True(t, exclude("src/cmd/compile/internal/syntax/testdata/issue47704.go"))
	})

	t.Run("default test inputs", func(t *testing.T) {
		exclude := BuildCompileExcludeFunc(nil, "", true)
		require.True(t, exclude("src/test/service_test.go"))
		require.True(t, exclude("src/testdata/issue47704.go"))
		// "testing" directories are now excluded whole like other test dirs;
		// a similarly-named production directory must stay untouched.
		require.True(t, exclude("src/testing/service.go"))
		require.False(t, exclude("src/contest/service.go"))
		// Root-level test files: the root form of "**/x" must match too.
		require.True(t, exclude("main_test.go"))
		require.True(t, exclude("test_main.py"))
		require.True(t, exclude("app.min.js"))
		require.False(t, exclude("main.go"))
	})

	t.Run("test trees prune regardless of case and spelling", func(t *testing.T) {
		exclude := BuildCompileExcludeFunc(nil, "", true)
		for _, p := range []string{
			"Tests/A.cs", "TEST/A.java", "src/Test/resources/a.json",
			"TestData/x.json", "src/test/java/A.java",
			"unittests/a.py", "integration-tests/a.go", "test-utils/a.go",
			"testcases/a.json", "spec/a.js", "specs/a.js", "e2e/a.ts",
			"__mocks__/api.js", "mocks/a.js",
		} {
			require.True(t, exclude(p), "test tree must be pruned: %s", p)
		}
		// Case folding covers DIRECTORY segments only. Lowering the file globs
		// too made "**/*Test.php" match "test.php" and dropped a real source
		// file, which broke TestBlueprintVirtual in the PHP suite.
		for _, p := range []string{"test.php", "test2.php", "Test.java", "Tests.java"} {
			require.False(t, exclude(p), "file names must keep their case: %s", p)
		}
		// Production paths that merely contain a test word stay in the pool.
		for _, p := range []string{
			"src/contest/a.go", "src/attestation/a.go",
			"src/specification/a.go", "src/testing.go", "src/mockserver/a.go",
		} {
			require.False(t, exclude(p), "production path must stay: %s", p)
		}
		// User patterns keep their own case sensitivity.
		userExclude := BuildCompileExcludeFunc([]string{"GeneratedSources/**"}, "", true)
		require.True(t, userExclude("GeneratedSources/a.go"))
		require.False(t, userExclude("generatedsources/a.go"))
	})

	t.Run("non-code assets stay out", func(t *testing.T) {
		exclude := BuildCompileExcludeFunc(nil, "", true)
		for _, asset := range []string{
			"media/demo.mp4", "docs/spec.docx", "slides/deck.pptx",
			"assets/logo.png", "fonts/icons.woff2", "bundle/app.js.map",
			"release/pkg.zip",
		} {
			require.True(t, exclude(asset), "non-code asset must be excluded: %s", asset)
		}
		for _, src := range []string{"lib/app.jar", "web/app.war", "src/main.go"} {
			require.False(t, exclude(src), "code or decompilable archive must stay: %s", src)
		}
	})

	t.Run("stylesheets and lockfiles stay out, scripts stay in", func(t *testing.T) {
		exclude := BuildCompileExcludeFunc(nil, "", true)
		for _, asset := range []string{
			"assets/app.css", "app.min.css", "dist/bundle.css",
			"package-lock.json", "web/package-lock.json", "yarn.lock",
		} {
			require.True(t, exclude(asset), "non-source asset must be excluded: %s", asset)
		}
		// Every script extension a rule filters on must stay in the pool, and
		// package.json is still read by the npm dependency rule.
		for _, src := range []string{"src/app.mjs", "src/app.cjs", "src/app.js", "package.json"} {
			require.False(t, exclude(src), "script or manifest must stay in the pool: %s", src)
		}
	})

	t.Run("documentation entry files never enter the scan pool", func(t *testing.T) {
		exclude := BuildCompileExcludeFunc(nil, "", true)
		for _, doc := range []string{
			"README.md", "readme", "README_zh.md", "README-1.2.md",
			"docs/CHANGELOG.md", "CHANGELOG.txt", "CHANGES", "HISTORY.md",
			"CONTRIBUTING.md", "CODE_OF_CONDUCT.md", "SECURITY.md",
			"LICENSE", "LICENCE.txt", "COPYING", "NOTICE.md",
			"AUTHORS", "package/README.markdown", "guide/README.rst",
		} {
			require.True(t, exclude(doc), "documentation file must be excluded: %s", doc)
		}
		// Only the listed names with a prose suffix are dropped: source files
		// that share a word, and documentation rules' own targets, stay in.
		for _, src := range []string{
			"src/security.go", "src/license.java", "src/readme.py",
			"SKILL.md", "notes.md", "docs.md", "readme.md5",
		} {
			require.False(t, exclude(src), "source file must stay in the pool: %s", src)
		}
		// The escape hatch still wins over the built-in documentation policy.
		require.False(t, BuildCompileExcludeFunc(nil, "", false)("README.md"))
	})

	t.Run("aggregated test directories and fixtures", func(t *testing.T) {
		exclude := BuildCompileExcludeFunc(nil, "", true)
		require.True(t, exclude("spring-orm/src/test/resources/order.jar"))
		require.True(t, exclude("src/tests/service_test.go"))
		require.True(t, exclude("src/__tests__/app.test.js"))
		require.True(t, exclude("src/test-fixtures/data.json"))
		require.True(t, exclude("src/it/java/Integration.java"))
	})

	t.Run("test-named archives excluded, runtime archives kept", func(t *testing.T) {
		exclude := BuildCompileExcludeFunc(nil, "", true)
		require.True(t, exclude("libs/mocktest.jar"))
		require.True(t, exclude("libs/MockTest.jar"))
		require.False(t, exclude("libs/spring-core.jar"))
	})

	t.Run("language-specific defaults", func(t *testing.T) {
		exclude := BuildCompileExcludeFunc(nil, "", true)
		// Java build machinery
		require.True(t, exclude("gradle/wrapper/gradle-wrapper.jar"))
		// Go
		require.True(t, exclude("pkg/service/service_test.go"))
		require.True(t, exclude("go.sum"))
		// JS/TS
		require.True(t, exclude("app/dist/bundle.min.js"))
		require.True(t, exclude("src/app.spec.ts"))
		// Python
		require.True(t, exclude(".venv/lib/site.py"))
		require.True(t, exclude("src/test_service.py"))
		// PHP
		require.True(t, exclude("app/Tests/UnitTest.php"))
		// C#
		require.True(t, exclude("src/bin/Debug/app.dll"))
		// C/C++
		require.True(t, exclude("build/CMakeFiles/rule.o"))
		// Yak
		require.True(t, exclude("yakit-projects/default/1.yak"))
		// OS metadata
		require.True(t, exclude(".DS_Store"))
		// macOS archive metadata: binary sidecars inherit the original suffix.
		require.True(t, exclude("__MACOSX"))
		require.True(t, exclude("__MACOSX/src/main/java/._App.java"))
		require.True(t, exclude("src/main/java/._App.java"))
		require.False(t, exclude("src/main/java/App.java"))
	})

	t.Run("default vendor", func(t *testing.T) {
		exclude := BuildCompileExcludeFunc(nil, "", true)
		require.True(t, exclude("src/vendor/lib.go"))
	})

	t.Run("default root dot git", func(t *testing.T) {
		exclude := BuildCompileExcludeFunc(nil, "", true)
		require.True(t, exclude(".git"))
		require.True(t, exclude(".git/objects/pack/pack.idx"))
		require.True(t, exclude("src/.git/config"))
		require.True(t, exclude(`src\.git\config`))
	})

	t.Run("default generated directories", func(t *testing.T) {
		exclude := BuildCompileExcludeFunc(nil, "", true)
		require.True(t, exclude("node_modules/pkg/index.js"))
		require.True(t, exclude("src/target/classes/App.java"))
		require.True(t, exclude("build/generated/App.go"))
		require.True(t, exclude("src/.gradle/caches/modules.lock"))
	})

	t.Run("folder trailing slash", func(t *testing.T) {
		exclude := BuildCompileExcludeFunc([]string{"vendor/"}, "", true)
		require.True(t, exclude("vendor/a.php"))
	})

	t.Run("defaults disabled keeps only user patterns", func(t *testing.T) {
		exclude := BuildCompileExcludeFunc([]string{"vendor/"}, "", false)
		// user pattern still applies (trailing slash expands to dir + dir/**)
		require.True(t, exclude("vendor/lib.go"))
		// built-in defaults no longer apply
		require.False(t, exclude("test.jar"))
		require.False(t, exclude("composer.lock"))
		require.False(t, exclude("node_modules/pkg/index.js"))
		require.False(t, exclude("src/testdata/issue47704.go"))
		require.False(t, exclude("service_test.go"))
	})
}

func TestIsDefaultCompileExcludeDirName(t *testing.T) {
	require.True(t, IsDefaultCompileExcludeDirName("testdata"))
	require.True(t, IsDefaultCompileExcludeDirName("test"))
	require.True(t, IsDefaultCompileExcludeDirName(".git"))
	require.True(t, IsDefaultCompileExcludeDirName("node_modules"))
	require.True(t, IsDefaultCompileExcludeDirName("target"))
	require.True(t, IsDefaultCompileExcludeDirName("tests"))
	require.True(t, IsDefaultCompileExcludeDirName("__pycache__"))
	require.True(t, IsDefaultCompileExcludeDirName("testing"))
	require.False(t, IsDefaultCompileExcludeDirName("contest"))
}

// A local scan rooted at its target reports paths as "/sapi/a.c"; a user who
// writes "sapi/**" means paths relative to that root. Both spellings must
// match, otherwise `yak ssa-compile --exclude-file 'sapi/**'` silently
// compiles the whole tree.
func TestBuildCompileExcludeFuncMatchesRootRelativePaths(t *testing.T) {
	f := BuildCompileExcludeFunc([]string{"sapi/**"}, "", true)

	require.True(t, f("/sapi/apache2handler/sapi_apache2.c"), "root-relative path")
	require.True(t, f("sapi/apache2handler/sapi_apache2.c"), "already relative")
	require.True(t, f("/sapi"), "directory itself")
	require.False(t, f("/Zend/zend.c"))
	require.False(t, f("/ext/sapi/thing.c"), "another sapi segment is not the root one")
}

// BenchmarkMatchCompiled records why the matcher keeps a loop over one compiled
// glob per pattern instead of joining them into a single alternation
// `{a,b,c}`: gobwas/glob tries every alternative without short-circuiting, and
// the loop stops at the first match.
//
// Measured here (5 patterns, 2000 paths, 30% matching): the two forms land
// within noise of each other (48-56 us vs 46-66 us per full pass), so the loop
// stays. It also short-circuits on the first match, which a single alternation
// cannot do.
func BenchmarkMatchCompiled(b *testing.B) {
	raw := []string{"vendor/**", "**/testdata/**", "sapi/**", "docs/**", "*.min.js"}

	compiled := make([]glob.Glob, 0, len(raw))
	quoted := make([]string, 0, len(raw))
	for _, p := range raw {
		compiled = append(compiled, glob.MustCompile(p))
		quoted = append(quoted, p)
	}
	combined := glob.MustCompile("{" + strings.Join(quoted, ",") + "}")

	paths := make([]string, 0, 2000)
	for i := 0; i < 2000; i++ {
		switch i % 10 {
		case 0:
			paths = append(paths, "sapi/mod"+strconv.Itoa(i)+"/x.c")
		case 1:
			paths = append(paths, "docs/manual/"+strconv.Itoa(i)+".md")
		case 2:
			paths = append(paths, "vendor/dep"+strconv.Itoa(i)+"/z.go")
		default:
			paths = append(paths, "src/pkg"+strconv.Itoa(i)+"/file"+strconv.Itoa(i)+".go")
		}
	}

	b.Run("per-pattern loop", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			for _, p := range paths {
				matchCompiled(compiled, p)
			}
		}
	})
	b.Run("single alternation", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			for _, p := range paths {
				combined.Match(p)
			}
		}
	})
}

func TestCppIncludeTreeExclusions(t *testing.T) {
	for _, dir := range []string{"include", "includes"} {
		root := "lib/" + dir
		for _, name := range []string{root, root + "/lib.h", root + "/sub/api.hpp"} {
			require.True(t, BuildCompileExcludeFunc(nil, "", true)(name))
			require.True(t, BuildLanguageCompileExcludeFunc(PHP, nil, "", true)(name))
			require.False(t, BuildLanguageCompileExcludeFunc(CPP, nil, "", true)(name))
			require.True(t, BuildLanguageCompileExcludeFunc(CPP, []string{"**" + dir + "/**"}, "", true)(name))
		}
	}
	for _, name := range []string{"vendor/include/internal.h", "include/tests/unused.h", "out/a.hpp"} {
		require.True(t, BuildLanguageCompileExcludeFunc(CPP, nil, "", true)(name))
	}
}

func TestPerlBinScripts(t *testing.T) {
	exclude := BuildLanguageCompileExcludeFunc(PERL, nil, "", true)
	for _, name := range []string{"bin", "bin/report", "tool/bin/report.pl"} {
		require.False(t, exclude(name), name)
	}
	require.True(t, exclude("test/bin/report"))
	require.True(t, BuildLanguageCompileExcludeFunc(PERL, []string{"bin/**"}, "", true)("bin/report"))
	require.True(t, BuildLanguageCompileExcludeFunc(GO, nil, "", true)("bin/report"))
}

func TestGoSourcePackageExclusions(t *testing.T) {
	defaults := BuildLanguageCompileExcludeFunc(GO, nil, "", true)
	for _, name := range []string{"cache", "cache/policy.go", "domain/cache/cache.go", "pkg/memcache", "a/caches/api.go"} {
		require.False(t, defaults(name), name)
		require.True(t, BuildCompileExcludeFunc(nil, "", true)(name), name)
	}
	for _, name := range []string{".cache", "tmpfiles/.cache/data.go", ".caches/cache.go", "src/.caches", "vendor/cache/third.go", "go/pkg/mod/x/cache/file.go", "cache/item_test.go", "pkg/__pycache__/entry.go"} {
		require.True(t, defaults(name), name)
	}
	require.True(t, BuildLanguageCompileExcludeFunc(GO, []string{"**cache/**"}, "", true)("core/cache/use.go"))
	require.False(t, BuildLanguageCompileExcludeFunc(GO, nil, "", false)(".cache/pkg/x.go"))
}
