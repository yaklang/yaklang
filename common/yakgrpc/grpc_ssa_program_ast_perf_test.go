//go:build !irify_exclude

package yakgrpc

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/yaklang/yaklang/common/yak/go2ssa"
)

// Run once over a project with -bench BenchmarkGoProjectAST -benchtime=1x.
// YAK_GO_PROJECT_TARGET overrides the default common/yak directory.
func BenchmarkGoProjectAST(b *testing.B) {
	dir := os.Getenv("YAK_GO_PROJECT_TARGET")
	if dir == "" {
		dir = filepath.Join("..", "yak")
	}
	var paths []string
	var size int64
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || filepath.Ext(path) != ".go" {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		size += info.Size()
		paths = append(paths, path)
		return nil
	})
	if err != nil {
		b.Fatal(err)
	}
	if len(paths) == 0 {
		b.Fatalf("no Go source under %s", dir)
	}
	b.SetBytes(size)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		builder := go2ssa.CreateBuilder()
		cache := builder.GetAntlrCache()
		for _, path := range paths {
			content, err := os.ReadFile(path)
			if err != nil {
				b.Fatal(err)
			}
			if _, err := builder.ParseAST(string(content), cache); err != nil {
				b.Fatalf("parse %s: %v", path, err)
			}
		}
	}
	b.ReportMetric(float64(len(paths)), "files/op")
}
