package preprocess

import (
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"strings"
	"testing"
)

func TestMacroPrescanAndRescan(t *testing.T) {
	const defs = `#define A replacement
#define PAIR(x,y) x##y, x, y, x##y
#define A1 joint
#define BOTH(x) #x, x
#define FORWARD(x) BOTH(x)
#define TEXT(...) #__VA_ARGS__
#define ID(x) x
#define FN ID
#define METHOD() FN
#define SELF SELF
#define LOOP(x) LOOP(x)
#define DROP(...)
`
	for _, tt := range [][2]string{
		{"BOTH(A)", `"A", replacement`},
		{"FORWARD(A)", `"replacement", replacement`},
		{"PAIR(A,1)", "joint, replacement, 1, joint"},
		{"PAIR(A,)", "replacement, replacement, , replacement"},
		{"PAIR(,A)", "replacement, , replacement, replacement"},
		{"TEXT(A,B,  C)", `"A,B, C"`},
		{"TEXT( A /* c */ B,C )", `"A B,C"`},
		{"FN(A) METHOD()(A)", "replacement replacement"},
		{"ID(ID(A)) ID /* spacer */ (A)", "replacement replacement"},
		{"SELF LOOP(2) SELF", "SELF LOOP(2) SELF"},
		{"DROP(ID(3)) A", "replacement"},
	} {
		got, err := ExpandFunctionMacros(defs + tt[0])
		require.NoError(t, err)
		require.Equal(t, tt[1], strings.TrimSpace(got), tt[0])
	}
}

func TestMacroBudgets(t *testing.T) {
	for _, e := range []*macroEnv{{work: maxMacroWork - 1}, {bytes: maxMacroBytes - 1}} {
		require.Equal(t, "a", e.expandSource("a"))
		require.NoError(t, e.err)
		e.expandSource("b")
		require.ErrorIs(t, e.err, ErrMacroExpansionLimit)
	}
	deep := strings.Repeat("ID(", maxMacroDepth) + "value" + strings.Repeat(")", maxMacroDepth)
	src := "#define ID(x) x\n" + deep
	out, err := ExpandFunctionMacros(src)
	require.ErrorIs(t, err, ErrMacroExpansionLimit)
	require.Empty(t, out)
	called := false
	err = VisitActiveLinesChecked(src, nil, func(int, int, string, bool) { called = true })
	require.ErrorIs(t, err, ErrMacroExpansionLimit)
	require.False(t, called)
	// Neither unused nor stringified arguments are prescanned.
	for _, body := range []string{"1", "#x"} {
		_, err = ExpandFunctionMacros("#define ID(x) " + body + "\n" + deep)
		require.NoError(t, err)
	}
	fs := filesys.NewVirtualFs()
	project := BuildProject(fs, DefaultConfig())
	defer project.Close()
	out, err = project.PreprocessTU("unit.c", src)
	require.ErrorIs(t, err, ErrMacroExpansionLimit)
	require.Empty(t, out)
}

func TestIncludeBudgetSkipsOnlyVisitedHeaders(t *testing.T) {
	fs := filesys.NewVirtualFs()
	cfg := DefaultConfig()
	cfg.MaxIncludeDepth = 1
	cfg.InlineProjectHeaders = true
	for _, name := range []string{"leaf.h", "cycle.h"} {
		require.NoError(t, fs.WriteFile(name, []byte("#include \""+name+"\"\n#define VALUE 42"), 0644))
	}
	require.NoError(t, fs.WriteFile("parent.h", []byte("#include \"leaf.h\"\n"), 0644))
	project := BuildProject(fs, cfg)
	defer project.Close()
	out, err := project.PreprocessTU("main.c", "#include \"cycle.h\"\nint n=VALUE;")
	require.NoError(t, err)
	require.Contains(t, out, "int n=42;")
	out, err = project.PreprocessTU("main.c", "#include \"parent.h\"\nint n=VALUE;")
	require.ErrorIs(t, err, ErrIncludeDepth)
	require.Empty(t, out)
}

func TestMacroOutputLimit(t *testing.T) {
	env := newMacroEnvFromTables(NewMacroTables())
	// Exercise the threshold with a flat replacement, without constructing a
	// deep or recursively multiplying definition.
	tokens := make([]macroToken, maxReplacementRun+1)
	for i := range tokens {
		tokens[i] = macroToken{macroTokPunct, "+"}
	}
	env.applyObjectMacro("TERM", "")
	env.objectBodyTokens = map[string][]macroToken{"TERM": tokens[:maxReplacementRun]}
	require.Len(t, env.expandSource("TERM"), maxReplacementRun)
	require.NoError(t, env.err)
	env.objectBodyTokens["TERM"] = tokens
	env.expandSource("TERM")
	require.ErrorIs(t, env.err, ErrMacroExpansionLimit)
}

func TestMacroDirectivesInsideLiterals(t *testing.T) {
	for _, quote := range []string{"R\"(", "u8R\"tag("} {
		end := ")\""
		if strings.Contains(quote, "tag") {
			end = ")tag\""
		}
		src := "#define VALUE 42\nconst char *s=" + quote + "\n#undef VALUE\n#define VALUE 3\n" + end + ";\nint n=VALUE;"
		out, err := ExpandFunctionMacros(src)
		require.NoError(t, err)
		require.Contains(t, out, "#define VALUE 3")
		require.Contains(t, out, "int n=42;")
		out, _, err = ExpandStandalone(src, nil)
		require.NoError(t, err)
		require.Contains(t, out, "#define VALUE 3")
		require.Contains(t, out, "int n= 42 ;")
	}
}

func TestMacroStatementRuns(t *testing.T) {
	statements := make([]macroToken, maxReplacementTokens+1)
	for i := range statements {
		statements[i] = macroToken{macroTokPunct, ";"}
	}
	require.True(t, boundedReplacement(statements[:maxReplacementTokens]))
	require.False(t, boundedReplacement(statements))
	for i := range statements[:maxReplacementRun+1] {
		statements[i] = macroToken{macroTokString, "\";\""}
	}
	require.False(t, boundedReplacement(statements[:maxReplacementRun+1]))
}

func TestMacroOnlyInlineHeadersKeepCallerLine(t *testing.T) {
	fs := filesys.NewVirtualFs()
	cfg := DefaultConfig()
	cfg.InlineProjectHeaders = true
	fs.AddFile("defs.h", "\n \n#define VALUE 42\n \t\n")
	fs.AddFile("bridge.h", "\n#include \"defs.h\"\n\n")
	fs.AddFile("impl.h", "#include \"bridge.h\"\nstatic int read_value(void){return VALUE;}\n")
	for _, file := range []string{"main.c", "main.cpp"} {
		for _, h := range []string{"defs.h", "bridge.h", "impl.h"} {
			project := BuildProject(fs, cfg)
			out, err := project.PreprocessTU(file, "#include \""+h+"\"\nint x=VALUE;")
			project.Close()
			require.NoError(t, err)
			if h == "impl.h" {
				require.Contains(t, out, "static int read_value(void){return 42;}")
				require.Contains(t, out, "int x=42;")
			} else {
				require.Equal(t, "\nint x=42;", out)
			}
		}
	}
}
