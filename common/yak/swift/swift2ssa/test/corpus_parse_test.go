package test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/yak/swift/swift2ssa"
)

// TestSwiftCorpusParseSmoke parses every .swift file under SWIFT_CORPUS. It is
// opt-in because the corpus is an external local checkout.
func TestSwiftCorpusParseSmoke(t *testing.T) {
	root := os.Getenv("SWIFT_CORPUS")
	if root == "" {
		t.Skip("set SWIFT_CORPUS to parse a local corpus")
	}
	type fileEntry struct {
		path string
		size int64
	}
	var files []fileEntry
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(path), ".swift") {
			info, err := d.Info()
			if err == nil {
				files = append(files, fileEntry{path: path, size: info.Size()})
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk corpus: %v", err)
	}
	type failure struct {
		path string
		err  string
	}
	var failuresMu sync.Mutex
	var failures []failure
	var okCount, failCount int64
	sem := make(chan struct{}, runtime.GOMAXPROCS(0))
	start := time.Now()
	var wg sync.WaitGroup
	for _, f := range files {
		f := f
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			src, err := os.ReadFile(f.path)
			if err != nil {
				atomic.AddInt64(&failCount, 1)
				failuresMu.Lock()
				failures = append(failures, failure{f.path, err.Error()})
				failuresMu.Unlock()
				return
			}
			tree, err := swift2ssa.Frontend(string(src))
			if tree != nil {
				if parser, ok := tree.GetParser().(interface{ ReleaseParseState() }); ok {
					parser.ReleaseParseState()
				}
			}
			if err != nil {
				atomic.AddInt64(&failCount, 1)
				failuresMu.Lock()
				if len(failures) < 40 {
					failures = append(failures, failure{f.path, err.Error()})
				}
				failuresMu.Unlock()
				return
			}
			atomic.AddInt64(&okCount, 1)
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)
	t.Logf("corpus=%s total=%d ok=%d failed=%d wall=%s", root, len(files), okCount, failCount, elapsed)
	for _, f := range failures {
		t.Logf("FAIL %s:\n%s", f.path, f.err)
	}
	if failCount != 0 {
		t.Fatalf("corpus parse failures: %d/%d", failCount, len(files))
	}
}
