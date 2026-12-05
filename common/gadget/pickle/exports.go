// Package pickle 是 vulncheck-oss/go-exploit 的 pickle 子包的本地化移植（Apache-2.0）。
// 原项目：https://github.com/vulncheck-oss/go-exploit
//
// 提供 Python pickle 载荷的组装能力：低层 opcode 发射器 + Fragment 组合，
// 以及 CreateOSSystem / CreateExec / CreateEval 等常用 RCE 预设。
package pickle

var Exports = map[string]interface{}{
	// 常用预设
	"CreateOSSystem":        CreateOSSystem,
	"CreateNTSystem":        CreateNTSystem,
	"CreateExec":            CreateExec,
	"CreateEval":            CreateEval,
	"CreateSubprocessPopen": CreateSubprocessPopen,
	// 组合与解析
	"Dump":        Dump,
	"Disassemble": Disassemble,
	"Str":         Str,
	"Int":         Int,
	"Bool":        Bool,
	"None":        None,
	"TupleOf":     TupleOf,
	"ListOf":      ListOf,
	"DictOf":      DictOf,
	"Call":        Call,
	"Method":      Method,
	"Build":       Build,
	// 低层字符串/字节发射器
	"Global":          Global,
	"BinUnicode":      BinUnicode,
	"ShortBinUnicode": ShortBinUnicode,
	"BinBytes":        BinBytes,
	"ShortBinBytes":   ShortBinBytes,
}
