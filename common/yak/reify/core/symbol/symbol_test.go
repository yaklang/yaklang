package symbol

import "testing"

func TestAtPrefersExactThenSizedRange(t *testing.T) {
	symbols := []Symbol{
		{Name: "start", Address: 0x1000, Size: 0x20, Kind: SymbolFunction},
		{Name: "main", Address: 0x1010, Kind: SymbolFunction},
		{Name: "puts", Address: 0x2000, Kind: SymbolFunction, Imported: true},
	}
	if got, ok := At(symbols, 0x1010); !ok || got.Name != "main" {
		t.Fatalf("exact = %+v %v", got, ok)
	}
	if got, ok := At(symbols, 0x1004); !ok || got.Name != "start" {
		t.Fatalf("range = %+v %v", got, ok)
	}
	if _, ok := At(symbols, 0x3000); ok {
		t.Fatal("unknown address matched")
	}
}

func TestLookupReturnsBuiltinSignature(t *testing.T) {
	definition, ok := Lookup("memcpy")
	if !ok || len(definition.Params) != 3 || definition.Params[0].Name != "destination" {
		t.Fatalf("memcpy = %+v %v", definition, ok)
	}
	if _, ok := Lookup("definitely_not_a_libc_function"); ok {
		t.Fatal("unknown signature matched")
	}
}

func TestMatchesNameAcceptsLanguageSignatures(t *testing.T) {
	entry := Symbol{Name: "_ZNK4Pair3sumEv", Kind: SymbolFunction}
	cases := []struct {
		name string
		want bool
	}{
		{"_ZNK4Pair3sumEv", true},
		{"Pair::sum() const", true},
		{"Pair::sum( )const", true},
		{"Pair::sum()", false},
		{"Pair::sum(int) const", false},
		{"sum", false},
	}
	for _, testCase := range cases {
		if got := MatchesName(entry, testCase.name); got != testCase.want {
			t.Errorf("MatchesName(%q) = %v, want %v", testCase.name, got, testCase.want)
		}
	}
}

func TestMatchesNameKeepsDisplayAndMangled(t *testing.T) {
	entry := Symbol{Name: "rust_hello::add", Mangled: "_RNvCs123_4test3add"}
	if !MatchesName(entry, "rust_hello::add") {
		t.Fatal("display name did not match")
	}
	if !MatchesName(entry, "_RNvCs123_4test3add") {
		t.Fatal("mangled name did not match")
	}
	if MatchesName(entry, "rust_hello::sub") {
		t.Fatal("unrelated name matched")
	}
}

func TestClassScopeOfConstructorsAndDestructors(t *testing.T) {
	for name, want := range map[string]string{
		"_ZN5AlphaC1Ev": "_ZN5Alpha",
		"_ZN5AlphaC2Ev": "_ZN5Alpha",
		"_ZN5AlphaD1Ev": "_ZN5Alpha",
		"_ZN5AlphaD0Ev": "_ZN5Alpha",
		"_ZN4node11EnvironmentC1EPNS_11IsolateDataE": "_ZN4node11Environment",
		"_ZN4node11Environment5TimerC1Ev":            "_ZN4node11Environment5Timer",
		"_ZN5Alpha4set0Em":                           "_ZN5Alpha",
		"_ZNK5Alpha4get0Ev":                          "_ZN5Alpha",
		"__ZNK5Alpha4get0Ev":                         "__ZN5Alpha",
		"_Z3addii":                                   "",
		"main":                                       "",
	} {
		if got := ClassScope(name); got != want {
			t.Fatalf("ClassScope(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestIsCtorOrDtor(t *testing.T) {
	for name, want := range map[string]bool{
		"_ZN5AlphaC1Ev": true,
		"_ZN5AlphaD2Ev": true,
		"_ZN4node11EnvironmentC1EPNS_11IsolateDataE": true,
		"_ZN5Alpha4set0Em":                           false,
		"_Z3addii":                                   false,
		"main":                                       false,
	} {
		if got := IsCtorOrDtor(name); got != want {
			t.Fatalf("IsCtorOrDtor(%q) = %v, want %v", name, got, want)
		}
	}
}
