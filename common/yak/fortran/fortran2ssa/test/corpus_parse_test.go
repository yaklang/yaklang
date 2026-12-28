package test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/fortran/fortran2ssa"
)

func TestFortranCorpusParseSmoke(t *testing.T) {
	root := os.Getenv("FORTRAN_CORPUS")
	if root == "" {
		t.Skip("set FORTRAN_CORPUS to parse a local corpus")
	}
	parseCorpus(t, root, []string{".f90", ".f95", ".f03", ".f08", ".f", ".for", ".fpp"}, func(src string) error {
		tree, err := fortran2ssa.Frontend(src)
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
	for _, path := range files {
		src, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if err := parse(string(src)); err != nil {
			if len(failures) < 30 {
				failures = append(failures, path+": "+err.Error())
			}
			continue
		}
		ok++
	}
	t.Logf("corpus=%s total=%d ok=%d failed=%d", root, len(files), ok, len(files)-ok)
	for _, f := range failures {
		t.Logf("FAIL %s", f)
	}
	if ok != len(files) {
		t.Fatalf("corpus parse failures: %d/%d", len(files)-ok, len(files))
	}
}
