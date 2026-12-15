package jvm_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestJavaCastMetadata(t *testing.T) {
	for _, tc := range []struct{ name, first, second string }{
		{"argument", "observe((Row)input);", ""},
		{"local", "Object a = ((Row) input); observe(a);", ""},
		{"subsequent", "observe((Row)input);", "Row v = items.next(); another(v);"},
		{"nested", "Row v = ((Rows) input).next(); observe(v);", ""},
		{"uncast", "Row v = items.next(); observe(v);", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := fmt.Sprintf(`package p;
class Row {int amount;}
class Rows implements java.util.Iterator<Row> {
 public boolean hasNext(){return false;}
 public Row next(){return null;}
}
class Main {
 static void observe(Object x){}
 static void another(Object y){}
 void visit(Object input,java.util.Iterator<Row> items) { %s %s }
}`, tc.first, tc.second)
			flow.WithProgram(t, ssaconfig.JAVA, func(t *testing.T, opts ...ssaconfig.Option) (*ssaapi.Program, error) {
				return ssaapi.Parse(src, opts...)
			}, func(t *testing.T, p *ssaapi.Program) {
				for _, q := range []string{"observe", "another"} {
					if q == "another" && tc.second == "" {
						continue
					}
					r, err := p.SyntaxFlowWithError(q + "(* as $arg)")
					require.NoError(t, err)
					require.Empty(t, r.GetErrors())
					require.False(t, r.IsIncomplete())
					args := r.GetValues("arg")
					require.Len(t, args, 1)
					arg, ok := args[0].GetSSAInst().(ssa.Typed)
					require.True(t, ok)
					v := arg.GetType()
					bp, ok := ssa.ToBluePrintType(v)
					require.True(t, ok)
					require.Equal(t, "Row", bp.Name)
					require.NotContains(t, v.GetFullTypeNames(), "__castType__")
				}
			})
		})
	}
}
