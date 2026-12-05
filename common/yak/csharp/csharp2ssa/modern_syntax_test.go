package csharp2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/antlr/v4"
	csharpparser "github.com/yaklang/yaklang/common/yak/csharp/parser"
)

func TestCSharpTargetTypedNewAndNegatedPatterns(t *testing.T) {
	tree, err := Frontend(`
class Example {
    class Item {
        public Item() {}
        public Item(int a, int b) {}
        public int Prop { get; set; }
    }
    Item empty = new();
    Item withArguments = new(1, 2);
    Item withInitializer = new() { Prop = 3 };
    bool Check(object value) {
        int not = 1;
        return not > 0 && value is not null && value is not Item;
    }
}
`)
	require.NoError(t, err)

	var negated []string
	var visit func(antlr.Tree)
	visit = func(node antlr.Tree) {
		if pattern, ok := node.(*csharpparser.Negated_patternContext); ok {
			negated = append(negated, pattern.GetText())
		}
		for _, child := range node.GetChildren() {
			visit(child)
		}
	}
	visit(tree)
	require.Equal(t, []string{"notnull", "notItem"}, negated)
}
