package planscan_test

import (
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/minirehs"
	"github.com/yaklang/yaklang/common/utils/filesys"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
)

func TestRuleSetRegistrationValidationAndConcurrency(t *testing.T) {
	require.Panics(t, func() {
		planscan.MustRuleSet("bad-out-of-range", planscan.Rule{ID: 3, Expr: `a`})
	})
	require.Panics(t, func() {
		planscan.MustRuleSet("bad-duplicate", planscan.Rule{ID: 0, Expr: `a`}, planscan.Rule{ID: 0, Expr: `b`})
	})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			name := "concurrent-reg-" + string(rune('a'+i))
			rs := planscan.MustRuleSet(name, planscan.Rule{ID: 0, Expr: `token`})
			require.Equal(t, name, rs.Name())
		}(i)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			_ = planscan.RuleSets()
		}
	}()
	wg.Wait()
}

func TestFastPathFiltersStringsAndComments(t *testing.T) {
	rs := planscan.MustRuleSet("test-fastpath", planscan.Rule{ID: 0, Expr: `import [A-Za-z_][A-Za-z0-9_.]*`})
	session, err := planscan.OpenSession(rs, rs.Allowed(true))
	require.NoError(t, err)
	defer session.Close()
	src := []byte("import real.One\n" +
		"// import fake.Line\n" +
		`var s = "import fake.String"` + "\n" +
		"import real.Two // comment after code\n")
	res, err := session.ScanSource(src, planscan.CommentFamilyC, planscan.MaskConfig{})
	require.NoError(t, err)
	require.Len(t, res.Matches, 2)
	require.Equal(t, "import real.One", string(res.Masked[res.Matches[0].From:res.Matches[0].To]))
	require.Equal(t, "import real.Two", string(res.Masked[res.Matches[1].From:res.Matches[1].To]))

	first, err := session.ScanSource([]byte("import kept.Name\n"), planscan.CommentFamilyC, planscan.MaskConfig{})
	require.NoError(t, err)
	_, err = session.ScanSource([]byte("no match here\n"), planscan.CommentFamilyC, planscan.MaskConfig{})
	require.NoError(t, err)
	require.Len(t, first.Matches, 1)
	require.Equal(t, "import kept.Name", string(first.Masked[first.Matches[0].From:first.Matches[0].To]))
}

func TestSlowPathPrefixTruncationAndFullCode(t *testing.T) {
	rs := planscan.MustRuleSet("test-prefix", planscan.Rule{ID: 0, Expr: `import [A-Za-z_][A-Za-z0-9_.]*`})
	session, err := planscan.OpenSession(rs, rs.Allowed(true))
	require.NoError(t, err)
	defer session.Close()
	tail := strings.Repeat("func filler() { x := 1 }\n", 5000)
	src := []byte("/* header\ncomment */\nimport real.One\n" + tail)
	res, err := session.ScanSource(src, planscan.CommentFamilyC, planscan.MaskConfig{})
	require.NoError(t, err)
	require.Len(t, res.Matches, 1)
	require.Less(t, len(res.Masked), len(src))
	require.Less(t, len(res.Code), len(src))
	full, err := session.ScanSourceWithOptions(src, planscan.ScanSourceOptions{NeedFullCode: true})
	require.NoError(t, err)
	require.Len(t, full.Matches, 1)
	require.Equal(t, len(src), len(full.Masked))
	require.Equal(t, len(src), len(full.Code))
}

func TestHeaderStopGuardAndBlockCommentFallback(t *testing.T) {
	rs := planscan.MustRuleSet("test-header-stop", planscan.Rule{ID: 0, Expr: `FAKE_IMPORT`})
	session, err := planscan.OpenSession(rs, rs.Allowed(true))
	require.NoError(t, err)
	defer session.Close()
	stop := regexp.MustCompile(`(?m)^func\b`)
	src := []byte("package main\nimport \"fmt\"\nfunc body() {\n\t_ = FAKE_IMPORT\n}\n")
	res, err := session.ScanSourceWithOptions(src, planscan.ScanSourceOptions{HeaderStopRe: stop})
	require.NoError(t, err)
	require.Empty(t, res.Matches)
	commented := []byte("package main\n/* license */\nimport \"fmt\"\nfunc body() {\n\t_ = FAKE_IMPORT\n}\n")
	res, err = session.ScanSourceWithOptions(commented, planscan.ScanSourceOptions{HeaderStopRe: stop})
	require.NoError(t, err)
	require.Len(t, res.Matches, 1)
}

func TestDualDatabaseIsolationAndBatchReadsOnce(t *testing.T) {
	rs := planscan.MustRuleSet("test-batch-dual",
		planscan.Rule{ID: 0, Expr: `always`, LineOnly: true, LinePrefix: "always"},
		planscan.Rule{ID: 1, Expr: `deponly`, DependencyOnly: true, LineOnly: true, LinePrefix: "deponly"},
	)
	full, err := planscan.OpenSession(rs, rs.Allowed(true))
	require.NoError(t, err)
	defer full.Close()
	part, err := planscan.OpenSession(rs, rs.Allowed(false))
	require.NoError(t, err)
	defer part.Close()
	src := []byte("always\n deponly\n")
	m, err := full.Scan(src)
	require.NoError(t, err)
	require.Len(t, m, 2)
	m, err = part.Scan(src)
	require.NoError(t, err)
	require.Len(t, m, 1)
	require.Equal(t, minirehs.PatternID(0), m[0].ID)

	vf := filesys.NewVirtualFs()
	files := make([]string, 0, 130)
	for i := 0; i < 130; i++ {
		name := "file" + string(rune('A'+i/26)) + string(rune('a'+i%26)) + ".txt"
		files = append(files, name)
		require.NoError(t, vf.WriteFile(name, []byte("always\n deponly\n"), 0o644))
	}
	var reads int32
	counts := make(map[string]int)
	var mu sync.Mutex
	var callbacks int32
	last := -1
	err = full.ScanBatchFiles(vf, files, func(_ fi.FileSystem, file string) ([]byte, error) {
		atomic.AddInt32(&reads, 1)
		mu.Lock()
		counts[file]++
		mu.Unlock()
		return vf.ReadFile(file)
	}, func(file string, _ planscan.ScanResult) error {
		atomic.AddInt32(&callbacks, 1)
		idx := 0
		for i, f := range files {
			if f == file {
				idx = i
				break
			}
		}
		require.Greater(t, idx, last)
		last = idx
		return nil
	})
	require.NoError(t, err)
	require.EqualValues(t, len(files), atomic.LoadInt32(&reads))
	require.EqualValues(t, len(files), atomic.LoadInt32(&callbacks))
	for _, n := range counts {
		require.Equal(t, 1, n)
	}

	depOnly := planscan.MustRuleSet("test-dep-only-ast",
		planscan.Rule{ID: 0, Expr: `deponly`, DependencyOnly: true, LineOnly: true, LinePrefix: "deponly"},
	)
	partDepOnly, err := planscan.OpenSession(depOnly, depOnly.Allowed(false))
	require.NoError(t, err)
	defer partDepOnly.Close()
	var depReads int32
	err = partDepOnly.ScanBatchFiles(vf, files[:2], func(_ fi.FileSystem, _ string) ([]byte, error) {
		atomic.AddInt32(&depReads, 1)
		return nil, nil
	}, nil)
	require.NoError(t, err)
	require.Zero(t, atomic.LoadInt32(&depReads))
}
