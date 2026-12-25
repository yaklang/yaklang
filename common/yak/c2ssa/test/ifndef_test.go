package test

import (
	"testing"

	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestIfndefReachesBothBranches(t *testing.T) {
	const src = `
int main() {
    int mode = 0;
#ifndef OTHER
    mode = 11;
#else
    mode = 22;
#endif
    println(mode);
    return 0;
}`
	t.Run("standalone", func(t *testing.T) {
		ssatest.CheckPrintlnValue(src, []string{"phi(mode)[11,22]"}, t)
	})
	t.Run("project", func(t *testing.T) {
		fs := filesys.NewVirtualFs()
		fs.AddFile("src/main.c", src)
		ssatest.CheckSyntaxFlowWithFS(t, fs, "println(* #-> as $target)", map[string][]string{
			"target": {"11", "22"},
		}, true, ssaapi.WithLanguage(ssaconfig.C))
	})
}

func TestIfndefBuildMarker(t *testing.T) {
	const src = `
#ifndef OTHER
#error "OTHER missing"
#define MARKER
#endif
int main() {
    int mode = 0;
#ifdef MARKER
    mode = 11;
#else
    mode = 22;
#endif
    println(mode);
    return 0;
}`
	ssatest.CheckPrintlnValue(src, []string{"phi(mode)[11,22]"}, t)
}

func TestIfndefDeclarationScope(t *testing.T) {
	const src = `
#define DEFAULT 11
int main() {
#ifndef OTHER
    int mode = DEFAULT;
#else
    int mode = 22;
#endif
    println(mode);
    return 0;
}`
	ssatest.CheckPrintlnValue(src, []string{"phi(mode)[11,22]"}, t)
	fs := filesys.NewVirtualFs()
	fs.AddFile("src/main.c", src)
	ssatest.CheckSyntaxFlowWithFS(t, fs, "println(* #-> as $target)", map[string][]string{
		"target": {"11", "22"},
	}, true, ssaapi.WithLanguage(ssaconfig.C))
}
