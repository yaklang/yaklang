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
		"_ZN4node11EnvironmentC1EPNS_11IsolateDataE":   "_ZN4node11Environment",
		"_ZN4node11Environment5TimerC1Ev":              "_ZN4node11Environment5Timer",
		"_ZN5Alpha4set0Em":                             "_ZN5Alpha",
		"_ZNK5Alpha4get0Ev":                            "_ZN5Alpha",
		"__ZNK5Alpha4get0Ev":                           "__ZN5Alpha",
		"_Z3addii":                                     "",
		"_ZNK4node15DeleteACHHandleclEPNS_9ACHHandleE": "_ZN4node15DeleteACHHandle",
		"_ZNK4Pair3sumEv":                              "_ZN4Pair",
		"_ZN3FooIiE3barEv":                             "",
		"main":                                         "",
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

func TestClassSpellingRestoresTheCPPName(t *testing.T) {
	cases := map[string]string{
		"_ZN4node11Environment": "node::Environment",
		"_ZN4node10AsyncHooks":  "node::AsyncHooks",
		"_ZN4node8profiler":     "node::profiler",
	}
	for scope, want := range cases {
		if got := ClassSpelling(scope); got != want {
			t.Fatalf("ClassSpelling(%q) = %q, want %q", scope, got, want)
		}
	}
	if got := ClassSpelling(""); got != "" {
		t.Fatalf("empty scope = %q", got)
	}
	if got := ClassSpelling("main"); got != "" {
		t.Fatalf("plain C name = %q", got)
	}
}

func TestPointerParameterNamesTheObjectType(t *testing.T) {
	const name = "_ZN4node8profiler14StartProfilersEPNS_11EnvironmentE"
	if got, ok := PointerParameter(name, "arg0"); !ok || got != "node::Environment" {
		t.Fatalf("arg0 = %q %v", got, ok)
	}
	if _, ok := PointerParameter(name, "arg1"); ok {
		t.Fatal("missing parameter matched")
	}
	// A reference parameter cannot be rebound to a subobject.
	const reference = "_ZN4node6crypto14GetEcKeyDetailEPNS_11EnvironmentERKNS0_13ObjectDataE"
	if got, ok := PointerParameter(reference, "arg1"); ok {
		t.Fatalf("reference parameter = %q", got)
	}
	if _, ok := PointerParameter("main", "arg0"); ok {
		t.Fatal("plain C name matched")
	}
	// A builtin pointer is not an object type.
	if got, ok := PointerParameter("_Z4fillPv", "arg0"); ok {
		t.Fatalf("void* parameter = %q", got)
	}
}

func TestIsConstOrRefQualifiedMethod(t *testing.T) {
	for name, want := range map[string]bool{
		"_ZNK4Pair3sumEv":  true,
		"__ZNK4Pair3sumEv": true,
		"_ZNR4Pair3sumEv":  true,
		"_ZNKR4Pair3sumEv": true,
		"_ZN4Pair3sumEv":   false,
		"_ZN4node8profiler14StartProfilersEPNS_11EnvironmentE": false,
		"_Z3addii": false,
		"main":     false,
	} {
		if got := IsConstOrRefQualifiedMethod(name); got != want {
			t.Errorf("IsConstOrRefQualifiedMethod(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestExplicitParameterCount(t *testing.T) {
	for _, testCase := range []struct {
		name   string
		count  int
		simple bool
	}{
		{"_ZN4node8profiler14StartProfilersEPNS_11EnvironmentE", 1, true},
		{"_ZN4node6crypto14GetEcKeyDetailEPNS_11EnvironmentERKNS0_13KeyObjectDataEN2v85LocalINS6_6ObjectEEE", 3, false},
		{"_ZN4Pair3sumEv", 0, true},
		{"_ZN4Pair3sumEi", 1, true},
		{"_Z4fillPv", 1, true},
		{"_Z7measuredd", 2, false},
		{"_Z5applySt6vectorIiSaIiEE", 1, false},
	} {
		count, simple, ok := ExplicitParameterCount(testCase.name)
		if !ok || count != testCase.count || simple != testCase.simple {
			t.Errorf("ExplicitParameterCount(%q) = %d/%v/%v, want %d/%v/true", testCase.name, count, simple, ok, testCase.count, testCase.simple)
		}
	}
	if _, _, ok := ExplicitParameterCount("main"); ok {
		t.Fatal("plain C name parsed as a C++ signature")
	}
}

func TestKnownClassScopesSeparatesClassesFromNamespaces(t *testing.T) {
	symbols := []Symbol{
		{Name: "_ZN5AlphaC1Ev", Mangled: "_ZN5AlphaC1Ev"},
		{Name: "node::Environment::GetNow()", Mangled: "_ZN4node11Environment6GetNowEv"},
		{Name: "_ZNK4Pair3sumEv", Mangled: "_ZNK4Pair3sumEv"},
		{Name: "_ZTVN4node11EnvironmentE", Mangled: "_ZTVN4node11EnvironmentE"},
		{Name: "_ZTI4Beta", Mangled: "_ZTI4Beta"},
		{Name: "_ZN4node8profiler14StartProfilersEPNS_11EnvironmentE", Mangled: "_ZN4node8profiler14StartProfilersEPNS_11EnvironmentE"},
		{Name: "main", Mangled: "main"},
	}
	known := KnownClassScopes(symbols)
	for _, scope := range []string{"_ZN5Alpha", "_ZN4node11Environment", "_ZN4Pair", "_ZN4Beta"} {
		if !known[scope] {
			t.Errorf("%s not recognized as a class: %v", scope, known)
		}
	}
	for _, scope := range []string{"_ZN4node8profiler", "_ZN4node6crypto"} {
		if known[scope] {
			t.Errorf("%s recognized as a class", scope)
		}
	}
}
