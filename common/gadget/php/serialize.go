package php

import (
	"strconv"
)

// Node is a single PHP-serialized value: one self-contained token that
// unserialize() consumes top-down. Primitives, arrays and objects all
// return Node, so they nest. Dump returns a Node's bytes ready for the
// sink.
type Node []byte

// Dump returns the Node's bytes. Identity function today; kept as a
// distinct entry point so chain helpers and callers have a single
// idiomatic invocation point (mirrors pickle.Dump).
func Dump(n Node) []byte { return []byte(n) }

// Null emits N;.
func Null() Node { return Node("N;") }

// Bool emits b:0; or b:1;.
func Bool(v bool) Node {
	if v {
		return Node("b:1;")
	}

	return Node("b:0;")
}

// Int emits i:<n>;.
func Int(n int) Node { return Node("i:" + strconv.Itoa(n) + ";") }

// Float emits d:<n>;. The textual form matches PHP's default
// (serialize_precision = -1 in PHP 7.1+), which is the shortest
// round-tripping decimal. Go's strconv.FormatFloat 'g' with precision
// -1 produces the same form for the values phpggc chains actually use
// (small integers, simple fractions); call sites that need a specific
// non-default repr should format the string themselves and wrap with a
// raw Node.
func Float(f float64) Node {
	return Node("d:" + strconv.FormatFloat(f, 'g', -1, 64) + ";")
}

// Str emits s:<len>:"<bytes>"; with len measured in bytes, not runes.
// Raw bytes, including NULs, are passed through verbatim; this is how
// PHP encodes protected and private property names (see Protected and
// Private).
func Str(s string) Node {
	return Node("s:" + strconv.Itoa(len(s)) + ":\"" + s + "\";")
}

// Enum emits E:<len>:"<class:case>"; for PHP 8.1+ enum cases. class is
// the fully-qualified enum type (e.g. Monolog\Level), case is the
// declared case name (e.g. Debug).
func Enum(class, kase string) Node {
	full := class + ":" + kase

	return Node("E:" + strconv.Itoa(len(full)) + ":\"" + full + "\";")
}

// Ref emits r:<idx>;. The index is the 1-based memo position of the
// value referenced (counted across every value PHP has pushed onto its
// reference table during the current unserialize, in declaration order:
// arrays, objects, and any non-trivial value depending on the protocol
// nuance the chain relies on). Most phpggc chains use Ref to create the
// circular reference that triggers __destruct ordering quirks; the
// chain author's notes pin the exact index.
func Ref(idx int) Node { return Node("r:" + strconv.Itoa(idx) + ";") }

// RefBinding emits R:<idx>;: a PHP binding reference (the `&$x` form)
// rather than a value reference. Used by some chains where the gadget
// requires the variable to mutate the memoised slot rather than just
// share its current value.
func RefBinding(idx int) Node { return Node("R:" + strconv.Itoa(idx) + ";") }

// ArrayEntry is a single key/value pair in a PHP array literal. PHP
// arrays preserve insertion order, so callers pass entries in the order
// the chain expects on the wire.
type ArrayEntry struct {
	Key   Node
	Value Node
}

// Entry is a positional shorthand for ArrayEntry{Key: key, Value: value}
// since gadget chains spell out array pairs at every level and the
// struct-literal form gets noisy.
func Entry(key, value Node) ArrayEntry { return ArrayEntry{Key: key, Value: value} }

// ArrayOf emits a:<count>:{<k1><v1><k2><v2>...}.
func ArrayOf(entries ...ArrayEntry) Node {
	out := []byte("a:" + strconv.Itoa(len(entries)) + ":{")
	for _, e := range entries {
		out = append(out, e.Key...)
		out = append(out, e.Value...)
	}
	out = append(out, '}')

	return Node(out)
}

// Prop is one property of a PHP object: a serialized name (typically
// Str(...) or Str(Protected(...))) and the serialized value. Property
// order is preserved on the wire so callers pass the slice in the order
// PHP writes it (declaration order on the class, parent properties
// before child properties, with mangled names for protected and
// private).
type Prop struct {
	Name  Node
	Value Node
}

// Pub returns a public-visibility Prop. The wire name is the bare
// property name.
func Pub(name string, value Node) Prop { return Prop{Name: Str(name), Value: value} }

// Prot returns a protected-visibility Prop. The wire name is NUL "*"
// NUL <name>.
func Prot(name string, value Node) Prop { return Prop{Name: Str(Protected(name)), Value: value} }

// Priv returns a private-visibility Prop declared in the given class.
// The wire name is NUL <class> NUL <name>.
func Priv(class, name string, value Node) Prop {
	return Prop{Name: Str(Private(class, name)), Value: value}
}

// IndexedProp returns a Prop with an integer key rather than a string
// name. PHP classes that override __serialize or implement Serializable
// with integer-indexed slot order (ArrayIterator, ArrayObject,
// SplObjectStorage, ...) emit object bodies whose property slots are
// "i:0;<value>;i:1;<value>;..." rather than the usual string-keyed form.
func IndexedProp(idx int, value Node) Prop {
	return Prop{Name: Int(idx), Value: value}
}

// Object emits O:<len(class)>:"<class>":<count>:{<n1><v1>...}.
func Object(class string, props ...Prop) Node {
	out := []byte("O:" + strconv.Itoa(len(class)) + ":\"" + class + "\":" + strconv.Itoa(len(props)) + ":{")
	for _, p := range props {
		out = append(out, p.Name...)
		out = append(out, p.Value...)
	}
	out = append(out, '}')

	return Node(out)
}

// Custom emits C:<len(class)>:"<class>":<len(payload)>:{<payload>} for
// classes that implement PHP's Serializable interface (legacy custom
// serialize protocol). The payload is whatever bytes the target's
// unserialize() expects for that class, often the result of a nested
// serialize() call.
func Custom(class string, payload []byte) Node {
	out := []byte("C:" + strconv.Itoa(len(class)) + ":\"" + class + "\":" + strconv.Itoa(len(payload)) + ":{")
	out = append(out, payload...)
	out = append(out, '}')

	return Node(out)
}

// Protected returns the wire-form name of a protected property: NUL "*"
// NUL <name>. The property's serialized Str length picks up the extra
// three bytes automatically.
func Protected(name string) string { return "\x00*\x00" + name }

// Private returns the wire-form name of a private property declared in
// the given class: NUL <class> NUL <name>.
func Private(class, name string) string { return "\x00" + class + "\x00" + name }
