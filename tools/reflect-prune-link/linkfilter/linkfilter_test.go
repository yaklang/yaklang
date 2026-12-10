package linkfilter

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type stubSym struct {
	name string
	pkg  string
}

type stubLoader map[uint32]stubSym

func (s stubLoader) SymName(sym uint32) string { return s[sym].name }
func (s stubLoader) SymPkg(sym uint32) string  { return s[sym].pkg }

func (s stubLoader) add(sym uint32, name, pkg string) {
	s[sym] = stubSym{name: name, pkg: pkg}
}

func TestStripGenericArgs(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{
			in:   "type:github.com/yaklang/yaklang/common/utils/omap.OrderedMap[go.shape.string,*github.com/yaklang/yaklang/common/yak/ssa.Function]",
			want: "type:github.com/yaklang/yaklang/common/utils/omap.OrderedMap",
		},
		{
			in:   "a.(*B[c,d[E[F]]]).G",
			want: "a.(*B).G",
		},
		{
			in:   "plain.Type",
			want: "plain.Type",
		},
	}
	for _, tc := range cases {
		if got := stripGenericArgs(tc.in); got != tc.want {
			t.Errorf("stripGenericArgs(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestYakReflectPruneMatch(t *testing.T) {
	ldr := stubLoader{}
	ldr.add(1, "type:github.com/yaklang/yaklang/common/utils/omap.OrderedMap[go.shape.string,*github.com/yaklang/yaklang/common/yak/ssa.Function]", "github.com/yaklang/yaklang/common/utils/omap")
	ldr.add(2, "type:*github.com/yaklang/yaklang/common/yak/php/parser.Foo", "github.com/yaklang/yaklang/common/yak/php/parser")
	ldr.add(3, "type:*github.com/yaklang/yaklang/common/yak/ssaapi.Program", "github.com/yaklang/yaklang/common/yak/ssaapi")
	ldr.add(4, "type:*github.com/yaklang/yaklang/common/yak/ssa.Function", "github.com/yaklang/yaklang/common/yak/ssa")
	ldr.add(5, "type:github.com/yaklang/yaklang/common/yak/yaklib.Kept", "github.com/yaklang/yaklang/common/yak/yaklib")

	t.Run("exclude patterns and keep guards", func(t *testing.T) {
		t.Setenv("YAK_REFLECT_PRUNE_EXCLUDE", "/parser.,common/yak/ssa.,!common/yak/ssaapi.")
		t.Setenv("YAK_REFLECT_PRUNE_EXCLUDE_FILE", "")
		f := LoadYakReflectPruneFilter()
		if f == nil {
			t.Fatal("filter is nil")
		}
		if YakReflectPruneMatch(f, ldr, 1) {
			t.Error("generic type args referencing an excluded package must not trigger pruning")
		}
		if !YakReflectPruneMatch(f, ldr, 2) {
			t.Error("parser symbol must be pruned")
		}
		if YakReflectPruneMatch(f, ldr, 3) {
			t.Error("keep guard (!common/yak/ssaapi.) must protect ssaapi")
		}
		if !YakReflectPruneMatch(f, ldr, 4) {
			t.Error("excluded ssa package must be pruned")
		}
		if YakReflectPruneMatch(f, ldr, 5) {
			t.Error("unrelated package must not be pruned")
		}
	})

	t.Run("ALL mode prunes everything except explicit guards", func(t *testing.T) {
		t.Setenv("YAK_REFLECT_PRUNE_EXCLUDE", "ALL,!common/yak/ssaapi.")
		t.Setenv("YAK_REFLECT_PRUNE_EXCLUDE_FILE", "")
		f := LoadYakReflectPruneFilter()
		if f == nil {
			t.Fatal("filter is nil")
		}
		if !YakReflectPruneMatch(f, ldr, 1) || !YakReflectPruneMatch(f, ldr, 5) {
			t.Error("ALL mode must prune unguarded symbols")
		}
		if YakReflectPruneMatch(f, ldr, 3) {
			t.Error("ALL mode must still honor '!' keep guards")
		}
	})

	t.Run("empty env disables pruning", func(t *testing.T) {
		t.Setenv("YAK_REFLECT_PRUNE_EXCLUDE", "")
		t.Setenv("YAK_REFLECT_PRUNE_EXCLUDE_FILE", "")
		if f := LoadYakReflectPruneFilter(); f != nil {
			t.Fatalf("expected nil filter, got %+v", f)
		}
	})
}

func TestLoadExcludeFileAndFinishReport(t *testing.T) {
	dir := t.TempDir()
	excludeFile := filepath.Join(dir, "exclude.txt")
	if err := os.WriteFile(excludeFile, []byte("# comment\n/parser.\n!common/bin-parser\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	reportPath := filepath.Join(dir, "report.json")
	t.Setenv("YAK_REFLECT_PRUNE_EXCLUDE", "")
	t.Setenv("YAK_REFLECT_PRUNE_EXCLUDE_FILE", excludeFile)
	t.Setenv("YAK_REFLECT_PRUNE_REPORT", reportPath)

	f := LoadYakReflectPruneFilter()
	if f == nil {
		t.Fatal("filter from exclude file is nil")
	}
	f.finish(3, map[string]int{
		"example.com/b": 1,
		"example.com/a": 2,
	})

	raw, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	var report struct {
		Mode            string         `json:"mode"`
		ExcludePatterns int            `json:"exclude_patterns"`
		AllowPatterns   int            `json:"allow_patterns"`
		TotalPruned     int            `json:"total_pruned"`
		PrunedByPackage map[string]int `json:"pruned_by_package"`
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatalf("unmarshal report %q: %v", raw, err)
	}
	if report.Mode != "exclude" || report.ExcludePatterns != 1 || report.AllowPatterns != 1 || report.TotalPruned != 3 {
		t.Fatalf("unexpected report: %+v", report)
	}
	if report.PrunedByPackage["example.com/a"] != 2 || report.PrunedByPackage["example.com/b"] != 1 {
		t.Fatalf("unexpected pruned_by_package: %+v", report.PrunedByPackage)
	}
}
