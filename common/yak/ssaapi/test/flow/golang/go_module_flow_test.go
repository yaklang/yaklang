package golang_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestGoRootPackageFlow(t *testing.T) {
	for _, layout := range []struct{ name, path, dir string }{
		{"root", "site.local/flow", ""},
		{"inner", "site.local/flow/items", "items/"},
		{"nested", "site.local/other", "library/"},
		{"implicit", "site.local/flow", ""},
	} {
		for _, ret := range []string{"a", "b"} {
			t.Run(layout.name+"/"+ret, func(t *testing.T) {
				files := map[string]string{
					"go.mod":               "module site.local/flow\n\ngo 1.21\n",
					layout.dir + "part.go": "package items\nfunc Pick(a,b int)int{return " + ret + "}\n",
					"cmd/app/main.go":      "package main\nimport it \"" + layout.path + "\"\nfunc origin()int{return 4}\nfunc observe(x int){}\nfunc main(){observe(it.Pick(origin(),2))}\n",
				}
				if layout.name == "implicit" {
					files["cmd/app/main.go"] = strings.NewReplacer("import it ", "import ", "it.Pick", "items.Pick").Replace(files["cmd/app/main.go"])
				}
				if layout.name == "nested" {
					files["library/go.mod"] = "module site.local/other\n"
				}
				flow.CheckFiles(t, ssaconfig.GO, files, ret == "a", flow.Backward, flow.Forward)
			})
		}
	}
}
