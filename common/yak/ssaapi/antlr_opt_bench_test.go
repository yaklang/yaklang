package ssaapi_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/c2ssa"
	"github.com/yaklang/yaklang/common/yak/csharp/asp"
	"github.com/yaklang/yaklang/common/yak/csharp/csharp2ssa"
	"github.com/yaklang/yaklang/common/yak/php/php2ssa"
	"github.com/yaklang/yaklang/common/yak/python/python2ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func repoRootPath(t testing.TB, rel string) string {
	t.Helper()
	p := filepath.Clean(filepath.Join("..", "..", "..", rel))
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("missing fixture %s: %v", p, err)
	}
	return p
}

func readFixtureString(t testing.TB, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(repoRootPath(t, rel))
	require.NoError(t, err)
	return string(raw)
}

// readMinirehsModuleFixtureString reads a fixture from the github.com/yaklang/minirehs
// module source tree, which lives in the Go module cache rather than this repository.
func readMinirehsModuleFixtureString(t testing.TB, rel string) string {
	t.Helper()
	cmd := exec.Command("go", "list", "-f", "{{.Dir}}", "github.com/yaklang/minirehs")
	cmd.Dir = repoRootPath(t, ".")
	out, err := cmd.Output()
	require.NoError(t, err, "go list github.com/yaklang/minirehs")
	dir := strings.TrimSpace(string(out))
	require.NotEmpty(t, dir, "empty module directory for github.com/yaklang/minirehs")
	raw, err := os.ReadFile(filepath.Join(dir, rel))
	require.NoError(t, err)
	return string(raw)
}

func makeDenseASP(rows int) string {
	var b strings.Builder
	b.WriteString("<%@ Page Language=\"C#\" %>\n<html><body>\n")
	for i := 0; i < rows; i++ {
		fmt.Fprintf(&b, "<div class=\"r%d\"><span><%% int n%d = %d; %%><%%= n%d %%></span></div>\n", i, i, i, i)
	}
	b.WriteString("</body></html>")
	return b.String()
}

func TestAntlrAdversarialBaseline(t *testing.T) {
	if os.Getenv("YAK_ANTLR_OPT_BENCH") != "1" {
		t.Skip("set YAK_ANTLR_OPT_BENCH=1 to run")
	}

	measure := func(name string, fn func() error) {
		var m0, m1 runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m0)
		start := time.Now()
		err := fn()
		dur := time.Since(start)
		runtime.ReadMemStats(&m1)
		require.NoError(t, err)
		t.Logf("METRIC name=%s elapsed=%s total_alloc=%dB mallocs=%d",
			name, dur, m1.TotalAlloc-m0.TotalAlloc, m1.Mallocs-m0.Mallocs)
	}

	asp60 := readFixtureString(t, "common/yak/csharp/asp/tests/code/ga/stress/many_tags.aspx")
	measure("asp_60_tags", func() error {
		ast, err := asp.Front(asp60)
		if err != nil {
			return err
		}
		if ast == nil {
			return fmt.Errorf("nil ast")
		}
		return nil
	})

	if os.Getenv("YAK_BENCH_ASP_192") == "1" {
		asp192 := makeDenseASP(96)
		measure("asp_192_tags", func() error {
			ast, err := asp.Front(asp192)
			if err != nil {
				return err
			}
			if ast == nil {
				return fmt.Errorf("nil ast")
			}
			return nil
		})
	}

	if os.Getenv("YAK_BENCH_ASP_843") == "1" {
		asp843 := makeDenseASP(421)
		measure("asp_843_tags", func() error {
			ast, err := asp.Front(asp843)
			if err != nil {
				return err
			}
			if ast == nil {
				return fmt.Errorf("nil ast")
			}
			return nil
		})
	}

	c96k := readMinirehsModuleFixtureString(t, "native/mvscan/mvscan.c")
	measure("c_mvscan_96k", func() error {
		ast, err := c2ssa.Frontend(c96k, nil)
		if err != nil {
			return err
		}
		if ast == nil {
			return fmt.Errorf("nil ast")
		}
		return nil
	})

	py251k := readFixtureString(t, "common/yak/python/test/syntax/wagtail/wagtail/tests/test_blocks.py")
	measure("python_wagtail_251k", func() error {
		ast, err := python2ssa.Frontend(py251k)
		if err != nil {
			return err
		}
		if ast == nil {
			return fmt.Errorf("nil ast")
		}
		return nil
	})

	php910k := readFixtureString(t, "common/yak/php/tests/large/qloapps/tools__tcpdf__tcpdf.php")
	measure("php_tcpdf_910k", func() error {
		ast, err := php2ssa.Frontend(php910k)
		if err != nil {
			return err
		}
		if ast == nil {
			return fmt.Errorf("nil ast")
		}
		return nil
	})

	cs29k := readFixtureString(t, "common/yak/csharp/tests/code/public/AllInOneNoPreprocessor.cs")
	measure("csharp_allinone_29k", func() error {
		ast, err := csharp2ssa.Frontend(cs29k)
		if err != nil {
			return err
		}
		if ast == nil {
			return fmt.Errorf("nil ast")
		}
		return nil
	})
}

func TestSSAMultiBatchLeakBaseline(t *testing.T) {
	if os.Getenv("YAK_ANTLR_OPT_BENCH") != "1" {
		t.Skip("set YAK_ANTLR_OPT_BENCH=1 to run")
	}

	runBatch := func(batch int) {
		for _, lang := range []struct {
			lang ssaconfig.Language
			ext  string
			code string
		}{
			{ssaconfig.Yak, ".yak", fmt.Sprintf("a_%d = 1 + 2 * 3\nprintln(a_%d)\n", batch, batch)},
			{ssaconfig.JAVA, ".java", fmt.Sprintf("package p%d; public class C%d { int f(int x){ return x + 1; } }", batch, batch)},
			{ssaconfig.PHP, ".php", fmt.Sprintf("<?php function fn_%d($x) { return $x + 1; }", batch)},
			{ssaconfig.PYTHON, ".py", fmt.Sprintf("def fn_%d(x):\n    return x + 1\n", batch)},
			{ssaconfig.GO, ".go", fmt.Sprintf("package p%d\ntype T%d struct { V int }\nfunc F%d(x T%d) int { return x.V }\n", batch, batch, batch, batch)},
			{ssaconfig.C, ".c", fmt.Sprintf("int fn_%d(int *p) { if (p) return *p; return 0; }\n", batch)},
		} {
			vf := filesys.NewVirtualFs()
			for i := 0; i < 8; i++ {
				vf.AddFile(fmt.Sprintf("f%d%s", i, lang.ext), lang.code)
			}
			prog, err := ssaapi.ParseProjectWithFS(vf,
				ssaapi.WithLanguage(lang.lang),
				ssaconfig.WithCompileConcurrency(4),
				ssaconfig.WithCompileMemoryCompile(true),
			)
			require.NoError(t, err)
			require.NotNil(t, prog)
		}
	}

	// Warmup batch
	runBatch(0)
	runtime.GC()
	runtime.GC()
	var baseMem runtime.MemStats
	runtime.ReadMemStats(&baseMem)

	for b := 1; b <= 6; b++ {
		runBatch(b)
		runtime.GC()
		runtime.GC()
		var cur runtime.MemStats
		runtime.ReadMemStats(&cur)
		t.Logf("BATCH=%d heap_alloc=%dB delta=%dB heap_objs=%d",
			b, cur.HeapAlloc, int64(cur.HeapAlloc)-int64(baseMem.HeapAlloc), cur.HeapObjects)
	}
}

func TestConcurrentMultiFrontendSSACorrectness(t *testing.T) {
	type frontendCase struct {
		name string
		lang ssaconfig.Language
		ext  string
		code func(i int) string
	}
	cases := []frontendCase{
		{
			name: "python",
			lang: ssaconfig.PYTHON,
			ext:  ".py",
			code: func(i int) string {
				return fmt.Sprintf("def target_%d(x):\n    return (x + %d) * 2\n", i, i)
			},
		},
		{
			name: "php",
			lang: ssaconfig.PHP,
			ext:  ".php",
			code: func(i int) string {
				return fmt.Sprintf("<?php function target_%d($x) { return ($x + %d) * 2; }\n", i, i)
			},
		},
		{
			name: "c",
			lang: ssaconfig.C,
			ext:  ".c",
			code: func(i int) string {
				return fmt.Sprintf("int target_%d(int x) { return (x + %d) * 2; }\n", i, i)
			},
		},
		{
			name: "csharp",
			lang: ssaconfig.CSHARP,
			ext:  ".cs",
			code: func(i int) string {
				return fmt.Sprintf("namespace N%d { public class C%d { public static int Fn%d(int x) { int target_%d = (x + %d) * 2; return target_%d; } } }\n", i, i, i, i, i, i)
			},
		},
		{
			name: "asp",
			lang: ssaconfig.CSHARP,
			ext:  ".aspx",
			code: func(i int) string {
				return fmt.Sprintf("<%%@ Page Language=\"C#\" %%><%% int target_%d = %d + 1; %%><%%= target_%d %%>\n", i, i, i)
			},
		},
		{
			name: "java",
			lang: ssaconfig.JAVA,
			ext:  ".java",
			code: func(i int) string {
				return fmt.Sprintf("package p%d; public class C%d { public static int fn%d(int x) { int target_%d = (x + %d) * 2; return target_%d; } }\n", i, i, i, i, i, i)
			},
		},
		{
			name: "js",
			lang: ssaconfig.TS,
			ext:  ".js",
			code: func(i int) string {
				return fmt.Sprintf("function target_%d(x) { return (x + %d) * 2; }\n", i, i)
			},
		},
		{
			name: "yak",
			lang: ssaconfig.Yak,
			ext:  ".yak",
			code: func(i int) string {
				return fmt.Sprintf("target_%d = func(x) { return (x + %d) * 2 }\n", i, i)
			},
		},
		{
			name: "go",
			lang: ssaconfig.GO,
			ext:  ".go",
			code: func(i int) string {
				pkg := "main"
				switch i / 2 {
				case 1:
					pkg = "sub1"
				case 2:
					pkg = "sub2"
				}
				return fmt.Sprintf("package %s\nfunc target_%d(x int) int { return (x + %d) * 2 }\n", pkg, i, i)
			},
		},
		{
			name: "cpp",
			lang: ssaconfig.CPP,
			ext:  ".cpp",
			code: func(i int) string {
				return fmt.Sprintf("int target_%d(int x) { return (x + %d) * 2; }\n", i, i)
			},
		},
		{
			name: "bash",
			lang: ssaconfig.BASH,
			ext:  ".sh",
			code: func(i int) string {
				return fmt.Sprintf("target_%d() {\n  echo $(( $1 + %d ))\n}\n", i, i)
			},
		},
	}

	const fileCount = 6
	type signature struct {
		refs [fileCount]int
		errs int
	}

	filePaths := [fileCount]string{"f0", "f1", "sub1/f2", "sub1/f3", "sub2/f4", "sub2/f5"}
	compileAndMeasure := func(fc frontendCase, concurrency int) (signature, error) {
		vf := filesys.NewVirtualFs()
		for i := 0; i < fileCount; i++ {
			vf.AddFile(filePaths[i]+fc.ext, fc.code(i))
		}
		progs, err := ssaapi.ParseProjectWithFS(vf,
			ssaapi.WithLanguage(fc.lang),
			ssaconfig.WithCompileConcurrency(concurrency),
			ssaconfig.WithCompileMemoryCompile(true),
		)
		if err != nil {
			return signature{}, err
		}
		if len(progs) == 0 || progs[0] == nil || progs[0].Program == nil {
			return signature{}, fmt.Errorf("%s: empty program", fc.name)
		}
		var sig signature
		for i := 0; i < fileCount; i++ {
			sig.refs[i] = len(progs[0].Ref(fmt.Sprintf("target_%d", i)))
		}
		sig.errs = len(progs[0].GetErrors())
		return sig, nil
	}

	for _, fc := range cases {
		t.Run(fc.name, func(t *testing.T) {
			want, err := compileAndMeasure(fc, 1)
			require.NoError(t, err)
			for i := 0; i < fileCount; i++ {
				require.Greater(t, want.refs[i], 0, "%s: expected non-empty refs for target_%d", fc.name, i)
			}

			const workers = 8
			var wg sync.WaitGroup
			errs := make([]error, workers)
			sigs := make([]signature, workers)
			for w := 0; w < workers; w++ {
				wg.Add(1)
				go func(idx int) {
					defer wg.Done()
					sigs[idx], errs[idx] = compileAndMeasure(fc, 4)
				}(w)
			}
			wg.Wait()

			for w := 0; w < workers; w++ {
				require.NoError(t, errs[w], "worker %d", w)
				require.Equal(t, want, sigs[w], "worker %d signature mismatch", w)
			}
		})
	}
}
