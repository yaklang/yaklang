package c2ssa

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
)

func TestPreprocessITCDeclarations(t *testing.T) {
	const src = `/* Table size **/
typedef enum {ZERO, ONE, TWO} values;
/* Allocation */
 #define ZERO 0
 #define ONE 1
 #define TWO 2
 #define MAX 10
void allocate(void) {
	long long int i = ZERO;
	long long int *ptr = (long long*)malloc(MAX * sizeof(long long));
	long unsigned int codepoint = ZERO;
	struct bits { __extension__ unsigned char present : 1; };
	const char *spelling = "long long int";
	/* long long int */
	for (long long int j = ONE; j < TWO; j++) ptr[j] = i;
}`
	fs := filesys.NewVirtualFs()
	fs.AddFile("main.c", src)
	b := CreateBuilder()
	out, err := b.WrapWithPreprocessedFS(fs, false).ReadFile("main.c")
	require.NoError(t, err)
	require.Contains(t, string(out), "enum {ZERO, ONE, TWO}")
	require.Contains(t, string(out), "i = 0;")
	require.Contains(t, string(out), "malloc(10 * sizeof(long long))")
	require.Contains(t, string(out), `"long long int"`)
	require.Contains(t, string(out), "/* long long int */")
	tree, err := Frontend(string(out), nil)
	require.NoError(t, err)
	require.Contains(t, tree.GetText(), "typedefenum{ZERO,ONE,TWO}values;")
}

func TestPreprocessCSourceDefineOrder(t *testing.T) {
	src := "enum {ZERO, ONE, TWO};\n#define ZERO 0 /* fallback\n value */\nint n = ZERO;"
	out, err := PreprocessCSource(src)
	require.NoError(t, err)
	require.Contains(t, out, "enum {ZERO, ONE, TWO};")
	require.Contains(t, out, "int n = 0;")
}

func TestAlignmentAndStorageSpecifiers(t *testing.T) {
	for _, src := range []string{
		`void f(void) { static alignas(16) double x[3], y[2]; }`,
		`void f(void) { static _Alignas(double) int x; }`,
		`void f(void) { _Alignas(16) static const int x = 0; }`,
		`int alignas = 0; int alignof = 1;`,
		`struct Block { _Alignas(8) const int word; };`,
		`_Alignas(8) _Alignas(16) int array[3];`,
		`static int _Alignas(8) data;`,
		`static alignas(16) int n; const char *word = "alignas";`,
	} {
		ast, err := Frontend(src, nil)
		require.NoError(t, err, src)
		require.NotNil(t, ast)
		require.Equal(t, strings.ReplaceAll(src, " ", "")+"<EOF>", strings.ReplaceAll(ast.GetText(), " ", ""))
	}
	for _, malformed := range []string{
		`static alignas(16) double x = ;`, `int * _Alignas(16) p;`,
	} {
		_, err := Frontend(malformed, nil)
		require.Error(t, err, malformed)
	}
}

func TestComplexDeclarationSpecifiers(t *testing.T) {
	for _, src := range []string{
		`void transform(double complex *out) { float complex temp[4]; }`,
		`_Complex double reduce(long double _Complex v) { return v; }`,
		`double complex = 3; int id(void) { return complex; }`,
	} {
		ast, err := Frontend(src, nil)
		require.NoError(t, err, src)
		require.Equal(t, strings.ReplaceAll(src, " ", "")+"<EOF>", strings.ReplaceAll(ast.GetText(), " ", ""))
	}
}
