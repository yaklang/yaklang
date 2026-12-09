package pickle

import (
	"bytes"
	"testing"
)

func testStr(t *testing.T, s string) Fragment {
	t.Helper()
	frag, ok := Str(s)
	if !ok {
		t.Fatalf("Str(%q) returned ok=false", s)
	}

	return frag
}

func TestDumpEnvelope(t *testing.T) {
	got := Dump(None())
	want := []byte{OpProto, Protocol, OpNone, OpStop}
	if !bytes.Equal(got, want) {
		t.Fatalf("Dump(None) = % x, want % x", got, want)
	}

	empty := Dump(nil)
	wantEmpty := []byte{OpProto, Protocol, OpStop}
	if !bytes.Equal(empty, wantEmpty) {
		t.Fatalf("Dump(nil) = % x, want % x", empty, wantEmpty)
	}
}

func TestStrEncoding(t *testing.T) {
	t.Run("ascii", func(t *testing.T) {
		frag := testStr(t, "hello")
		want, _ := BinUnicode("hello")
		if !bytes.Equal(frag, want) {
			t.Fatalf("Str = % x, want % x", frag, want)
		}
		assertFragmentOps(t, frag, "BINUNICODE")
	})

	t.Run("empty", func(t *testing.T) {
		frag := testStr(t, "")
		assertFragmentOps(t, frag, "BINUNICODE")
	})

	t.Run("multibyte utf8", func(t *testing.T) {
		frag := testStr(t, "\u4f60\u597d")
		ops := assertFragmentOps(t, frag, "BINUNICODE")
		if got := ops[1].Arg.(string); got != "\u4f60\u597d" {
			t.Fatalf("BINUNICODE arg = %q", got)
		}
	})

	t.Run("invalid utf8", func(t *testing.T) {
		frag, ok := Str("bad\xff")
		if ok || frag != nil {
			t.Fatalf("Str(invalid utf8) = (% x, %v), want (nil, false)", frag, ok)
		}
	})
}

func TestScalarFragments(t *testing.T) {
	if got := Bool(true); !bytes.Equal(got, []byte{OpNewTrue}) {
		t.Fatalf("Bool(true) = % x", got)
	}
	if got := Bool(false); !bytes.Equal(got, []byte{OpNewFalse}) {
		t.Fatalf("Bool(false) = % x", got)
	}
	if got := None(); !bytes.Equal(got, []byte{OpNone}) {
		t.Fatalf("None() = % x", got)
	}
	assertFragmentOps(t, Bool(true), "NEWTRUE")
	assertFragmentOps(t, Bool(false), "NEWFALSE")
	assertFragmentOps(t, None(), "NONE")
}

func TestTupleOfArities(t *testing.T) {
	str := func(v string) Fragment { return testStr(t, v) }

	cases := []struct {
		name string
		frag Fragment
		want []string
	}{
		{"arity 0", TupleOf(), []string{"EMPTY_TUPLE"}},
		{"arity 1", TupleOf(str("a")), []string{"BINUNICODE", "TUPLE1"}},
		{"arity 2", TupleOf(str("a"), str("b")), []string{"BINUNICODE", "BINUNICODE", "TUPLE2"}},
		{"arity 3", TupleOf(str("a"), str("b"), str("c")), []string{"BINUNICODE", "BINUNICODE", "BINUNICODE", "TUPLE3"}},
		{"arity 4", TupleOf(str("a"), str("b"), str("c"), str("d")), []string{"MARK", "BINUNICODE", "BINUNICODE", "BINUNICODE", "BINUNICODE", "TUPLE"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertFragmentOps(t, tc.frag, tc.want...)
		})
	}
}

func TestListOf(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		assertFragmentOps(t, ListOf(), "EMPTY_LIST")
	})

	t.Run("items", func(t *testing.T) {
		ops := assertFragmentOps(t, ListOf(testStr(t, "a"), testStr(t, "b")),
			"EMPTY_LIST", "MARK", "BINUNICODE", "BINUNICODE", "APPENDS")
		if got := ops[3].Arg.(string); got != "a" {
			t.Fatalf("first item = %q, want a", got)
		}
		if got := ops[4].Arg.(string); got != "b" {
			t.Fatalf("second item = %q, want b", got)
		}
	})

	t.Run("nested tuple item", func(t *testing.T) {
		assertFragmentOps(t, ListOf(TupleOf(testStr(t, "a"), testStr(t, "b"))),
			"EMPTY_LIST", "MARK", "BINUNICODE", "BINUNICODE", "TUPLE2", "APPENDS")
	})
}

func TestDictOf(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		assertFragmentOps(t, DictOf(), "EMPTY_DICT")
	})

	t.Run("entries", func(t *testing.T) {
		frag := DictOf(
			DictEntry{Key: testStr(t, "k1"), Value: testStr(t, "v1")},
			DictEntry{Key: testStr(t, "k2"), Value: testStr(t, "v2")},
		)
		ops := assertFragmentOps(t, frag,
			"EMPTY_DICT", "MARK", "BINUNICODE", "BINUNICODE", "BINUNICODE", "BINUNICODE", "SETITEMS")
		want := []string{"k1", "v1", "k2", "v2"}
		for i, value := range want {
			if got := ops[3+i].Arg.(string); got != value {
				t.Fatalf("pair[%d] = %q, want %q", i, got, value)
			}
		}
	})
}

func TestCallAndCallFragment(t *testing.T) {
	t.Run("call with no args", func(t *testing.T) {
		frag := Call("os", "system")
		ops := assertFragmentOps(t, frag, "GLOBAL", "EMPTY_TUPLE", "REDUCE")
		requireGlobal(t, ops, "os", "system")
	})

	t.Run("call with one arg", func(t *testing.T) {
		frag := Call("os", "system", testStr(t, "id"))
		ops := assertFragmentOps(t, frag, "GLOBAL", "BINUNICODE", "TUPLE1", "REDUCE")
		requireGlobal(t, ops, "os", "system")
	})

	t.Run("call fragment on stack callable", func(t *testing.T) {
		frag := CallFragment(testStr(t, "callable"), testStr(t, "x"))
		assertFragmentOps(t, frag, "BINUNICODE", "BINUNICODE", "TUPLE1", "REDUCE")
	})
}

func TestMethod(t *testing.T) {
	t.Run("method with arg", func(t *testing.T) {
		frag, ok := Method(testStr(t, "obj"), "run", testStr(t, "x"))
		if !ok {
			t.Fatal("Method returned ok=false")
		}
		ops := assertFragmentOps(t, frag,
			"GLOBAL", "BINUNICODE", "BINUNICODE", "TUPLE2", "REDUCE",
			"BINUNICODE", "TUPLE1", "REDUCE")
		requireGlobal(t, ops, "builtins", "getattr")
		if got := ops[2].Arg.(string); got != "obj" {
			t.Fatalf("receiver = %q, want obj", got)
		}
		if got := ops[3].Arg.(string); got != "run" {
			t.Fatalf("method name = %q, want run", got)
		}
		if reducers := opsByName(ops, "REDUCE"); len(reducers) != 2 {
			t.Fatalf("REDUCE count = %d, want 2", len(reducers))
		}
	})

	t.Run("method with no args", func(t *testing.T) {
		frag, ok := Method(testStr(t, "obj"), "run")
		if !ok {
			t.Fatal("Method returned ok=false")
		}
		assertFragmentOps(t, frag,
			"GLOBAL", "BINUNICODE", "BINUNICODE", "TUPLE2", "REDUCE",
			"EMPTY_TUPLE", "REDUCE")
	})

	t.Run("invalid method name", func(t *testing.T) {
		frag, ok := Method(None(), "bad\xff")
		if ok || frag != nil {
			t.Fatalf("Method(invalid name) = (% x, %v), want (nil, false)", frag, ok)
		}
	})
}

func TestBuild(t *testing.T) {
	frag := Build(testStr(t, "obj"), DictOf(DictEntry{Key: testStr(t, "k"), Value: testStr(t, "v")}))
	ops := assertFragmentOps(t, frag,
		"BINUNICODE", "EMPTY_DICT", "MARK", "BINUNICODE", "BINUNICODE", "SETITEMS", "BUILD")
	if last := ops[len(ops)-2]; last.Name != "BUILD" {
		t.Fatalf("last inner opcode = %q, want BUILD", last.Name)
	}
}
