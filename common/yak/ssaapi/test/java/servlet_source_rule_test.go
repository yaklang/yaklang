package java

import (
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestServletIndirectSourceRuleUsesRegisteredNatives(t *testing.T) {
	rule, err := os.ReadFile("../../../../syntaxflow/sfbuildin/buildin/java/lib/user-input-http-source/java-servlet-params.sf")
	require.NoError(t, err)
	prog, err := ssaapi.Parse(`import javax.servlet.http.HttpServletRequest;
class Handler {
void arbitraryName(HttpServletRequest request) {
println(request.getQueryString());
println(request.getParameterValues("key"));
}
}`, ssaapi.WithLanguage(ssaconfig.JAVA))
	require.NoError(t, err)
	result, err := prog.SyntaxFlowWithError(string(rule))
	require.NoError(t, err)
	require.NotEmpty(t, result.GetValues("indirectQueryString"))
	require.NotEmpty(t, result.GetValues("indirectParamValues"))
}

func TestServletForwardingAcrossFiles(t *testing.T) {
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MIN_FILES", "1")
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MIN_BYTES", "0")
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MIN_UNITS", "1")
	rule, err := os.ReadFile("../../../../syntaxflow/sfbuildin/buildin/java/lib/user-input-http-source/java-servlet-params.sf")
	require.NoError(t, err)
	for _, tc := range []struct {
		name   string
		memory bool
	}{{"memory", true}, {"reload", false}} {
		t.Run(tc.name, func(t *testing.T) {
			fs := filesys.NewVirtualFs()
			fs.AddFile("web/Handler.java", `package web;
import javax.servlet.http.HttpServletRequest;
import vendor.api.Factory;
import web.util.RequestValues;
class Handler {
    void handle(HttpServletRequest request) throws Exception {
        Factory.launch("caller");
        web.util.RequestValues values = new web.util.RequestValues(request);
        accept(values.fetch("key"));
        accept(web.util.RequestValues.open(request));
        read(RequestValues.text(request));
        discard(values.fetch(1));
        discard(web.util.RequestValues.open(1));
    }
}`)
			fs.AddFile("web/OtherHandler.java", `package web;
import vendor.util.RequestValues;
class OtherHandler {
    void handle() { RequestValues.text("unrelated"); }
}`)
			fs.AddFile("web/util/RequestValues.java", `package web.util;
import java.io.BufferedReader;
import javax.servlet.http.HttpServletRequest;
import vendor.api.Factory;
public class RequestValues {
    private final HttpServletRequest request;
    public RequestValues(HttpServletRequest request) {
        Factory.launch("constructor");
        this.request = request;
    }
    public String fetch(int index) { return "fixed"; }
    public String fetch(String name) { return request.getParameter(name); }
    public static BufferedReader open(int index) { return null; }
    public static BufferedReader open(HttpServletRequest request) throws Exception { return request.getReader(); }
    public static String text(HttpServletRequest request) throws Exception {
        return readLine(request.getReader());
    }
    private static String readLine(BufferedReader reader) throws Exception {
        return reader.readLine();
    }
}`)
			name := uuid.NewString()
			programs, err := ssaapi.ParseProjectWithFS(fs, ssaapi.WithLanguage(ssaconfig.JAVA), ssaapi.WithProgramName(name),
				ssaconfig.WithCompileMemoryCompile(tc.memory), ssaconfig.WithCompileIrCacheMax(256))
			require.NoError(t, err)
			require.Len(t, programs, 1)
			prog := programs[0]
			if !tc.memory {
				t.Cleanup(func() { ssadb.DeleteProgram(ssadb.GetDB(), name) })
				prog, err = ssaapi.FromDatabase(name)
				require.NoError(t, err)
			}
			result, err := prog.SyntaxFlowWithError(string(rule) + "\n" + `read(* #{until: "* & $directInput"}-> as $body)`)
			require.NoError(t, err)
			require.Len(t, result.GetValues("directInput"), 3)
			require.Len(t, result.GetValues("body"), 1)
			calls, err := prog.SyntaxFlowWithError(`accept(* as $args)`)
			require.NoError(t, err)
			require.Len(t, calls.GetValues("args"), 2)
			var forwarded, args []int64
			for _, value := range result.GetValues("forwarded") {
				forwarded = append(forwarded, value.GetId())
			}
			for _, value := range calls.GetValues("args") {
				args = append(args, value.GetId())
			}
			require.ElementsMatch(t, args, forwarded)
			factory, err := prog.SyntaxFlowWithError(`Factory.launch(*<slice(index=1)> as $labels)`)
			require.NoError(t, err)
			var labels []any
			for _, value := range factory.GetValues("labels") {
				labels = append(labels, value.GetConstValue())
			}
			require.ElementsMatch(t, []any{"caller", "constructor"}, labels)
		})
	}
}
