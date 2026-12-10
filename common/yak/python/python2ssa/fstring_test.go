package python2ssa

import (
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"os"
	"path/filepath"
	"testing"
)

func TestFrontendPEP701FStrings(t *testing.T) {
	cases := map[string]string{
		"BenchmarkTest00005 adjacent literals": `result = (f'The beginning of file: \'{filename}\' is:\n\n' f'{escape_for_html(fd.read(1000).decode('utf-8'))}')`,
		"BenchmarkTest00265 indexing":          `result = f'Record found with name {e['uid']}<br>'`,
		"BenchmarkTest00923 double quotes":     `result = f"expected parameter \'{"BenchmarkTest00923"}\'."`,
		"BenchmarkTest01183 decoding":          `result = f'{escape_for_html(fd.read(1000).decode('utf-8'))}'`,
		"comment and same-quote multiline":     "result = f\"{\r\n  record[\"key\"]  # comment with \" and }\r\n}\"",
		"escaped braces and format spec":       `result = f"{{hello}} {x:10s} {x:{width}.{places}f}"`,
		"nested f-strings":                     `result = f"{f"{d["key"]}"}"`,
		"triple-quoted nested literal": `result = f"""{"""nested
string"""}"""`,
		"raw and escaped quotes":              `result = RF"prefix \" {d["key"]}"`,
		"raw and regular strings and comment": `result = (r"f'{x}" "escaped \" quote" """regular f"{x}" string""") # f"{broken`,
	}
	for name, code := range cases {
		t.Run(name, func(t *testing.T) {
			ast, err := Frontend(code + "\nnext_statement = 1\n")
			require.NoError(t, err)
			require.NotNil(t, ast)
			ssa.ReleaseASTRoot(ast)
		})
	}
}

func TestBenchmarkPythonCorpusParses(t *testing.T) {
	root := os.Getenv("YAK_TEST_BENCHMARK_PYTHON")
	if root == "" {
		t.Skip("set YAK_TEST_BENCHMARK_PYTHON to the BenchmarkPython testcode directory")
	}
	paths, err := filepath.Glob(filepath.Join(root, "BenchmarkTest*.py"))
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		ast, err := Frontend(string(raw))
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(path), err)
		}
		ssa.ReleaseASTRoot(ast)
	}
	t.Logf("parsed %d BenchmarkPython files", len(paths))
}
