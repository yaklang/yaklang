package preprocess

import (
	"fmt"
	"strings"
	"testing"
)

func BenchmarkExpandMacros(b *testing.B) {
	for _, depth := range []int{8, 32, 128} {
		base := NewMacroTables()
		for i := 0; i < depth; i++ {
			base.Object[fmt.Sprintf("STAGE_%d", i)] = fmt.Sprintf("STAGE_%d", i+1)
		}
		base.Object[fmt.Sprintf("STAGE_%d", depth)] = "value"
		base.Function["TAKE"] = FunctionMacro{Params: []string{"x"}, Body: "(x)"}
		for _, test := range []struct{ name, src string }{
			{"alias", "int n = STAGE_0;"},
			{"nested", strings.Repeat("TAKE(", depth) + "value" + strings.Repeat(")", depth)},
		} {
			b.Run(fmt.Sprintf("%s/%d", test.name, depth), func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					out, err := ExpandFunctionMacrosWithTables(test.src, base)
					if err != nil || !strings.Contains(out, "value") {
						b.Fatalf("%s: %v", out, err)
					}
				}
			})
		}
	}
}
