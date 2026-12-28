package planscan_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
)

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
		if _, _, err := session.ScanSource(data, planscan.CommentFamilyC, planscan.MaskConfig{}); err != nil {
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
