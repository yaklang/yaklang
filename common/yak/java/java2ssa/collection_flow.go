package java2ssa

import (
	"strings"

	javaparser "github.com/yaklang/yaklang/common/yak/java/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// javaLocalCollection models a freshly allocated collection within one basic
// block. Map facts describe individual last writes. A list additionally
// needs its size and order to resolve an index.
type javaLocalCollection struct {
	entries  map[string]ssa.Value
	elements []ssa.Value
}

func (y *singleFileBuilder) invalidateLocalCollections() {
	for id, collection := range y.localCollections {
		if collection.entries == nil || y.collectionBlock != y.CurrentBlock {
			delete(y.localCollections, id)
		} else {
			// A call may change any entry, but cannot change the allocated
			// object's class. A later put can establish a new fact.
			clear(collection.entries)
		}
	}
}

func (y *singleFileBuilder) EmitCall(call *ssa.Call) *ssa.Call {
	y.invalidateLocalCollections()
	return y.FunctionBuilder.EmitCall(call)
}

func (y *singleFileBuilder) trackLocalCollection(value ssa.Value, rawName string) {
	if value == nil || value.GetId() <= 0 {
		return
	}
	name, _, _ := strings.Cut(rawName, "<")
	if imported := y.fullTypeNameMap[name]; len(imported) > 0 {
		name = strings.Join(imported, ".")
	}
	var collection *javaLocalCollection
	switch name {
	case "java.util.HashMap", "java.util.LinkedHashMap":
		collection = &javaLocalCollection{entries: make(map[string]ssa.Value)}
	case "java.util.ArrayList", "java.util.LinkedList":
		collection = &javaLocalCollection{}
	default:
		return
	}
	y.collectionBlock = y.CurrentBlock
	if y.localCollections == nil {
		y.localCollections = make(map[int64]*javaLocalCollection)
	}
	y.localCollections[value.GetId()] = collection
}

func (y *singleFileBuilder) localCollection(value ssa.Value) *javaLocalCollection {
	if len(y.localCollections) == 0 || y.collectionBlock != y.CurrentBlock {
		return nil
	}
	return y.localCollections[value.GetId()]
}

func (y *singleFileBuilder) applyCollectionCall(collection *javaLocalCollection, method string, args []ssa.Value, arguments javaparser.IArgumentsContext) (ssa.Value, bool) {
	if len(args) == 0 {
		return nil, false
	}
	if collection.entries != nil {
		key, known := ssa.ReachingConstant(args[0])
		if !known || !key.IsString() {
			return nil, false
		}
		text := key.VarString()
		switch {
		case method == "put" && len(args) == 2:
			old := collection.entries[text]
			collection.entries[text] = args[1]
			return old, true
		case method == "get" && len(args) == 1:
			return collection.entries[text], true
		case method == "remove" && len(args) == 1:
			old := collection.entries[text]
			delete(collection.entries, text)
			return old, true
		default:
			return nil, false
		}
	}
	if method == "add" && len(args) == 1 {
		collection.elements = append(collection.elements, args[0])
		return nil, true
	}
	index, known := ssa.ReachingConstant(args[0])
	if !known {
		return nil, false
	}
	position, integral := index.GetRawValue().(int)
	if !integral || position < 0 || position > len(collection.elements) {
		return nil, false
	}
	if method == "add" && len(args) == 2 {
		collection.elements = append(collection.elements, nil)
		copy(collection.elements[position+1:], collection.elements[position:])
		collection.elements[position] = args[1]
		return nil, true
	}
	if position == len(collection.elements) {
		return nil, false
	}
	value := collection.elements[position]
	switch {
	case method == "get" && len(args) == 1:
		return value, true
	case method == "set" && len(args) == 2:
		collection.elements[position] = args[1]
		return value, true
	case method == "remove" && len(args) == 1:
		// Autoboxing can give an Integer variable the same reaching SSA
		// constant as an int. An integer literal selects remove(int).
		expr := arguments.ExpressionList().Expression(0)
		primary, ok := expr.(*javaparser.PrimaryExpressionContext)
		if !ok || primary.Primary().Literal() == nil || primary.Primary().Literal().IntegerLiteral() == nil {
			return nil, false
		}
		collection.elements = append(collection.elements[:position], collection.elements[position+1:]...)
		return value, true
	default:
		return nil, false
	}
}
