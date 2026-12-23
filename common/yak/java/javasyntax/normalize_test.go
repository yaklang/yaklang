package javasyntax

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeDecompiledForms(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"null.null = null + null;", "__yak_decompiled_null__.__yak_decompiled_null__ = __yak_decompiled_null__ + null;"},
		{"if (value != null) return notnull.x + nulls;", "if (value != null) return notnull.x + nulls;"},
		{"call( ( ) )", "call(__yak_decompiled_placeholder__)"},
		{"f(1, (), x)", "f(1, __yak_decompiled_placeholder__, x)"},
		{"} null)", "}, null)"},
		{"} (Tree.Node) x", "}, (Tree.Node) x"},
		{"} this.x", "}, this.x"},
		{"} new X()", "}, new X()"},
		{"} (a,b) -> c", "}, (a,b) -> c"},
		{"return null == getId();", "return null == getId();"},
		{"if (null==value) null=null.x;", "if (null==value) __yak_decompiled_null__=__yak_decompiled_null__.x;"},
		{"null=1; null.x; null + 2;", "__yak_decompiled_null__=1; __yak_decompiled_null__.x; __yak_decompiled_null__ + 2;"},
		{" Foo.this = Foo.this;", " this.this$0 = this$0;"},
		{"  int t = x, u = x = 7;", "  x = 7;"},
		{"int t = x, u = y = 7;", "int t = x, u = y = 7;"},
		{"class Outer { class Inner { Object x = Outer.this; } }", "class Outer { class Inner { Object x = Outer.this; } }"},
	} {
		require.Equal(t, tc.want, NormalizeDecompiledJava(tc.src), tc.src)
	}
}

func BenchmarkNormalizeJavaSource(b *testing.B) {
	src := strings.Repeat("  void check(Object x, int count) { if (x != null) { update(x, count); } }\n", 64)
	b.SetBytes(int64(len(src)))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if NormalizeDecompiledJava(src) != src {
			b.Fatal("plain Java was rewritten")
		}
	}
}
