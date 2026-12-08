package excelparser

// excelize Cols/Rows/StreamWriter/DataValidation structs reached from *File
// methods (File itself is discovered first-hand from NewFile).
//yak:reflect-keep type:github.com/xuri/excelize/v2.Cols
//yak:reflect-keep type:github.com/xuri/excelize/v2.Rows
//yak:reflect-keep type:github.com/xuri/excelize/v2.StreamWriter
//yak:reflect-keep type:github.com/xuri/excelize/v2.DataValidation

// archive/zip.Reader is the second-hop stdlib parameter of
// excelize.File.ReadZipReader (an external signature never expands further).
//yak:reflect-keep type:archive/zip.Reader

// ExcelExports 导出给yak脚本使用的Excel操作函数
var ExcelExports = map[string]interface{}{
	// 文件操作
	"NewFile": CreateExcelFile,
	"Save":    SaveExcelFile,

	// 工作表操作
	"NewSheet":        NewSheet,
	"DeleteSheet":     DeleteSheet,
	"SetSheetVisible": SetSheetVisible,

	// 单元格操作
	"WriteCell":  WriteCell,
	"SetFormula": SetFormula,

	// 样式操作
	"SetCellStyle": SetCellStyle,
	"CreateStyle":  CreateStyle,

	// 图片操作
	"InsertImage": InsertImage,

	// 现有的解析功能
	"Parse":          ParseExcelFile,
	"ParseTableOnly": ParseExcelTableOnly,
	"ParseTableFast": ParseExcelTableFast,
	"ClassifyNodes":  ClassifyNodes,
}
