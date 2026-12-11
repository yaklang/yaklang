package pickle

import "unicode/utf8"

// Fragment is a pickle byte slice that pushes exactly one value onto
// the unpickler stack. Primitives, composites and calls all return
// Fragments, so they nest. Dump wraps a top-level Fragment with PROTO
// + STOP into a complete stream.
type Fragment []byte

// Dump wraps top with PROTO + STOP into a complete pickle stream.
func Dump(top Fragment) []byte {
	out := make([]byte, 0, 2+len(top)+1)
	out = append(out, OpProto, Protocol)
	out = append(out, top...)
	out = append(out, OpStop)

	return out
}

// concatFragments concatenates parts into a single pre-sized Fragment.
func concatFragments(parts ...Fragment) Fragment {
	total := 0
	for _, p := range parts {
		total += len(p)
	}
	out := make(Fragment, 0, total)
	for _, p := range parts {
		out = append(out, p...)
	}

	return out
}

// Str pushes the Python string s onto the stack. Returns ok=false if s
// is not valid UTF-8 or exceeds the 4-byte length cap baked into
// BINUNICODE. The low-level BinUnicode emitter below intentionally does
// not validate; Str is the checked composition primitive.
func Str(s string) (Fragment, bool) {
	if !utf8.ValidString(s) {
		return nil, false
	}
	out, ok := BinUnicode(s)
	if !ok {
		return nil, false
	}

	return Fragment(out), true
}

// Int pushes a Python int via the smallest BININTx opcode that fits.
// Wider values (LONG1 / LONG4) are not implemented; use the int32
// signature so callers convert at the call site rather than at runtime.
func Int(n int32) Fragment {
	switch {
	case n >= 0 && n <= 0xff:
		return Fragment(BinInt1(uint8(n)))
	case n >= 0 && n <= 0xffff:
		return Fragment(BinInt2(uint16(n)))
	default:
		return Fragment(BinInt(n))
	}
}

// Bool pushes True or False onto the stack.
func Bool(b bool) Fragment {
	if b {
		return Fragment{OpNewTrue}
	}

	return Fragment{OpNewFalse}
}

// None pushes Python None.
func None() Fragment { return Fragment{OpNone} }

// tupleSmallClosers indexes the protocol-2 fast-path opcodes by tuple
// arity: EMPTY_TUPLE for 0, TUPLE1..TUPLE3 for 1..3.
var tupleSmallClosers = [...]byte{OpEmptyTuple, OpTuple1, OpTuple2, OpTuple3}

// TupleOf pushes a Python tuple. Arities 0..3 use the dedicated
// EMPTY_TUPLE / TUPLE1..3 fast-path opcodes; larger tuples fall back
// to MARK + items + TUPLE.
func TupleOf(elems ...Fragment) Fragment {
	if n := len(elems); n < len(tupleSmallClosers) {
		parts := make([]Fragment, 0, n+1)
		parts = append(parts, elems...)
		parts = append(parts, Fragment{tupleSmallClosers[n]})

		return concatFragments(parts...)
	}
	parts := make([]Fragment, 0, 2+len(elems))
	parts = append(parts, Fragment{OpMark})
	parts = append(parts, elems...)
	parts = append(parts, Fragment{OpTuple})

	return concatFragments(parts...)
}

// collection emits an EMPTY_<X> opener and, if items is non-empty,
// wraps the items in MARK + items + closeOp. Shared body of ListOf
// and DictOf, since the only thing that differs between them is the
// pair of opcodes and how items are flattened from the input shape.
func collection(emptyOp, closeOp byte, items []Fragment) Fragment {
	if len(items) == 0 {
		return Fragment{emptyOp}
	}
	parts := make([]Fragment, 0, 3+len(items))
	parts = append(parts, Fragment{emptyOp}, Fragment{OpMark})
	parts = append(parts, items...)
	parts = append(parts, Fragment{closeOp})

	return concatFragments(parts...)
}

// ListOf pushes a Python list. Wire form: EMPTY_LIST [+ MARK + items
// + APPENDS].
func ListOf(elems ...Fragment) Fragment {
	return collection(OpEmptyList, OpAppends, elems)
}

// DictEntry is a key/value pair for DictOf. Both sides are Fragments
// so they can themselves be calls or other composites.
type DictEntry struct {
	Key   Fragment
	Value Fragment
}

// DictOf pushes a Python dict. Wire form: EMPTY_DICT [+ MARK + pairs
// + SETITEMS].
func DictOf(entries ...DictEntry) Fragment {
	items := make([]Fragment, 0, 2*len(entries))
	for _, e := range entries {
		items = append(items, e.Key, e.Value)
	}

	return collection(OpEmptyDict, OpSetItems, items)
}

// Call pushes module.attr(*args) using the legacy GLOBAL opcode.
func Call(module, attr string, args ...Fragment) Fragment {
	return CallFragment(Fragment(Global(module, attr)), args...)
}

// CallFragment pushes callable(*args) for a callable already on the
// stack (from a previous Call, Method, attribute access, etc.).
func CallFragment(callable Fragment, args ...Fragment) Fragment {
	return concatFragments(callable, TupleOf(args...), Fragment{OpReduce})
}

// Method pushes obj.name(*args) via the static archive's method-call helper;
// pickle has no dedicated method-call opcode. Returns ok=false if name cannot
// be encoded as a BINUNICODE string (delegated to Str).
func Method(obj Fragment, name string, args ...Fragment) (Fragment, bool) {
	nameFrag, ok := Str(name)
	if !ok {
		return nil, false
	}

	global := mustMethodGlobal()

	return CallFragment(Call(global.Module, global.Attr, obj, nameFrag), args...), true
}

// Build pushes obj with state applied via __setstate__. Wire form:
// obj + state + BUILD.
func Build(obj Fragment, state Fragment) Fragment {
	return concatFragments(obj, state, Fragment{OpBuild})
}
