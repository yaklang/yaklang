package scala2ssa

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Only concrete constructors give enough information to reject an
// extractor. A parameter of type Seq may have any implementation.
type valueShape struct {
	name  string
	empty bool
}

func (b *singleFileBuilder) recordShape(v ssa.Value, name string, empty bool) {
	if v == nil || name == "" {
		return
	}
	if b.shapes == nil {
		b.shapes = make(map[int64]valueShape)
	}
	b.shapes[v.GetId()] = valueShape{name, empty}
}

func primitiveName(name string) string {
	switch name {
	case "Int", "Long", "Byte", "Short", "Float", "Double", "Boolean", "Char", "String":
		return name
	}
	return ""
}

func (b *singleFileBuilder) shape(v ssa.Value) valueShape {
	if v == nil {
		return valueShape{}
	}
	if shape, ok := b.shapes[v.GetId()]; ok {
		return shape
	}
	if ssa.UnresolvedPath(v, "Nil") {
		return valueShape{"List", true}
	}
	if typ := v.GetType(); typ != nil && typ.GetTypeKind() == ssa.TupleTypeKind {
		return valueShape{name: "Tuple"}
	}
	return valueShape{}
}

func scalaSequence(name string) string {
	switch name {
	case "List", "Vector", "Seq", "Array", "IndexedSeq":
		return name
	}
	return ""
}

func sequenceCompanion(v ssa.Value) string {
	if v == nil || v.GetOpcode() != ssa.SSAOpcodeUndefined {
		return ""
	}
	if !v.IsMember() {
		if name := scalaSequence(v.GetName()); name != "" && ssa.UnresolvedPath(v, name) {
			return name
		}
		return ""
	}
	pair, ok := ssa.GetLatestObjectKeyPair(v)
	if !ok {
		return ""
	}
	key, ok := ssa.ToConstInst(pair.Key)
	if !ok || !key.IsString() {
		return ""
	}
	name := scalaSequence(key.VarString())
	if name == "" {
		return ""
	}
	if ssa.UnresolvedPath(pair.Object, "scala") ||
		name != "Array" && (ssa.UnresolvedPath(pair.Object, "scala", "collection", "immutable") || ssa.UnresolvedPath(pair.Object, "collection", "immutable")) {
		return name
	}
	return ""
}

func (b *singleFileBuilder) bindSequence(v ssa.Value, name string, elements []ssa.Value) {
	if v == nil {
		return
	}
	switch name {
	case "Seq":
		name = "List"
	case "IndexedSeq":
		name = "Vector"
	}
	b.recordShape(v, name, len(elements) == 0)
	if len(elements) == 0 {
		v.SetType(ssa.NewSliceType(ssa.CreateAnyType()))
		return
	}
	b.indexed.Bind(b.FunctionBuilder, v, elements, true)
}

func (b *singleFileBuilder) sequenceLength(v ssa.Value) (int, bool) {
	if b.shape(v).empty {
		return 0, true
	}
	return b.indexed.Length(v)
}

func sequenceMismatch(actual, pattern string) bool {
	if actual == "" || actual == pattern {
		return false
	}
	switch pattern {
	case "Seq":
		return actual != "List" && actual != "Vector" && actual != "IndexedSeq"
	case "IndexedSeq":
		return actual != "Vector"
	}
	return true
}

func extractorName(name string) string {
	name = strings.TrimPrefix(name, "scala.")
	return strings.TrimPrefix(name, "collection.immutable.")
}
