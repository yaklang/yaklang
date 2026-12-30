package planscan

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/yaklang/minirehs"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func benchmarkState(name string, profile SyntaxProfile, syntax SyntaxOptions, patterns ...string) *scanState {
	rules := make([]RuleSpec, len(patterns))
	for i, expr := range patterns {
		rules[i] = RuleSpec{ID: minirehs.PatternID(i), Role: RoleImport, DependencyOnly: true, Expr: expr}
	}
	rs := newRuleSet(name, profile, syntax, rules)
	return newScanState(rs, true)
}

func benchmarkScanSource(st *scanState, data []byte, stop *regexp.Regexp) ScanResult {
	if stop != nil {
		data = data[:ssa.HeaderScanLimit(data, stop)]
	}
	raw := st.scan(data)
	return st.scanSourceFromRaw(data, raw, false)
}

func TestBenchPayloadBuilders(t *testing.T) {
	for name, data := range map[string][]byte{
		"no-keywords":  noKeywordsPayload(),
		"imports":      importsPayload(),
		"mixed":        mixedPayload(),
		"block":        blockCommentPayload(),
		"go-header":    goHeaderPayload(false),
		"go-header-bc": goHeaderPayload(true),
	} {
		if len(data) == 0 {
			t.Fatalf("%s payload empty", name)
		}
	}
}

func noKeywordsPayload() []byte {
	return []byte(strings.Repeat("fn compute(value: usize) -> usize { value * 3 + 1 }\n", 20000))
}

func importsPayload() []byte {
	var sb strings.Builder
	for i := 0; i < 500; i++ {
		sb.WriteString("import com.example.module")
		sb.WriteString(string(rune('a' + i%26)))
		sb.WriteString(";\n")
	}
	sb.WriteString(strings.Repeat("// filler\n", 20000))
	return []byte(sb.String())
}

func mixedPayload() []byte {
	var sb strings.Builder
	for i := 0; i < 20000; i++ {
		sb.WriteString("val text = \"import com.fake.Ignored\"\n")
	}
	sb.WriteString("package com.example\n")
	return []byte(sb.String())
}

func blockCommentPayload() []byte {
	var sb strings.Builder
	sb.WriteString("/* header block\n")
	for i := 0; i < 20000; i++ {
		sb.WriteString(" * filler line in a very large block comment\n")
	}
	sb.WriteString(" */\n")
	for i := 0; i < 500; i++ {
		sb.WriteString("import com.example.module")
		sb.WriteString(string(rune('a' + i%26)))
		sb.WriteString(";\n")
	}
	return []byte(sb.String())
}

func goHeaderPayload(blockComment bool) []byte {
	var sb strings.Builder
	sb.WriteString("package main\n\n")
	if blockComment {
		sb.WriteString("/* block comment before declarations */\n")
	}
	sb.WriteString("import (\n\t\"fmt\"\n)\n\n")
	for i := 0; i < 20000; i++ {
		sb.WriteString("func compute(value int) int { return value*3 + 1 }\n")
	}
	return []byte(sb.String())
}

func runBenchmarkScan(b *testing.B, st *scanState, data []byte, stop *regexp.Regexp) {
	defer st.close()
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = benchmarkScanSource(st, data, stop)
	}
}

func BenchmarkPlanScanNoKeywordsLargeFile(b *testing.B) {
	st := benchmarkState("bench-rust", ProfileC, SyntaxOptions{RustRaw: true},
		`\buse[ \t]+[A-Za-z_][A-Za-z0-9_:]*`,
		`\bmod[ \t]+[A-Za-z_][A-Za-z0-9_]*`,
		`\binclude![ \t]*\([ \t]*"[^"]+"[ \t]*\)`,
	)
	runBenchmarkScan(b, st, noKeywordsPayload(), nil)
}

func BenchmarkPlanScanImportsLargeFile(b *testing.B) {
	st := benchmarkState("bench-java-imports", ProfileC, SyntaxOptions{},
		`(?m)^[ \t]*package[ \t]+[A-Za-z_][A-Za-z0-9_.]*[ \t]*;`,
		`(?m)^[ \t]*import[ \t]+(?:static[ \t]+)?[A-Za-z_][A-Za-z0-9_.]*(?:\.\*)?[ \t]*;`,
	)
	runBenchmarkScan(b, st, importsPayload(), nil)
}

func BenchmarkPlanScanMixedLargeFile(b *testing.B) {
	st := benchmarkState("bench-kotlin-mixed", ProfileC, SyntaxOptions{Nested: true, Triple: true},
		`(?m)^[ \t]*package[ \t]+[^\r\n;{]+`,
		`(?m)^[ \t]*import[ \t]+[^\r\n;]+`,
	)
	runBenchmarkScan(b, st, mixedPayload(), nil)
}

func BenchmarkPlanScanBlockCommentLargeFile(b *testing.B) {
	st := benchmarkState("bench-java-block", ProfileC, SyntaxOptions{},
		`(?m)^[ \t]*package[ \t]+[A-Za-z_][A-Za-z0-9_.]*[ \t]*;`,
		`(?m)^[ \t]*import[ \t]+(?:static[ \t]+)?[A-Za-z_][A-Za-z0-9_.]*(?:\.\*)?[ \t]*;`,
	)
	runBenchmarkScan(b, st, blockCommentPayload(), nil)
}

func BenchmarkPlanBatchProject(b *testing.B) {
	st := benchmarkState("bench-batch", ProfileC, SyntaxOptions{},
		`(?m)^[ \t]*package[ \t]+[A-Za-z_][A-Za-z0-9_.]*[ \t]*;`,
		`(?m)^[ \t]*import[ \t]+(?:static[ \t]+)?[A-Za-z_][A-Za-z0-9_.]*(?:\.\*)?[ \t]*;`,
	)
	defer st.close()
	files := make([]string, 200)
	sources := make([][]byte, len(files))
	for i := range files {
		files[i] = fmt.Sprintf("project/module%03d/File%03d.java", i%20, i)
		sources[i] = []byte(fmt.Sprintf("package com.example.mod%03d;\n\nimport com.example.base.Core;\nimport com.example.util.Helper;\n\npublic class File%03d { int x = %d; }\n", i%20, i, i))
	}
	byName := make(map[string][]byte, len(files))
	for i, name := range files {
		byName[name] = sources[i]
	}
	read := func(_ fi.FileSystem, file string) ([]byte, error) { return byName[file], nil }
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		st.scanBatch(nil, files, read, nil, false, func(string, ScanResult) {})
	}
}

func BenchmarkPlanScanGoHeaderStopLargeFile(b *testing.B) {
	st := benchmarkState("bench-go-header", ProfileC, SyntaxOptions{Backtick: true},
		`(?m)^[ \t]*package[ \t]+[A-Za-z_][A-Za-z0-9_]*`,
		`(?m)^[ \t]*import[ \t]+"[^"]+"`,
	)
	runBenchmarkScan(b, st, goHeaderPayload(false), regexp.MustCompile(`(?m)^(?:func|type|var|const)\b`))
}

func BenchmarkPlanScanGoHeaderStopWithBlockComment(b *testing.B) {
	st := benchmarkState("bench-go-header-bc", ProfileC, SyntaxOptions{Backtick: true},
		`(?m)^[ \t]*package[ \t]+[A-Za-z_][A-Za-z0-9_]*`,
		`(?m)^[ \t]*import[ \t]+"[^"]+"`,
	)
	runBenchmarkScan(b, st, goHeaderPayload(true), regexp.MustCompile(`(?m)^(?:func|type|var|const)\b`))
}
