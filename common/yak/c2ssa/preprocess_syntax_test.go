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

func TestUnexpandedZendDeclarations(t *testing.T) {
	const src = `ZEND_BEGIN_ARG_WITH_RETURN_TYPE_INFO_EX(first, 0, 0, IS_LONG, 0)
ZEND_END_ARG_INFO()
ZEND_BEGIN_ARG_WITH_RETURN_TYPE_INFO_EX(second, 0, 0, IS_LONG, 0)
ZEND_ARG_TYPE_INFO(0, param, IS_LONG, 0)
ZEND_END_ARG_INFO()
static const zend_function_entry entries[] = {
  ZEND_FE(first, arg(first))
  ZEND_FE(second, second)
  ZEND_RAW_FENTRY("raw", NULL, info, FLAGS, NULL, NULL)
  ZEND_FE_END
};
int after(void) { return probe(32); }`
	ast, err := Frontend(src, nil)
	require.NoError(t, err)
	require.Contains(t, ast.GetText(), "probe(32)")
	require.Equal(t, 12, ast.GetStop().GetLine())
	for _, invalid := range []string{
		"int a[] = { one(x) two(x) };",
		"int f(void) { ZEND_FE(a, b) ZEND_FE_END }",
		"int a[] = { ZEND_FE(a, b) ZEND_FE_END }; int broken = ;",
	} {
		_, err := Frontend(invalid, nil)
		require.Error(t, err, invalid)
	}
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
