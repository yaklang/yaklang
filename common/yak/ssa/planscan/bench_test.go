package planscan_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
)

type planscanFileSystem = fi.FileSystem

func benchmarkScanSource(b *testing.B, ruleSetName, source string) {
	byName := make(map[string]*planscan.RuleSet)
	for _, rs := range planscan.RuleSets() {
		byName[rs.Name()] = rs
	}
	rs, ok := byName[ruleSetName]
	require.Truef(b, ok, "missing RuleSet %q", ruleSetName)
	session, err := planscan.OpenSession(rs, rs.Allowed(true))
	require.NoError(b, err)
	defer session.Close()
	data := []byte(source)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := session.ScanSource(data, planscan.CommentFamilyC, planscan.MaskConfig{}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPlanScanNoKeywordsLargeFile(b *testing.B) {
	source := strings.Repeat("fn compute(value: usize) -> usize { value * 3 + 1 }\n", 20000)
	benchmarkScanSource(b, "rust", source)
}

func BenchmarkPlanScanImportsLargeFile(b *testing.B) {
	var sb strings.Builder
	for i := 0; i < 500; i++ {
		sb.WriteString("import com.example.module")
		sb.WriteString(string(rune('a' + i%26)))
		sb.WriteString(";\n")
	}
	source := sb.String() + strings.Repeat("// filler\n", 20000)
	benchmarkScanSource(b, "java", source)
}

func BenchmarkPlanScanMixedLargeFile(b *testing.B) {
	var sb strings.Builder
	for i := 0; i < 20000; i++ {
		sb.WriteString("val text = \"import com.fake.Ignored\"\n")
	}
	sb.WriteString("package com.example\n")
	benchmarkScanSource(b, "kotlin", sb.String())
}

func findRuleSet(b *testing.B, name string) *planscan.RuleSet {
	b.Helper()
	for _, rs := range planscan.RuleSets() {
		if rs.Name() == name {
			return rs
		}
	}
	b.Fatalf("missing RuleSet %q", name)
	return nil
}

func BenchmarkPlanScanBatchProject(b *testing.B) {
	var files []string
	byName := make([]string, 0, 201)
	for i := 0; i < 200; i++ {
		name := fmt.Sprintf("project/module%03d/File%03d.java", i%20, i)
		files = append(files, name)
		byName = append(byName, name)
	}
	sources := make([][]byte, len(files))
	for i := range files {
		sources[i] = []byte(fmt.Sprintf("package com.example.mod%03d;\n\nimport com.example.base.Core;\nimport com.example.util.Helper;\n\npublic class File%03d { int x = %d; }\n", i%20, i, i))
	}
	rs := findRuleSet(b, "java")
	session, err := planscan.OpenSession(rs, rs.Allowed(true))
	require.NoError(b, err)
	defer session.Close()
	var totalBytes int64
	for _, s := range sources {
		totalBytes += int64(len(s))
	}
	b.SetBytes(totalBytes / int64(len(sources)))
	b.ReportAllocs()
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		err := session.ScanBatchFiles(nil, files, func(_ planscanFileSystem, file string) ([]byte, error) {
			for i, name := range byName {
				if name == file {
					return sources[i], nil
				}
			}
			return nil, fmt.Errorf("missing file %s", file)
		}, func(string, planscan.ScanResult) error { return nil })
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPlanScanBlockCommentLargeFile(b *testing.B) {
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
	benchmarkScanSource(b, "java", sb.String())
}

func BenchmarkPlanScanGoHeaderStopLargeFile(b *testing.B) {
	rs := findRuleSet(b, "go")
	var sb strings.Builder
	sb.WriteString("package main\n\nimport (\n\t\"fmt\"\n)\n\n")
	for i := 0; i < 20000; i++ {
		sb.WriteString("func compute(value int) int { return value*3 + 1 }\n")
	}
	data := []byte(sb.String())
	stop := regexp.MustCompile(`(?m)^(?:func|type|var|const)\b`)
	session, err := planscan.OpenSession(rs, rs.Allowed(true))
	require.NoError(b, err)
	defer session.Close()
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := session.ScanSourceWithOptions(data, planscan.ScanSourceOptions{HeaderStopRe: stop}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPlanScanGoHeaderStopWithBlockComment(b *testing.B) {
	rs := findRuleSet(b, "go")
	var sb strings.Builder
	sb.WriteString("package main\n\n/* block comment before declarations */\nimport (\n\t\"fmt\"\n)\n\n")
	for i := 0; i < 20000; i++ {
		sb.WriteString("func compute(value int) int { return value*3 + 1 }\n")
	}
	data := []byte(sb.String())
	stop := regexp.MustCompile(`(?m)^(?:func|type|var|const)\b`)
	session, err := planscan.OpenSession(rs, rs.Allowed(true))
	require.NoError(b, err)
	defer session.Close()
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := session.ScanSourceWithOptions(data, planscan.ScanSourceOptions{HeaderStopRe: stop}); err != nil {
			b.Fatal(err)
		}
	}
}
