// Package dotnet 是 vulncheck-oss/go-exploit 的 dotnet 子包的本地化移植（Apache-2.0）。
// 原项目：https://github.com/vulncheck-oss/go-exploit
//
// 覆盖 .NET 反序列化载荷生成：BinaryFormatter / LOSFormatter / SOAPFormatter 三种序列化格式，
// 以及 TypeConfuseDelegate、TextFormattingRunProperties、DataSet、WindowsIdentity 等 gadget
// 与 ASP.NET ViewState 加密（machineKey）支持。
package dotnet

// 序列化格式常量（与上游一致，可直接传给各 Create* 函数的 formatter 参数）
const (
	FormatterBinaryFormatter             = BinaryFormatter
	FormatterLOSFormatter                = LOSFormatter
	FormatterSOAPFormatter               = SOAPFormatter
	FormatterSOAPFormatterWithExceptions = SOAPFormatterWithExceptions
)

var Exports = map[string]interface{}{
	// 序列化格式
	"BinaryFormatter":             BinaryFormatter,
	"LOSFormatter":                LOSFormatter,
	"SOAPFormatter":               SOAPFormatter,
	"SOAPFormatterWithExceptions": SOAPFormatterWithExceptions,

	// 常用 gadget：cmd 执行
	"CreateTypeConfuseDelegate":         CreateTypeConfuseDelegate,
	"CreateTextFormattingRunProperties": CreateTextFormattingRunProperties,
	"CreateWindowsIdentity":             CreateWindowsIdentity,
	"CreateClaimsPrincipal":             CreateClaimsPrincipal,
	"CreateObjectDataProvider":          CreateObjectDataProvider,
	"CreateDataSet":                     CreateDataSet,
	"CreateDataSetTypeSpoof":            CreateDataSetTypeSpoof,
	"CreateDataSetXMLDiffGram":          CreateDataSetXMLDiffGram,
	// 类加载 / 其他
	"CreateObjectRef":          CreateObjectRef,
	"CreateVeeamCryptoKeyInfo": CreateVeeamCryptoKeyInfo,
	"CreateDLLReflection":      CreateDLLReflection,
	"CreateAxHostStateDLL":     CreateAxHostStateDLL,
	// ViewState
	"CreateViewstatePayload": CreateViewstatePayload,
	"GenerateViewstateHMAC":  GenerateViewstateHMAC,
	"EncryptViewState":       EncryptViewState,
	"Protect":                Protect,
	"DeriveKeys":             DeriveKeys,
	"FormatLOS":              FormatLOS,
	"ReadGadget":             ReadGadget,
}
