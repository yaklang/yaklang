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

func TestCSharpNullableArrayAndNestedGenericShift(t *testing.T) {
	tree, err := Frontend(`namespace Samples;
internal struct Point { public int X; }
internal class Buffer<T> {
    private T[]? storage;
    private T?[,] nullableCells;
    private Point[] points;
    public Wrap<Wrap<Wrap<T>>> Nested;
    public int Mix(int n) {
        n >>>= 2;
        return n ^ (n >>> 3);
    }
}
`)
	require.NoError(t, err)
	require.Contains(t, tree.GetText(), "T[]?storage")
	require.Contains(t, tree.GetText(), "T?[,]nullableCells")
	require.Contains(t, tree.GetText(), "Wrap<Wrap<Wrap<T>>>Nested")
	require.Contains(t, tree.GetText(), "n>>>=2")
	_, err = Frontend("class Buffer { int Mix(int n) { return n >>> ; } }")
	require.Error(t, err)
}
