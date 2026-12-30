package java2ssa

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
)

func TestTemplateLookupKeepsAmbiguousNames(t *testing.T) {
	const path = "src/main/resources/templates/"
	units := []*ssa.CompileUnit{
		{Key: "java:app", Files: []string{"App.java"}},
		{Key: "first", Files: []string{path + "first/view.html"}},
		{Key: "second", Files: []string{path + "second/view.ftl"}},
		{Key: "report", Files: []string{path + "other/report.jsp"}},
		{Key: "compound", Files: []string{path + "card.html.ftl"}},
		{Key: "dotted", Files: []string{path + "info.old.html"}},
		{Key: "multiple", Files: []string{path + "multiple.jsp"}},
		{Key: "multiple-html", Files: []string{path + "multiple.html"}},
	}
	for _, tc := range []struct{ literal, want string }{
		{"view", ""},
		{"view.ftl", "second"},
		{"first/view", "first"},
		{"/second/view.ftl?mode=print", "second"},
		{`first\\view.html#anchor`, "first"},
		{"first/../second/view", "second"},
		{"report", "report"},
		{"multiple", "multiple"},
		{"card", "compound"},
		{"card.html", "compound"},
		{"info.old", "dotted"},
		{"info.old.html/.", "dotted"},
		{"ordinary string", ""},
	} {
		t.Run(tc.literal, func(t *testing.T) {
			fs := filesys.NewVirtualFs()
			fs.AddFile("App.java", "class App {}")
			facts := map[string]*planscan.FileFacts{
				ssa.NormalizeUnitPath(fs, "App.java"): {
					File: "App.java",
					Extra: &javaPlannerExtra{
						TemplateLiterals: []string{javaUnquoteLight(tc.literal)},
					},
				},
			}
			edges := javaResolveExtra(fs, units, facts, planscan.PlanIndex{})
			if tc.want == "" {
				require.Empty(t, edges)
				return
			}
			require.ElementsMatch(t, []ssa.UnitRef{
				{From: "java:app", To: tc.want, Kind: "template", Raw: javaUnquoteLight(tc.literal)},
				{From: tc.want, To: "java:app", Kind: "template-owner", Raw: javaUnquoteLight(tc.literal)},
			}, edges)
		})
	}
}

func BenchmarkJavaTemplateDependencies(b *testing.B) {
	var src strings.Builder
	src.WriteString("package app; class App {\n")
	for i := 0; i < 128; i++ {
		fmt.Fprintf(&src, "String word%d = \"ordinary value %d\";\n", i, i)
	}
	src.WriteString("String view = \"app/main\";\n}")
	fs := filesys.NewVirtualFs()
	fs.AddFile("App.java", "class App {}")
	facts := map[string]*planscan.FileFacts{
		ssa.NormalizeUnitPath(fs, "App.java"): {
			File:  "App.java",
			Extra: &javaPlannerExtra{TemplateLiterals: []string{"app/main"}},
		},
	}
	units := []*ssa.CompileUnit{
		{Key: "java:app", Files: []string{"App.java"}},
		{Key: "template", Files: []string{"src/main/resources/templates/app/main.html"}},
	}
	for _, n := range []int{1, 2} {
		b.Run(fmt.Sprintf("templates=%d", n-1), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				edges := javaResolveExtra(fs, units[:n], facts, planscan.PlanIndex{})
				if len(edges) != 2*(n-1) {
					b.Fatalf("lost template edge: %v", edges)
				}
			}
		})
	}
}
