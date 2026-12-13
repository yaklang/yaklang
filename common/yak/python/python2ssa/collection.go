package python2ssa

import (
	"strconv"
	"strings"

	pythonparser "github.com/yaklang/yaklang/common/yak/python/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func listLengthName(v ssa.Value) string {
	return "$python.list.len." + strconv.FormatInt(v.GetId(), 10)
}

// A star target receives a fresh, mutable list even when the input was
// a tuple or string. Track its length without fixing an element type.
func (b *singleFileBuilder) starredList(items []ssa.Value) ssa.Value {
	list := b.buildSliceValueFromValues(items)
	b.AssignVariable(b.CreateVariableForce(listLengthName(list)), b.EmitConstInst(int64(len(items))))
	return list
}

func (b *singleFileBuilder) pythonList(items []ssa.Value) ssa.Value {
	list := b.starredList(items)
	if len(items) > 0 {
		numeric := true
		for _, v := range items {
			if v.GetType() == nil || v.GetType().GetTypeKind() != ssa.NumberTypeKind {
				numeric = false
				break
			}
		}
		if numeric {
			list.SetType(ssa.NewSliceType(ssa.CreateNumberType()))
		}
	}
	return list
}

func constantInt(v ssa.Value) (int64, bool) {
	if c, ok := ssa.ReachingConstant(v); ok {
		return c.Int64()
	}
	return 0, false
}

func (b *singleFileBuilder) literalIndex(obj, index ssa.Value) ssa.Value {
	i, ok := constantInt(index)
	if !ok {
		return nil
	}
	if text, ok := constStringValue(obj); ok {
		runes := []rune(text)
		if i < 0 {
			i += int64(len(runes))
		}
		if i >= 0 && i < int64(len(runes)) {
			return b.EmitConstInst(string(runes[i]))
		}
	}
	return nil
}

// Negative sequence offsets count from the current end, including mutations
// performed through aliases. A negative mapping key is an ordinary key.
func (b *singleFileBuilder) sequenceIndex(obj, index ssa.Value) ssa.Value {
	i, known := constantInt(index)
	if !known || i >= 0 || obj.GetType() == nil || obj.GetType().GetTypeKind() != ssa.SliceTypeKind {
		return index
	}
	size := b.PeekValueInThisFunction(listLengthName(obj))
	if size == nil {
		if seq, ok := ssa.ToMake(obj); ok && seq.Len > 0 {
			size, _ = seq.GetValueById(seq.Len)
		}
	}
	if n, ok := constantInt(size); ok && i >= -n {
		return b.EmitConstInst(n + i)
	}
	return index
}

func (b *singleFileBuilder) readPythonSubscript(obj, index ssa.Value) ssa.Value {
	index = b.sequenceIndex(obj, index)
	obj = b.ensureDynamicObjectType(obj)
	value := b.ReadMemberCallValue(obj, index)
	if missing, ok := ssa.ToUndefined(value); ok && (missing.Kind == ssa.UndefinedMemberValid || missing.Kind == ssa.UndefinedMemberInValid) {
		size := b.PeekValueInThisFunction(listLengthName(obj))
		if _, known := constantInt(size); size != nil && !known {
			return b.EmitCall(b.NewCall(b.newDynamicPlaceholder("operator.getitem"), []ssa.Value{obj, index, size}))
		}
	}
	return b.ensureDynamicValueType(value)
}

func (b *singleFileBuilder) invalidateListFacts(obj, effect ssa.Value, firstAffected int64) {
	name := listLengthName(obj)
	size := b.PeekValueInThisFunction(name)
	if size == nil {
		return
	}

	// Keep the mutation and the previous element values as origins while
	// replacing the precise mappings from indices to elements.
	var keys []ssa.Value
	origins := []ssa.Value{effect}
	if _, known := constantInt(size); !known {
		origins = append(origins, size)
	}
	for _, pair := range ssa.GetLastWinsMemberPairs(obj) {
		if i, known := constantInt(pair.Key); known && i >= 0 && i < firstAffected {
			continue
		}
		keys = append(keys, pair.Key)
		origins = append(origins, b.ReadMemberCallValue(obj, pair.Key))
	}
	items := b.EmitCall(b.NewCall(b.newDynamicPlaceholder("list.items"), origins))
	for _, key := range keys {
		b.AssignVariable(b.CreateMemberCallVariable(obj, key), items)
	}
	length := b.EmitCall(b.NewCall(b.newDynamicPlaceholder("list.length"), []ssa.Value{obj, items}))
	length.SetType(ssa.CreateNumberType())
	b.AssignVariable(b.CreateVariable(name), length)
}

func isListMutator(method string) bool {
	switch method {
	case "append", "pop", "extend", "insert", "clear", "remove", "reverse", "sort",
		"__init__", "__setitem__", "__delitem__", "__iadd__", "__imul__":
		return true
	}
	return false
}

func (b *singleFileBuilder) builtinListMutation(obj ssa.Value, method string, call *pythonparser.ArgumentsContext) ssa.Value {
	name := listLengthName(obj)
	actual := b.callArguments(call.Arglist())
	args := actual.values()
	fallback := func() ssa.Value {
		return b.EmitCall(b.NewCall(b.newDynamicPlaceholder("list."+method), append([]ssa.Value{obj}, args...)))
	}
	size := b.PeekValueInThisFunction(name)
	n, known := constantInt(size)
	onePositional := len(actual) == 1 && actual[0].name == "" && actual[0].unpacked == ""
	if method == "append" && known && onePositional {
		b.AssignVariable(b.CreateMemberCallVariable(obj, size), args[0])
		b.AssignVariable(b.CreateVariable(name), b.EmitConstInst(n+1))
		return b.EmitConstInstNil()
	}
	var firstAffected int64
	if method == "pop" && known && n > 0 && (len(args) == 0 || onePositional) {
		idx := n - 1
		if len(args) == 1 {
			idx, known = constantInt(args[0])
			if idx < 0 {
				idx += n
			}
		}
		if known && idx >= 0 && idx < n {
			const maxShifts = 256
			firstAffected = idx
			if n-1-idx <= maxShifts {
				// Bound the number of shifts. A 257-element pop at index zero
				// still needs only 256 shifts, and large tail pops need fewer.
				if n > maxShifts {
					fallback()
				}
				ret := b.ReadMemberCallValue(obj, b.EmitConstInst(idx))
				for i := idx; i+1 < n; i++ {
					next := b.ReadMemberCallValue(obj, b.EmitConstInst(i+1))
					b.AssignVariable(b.CreateMemberCallVariable(obj, b.EmitConstInst(i)), next)
				}
				deleted := b.EmitUndefined("deleted list item")
				deleted.Kind = ssa.UndefinedDeletedMember
				b.AssignVariable(b.CreateMemberCallVariable(obj, b.EmitConstInst(n-1)), deleted)
				b.AssignVariable(b.CreateVariable(name), b.EmitConstInst(n-1))
				return ret
			}
		}
	}
	effect := fallback()
	b.invalidateListFacts(obj, effect, firstAffected)
	return effect
}

// visitPythonSlice normalizes the bounds once for both strings and sequences.
// The default stop for a negative step is before index zero. An explicit -1
// instead denotes the last element. Do not visit any items on dynamic bounds.
func visitPythonSlice(bounds [3]ssa.Value, size int, visit func(int)) bool {
	read := func(v ssa.Value, def int64, index bool) (int64, bool) {
		if v == nil {
			return def, true
		}
		c, ok := ssa.ReachingConstant(v)
		if !ok {
			return 0, false
		}
		if c.GetRawValue() == nil {
			return def, true
		}
		i, known := pythonInteger(c)
		if index && i < 0 {
			i += int64(size)
		}
		return i, known
	}
	step, ok := read(bounds[2], 1, false)
	if !ok || step == 0 {
		return false
	}
	n := int64(size)
	lo, hi := int64(0), n
	if step < 0 {
		lo, hi = n-1, -1
	}
	bound := func(v ssa.Value, def int64) (int64, bool) {
		i, known := read(v, def, true)
		if step > 0 {
			return min(n, max(0, i)), known
		}
		return min(n-1, max(-1, i)), known
	}
	start, startKnown := bound(bounds[0], lo)
	end, endKnown := bound(bounds[1], hi)
	if !startKnown || !endKnown {
		return false
	}
	for i := start; i >= 0 && i < n && ((step > 0 && i < end) || (step < 0 && i > end)); i += step {
		visit(int(i))
	}
	return true
}

func (b *singleFileBuilder) pythonSlice(obj ssa.Value, sub *pythonparser.SubscriptContext) ssa.Value {
	var bounds [3]ssa.Value
	for _, raw := range sub.AllTest() {
		i := 0
		if raw.GetStart().GetStart() > sub.COLON().GetSymbol().GetStart() {
			i = 1
		}
		bounds[i], _ = b.VisitTest(raw.(*pythonparser.TestContext)).(ssa.Value)
	}
	if op := sub.Sliceop(); op != nil && op.Test() != nil {
		bounds[2], _ = b.VisitTest(op.Test().(*pythonparser.TestContext)).(ssa.Value)
	}
	if text, ok := constStringValue(obj); ok {
		runes := []rune(text)
		var out strings.Builder
		if visitPythonSlice(bounds, len(runes), func(i int) { out.WriteRune(runes[i]) }) {
			return b.EmitConstInst(out.String())
		}
	} else if typ := obj.GetType(); typ != nil && typ.GetTypeKind() == ssa.SliceTypeKind {
		if items, known := b.extractStaticSequenceValues(obj); known {
			var out []ssa.Value
			if visitPythonSlice(bounds, len(items), func(i int) { out = append(out, items[i]) }) {
				// Copy the container, but share the selected element values. Only
				// list literals track mutable length. Tuples use immutable slices.
				if b.PeekValueInThisFunction(listLengthName(obj)) != nil {
					return b.pythonList(out)
				}
				return b.buildSliceValueFromValues(out)
			}
		}
	}
	// Python's third slice component is a step. SSA MakeSlice uses it as a
	// capacity. Model __getitem__(slice(...)) with all four operands.
	for i, bound := range bounds {
		if bound == nil {
			bounds[i] = b.EmitConstInstNil()
		}
	}
	slice := b.EmitCall(b.NewCall(b.newDynamicPlaceholder("slice"), bounds[:]))
	if method := b.instanceMethod(obj, "__getitem__"); method != nil {
		return b.EmitCall(b.NewCall(method, []ssa.Value{slice}))
	}
	result := b.EmitCall(b.NewCall(b.newDynamicPlaceholder("operator.getitem"), []ssa.Value{obj, slice}))
	if typ := obj.GetType(); typ != nil {
		switch typ.GetTypeKind() {
		case ssa.StringTypeKind, ssa.BytesTypeKind, ssa.SliceTypeKind, ssa.TupleTypeKind:
			result.SetType(typ)
		}
	}
	return result
}

func (b *singleFileBuilder) builtinMethod(obj ssa.Value, method string, call *pythonparser.ArgumentsContext) (ssa.Value, bool) {
	if obj.GetType() == nil {
		return nil, false
	}
	kind := obj.GetType().GetTypeKind()
	switch {
	case kind == ssa.SliceTypeKind && isListMutator(method):
		if b.PeekValueInThisFunction(listLengthName(obj)) != nil {
			return b.builtinListMutation(obj, method, call), true
		}
	case kind == ssa.MapTypeKind && method == "get" && obj.GetOpcode() == ssa.SSAOpcodeMake:
		args := b.VisitArglist(call.Arglist())
		if len(args) == 1 || len(args) == 2 {
			key, known := ssa.ReachingConstant(args[0])
			if known {
				if key.IsString() {
					if value := b.ReadMemberCallValueByName(obj, key.VarString()); value != nil {
						return value, true
					}
				}
				missing := true
				for _, pair := range ssa.GetLastWinsMemberPairs(obj) {
					member, ok := ssa.ReachingConstant(pair.Key)
					if !ok {
						missing = false
						continue
					}
					equal := foldPythonBinary(key, member, ssa.OpEq)
					if equal != nil && equal.IsBoolean() && equal.Boolean() {
						return b.ReadMemberCallValue(obj, args[0]), true
					}
				}
				if missing {
					if len(args) == 2 {
						return args[1], true
					}
					return b.EmitConstInstNil(), true
				}
			}
		}
		return b.EmitCall(b.NewCall(b.newDynamicPlaceholder("dict.get"), append([]ssa.Value{obj}, args...))), true
	case kind == ssa.StringTypeKind && method == "isidentifier" && call.Arglist() == nil:
		if text, ok := constStringValue(obj); ok {
			return b.EmitConstInst(isIdentifierString(text)), true
		}
	case kind == ssa.StringTypeKind && method == "partition":
		args := b.VisitArglist(call.Arglist())
		if text, ok := constStringValue(obj); ok && len(args) == 1 {
			if sep, ok := constStringValue(args[0]); ok && sep != "" {
				before, after, found := strings.Cut(text, sep)
				if !found {
					sep = ""
				}
				return b.buildSliceValueFromValues([]ssa.Value{b.EmitConstInst(before), b.EmitConstInst(sep), b.EmitConstInst(after)}), true
			}
		}
		return b.EmitCall(b.NewCall(b.newDynamicPlaceholder("string.partition"), append([]ssa.Value{obj}, args...))), true
	case kind == ssa.StringTypeKind && (method == "replace" || method == "join" || method == "format"):
		args := b.VisitArglist(call.Arglist())
		raw, literal := constStringValue(obj)
		if method == "join" && len(args) == 1 {
			if values, known := b.extractStaticSequenceValues(args[0]); known {
				if len(values) == 0 {
					return b.EmitConstInst(""), true
				}
				result := values[0]
				for _, value := range values[1:] {
					result = b.EmitBinOp(ssa.OpAdd, b.EmitBinOp(ssa.OpAdd, result, obj), value)
				}
				return result, true
			}
		}
		if method == "replace" && literal && (len(args) == 2 || len(args) == 3) {
			before, bok := constStringValue(args[0])
			after, aok := constStringValue(args[1])
			count, cok := int64(-1), true
			if len(args) == 3 {
				count, cok = constantInt(args[2])
			}
			if bok && aok && cok {
				return b.EmitConstInst(strings.Replace(raw, before, after, int(count))), true
			}
		}
		if method == "format" && literal {
			if v := b.simpleFormat(raw, call.Arglist(), args); v != nil {
				return v, true
			}
		}
		return b.stringOperation(method, append([]ssa.Value{obj}, args...)), true
	}
	return nil, false
}

// Resolve only literal container lookups such as "{0[name]}" and
// "{items[1][key]}". A custom __getitem__, a dynamic mapping or an
// unsupported format expression must retain the original call.
func (b *singleFileBuilder) formatSubscripts(value ssa.Value, suffix string) ssa.Value {
	for depth := 0; suffix != ""; depth++ {
		if depth >= 16 || !strings.HasPrefix(suffix, "[") {
			return nil
		}
		part, rest, ok := strings.Cut(suffix[1:], "]")
		if !ok || part == "" || strings.ContainsAny(part, "{}") {
			return nil
		}
		suffix = rest
		if _, ok := ssa.ToMake(value); !ok || value.GetType() == nil {
			return nil
		}
		switch value.GetType().GetTypeKind() {
		case ssa.SliceTypeKind, ssa.TupleTypeKind, ssa.MapTypeKind:
		default:
			return nil
		}
		var key ssa.Value
		if idx, err := strconv.ParseUint(part, 10, 63); err == nil {
			key = b.EmitConstInst(int64(idx))
		} else {
			key = b.EmitConstInst(part)
		}
		if _, ok := ssa.GetLatestMemberByKey(value, key); !ok {
			return nil
		}
		value = b.ReadMemberCallValue(value, key)
		if value == nil {
			return nil
		}
	}
	return value
}

// Lower plain replacement fields independently so unused arguments have no
// data edge to the result. Complex format specifications retain the call.
func (b *singleFileBuilder) simpleFormat(format string, raw pythonparser.IArglistContext, args []ssa.Value) ssa.Value {
	var positional []ssa.Value
	named := make(map[string]ssa.Value)
	if raw != nil {
		if len(raw.AllArgument()) != len(args) {
			return nil
		}
		for i, arg := range raw.AllArgument() {
			switch {
			case arg.STAR() != nil || arg.POWER() != nil:
				return nil
			case arg.ASSIGN() != nil:
				named[arg.Test(0).GetText()] = args[i]
			default:
				positional = append(positional, args[i])
			}
		}
	}
	var parts []ssa.Value
	next := 0
	for len(format) > 0 {
		i := strings.IndexAny(format, "{}")
		if i < 0 {
			parts = append(parts, b.EmitConstInst(format))
			break
		}
		if i > 0 {
			parts = append(parts, b.EmitConstInst(format[:i]))
		}
		format = format[i:]
		if len(format) >= 2 && format[0] == format[1] {
			parts = append(parts, b.EmitConstInst(format[:1]))
			format = format[2:]
			continue
		}
		end := strings.IndexByte(format, '}')
		if format[0] != '{' || end < 1 {
			return nil
		}
		field := format[1:end]
		var suffix string
		if bracket := strings.IndexByte(field, '['); bracket >= 0 {
			field, suffix = field[:bracket], field[bracket:]
		}
		v := named[field]
		index, err := strconv.Atoi(field)
		if field == "" {
			index = next
			next++
			err = nil
		}
		if err == nil && index >= 0 && index < len(positional) {
			v = positional[index]
		}
		if v == nil {
			return nil
		}
		if suffix != "" {
			v = b.formatSubscripts(v, suffix)
			if v == nil {
				return nil
			}
		}
		parts = append(parts, b.formatField(v, "", nil))
		format = format[end+1:]
	}
	var result strings.Builder
	for _, part := range parts {
		text, ok := constStringValue(part)
		if !ok {
			// One formatting result uses all selected fields directly. A chain of
			// additions makes even a single field's flow grow with template length.
			return b.stringOperation("format", parts)
		}
		result.WriteString(text)
	}
	return b.EmitConstInst(result.String())
}

// For the positional %s conversion Python formats each tuple element. Other
// conversion codes retain the original formatting operator.
func (b *singleFileBuilder) percentFormat(template string, operand ssa.Value) ssa.Value {
	args := []ssa.Value{operand}
	if b.PeekValueInThisFunction(listLengthName(operand)) == nil {
		if values, ok := b.extractStaticSequenceValues(operand); ok {
			args = values
		}
	}
	var fields []string
	var literal strings.Builder
	for i := 0; i < len(template); i++ {
		if template[i] != '%' {
			literal.WriteByte(template[i])
			continue
		}
		i++
		if i >= len(template) {
			return nil
		}
		switch template[i] {
		case '%':
			literal.WriteByte('%')
		case 's':
			fields = append(fields, literal.String())
			literal.Reset()
		default:
			return nil
		}
	}
	if len(fields) != len(args) {
		return nil
	}
	result := ssa.Value(b.EmitConstInst(""))
	for i, field := range fields {
		result = b.EmitBinOp(ssa.OpAdd, result, b.EmitConstInst(field))
		result = b.EmitBinOp(ssa.OpAdd, result, b.formatField(args[i], "s", nil))
	}
	return b.EmitBinOp(ssa.OpAdd, result, b.EmitConstInst(literal.String()))
}
