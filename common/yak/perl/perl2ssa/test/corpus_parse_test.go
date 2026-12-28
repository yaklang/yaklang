package test

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yaklang/yaklang/common/yak/perl/perl2ssa"
	perlparser "github.com/yaklang/yaklang/common/yak/perl/perl2ssa/parser"
)

func TestPerlCorpusParseSmoke(t *testing.T) {
	root := os.Getenv("PERL_CORPUS")
	if root == "" {
		t.Skip("set PERL_CORPUS to parse a local corpus")
	}
	exts := []string{".pl", ".pm", ".t", ".cgi", ".pod"}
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
		ext := strings.ToLower(filepath.Ext(path))
		for _, want := range exts {
			if ext == want {
				files = append(files, path)
				return nil
			}
		}
		if f, err := os.Open(path); err == nil {
			line := make([]byte, 128)
			n, _ := f.Read(line)
			f.Close()
			firstLine := string(line[:n])
			if strings.HasPrefix(firstLine, "#!") && strings.Contains(strings.ToLower(firstLine), "perl") {
				files = append(files, path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk corpus: %v", err)
	}
	ok := 0
	var mu sync.Mutex
	var failures []string
	jobs := make(chan string)
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for path := range jobs {
				src, err := os.ReadFile(path)
				if err != nil {
					continue
				}
				ast, err := perl2ssa.Frontend(string(src))
				if ast != nil {
					if p, ok := ast.GetParser().(*perlparser.PerlParser); ok && p != nil {
						p.ReleaseParseState()
					}
				}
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
