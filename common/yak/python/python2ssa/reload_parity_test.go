package python2ssa_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestPythonImportMemberReloadParity(t *testing.T) {
	var expected map[string][]string
	for _, memory := range []bool{true, false} {
		fs := filesys.NewVirtualFs()
		fs.AddFile("views.py", `from flask import request

def remember():
    import flask
    form = request.form.get("display")
    flask.session["display"] = form
`)
		fs.AddFile("xml_view.py", `from flask import request
import xml.sax

def read_xml():
    parser = xml.sax.make_parser()
    parser.parse(request.get_data())
`)
		name := uuid.NewString()
		programs, err := ssaapi.ParseProjectWithFS(fs, ssaapi.WithLanguage(ssaconfig.PYTHON),
			ssaapi.WithProgramName(name), ssaconfig.WithCompileMemoryCompile(memory))
		require.NoError(t, err)
		require.Len(t, programs, 1)
		prog := programs[0]
		if !memory {
			t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), name) })
			ssaapi.ProgramCache.Remove(name)
			prog, err = ssaapi.FromDatabase(name)
			require.NoError(t, err)
			require.Equal(t, ssa.ProgramCacheDBRead, prog.Program.DatabaseKind)
		}
		result, err := prog.SyntaxFlowWithError(`
flask.session<getMembers>?{opcode: call} as $sessionWrites
request.form.get() as $formReads
$sessionWrites & $formReads as $sessionFlow
xml.sax.make_parser() as $parser
$parser.parse()<getActualParams> as $parseArgs
request.get_data() as $requestData
$parseArgs & $requestData as $xmlFlow
`)
		require.NoError(t, err)
		got := make(map[string][]string)
		for _, symbol := range []string{"sessionFlow", "xmlFlow"} {
			values := result.GetValues(symbol)
			require.Len(t, values, 1, "%s (memory=%v)", symbol, memory)
			got[symbol] = []string{values[0].GetRange().GetText()}
		}
		if memory {
			expected = got
		} else {
			require.Equal(t, expected, got)
		}
	}
}
