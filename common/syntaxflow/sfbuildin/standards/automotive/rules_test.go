package automotive

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type sample struct {
	ID, Rule, Lang, Mode, Reason, Code string
	Line                               int // Original 1-based source line. Zero means no alert.
}

func loadSamples(t testing.TB) ([]sample, map[string]string) {
	t.Helper()
	data, err := os.ReadFile("testdata/cases.json")
	require.NoError(t, err)
	var cases []sample
	require.NoError(t, json.Unmarshal(data, &cases))
	require.Len(t, cases, 110)
	seen := make(map[string]bool)
	queries := make(map[string]string)
	for _, tc := range cases {
		require.NotEmpty(t, tc.ID)
		require.NotEmpty(t, tc.Code, tc.ID)
		require.NotEmpty(t, tc.Reason, tc.ID)
		require.GreaterOrEqual(t, tc.Line, 0, tc.ID)
		require.False(t, seen[tc.ID], tc.ID)
		seen[tc.ID] = true
		if _, ok := queries[tc.Rule]; ok {
			continue
		}
		var rule []byte
		if tc.Rule == "PROJECT-UNIT-01" {
			// Private unit conventions are data-flow controls, not standard clauses.
			rule, err = os.ReadFile("testdata/PROJECT-UNIT-01.sf")
		} else {
			rule, err = Rules.ReadFile(tc.Rule + ".sf")
		}
		require.NoError(t, err)
		frame, err := sfvm.CompileRule(string(rule))
		require.NoError(t, err, tc.Rule)
		require.Equal(t, tc.Mode, string(frame.GetRule().Mode), tc.Rule)
		require.Equal(t, tc.Lang, string(frame.GetRule().Language), tc.Rule)
		queries[tc.Rule] = string(rule)
	}
	return cases, queries
}

func checkSample(t testing.TB, tc sample, query string, reload bool) {
	t.Helper()
	lang, err := ssaconfig.ValidateLanguage(tc.Lang)
	require.NoError(t, err)
	fs := filesys.NewVirtualFs()
	fs.AddFile("sample."+tc.Lang, tc.Code)
	name := "automotive-" + uuid.NewString()
	var result *ssaapi.SyntaxFlowResult
	if tc.Mode == "source" {
		target, err := ssaapi.NewSourceQueryTargetFromFS(name, fs)
		require.NoError(t, err)
		result, err = target.SetLanguage(lang).SyntaxFlowWithError(query)
		require.NoError(t, err)
	} else {
		if reload {
			defer func() { ssadb.DeleteProgram(ssadb.GetDB(), name) }()
		} else {
			// Anonymous in-memory programs do not enter the program cache.
			name = ""
		}
		programs, err := ssaapi.ParseProjectWithFS(fs, ssaapi.WithLanguage(lang),
			ssaapi.WithMemory(!reload), ssaapi.WithProgramName(name))
		require.NoError(t, err)
		require.Len(t, programs, 1)
		p := programs[0]
		defer p.Close()
		diag := p.Program.CompileDiagnostics()
		require.False(t, diag.Incomplete(), "%s: %+v", tc.ID, diag)
		if reload {
			ssaapi.ProgramCache.Remove(name)
			p, err = ssaapi.FromDatabase(name)
			require.NoError(t, err)
			defer ssaapi.ProgramCache.Remove(name)
			defer p.Close()
			require.True(t, p.IsFromDatabase(), tc.ID)
		}
		result, err = p.SyntaxFlowWithError(query)
		require.NoError(t, err)
	}
	require.NotNil(t, result)
	require.Empty(t, result.GetErrors())
	if tc.Rule == "PROJECT-UNIT-01" {
		// A missing nested call must not make a negative example pass.
		require.Len(t, result.GetValues("ticks"), 1, tc.ID)
		require.Len(t, result.GetValues("display"), 1, tc.ID)
	}
	var lines []int
	for _, symbol := range result.GetAlertVariables() {
		for _, v := range result.GetValues(symbol) {
			r := v.GetRange()
			require.NotNil(t, r, tc.ID)
			require.NotNil(t, r.GetStart(), tc.ID)
			lines = append(lines, r.GetStart().GetLine())
		}
	}
	if tc.Line == 0 {
		require.Empty(t, lines, "%s: %s", tc.ID, tc.Reason)
	} else {
		require.Equal(t, []int{tc.Line}, lines, "%s: %s", tc.ID, tc.Reason)
	}
}

func TestAutomotiveRules(t *testing.T) {
	t.Setenv("YAK_DISABLE_C_HEADERS_AUTO_DOWNLOAD", "1")
	cases, queries := loadSamples(t)
	for _, tc := range cases {
		t.Run(tc.ID, func(t *testing.T) {
			checkSample(t, tc, queries[tc.Rule], false)
			if tc.Mode != "source" {
				t.Run("reload", func(t *testing.T) { checkSample(t, tc, queries[tc.Rule], true) })
			}
		})
	}
}

// Each operation is a complete pass over the given mode's independent files.
func BenchmarkAutomotiveRules(b *testing.B) {
	b.Setenv("YAK_DISABLE_C_HEADERS_AUTO_DOWNLOAD", "1")
	cases, queries := loadSamples(b)
	for _, mode := range []string{"source", "struct", "ssa"} {
		b.Run(mode, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				for _, tc := range cases {
					if tc.Mode == mode {
						checkSample(b, tc, queries[tc.Rule], false)
					}
				}
			}
		})
	}
}

// The alert should identify the conversion call, including when its null
// argument is on a different line and a checked call precedes it.
func TestConversionCallRange(t *testing.T) {
	t.Setenv("YAK_DISABLE_C_HEADERS_AUTO_DOWNLOAD", "1")
	const code = `#include <cstdlib>
long parse(const char* s) {
    char* end = nullptr;
    std::strtol(s, &end, 10);
    return std::strtol(
        s, nullptr, 10);
}
`
	rule, err := Rules.ReadFile("A18-0-2.sf")
	require.NoError(t, err)
	tc := sample{ID: "conversion-call-range", Rule: "A18-0-2", Lang: "cpp", Mode: "struct", Line: 5, Code: code}
	checkSample(t, tc, string(rule), false)
	checkSample(t, tc, string(rule), true)
}
