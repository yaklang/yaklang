package ssaapi

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Java imports are file scoped, even when files share a package. The package's
// accumulated imports must not choose a same-named class for a different file.
func TestJavaSamePackageFilesKeepTheirOwnImportedClasses(t *testing.T) {
	for _, tc := range []struct{ name, expression string }{
		{"constructor", "new Factory().value()"},
		{"static", "Factory.value()"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fs := filesys.NewVirtualFs()
			fs.AddFile("one/Factory.java", `package one;
public class Factory { public static String value() { return "one"; } }`)
			fs.AddFile("two/Factory.java", `package two;
public class Factory { public static String value() { return "two"; } }`)
			for _, label := range []string{"one", "two"} {
				fs.AddFile("app/Caller_"+label+".java", fmt.Sprintf(`package app;
import %s.Factory;
class Caller_%s { void run() { %sSink(%s); } }`, label, label, label, tc.expression))
			}
			progs, err := ParseProjectWithFS(fs, WithLanguage(ssaconfig.JAVA), WithProgramName(uuid.NewString()), WithMemory())
			require.NoError(t, err)
			require.Len(t, progs, 1)
			res, err := progs[0].SyntaxFlowWithError(`oneSink(* #-> as $one)
twoSink(* #-> as $two)`, QueryWithNoFinalize())
			require.NoError(t, err)
			for _, variable := range []string{"one", "two"} {
				values := res.GetValues(variable)
				var constants []interface{}
				for _, value := range values {
					if value.IsConstInst() {
						constants = append(constants, value.GetConstValue())
					}
				}
				require.Equal(t, []interface{}{variable}, constants, "%s must use its own file import; values=%v", variable, values)
			}
		})
	}
}
