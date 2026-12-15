package php2ssa

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPHPDocumentBoundaries(t *testing.T) {
	for _, src := range []string{
		"<?php $s=<<<AAAA\nAAAAnot\nAAAA;\n",
		"<?php $s=<<<TXT\r\n\ttext\r\n\tTXT;\r\n",
		"<?php $s=<<<'ABC'\n${<<<ABC\nABC;\n",
		"<?php $s=<<<Outer\n${<<<Inner\nx\nInner\n}\nOuter;",
	} {
		ast, err := Frontend(src + "print(42);")
		require.NoError(t, err, src)
		require.Contains(t, ast.GetText(), "print(42)")
	}
	ast, err := Frontend("<?php print(7);__halt_compiler /* tail */ ();print(42);" + string([]byte{0, 1, 2}))
	require.NoError(t, err)
	require.Contains(t, ast.GetText(), "print(7)")
	require.NotContains(t, ast.GetText(), "print(42)")
	for _, src := range []string{
		"<?php $s=<<<TXT\nTXTlong;\n",
		"<?php $s=<<<TXT\n  text TXT;\n",
		"<?php $s=<<<'TXT'\n$x\ntxt;\n",
		"<?php $s=<<<TXT\n{$x\nTXT;\n",
		"<?php __halt_compiler( ;bad+;",
		"<?php $s=<<<T\n x\n  T;echo $s;",
		"<?php $s=<<<T\n \tx\n \tT;echo $s;",
		"<?php $s=<<<S\n\t\tx\n  S;echo $s;",
		"<?php $s=<<<S\n\\u{110000}\nS;echo $s;",
		"<?php $s=<<<T\n  a\n\t\n  b\n  T;echo $s;",

		"<?php function f(){__halt_compiler();bad+;}",
		"<?php $x='__halt_compiler();';bad+;",
	} {
		_, err := Frontend(src)
		require.Error(t, err, src)
	}
}

func BenchmarkPHPDocumentLines(b *testing.B) {
	for _, n := range []int{512, 8192, 65536} {
		src := "<?php $s=<<<END\n" + strings.Repeat("a", n) + "\nEND;\n"
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			cache := CreateBuilder().GetAntlrCache()
			defer cache.Clear()
			if _, err := Frontend(src, cache); err != nil {
				b.Fatal(err)
			}
			b.SetBytes(int64(len(src)))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := Frontend(src, cache); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
