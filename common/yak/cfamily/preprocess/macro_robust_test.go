package preprocess

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
)

// TestDirectiveNameStopsAtComment guards the #endif// and #if(x) forms: the
// directive name is the leading identifier run, not the whole first field.
func TestDirectiveNameStopsAtComment(t *testing.T) {
	require.Equal(t, "endif", DirectiveName("#endif// no space"))
	require.Equal(t, "endif", DirectiveName("#endif/* block */"))
	require.Equal(t, "if", DirectiveName("#if(x)"))
	require.Equal(t, "define", DirectiveName("#  define X 1"))
	require.Equal(t, "", DirectiveName("#"))
}

// TestConditionalElifThenElse checks that an #elif branch does not consume the
// following #else: the else must still activate when every earlier branch is false.
func TestConditionalElifThenElse(t *testing.T) {
	cs := NewConditionalStack(&MacroEnvironment{tables: NewMacroTables()}, nil)
	cs.HandleDirective("#if 0")
	require.False(t, cs.Active())
	cs.HandleDirective("#elif 0")
	require.False(t, cs.Active())
	cs.HandleDirective("#else")
	require.True(t, cs.Active())
	cs.HandleDirective("#endif")
	require.True(t, cs.Active())
}

// TestMacroStringifyEscapesAndCollapsesWhitespace covers a multi-line argument:
// whitespace becomes one space and inner quotes are escaped.
func TestMacroStringifyEscapesAndCollapsesWhitespace(t *testing.T) {
	out, err := ExpandFunctionMacros("#define S(...) #__VA_ARGS__\nconst char* s = S(a(\"x\", \"y\"),\n  b);\n")
	require.NoError(t, err)
	require.Contains(t, out, `"a(\"x\", \"y\"), b"`)
}

func TestVariadicCommaPaste(t *testing.T) {
	const defs = "#define CODE 42\n#define LOG(msg, ...) emit(msg, ## __VA_ARGS__)\n"
	for _, tc := range []struct{ input, want string }{
		{"LOG(1)", "emit(1)"},
		{"LOG(1,)", "emit(1,)"},
		{"LOG(1, CODE)", "emit(1,42)"},
		{"LOG(1, f(2, 3), CODE)", "emit(1,f(2, 3), 42)"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			out, err := ExpandFunctionMacros(defs + tc.input + "\n")
			require.NoError(t, err)
			require.Contains(t, out, tc.want)
		})
	}
}

func TestEmptyMacroArgument(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{"__VA_ARGS__", "[]"},
		{"f(__VA_ARGS__)", "[f()]"},
		{"__VA_ARGS__ ## tail", "[tail]"},
		{"head ## __VA_ARGS__", "[head]"},
	} {
		t.Run(tc.body, func(t *testing.T) {
			out, err := ExpandFunctionMacros("#define M(...) " + tc.body + "\n[M()]\n")
			require.NoError(t, err)
			require.Contains(t, out, tc.want)
		})
	}
}

// TestGNUCommaVariadic covers `, ##__VA_ARGS__`: an empty tail removes the
// comma, and a non-empty tail keeps it as a separator for nested expansions.
func TestGNUCommaVariadic(t *testing.T) {
	out, err := ExpandFunctionMacros(`
#define LOG(fmt, ...) call(fmt, ##__VA_ARGS__)
#define NLOG(fmt, args...) ncall(fmt, ## args)
#define WRAP(...) call(@"" __VA_ARGS__)
void f() {
    LOG("a");
    LOG("a %@", value);
    NLOG("a");
    NLOG("a %@", value);
    NLOG("a %d %d", x, y);
    WRAP(@"a %@", value);
}
`)
	require.NoError(t, err)
	require.Contains(t, out, `call("a")`)
	require.NotContains(t, out, `call("a",)`)
	require.Contains(t, out, `call("a %@",value)`)
	require.Contains(t, out, `ncall("a")`)
	require.Contains(t, out, `ncall("a %@",value)`)
	require.Contains(t, out, `ncall("a %d %d",x, y)`)
	require.Contains(t, out, `call(@"" @"a %@", value)`)
	require.NotContains(t, out, `value,)`)
}

func TestGNUCommaVariadicTableRoundTrip(t *testing.T) {
	tables := ScanMacroTablesFromSource(`#define NLOG(fmt, args...) ncall(fmt, ## args)`)
	cloned := tables.Clone()
	out := ExpandSourceWithTables(`NLOG("a"); NLOG("a %@", value); NLOG("a %d %d", x, y);`, cloned)
	require.Contains(t, out, `ncall("a");`)
	require.Contains(t, out, `ncall("a %@",value);`)
	require.Contains(t, out, `ncall("a %d %d",x, y);`)
	require.NotContains(t, out, "value,)")
}

func TestConditionalIntegerSuffix(t *testing.T) {
	out, _, err := ExpandStandaloneWithMacros("#if 4294967295U > 0\nint ok;\n#else\nint bad;\n#endif\n", nil, nil)
	require.NoError(t, err)
	require.Contains(t, out, "int ok;")
	require.NotContains(t, out, "int bad;")
}

// TestMacroPasteAfterStringify covers #x##suffix: the paste must apply to the
// string literal produced by #, not leave the ## behind.
func TestMacroPasteAfterStringify(t *testing.T) {
	out, err := ExpandFunctionMacros("#define M(x) #x##_tag\nauto v = M(hi);\n")
	require.NoError(t, err)
	require.Contains(t, out, `"hi"_tag`)
}

// TestMacroBodyCommentDoesNotSwallowSemicolon covers a line comment at the end
// of a macro body: phase 3 removes it, so the caller's semicolon survives.
func TestMacroBodyCommentDoesNotSwallowSemicolon(t *testing.T) {
	out, err := ExpandFunctionMacros("#define M(x) do { x; } while(false) // note\nvoid f() { M(a); }\n")
	require.NoError(t, err)
	require.NotContains(t, out, "// note")
	require.Contains(t, out, "while(false)")
	require.Regexp(t, `while\(false\)\s*;`, out)
}

// TestConcatAdjacentStringLiterals covers translation phase 6.
func TestConcatAdjacentStringLiterals(t *testing.T) {
	require.Equal(t, `const char* s = "ab";`, ConcatAdjacentStringLiterals(`const char* s = "a" "b";`))
	require.Equal(t, `const char* s = L"ab";`, ConcatAdjacentStringLiterals(`const char* s = L"a" "b";`))
	require.Equal(t, `const char* s = "ab";`, ConcatAdjacentStringLiterals("const char* s = \"a\"\n  \"b\";"))
	// Raw strings stay separate: source concatenation would change the contents.
	require.Equal(t, `auto r = R"(a)" "b";`, ConcatAdjacentStringLiterals(`auto r = R"(a)" "b";`))
}

// TestPreprocessTUExpandsMultiLineInvocation covers a macro call whose arguments
// span source lines, which the per-line expansion used to leave untouched.
func TestPreprocessTUExpandsMultiLineInvocation(t *testing.T) {
	fs := filesys.NewVirtualFs()
	fs.AddFile("framework.hpp", "#define T(name, tag) do { name(tag); } while(false)\n")
	entry := "#include \"framework.hpp\"\nvoid f() {\n  T(run,\n    \"multi-line\");\n}\n"
	fs.AddFile("main.cpp", entry)
	config := DefaultConfig()
	config.HeaderExtensions = []string{".hpp"}
	project := BuildProject(fs, config)
	defer project.Close()
	out, err := project.PreprocessTU("main.cpp", entry)
	require.NoError(t, err)
	require.Contains(t, out, `do { run("multi-line"); } while(false)`)
}

// A macro that appears after a multi-line block comment must still expand: the
// incremental scanner has to consume comment lines for their state even when
// they cannot contain a macro, or it never sees the closing */ and treats the
// rest of the translation unit as comment text.
func TestPreprocessTUExpandsAfterMultiLineComment(t *testing.T) {
	src := "/* first line\n * second line\n */\n#define ADD_ONE(x) ((x) + 1)\nint v = ADD_ONE(1);\n"
	fs := filesys.NewVirtualFs()
	require.NoError(t, fs.WriteFile("main.c", []byte(src), 0o644))
	proj := BuildProject(fs, DefaultConfig())

	out, err := proj.PreprocessTU("main.c", src)
	require.NoError(t, err)
	require.NotContains(t, out, "ADD_ONE(")
	require.Contains(t, out, "((1) + 1)")
}
