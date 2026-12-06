package c2ssa

import (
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
