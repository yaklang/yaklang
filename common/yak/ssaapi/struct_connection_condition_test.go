package ssaapi

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// The Connection rule selects functions through a nested return/type predicate.
// Unrelated return types must not inherit a matching function's condition bits.
func TestStructConnectionFunctionConditionDoesNotMatchOtherReturnTypes(t *testing.T) {
	fs := filesys.NewVirtualFs()
	var methods strings.Builder
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&methods, "String unrelated%d() { return \"ordinary%d\"; }\n", i, i)
	}
	fs.AddFile("example/Connections.java", `package example;
import java.sql.Connection;
class Connections {
`+methods.String()+`
Connection open(Connection input) { return input; }
Object direct(Connection input) { return input; }
Object reTyped(Connection input) { Object local = input; return local; }
Object unrelatedObject() { return new Object(); }
void caller(Connection input) { unrelated0(); open(input); direct(input); reTyped(input); unrelatedObject(); }
}`)
	progs, err := ParseProjectWithFS(fs, WithLanguage(ssaconfig.JAVA), WithProgramName(uuid.NewString()), WithMemory())
	require.NoError(t, err)
	require.Len(t, progs, 1)
	prog := progs[0]
	require.NotEmpty(t, prog.Program.CompileUnits)
	for _, unit := range prog.Program.CompileUnits {
		result, err := NewStructQueryTarget(prog, unit, nil).SyntaxFlowWithError(`desc(mode: "struct", language: "java")
*?{opcode:function}?{<getReturns()><typeName()>?{have:"java.sql.Connection"}} as $fun
alert $fun`, QueryWithNoFinalize())
		require.NoError(t, err)
		got := result.GetValues("fun")
		var names []string
		for _, value := range got {
			names = append(names, value.GetName())
		}
		// getReturns reads each return value's own static type, so only the method
		// that declares java.sql.Connection matches. Declaring Object keeps that
		// declaration; it does not re-type the returned Connection value.
		require.Len(t, got, 1, "only open declares a Connection return: %v", names)
		require.Contains(t, strings.Join(names, " "), "open")
		require.NotContains(t, strings.Join(names, " "), "direct")
		require.NotContains(t, strings.Join(names, " "), "reTyped")
		require.NotContains(t, strings.Join(names, " "), "unrelated")
	}
}
