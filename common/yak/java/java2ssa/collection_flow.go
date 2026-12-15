package java2ssa

import (
	"strings"

	javaparser "github.com/yaklang/yaklang/common/yak/java/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Lists are positional and local to one basic block. Maps use SSA
// members, so writes to individual keys survive control-flow joins.
type javaLocalCollection struct {
	entries  *ssa.KnownMap
	elements []ssa.Value
}

func (y *singleFileBuilder) invalidateLocalCollections() {
	for id, collection := range y.localCollections {
		if collection.entries == nil {
			delete(y.localCollections, id)
		} else {
			// A call may change any entry, but cannot change the allocated
			// object's class. A later put can establish a new fact.
			collection.entries.Invalidate()
		}
	}
}

func (y *singleFileBuilder) EmitCall(call *ssa.Call) *ssa.Call {
	result := y.FunctionBuilder.EmitCall(call)
	y.bindForwardedResult(result)
	if len(y.localCollections) == 0 {
		return result
	}
	if result == nil {
		y.invalidateLocalCollections()
		return result
	}
	method, _ := result.GetValueById(result.Method)
	fn, known := ssa.ToFunction(method)
	for id, c := range y.localCollections {
		if c.entries == nil {
			delete(y.localCollections, id)
		}
	}
	for i, arg := range result.Args {
		if c := y.localCollections[arg]; c != nil {
			if known && len(fn.Blocks) > 0 && i < len(fn.Params) {
				param, _ := fn.GetValueById(fn.Params[i])
				if ssa.MapParameterUsesOnlySlots(param) {
					c.entries.AfterCall(y.FunctionBuilder, result)
					continue
				}
			}
			c.entries.Invalidate()
		}
	}
	return result
}

// Explicit imports and declarations take precedence over an on-demand
// import. Do not give user classes with a JDK name collection semantics.
func (y *singleFileBuilder) newLocalCollection(class *ssa.Blueprint, rawName string, formal bool) *javaLocalCollection {
	name, _, _ := strings.Cut(rawName, "<")
	if !strings.Contains(name, ".") {
		switch name {
		case "HashMap", "LinkedHashMap", "ArrayList", "LinkedList", "Map":
		default:
			return nil
		}
		if class == nil || class.Name != name {
			return nil
		}
		if _, declared := y.GetProgram().GetExportType(name); declared {
			return nil
		}
		if imported := y.fullTypeNameMap[name]; len(imported) > 0 {
			name = strings.Join(imported, ".")
		} else {
			for _, p := range y.allImportPkgSlice {
				if len(p) == 3 && p[0] == "java" && p[1] == "util" && p[2] == "*" {
					name = "java.util." + name
					break
				}
			}
		}
	}
	if formal {
		switch name {
		case "java.util.Map", "java.util.HashMap", "java.util.LinkedHashMap":
			entries := new(ssa.KnownMap)
			entries.Invalidate()
			return &javaLocalCollection{entries: entries}
		}
		return nil
	}
	switch name {
	case "java.util.HashMap", "java.util.LinkedHashMap":
		return &javaLocalCollection{entries: new(ssa.KnownMap)}
	case "java.util.ArrayList", "java.util.LinkedList":
		return &javaLocalCollection{}
	}
	return nil
}

func (y *singleFileBuilder) trackLocalCollection(value ssa.Value, collection *javaLocalCollection) {
	if value == nil || value.GetId() <= 0 || collection == nil {
		return
	}
	if y.collectionBlock != y.CurrentBlock {
		for id, c := range y.localCollections {
			if c.entries == nil {
				delete(y.localCollections, id)
			}
		}
	}
	if collection.entries != nil {
		collection.entries.Bind(value)
	}
	y.collectionBlock = y.CurrentBlock
	if y.localCollections == nil {
		y.localCollections = make(map[int64]*javaLocalCollection)
	}
	y.localCollections[value.GetId()] = collection
}

func (y *singleFileBuilder) localCollection(value ssa.Value) *javaLocalCollection {
	if value == nil || len(y.localCollections) == 0 {
		return nil
	}
	collection := y.localCollections[value.GetId()]
	if collection == nil || (collection.entries == nil && y.collectionBlock != y.CurrentBlock) {
		return nil
	}
	return collection
}

func (y *singleFileBuilder) applyCollectionCall(collection *javaLocalCollection, method string, args []ssa.Value, arguments javaparser.IArgumentsContext) (ssa.Value, bool) {
	if entries := collection.entries; entries != nil {
		return entries.Accessor(y.FunctionBuilder, method, args, true)
	}
	if len(args) == 0 {
		return nil, false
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
