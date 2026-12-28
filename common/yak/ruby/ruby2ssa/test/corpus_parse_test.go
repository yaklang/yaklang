package test

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ruby/ruby2ssa"
)

func TestRubyCorpusParseSmoke(t *testing.T) {
	root := os.Getenv("RUBY_CORPUS")
	if root == "" {
		t.Skip("set RUBY_CORPUS to parse a local corpus")
	}
	parseCorpus(t, root, []string{".rb", ".rake", ".gemspec", ".ru"}, func(src string) error {
		tree, err := ruby2ssa.Frontend(src)
		if tree != nil {
			if p, ok := tree.GetParser().(interface{ ReleaseParseState() }); ok {
				p.ReleaseParseState()
			}
		}
		return err
	})
}

func parseCorpus(t *testing.T, root string, exts []string, parse func(string) error) {
	t.Helper()
	var files []string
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
		for _, ext := range exts {
			if strings.EqualFold(filepath.Ext(path), ext) {
				files = append(files, path)
				return nil
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk corpus: %v", err)
	}
	ok := 0
	var failures []string
	var mu sync.Mutex
	jobs := make(chan string)
	var wg sync.WaitGroup
	workers := 8
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for path := range jobs {
				src, err := os.ReadFile(path)
				if err != nil {
					continue
				}
				err = parse(string(src))
				mu.Lock()
				if err != nil {
					if len(failures) < 60 {
						failures = append(failures, path+": "+err.Error())
					}
				} else {
					ok++
				}
				mu.Unlock()
			}
		}()
	}
	for _, path := range files {
		jobs <- path
	}
	close(jobs)
	wg.Wait()
	t.Logf("corpus=%s total=%d ok=%d failed=%d", root, len(files), ok, len(files)-ok)
	for _, f := range failures {
		t.Logf("FAIL %s", f)
	}
	if ok != len(files) {
		t.Fatalf("corpus parse failures: %d/%d", len(files)-ok, len(files))
	}
}
