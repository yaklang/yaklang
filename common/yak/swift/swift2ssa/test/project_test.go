package test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	ssatest "github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

func TestSwiftMultiFileProject(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("Sources/Support.swift", `
import Foundation

func helper(_ value: Int) -> Int {
    return value + 1
}

struct Model {
    let name: String
    func greet() -> String {
        return name
    }
}
`)
	vf.AddFile("Sources/Main.swift", `
import Foundation

func render(_ model: Model) -> String {
    return model.greet()
}

let model = Model(name: "cross-file")
let number = helper(4)
println(render(model))
println(number)
`)
	ssatest.CheckWithFS(vf, t, func(progs ssaapi.Programs) error {
		require.NotEmpty(t, progs)
		prog := progs[0]
		require.NotEmpty(t, prog.Ref("helper"))
		require.NotEmpty(t, prog.Ref("render"))
		require.NotEmpty(t, prog.Ref("Model"))
		return nil
	}, ssaapi.WithLanguage(ssaconfig.SWIFT), ssaapi.WithMemory())

	ssatest.CheckSyntaxFlowWithFS(t, vf, `println(* #-> * as $source)`, map[string][]string{
		"source": {`"cross-file"`, "4"},
	}, true, ssaapi.WithLanguage(ssaconfig.SWIFT), ssaapi.WithMemory())
}

func TestSwiftMultiFileExtensionAcrossFiles(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("Point.swift", `
struct Point {
    var x: Int
    var y: Int
}
`)
	vf.AddFile("Point+Math.swift", `
extension Point {
    func total() -> Int {
        return x + y
    }
}

func run() -> Int {
    let point = Point(x: 5, y: 6)
    return point.total()
}

println(run())
`)
	ssatest.CheckWithFS(vf, t, func(progs ssaapi.Programs) error {
		require.NotEmpty(t, progs)
		prog := progs[0]
		require.NotEmpty(t, prog.Ref("run"))
		require.NotEmpty(t, prog.Ref("Point"))
		return nil
	}, ssaapi.WithLanguage(ssaconfig.SWIFT), ssaapi.WithMemory())

	ssatest.CheckSyntaxFlowWithFS(t, vf, `println(* #-> * as $source)`, map[string][]string{
		"source": {"5", "6"},
	}, true, ssaapi.WithLanguage(ssaconfig.SWIFT), ssaapi.WithMemory())
}
