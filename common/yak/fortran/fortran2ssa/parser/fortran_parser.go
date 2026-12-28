// Code generated from ./Fortran.g4 by ANTLR 4.13.2. DO NOT EDIT.

package fortranparser // Fortran
import (
	"fmt"
	"strconv"
	"sync"

	"github.com/yaklang/antlr/v4"
)

// Suppress unused import errors
var _ = fmt.Printf
var _ = strconv.Itoa
var _ = sync.Once{}

type FortranParser struct {
	*antlr.BaseParser
}

var FortranParserStaticData struct {
	once                   sync.Once
	serializedATN          []int32
	LiteralNames           []string
	SymbolicNames          []string
	RuleNames              []string
	PredictionContextCache *antlr.PredictionContextCache
	atn                    *antlr.ATN
	decisionToDFA          []*antlr.DFA
}

func fortranParserInit() {
	staticData := &FortranParserStaticData
	staticData.LiteralNames = []string{
		"", "'('", "','", "')'", "'='", "'=>'", "'*'", "'**'", "'+'", "'-'",
		"'/'", "'%'", "", "", "'.true.'", "'.false.'", "'.and.'", "'.or.'",
		"'.not.'", "'.eqv.'", "'.neqv.'", "'.eq.'", "'.ne.'", "'.lt.'", "'.le.'",
		"'.gt.'", "'.ge.'", "'program'", "'module'", "'subroutine'", "'function'",
		"'contains'", "'end'", "'endprogram'", "'endmodule'", "'endsubroutine'",
		"'endfunction'", "'endif'", "'enddo'", "'if'", "'then'", "'elseif'",
		"'else'", "'do'", "'while'", "'print'", "'write'", "'read'", "'call'",
		"'return'", "'use'", "'implicit'", "'integer'", "'real'", "'logical'",
		"'character'", "'double'", "'type'", "'class'", "'procedure'", "'result'",
		"'recursive'", "'pure'", "'elemental'", "", "", "", "", "", "", "",
		"", "", "", "';'",
	}
	staticData.SymbolicNames = []string{
		"", "", "", "", "", "", "", "", "", "", "", "", "REL_OP", "LOGICAL_OP",
		"DOT_TRUE", "DOT_FALSE", "DOT_AND", "DOT_OR", "DOT_NOT", "DOT_EQV",
		"DOT_NEQV", "DOT_EQ", "DOT_NE", "DOT_LT", "DOT_LE", "DOT_GT", "DOT_GE",
		"PROGRAM", "MODULE", "SUBROUTINE", "FUNCTION", "CONTAINS", "END", "ENDPROGRAM",
		"ENDMODULE", "ENDSUBROUTINE", "ENDFUNCTION", "ENDIF", "ENDDO", "IF",
		"THEN", "ELSEIF", "ELSE", "DO", "WHILE", "PRINT", "WRITE", "READ", "CALL",
		"RETURN", "USE", "IMPLICIT", "INTEGER", "REAL", "LOGICAL", "CHARACTER",
		"DOUBLE", "TYPE", "CLASS", "PROCEDURE", "RESULT", "RECURSIVE", "PURE",
		"ELEMENTAL", "REAL_LITERAL", "INT_LITERAL", "STRING_LITERAL", "ID",
		"COMMENT", "WS", "NL", "LINE_CONT", "LEAD_CONT", "OTHER", "SEMI",
	}
	staticData.RuleNames = []string{
		"translation_unit", "unmatched_end", "program", "module", "subroutine",
		"function", "program_statement", "module_statement", "subroutine_statement",
		"function_statement", "parameters", "keyword_argument", "function_result",
		"end_program_statement", "end_module_statement", "end_subroutine_statement",
		"end_function_statement", "statement", "do_statement", "while_statement",
		"loop_control_expression", "end_do_loop_statement", "elseif_clause",
		"else_clause", "end_if_statement", "format_identifier", "control_list",
		"output_item_list", "expression", "parenthesized_expression", "argument_list",
		"ident",
	}
	staticData.PredictionContextCache = antlr.NewPredictionContextCache()
	staticData.serializedATN = []int32{
		4, 1, 74, 549, 2, 0, 7, 0, 2, 1, 7, 1, 2, 2, 7, 2, 2, 3, 7, 3, 2, 4, 7,
		4, 2, 5, 7, 5, 2, 6, 7, 6, 2, 7, 7, 7, 2, 8, 7, 8, 2, 9, 7, 9, 2, 10, 7,
		10, 2, 11, 7, 11, 2, 12, 7, 12, 2, 13, 7, 13, 2, 14, 7, 14, 2, 15, 7, 15,
		2, 16, 7, 16, 2, 17, 7, 17, 2, 18, 7, 18, 2, 19, 7, 19, 2, 20, 7, 20, 2,
		21, 7, 21, 2, 22, 7, 22, 2, 23, 7, 23, 2, 24, 7, 24, 2, 25, 7, 25, 2, 26,
		7, 26, 2, 27, 7, 27, 2, 28, 7, 28, 2, 29, 7, 29, 2, 30, 7, 30, 2, 31, 7,
		31, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1,
		0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 5, 0, 84, 8, 0, 10, 0, 12,
		0, 87, 9, 0, 1, 0, 1, 0, 1, 1, 1, 1, 5, 1, 93, 8, 1, 10, 1, 12, 1, 96,
		9, 1, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2,
		1, 2, 5, 2, 110, 8, 2, 10, 2, 12, 2, 113, 9, 2, 1, 2, 1, 2, 1, 3, 1, 3,
		1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 5, 3, 129,
		8, 3, 10, 3, 12, 3, 132, 9, 3, 1, 3, 1, 3, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4,
		1, 4, 5, 4, 142, 8, 4, 10, 4, 12, 4, 145, 9, 4, 1, 4, 1, 4, 1, 5, 1, 5,
		1, 5, 1, 5, 1, 5, 1, 5, 5, 5, 155, 8, 5, 10, 5, 12, 5, 158, 9, 5, 1, 5,
		1, 5, 1, 6, 1, 6, 3, 6, 164, 8, 6, 1, 7, 1, 7, 1, 7, 1, 8, 5, 8, 170, 8,
		8, 10, 8, 12, 8, 173, 9, 8, 1, 8, 1, 8, 1, 8, 3, 8, 178, 8, 8, 1, 9, 5,
		9, 181, 8, 9, 10, 9, 12, 9, 184, 9, 9, 1, 9, 1, 9, 1, 9, 3, 9, 189, 8,
		9, 1, 9, 3, 9, 192, 8, 9, 1, 10, 1, 10, 1, 10, 3, 10, 197, 8, 10, 1, 10,
		1, 10, 1, 10, 3, 10, 202, 8, 10, 5, 10, 204, 8, 10, 10, 10, 12, 10, 207,
		9, 10, 3, 10, 209, 8, 10, 1, 10, 1, 10, 1, 11, 1, 11, 1, 11, 1, 11, 1,
		12, 1, 12, 1, 12, 1, 12, 1, 12, 1, 13, 1, 13, 1, 13, 3, 13, 225, 8, 13,
		3, 13, 227, 8, 13, 1, 13, 1, 13, 3, 13, 231, 8, 13, 3, 13, 233, 8, 13,
		1, 14, 1, 14, 1, 14, 3, 14, 238, 8, 14, 3, 14, 240, 8, 14, 1, 14, 1, 14,
		3, 14, 244, 8, 14, 3, 14, 246, 8, 14, 1, 15, 1, 15, 1, 15, 3, 15, 251,
		8, 15, 3, 15, 253, 8, 15, 1, 15, 1, 15, 3, 15, 257, 8, 15, 3, 15, 259,
		8, 15, 1, 16, 1, 16, 1, 16, 3, 16, 264, 8, 16, 3, 16, 266, 8, 16, 1, 16,
		1, 16, 3, 16, 270, 8, 16, 3, 16, 272, 8, 16, 1, 17, 1, 17, 1, 17, 1, 17,
		1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 3, 17, 284, 8, 17, 1, 17, 3,
		17, 287, 8, 17, 1, 17, 3, 17, 290, 8, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1,
		17, 3, 17, 297, 8, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 3, 17, 304, 8,
		17, 1, 17, 1, 17, 1, 17, 3, 17, 309, 8, 17, 1, 17, 1, 17, 1, 17, 1, 17,
		5, 17, 315, 8, 17, 10, 17, 12, 17, 318, 9, 17, 1, 17, 1, 17, 5, 17, 322,
		8, 17, 10, 17, 12, 17, 325, 9, 17, 1, 17, 1, 17, 5, 17, 329, 8, 17, 10,
		17, 12, 17, 332, 9, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17,
		1, 17, 1, 17, 1, 17, 5, 17, 344, 8, 17, 10, 17, 12, 17, 347, 9, 17, 1,
		17, 5, 17, 350, 8, 17, 10, 17, 12, 17, 353, 9, 17, 1, 17, 3, 17, 356, 8,
		17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17,
		1, 17, 1, 17, 1, 17, 1, 17, 5, 17, 372, 8, 17, 10, 17, 12, 17, 375, 9,
		17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 5, 17, 382, 8, 17, 10, 17, 12, 17,
		385, 9, 17, 1, 17, 1, 17, 5, 17, 389, 8, 17, 10, 17, 12, 17, 392, 9, 17,
		3, 17, 394, 8, 17, 1, 18, 1, 18, 1, 18, 1, 18, 1, 18, 3, 18, 401, 8, 18,
		1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 20, 1, 20, 1, 20, 1, 20, 1, 20, 5,
		20, 413, 8, 20, 10, 20, 12, 20, 416, 9, 20, 1, 21, 1, 21, 1, 21, 3, 21,
		421, 8, 21, 1, 21, 1, 21, 3, 21, 425, 8, 21, 3, 21, 427, 8, 21, 1, 22,
		1, 22, 1, 22, 3, 22, 432, 8, 22, 1, 22, 1, 22, 1, 22, 1, 22, 1, 22, 1,
		22, 1, 22, 1, 22, 1, 22, 5, 22, 443, 8, 22, 10, 22, 12, 22, 446, 9, 22,
		1, 23, 1, 23, 1, 23, 1, 23, 1, 23, 1, 23, 5, 23, 454, 8, 23, 10, 23, 12,
		23, 457, 9, 23, 1, 24, 1, 24, 1, 24, 3, 24, 462, 8, 24, 1, 25, 1, 25, 1,
		25, 1, 25, 1, 25, 3, 25, 469, 8, 25, 1, 26, 5, 26, 472, 8, 26, 10, 26,
		12, 26, 475, 9, 26, 1, 27, 1, 27, 1, 27, 5, 27, 480, 8, 27, 10, 27, 12,
		27, 483, 9, 27, 1, 28, 1, 28, 1, 28, 1, 28, 1, 28, 1, 28, 1, 28, 1, 28,
		1, 28, 1, 28, 1, 28, 1, 28, 1, 28, 3, 28, 498, 8, 28, 1, 28, 1, 28, 1,
		28, 1, 28, 1, 28, 1, 28, 1, 28, 1, 28, 1, 28, 1, 28, 1, 28, 1, 28, 1, 28,
		1, 28, 1, 28, 5, 28, 515, 8, 28, 10, 28, 12, 28, 518, 9, 28, 1, 29, 1,
		29, 1, 29, 1, 29, 1, 30, 1, 30, 1, 30, 1, 30, 3, 30, 528, 8, 30, 1, 30,
		1, 30, 1, 30, 1, 30, 1, 30, 3, 30, 535, 8, 30, 1, 30, 5, 30, 538, 8, 30,
		10, 30, 12, 30, 541, 9, 30, 3, 30, 543, 8, 30, 1, 30, 1, 30, 1, 31, 1,
		31, 1, 31, 0, 1, 56, 32, 0, 2, 4, 6, 8, 10, 12, 14, 16, 18, 20, 22, 24,
		26, 28, 30, 32, 34, 36, 38, 40, 42, 44, 46, 48, 50, 52, 54, 56, 58, 60,
		62, 0, 11, 1, 0, 32, 36, 1, 0, 70, 70, 1, 0, 61, 63, 2, 0, 52, 56, 61,
		63, 1, 0, 52, 59, 2, 0, 57, 57, 67, 67, 2, 0, 32, 36, 70, 70, 2, 1, 3,
		3, 70, 70, 2, 0, 8, 9, 18, 18, 2, 0, 6, 6, 10, 11, 1, 0, 8, 9, 626, 0,
		85, 1, 0, 0, 0, 2, 90, 1, 0, 0, 0, 4, 97, 1, 0, 0, 0, 6, 116, 1, 0, 0,
		0, 8, 135, 1, 0, 0, 0, 10, 148, 1, 0, 0, 0, 12, 161, 1, 0, 0, 0, 14, 165,
		1, 0, 0, 0, 16, 171, 1, 0, 0, 0, 18, 182, 1, 0, 0, 0, 20, 193, 1, 0, 0,
		0, 22, 212, 1, 0, 0, 0, 24, 216, 1, 0, 0, 0, 26, 232, 1, 0, 0, 0, 28, 245,
		1, 0, 0, 0, 30, 258, 1, 0, 0, 0, 32, 271, 1, 0, 0, 0, 34, 393, 1, 0, 0,
		0, 36, 400, 1, 0, 0, 0, 38, 402, 1, 0, 0, 0, 40, 407, 1, 0, 0, 0, 42, 426,
		1, 0, 0, 0, 44, 431, 1, 0, 0, 0, 46, 447, 1, 0, 0, 0, 48, 461, 1, 0, 0,
		0, 50, 468, 1, 0, 0, 0, 52, 473, 1, 0, 0, 0, 54, 476, 1, 0, 0, 0, 56, 497,
		1, 0, 0, 0, 58, 519, 1, 0, 0, 0, 60, 523, 1, 0, 0, 0, 62, 546, 1, 0, 0,
		0, 64, 84, 5, 70, 0, 0, 65, 66, 3, 4, 2, 0, 66, 67, 5, 70, 0, 0, 67, 84,
		1, 0, 0, 0, 68, 69, 3, 6, 3, 0, 69, 70, 5, 70, 0, 0, 70, 84, 1, 0, 0, 0,
		71, 72, 3, 8, 4, 0, 72, 73, 5, 70, 0, 0, 73, 84, 1, 0, 0, 0, 74, 75, 3,
		10, 5, 0, 75, 76, 5, 70, 0, 0, 76, 84, 1, 0, 0, 0, 77, 78, 3, 34, 17, 0,
		78, 79, 5, 70, 0, 0, 79, 84, 1, 0, 0, 0, 80, 81, 3, 2, 1, 0, 81, 82, 5,
		70, 0, 0, 82, 84, 1, 0, 0, 0, 83, 64, 1, 0, 0, 0, 83, 65, 1, 0, 0, 0, 83,
		68, 1, 0, 0, 0, 83, 71, 1, 0, 0, 0, 83, 74, 1, 0, 0, 0, 83, 77, 1, 0, 0,
		0, 83, 80, 1, 0, 0, 0, 84, 87, 1, 0, 0, 0, 85, 83, 1, 0, 0, 0, 85, 86,
		1, 0, 0, 0, 86, 88, 1, 0, 0, 0, 87, 85, 1, 0, 0, 0, 88, 89, 5, 0, 0, 1,
		89, 1, 1, 0, 0, 0, 90, 94, 7, 0, 0, 0, 91, 93, 8, 1, 0, 0, 92, 91, 1, 0,
		0, 0, 93, 96, 1, 0, 0, 0, 94, 92, 1, 0, 0, 0, 94, 95, 1, 0, 0, 0, 95, 3,
		1, 0, 0, 0, 96, 94, 1, 0, 0, 0, 97, 98, 3, 12, 6, 0, 98, 111, 5, 70, 0,
		0, 99, 110, 5, 70, 0, 0, 100, 101, 3, 8, 4, 0, 101, 102, 5, 70, 0, 0, 102,
		110, 1, 0, 0, 0, 103, 104, 3, 10, 5, 0, 104, 105, 5, 70, 0, 0, 105, 110,
		1, 0, 0, 0, 106, 107, 3, 34, 17, 0, 107, 108, 5, 70, 0, 0, 108, 110, 1,
		0, 0, 0, 109, 99, 1, 0, 0, 0, 109, 100, 1, 0, 0, 0, 109, 103, 1, 0, 0,
		0, 109, 106, 1, 0, 0, 0, 110, 113, 1, 0, 0, 0, 111, 109, 1, 0, 0, 0, 111,
		112, 1, 0, 0, 0, 112, 114, 1, 0, 0, 0, 113, 111, 1, 0, 0, 0, 114, 115,
		3, 26, 13, 0, 115, 5, 1, 0, 0, 0, 116, 117, 3, 14, 7, 0, 117, 130, 5, 70,
		0, 0, 118, 129, 5, 70, 0, 0, 119, 120, 3, 8, 4, 0, 120, 121, 5, 70, 0,
		0, 121, 129, 1, 0, 0, 0, 122, 123, 3, 10, 5, 0, 123, 124, 5, 70, 0, 0,
		124, 129, 1, 0, 0, 0, 125, 126, 3, 34, 17, 0, 126, 127, 5, 70, 0, 0, 127,
		129, 1, 0, 0, 0, 128, 118, 1, 0, 0, 0, 128, 119, 1, 0, 0, 0, 128, 122,
		1, 0, 0, 0, 128, 125, 1, 0, 0, 0, 129, 132, 1, 0, 0, 0, 130, 128, 1, 0,
		0, 0, 130, 131, 1, 0, 0, 0, 131, 133, 1, 0, 0, 0, 132, 130, 1, 0, 0, 0,
		133, 134, 3, 28, 14, 0, 134, 7, 1, 0, 0, 0, 135, 136, 3, 16, 8, 0, 136,
		143, 5, 70, 0, 0, 137, 142, 5, 70, 0, 0, 138, 139, 3, 34, 17, 0, 139, 140,
		5, 70, 0, 0, 140, 142, 1, 0, 0, 0, 141, 137, 1, 0, 0, 0, 141, 138, 1, 0,
		0, 0, 142, 145, 1, 0, 0, 0, 143, 141, 1, 0, 0, 0, 143, 144, 1, 0, 0, 0,
		144, 146, 1, 0, 0, 0, 145, 143, 1, 0, 0, 0, 146, 147, 3, 30, 15, 0, 147,
		9, 1, 0, 0, 0, 148, 149, 3, 18, 9, 0, 149, 156, 5, 70, 0, 0, 150, 155,
		5, 70, 0, 0, 151, 152, 3, 34, 17, 0, 152, 153, 5, 70, 0, 0, 153, 155, 1,
		0, 0, 0, 154, 150, 1, 0, 0, 0, 154, 151, 1, 0, 0, 0, 155, 158, 1, 0, 0,
		0, 156, 154, 1, 0, 0, 0, 156, 157, 1, 0, 0, 0, 157, 159, 1, 0, 0, 0, 158,
		156, 1, 0, 0, 0, 159, 160, 3, 32, 16, 0, 160, 11, 1, 0, 0, 0, 161, 163,
		5, 27, 0, 0, 162, 164, 3, 62, 31, 0, 163, 162, 1, 0, 0, 0, 163, 164, 1,
		0, 0, 0, 164, 13, 1, 0, 0, 0, 165, 166, 5, 28, 0, 0, 166, 167, 3, 62, 31,
		0, 167, 15, 1, 0, 0, 0, 168, 170, 7, 2, 0, 0, 169, 168, 1, 0, 0, 0, 170,
		173, 1, 0, 0, 0, 171, 169, 1, 0, 0, 0, 171, 172, 1, 0, 0, 0, 172, 174,
		1, 0, 0, 0, 173, 171, 1, 0, 0, 0, 174, 175, 5, 29, 0, 0, 175, 177, 3, 62,
		31, 0, 176, 178, 3, 20, 10, 0, 177, 176, 1, 0, 0, 0, 177, 178, 1, 0, 0,
		0, 178, 17, 1, 0, 0, 0, 179, 181, 7, 3, 0, 0, 180, 179, 1, 0, 0, 0, 181,
		184, 1, 0, 0, 0, 182, 180, 1, 0, 0, 0, 182, 183, 1, 0, 0, 0, 183, 185,
		1, 0, 0, 0, 184, 182, 1, 0, 0, 0, 185, 186, 5, 30, 0, 0, 186, 188, 3, 62,
		31, 0, 187, 189, 3, 20, 10, 0, 188, 187, 1, 0, 0, 0, 188, 189, 1, 0, 0,
		0, 189, 191, 1, 0, 0, 0, 190, 192, 3, 24, 12, 0, 191, 190, 1, 0, 0, 0,
		191, 192, 1, 0, 0, 0, 192, 19, 1, 0, 0, 0, 193, 208, 5, 1, 0, 0, 194, 197,
		3, 22, 11, 0, 195, 197, 3, 62, 31, 0, 196, 194, 1, 0, 0, 0, 196, 195, 1,
		0, 0, 0, 197, 205, 1, 0, 0, 0, 198, 201, 5, 2, 0, 0, 199, 202, 3, 22, 11,
		0, 200, 202, 3, 62, 31, 0, 201, 199, 1, 0, 0, 0, 201, 200, 1, 0, 0, 0,
		202, 204, 1, 0, 0, 0, 203, 198, 1, 0, 0, 0, 204, 207, 1, 0, 0, 0, 205,
		203, 1, 0, 0, 0, 205, 206, 1, 0, 0, 0, 206, 209, 1, 0, 0, 0, 207, 205,
		1, 0, 0, 0, 208, 196, 1, 0, 0, 0, 208, 209, 1, 0, 0, 0, 209, 210, 1, 0,
		0, 0, 210, 211, 5, 3, 0, 0, 211, 21, 1, 0, 0, 0, 212, 213, 3, 62, 31, 0,
		213, 214, 5, 4, 0, 0, 214, 215, 3, 56, 28, 0, 215, 23, 1, 0, 0, 0, 216,
		217, 5, 60, 0, 0, 217, 218, 5, 1, 0, 0, 218, 219, 3, 62, 31, 0, 219, 220,
		5, 3, 0, 0, 220, 25, 1, 0, 0, 0, 221, 226, 5, 32, 0, 0, 222, 224, 5, 27,
		0, 0, 223, 225, 3, 62, 31, 0, 224, 223, 1, 0, 0, 0, 224, 225, 1, 0, 0,
		0, 225, 227, 1, 0, 0, 0, 226, 222, 1, 0, 0, 0, 226, 227, 1, 0, 0, 0, 227,
		233, 1, 0, 0, 0, 228, 230, 5, 33, 0, 0, 229, 231, 3, 62, 31, 0, 230, 229,
		1, 0, 0, 0, 230, 231, 1, 0, 0, 0, 231, 233, 1, 0, 0, 0, 232, 221, 1, 0,
		0, 0, 232, 228, 1, 0, 0, 0, 233, 27, 1, 0, 0, 0, 234, 239, 5, 32, 0, 0,
		235, 237, 5, 28, 0, 0, 236, 238, 3, 62, 31, 0, 237, 236, 1, 0, 0, 0, 237,
		238, 1, 0, 0, 0, 238, 240, 1, 0, 0, 0, 239, 235, 1, 0, 0, 0, 239, 240,
		1, 0, 0, 0, 240, 246, 1, 0, 0, 0, 241, 243, 5, 34, 0, 0, 242, 244, 3, 62,
		31, 0, 243, 242, 1, 0, 0, 0, 243, 244, 1, 0, 0, 0, 244, 246, 1, 0, 0, 0,
		245, 234, 1, 0, 0, 0, 245, 241, 1, 0, 0, 0, 246, 29, 1, 0, 0, 0, 247, 252,
		5, 32, 0, 0, 248, 250, 5, 29, 0, 0, 249, 251, 3, 62, 31, 0, 250, 249, 1,
		0, 0, 0, 250, 251, 1, 0, 0, 0, 251, 253, 1, 0, 0, 0, 252, 248, 1, 0, 0,
		0, 252, 253, 1, 0, 0, 0, 253, 259, 1, 0, 0, 0, 254, 256, 5, 35, 0, 0, 255,
		257, 3, 62, 31, 0, 256, 255, 1, 0, 0, 0, 256, 257, 1, 0, 0, 0, 257, 259,
		1, 0, 0, 0, 258, 247, 1, 0, 0, 0, 258, 254, 1, 0, 0, 0, 259, 31, 1, 0,
		0, 0, 260, 265, 5, 32, 0, 0, 261, 263, 5, 30, 0, 0, 262, 264, 3, 62, 31,
		0, 263, 262, 1, 0, 0, 0, 263, 264, 1, 0, 0, 0, 264, 266, 1, 0, 0, 0, 265,
		261, 1, 0, 0, 0, 265, 266, 1, 0, 0, 0, 266, 272, 1, 0, 0, 0, 267, 269,
		5, 36, 0, 0, 268, 270, 3, 62, 31, 0, 269, 268, 1, 0, 0, 0, 269, 270, 1,
		0, 0, 0, 270, 272, 1, 0, 0, 0, 271, 260, 1, 0, 0, 0, 271, 267, 1, 0, 0,
		0, 272, 33, 1, 0, 0, 0, 273, 274, 3, 62, 31, 0, 274, 275, 5, 4, 0, 0, 275,
		276, 3, 56, 28, 0, 276, 394, 1, 0, 0, 0, 277, 278, 3, 62, 31, 0, 278, 279,
		5, 5, 0, 0, 279, 280, 3, 56, 28, 0, 280, 394, 1, 0, 0, 0, 281, 283, 5,
		45, 0, 0, 282, 284, 3, 50, 25, 0, 283, 282, 1, 0, 0, 0, 283, 284, 1, 0,
		0, 0, 284, 289, 1, 0, 0, 0, 285, 287, 5, 2, 0, 0, 286, 285, 1, 0, 0, 0,
		286, 287, 1, 0, 0, 0, 287, 288, 1, 0, 0, 0, 288, 290, 3, 54, 27, 0, 289,
		286, 1, 0, 0, 0, 289, 290, 1, 0, 0, 0, 290, 394, 1, 0, 0, 0, 291, 292,
		5, 46, 0, 0, 292, 293, 5, 1, 0, 0, 293, 294, 3, 52, 26, 0, 294, 296, 5,
		3, 0, 0, 295, 297, 3, 54, 27, 0, 296, 295, 1, 0, 0, 0, 296, 297, 1, 0,
		0, 0, 297, 394, 1, 0, 0, 0, 298, 299, 5, 47, 0, 0, 299, 300, 5, 1, 0, 0,
		300, 301, 3, 52, 26, 0, 301, 303, 5, 3, 0, 0, 302, 304, 3, 54, 27, 0, 303,
		302, 1, 0, 0, 0, 303, 304, 1, 0, 0, 0, 304, 394, 1, 0, 0, 0, 305, 306,
		5, 48, 0, 0, 306, 308, 3, 62, 31, 0, 307, 309, 3, 60, 30, 0, 308, 307,
		1, 0, 0, 0, 308, 309, 1, 0, 0, 0, 309, 394, 1, 0, 0, 0, 310, 394, 5, 49,
		0, 0, 311, 394, 5, 31, 0, 0, 312, 316, 5, 50, 0, 0, 313, 315, 8, 1, 0,
		0, 314, 313, 1, 0, 0, 0, 315, 318, 1, 0, 0, 0, 316, 314, 1, 0, 0, 0, 316,
		317, 1, 0, 0, 0, 317, 394, 1, 0, 0, 0, 318, 316, 1, 0, 0, 0, 319, 323,
		5, 51, 0, 0, 320, 322, 8, 1, 0, 0, 321, 320, 1, 0, 0, 0, 322, 325, 1, 0,
		0, 0, 323, 321, 1, 0, 0, 0, 323, 324, 1, 0, 0, 0, 324, 394, 1, 0, 0, 0,
		325, 323, 1, 0, 0, 0, 326, 330, 7, 4, 0, 0, 327, 329, 8, 1, 0, 0, 328,
		327, 1, 0, 0, 0, 329, 332, 1, 0, 0, 0, 330, 328, 1, 0, 0, 0, 330, 331,
		1, 0, 0, 0, 331, 394, 1, 0, 0, 0, 332, 330, 1, 0, 0, 0, 333, 334, 5, 39,
		0, 0, 334, 335, 5, 1, 0, 0, 335, 336, 3, 56, 28, 0, 336, 337, 5, 3, 0,
		0, 337, 338, 5, 40, 0, 0, 338, 345, 5, 70, 0, 0, 339, 344, 5, 70, 0, 0,
		340, 341, 3, 34, 17, 0, 341, 342, 5, 70, 0, 0, 342, 344, 1, 0, 0, 0, 343,
		339, 1, 0, 0, 0, 343, 340, 1, 0, 0, 0, 344, 347, 1, 0, 0, 0, 345, 343,
		1, 0, 0, 0, 345, 346, 1, 0, 0, 0, 346, 351, 1, 0, 0, 0, 347, 345, 1, 0,
		0, 0, 348, 350, 3, 44, 22, 0, 349, 348, 1, 0, 0, 0, 350, 353, 1, 0, 0,
		0, 351, 349, 1, 0, 0, 0, 351, 352, 1, 0, 0, 0, 352, 355, 1, 0, 0, 0, 353,
		351, 1, 0, 0, 0, 354, 356, 3, 46, 23, 0, 355, 354, 1, 0, 0, 0, 355, 356,
		1, 0, 0, 0, 356, 357, 1, 0, 0, 0, 357, 358, 3, 48, 24, 0, 358, 394, 1,
		0, 0, 0, 359, 360, 5, 39, 0, 0, 360, 361, 5, 1, 0, 0, 361, 362, 3, 56,
		28, 0, 362, 363, 5, 3, 0, 0, 363, 364, 3, 34, 17, 0, 364, 394, 1, 0, 0,
		0, 365, 366, 3, 36, 18, 0, 366, 373, 5, 70, 0, 0, 367, 372, 5, 70, 0, 0,
		368, 369, 3, 34, 17, 0, 369, 370, 5, 70, 0, 0, 370, 372, 1, 0, 0, 0, 371,
		367, 1, 0, 0, 0, 371, 368, 1, 0, 0, 0, 372, 375, 1, 0, 0, 0, 373, 371,
		1, 0, 0, 0, 373, 374, 1, 0, 0, 0, 374, 376, 1, 0, 0, 0, 375, 373, 1, 0,
		0, 0, 376, 377, 3, 42, 21, 0, 377, 394, 1, 0, 0, 0, 378, 379, 5, 32, 0,
		0, 379, 383, 7, 5, 0, 0, 380, 382, 8, 1, 0, 0, 381, 380, 1, 0, 0, 0, 382,
		385, 1, 0, 0, 0, 383, 381, 1, 0, 0, 0, 383, 384, 1, 0, 0, 0, 384, 394,
		1, 0, 0, 0, 385, 383, 1, 0, 0, 0, 386, 390, 8, 6, 0, 0, 387, 389, 8, 1,
		0, 0, 388, 387, 1, 0, 0, 0, 389, 392, 1, 0, 0, 0, 390, 388, 1, 0, 0, 0,
		390, 391, 1, 0, 0, 0, 391, 394, 1, 0, 0, 0, 392, 390, 1, 0, 0, 0, 393,
		273, 1, 0, 0, 0, 393, 277, 1, 0, 0, 0, 393, 281, 1, 0, 0, 0, 393, 291,
		1, 0, 0, 0, 393, 298, 1, 0, 0, 0, 393, 305, 1, 0, 0, 0, 393, 310, 1, 0,
		0, 0, 393, 311, 1, 0, 0, 0, 393, 312, 1, 0, 0, 0, 393, 319, 1, 0, 0, 0,
		393, 326, 1, 0, 0, 0, 393, 333, 1, 0, 0, 0, 393, 359, 1, 0, 0, 0, 393,
		365, 1, 0, 0, 0, 393, 378, 1, 0, 0, 0, 393, 386, 1, 0, 0, 0, 394, 35, 1,
		0, 0, 0, 395, 396, 5, 43, 0, 0, 396, 401, 3, 40, 20, 0, 397, 398, 5, 43,
		0, 0, 398, 401, 3, 38, 19, 0, 399, 401, 5, 43, 0, 0, 400, 395, 1, 0, 0,
		0, 400, 397, 1, 0, 0, 0, 400, 399, 1, 0, 0, 0, 401, 37, 1, 0, 0, 0, 402,
		403, 5, 44, 0, 0, 403, 404, 5, 1, 0, 0, 404, 405, 3, 56, 28, 0, 405, 406,
		5, 3, 0, 0, 406, 39, 1, 0, 0, 0, 407, 408, 3, 62, 31, 0, 408, 409, 5, 4,
		0, 0, 409, 414, 3, 56, 28, 0, 410, 411, 5, 2, 0, 0, 411, 413, 3, 56, 28,
		0, 412, 410, 1, 0, 0, 0, 413, 416, 1, 0, 0, 0, 414, 412, 1, 0, 0, 0, 414,
		415, 1, 0, 0, 0, 415, 41, 1, 0, 0, 0, 416, 414, 1, 0, 0, 0, 417, 418, 5,
		32, 0, 0, 418, 420, 5, 43, 0, 0, 419, 421, 3, 62, 31, 0, 420, 419, 1, 0,
		0, 0, 420, 421, 1, 0, 0, 0, 421, 427, 1, 0, 0, 0, 422, 424, 5, 38, 0, 0,
		423, 425, 3, 62, 31, 0, 424, 423, 1, 0, 0, 0, 424, 425, 1, 0, 0, 0, 425,
		427, 1, 0, 0, 0, 426, 417, 1, 0, 0, 0, 426, 422, 1, 0, 0, 0, 427, 43, 1,
		0, 0, 0, 428, 432, 5, 41, 0, 0, 429, 430, 5, 42, 0, 0, 430, 432, 5, 39,
		0, 0, 431, 428, 1, 0, 0, 0, 431, 429, 1, 0, 0, 0, 432, 433, 1, 0, 0, 0,
		433, 434, 5, 1, 0, 0, 434, 435, 3, 56, 28, 0, 435, 436, 5, 3, 0, 0, 436,
		437, 5, 40, 0, 0, 437, 444, 5, 70, 0, 0, 438, 443, 5, 70, 0, 0, 439, 440,
		3, 34, 17, 0, 440, 441, 5, 70, 0, 0, 441, 443, 1, 0, 0, 0, 442, 438, 1,
		0, 0, 0, 442, 439, 1, 0, 0, 0, 443, 446, 1, 0, 0, 0, 444, 442, 1, 0, 0,
		0, 444, 445, 1, 0, 0, 0, 445, 45, 1, 0, 0, 0, 446, 444, 1, 0, 0, 0, 447,
		448, 5, 42, 0, 0, 448, 455, 5, 70, 0, 0, 449, 454, 5, 70, 0, 0, 450, 451,
		3, 34, 17, 0, 451, 452, 5, 70, 0, 0, 452, 454, 1, 0, 0, 0, 453, 449, 1,
		0, 0, 0, 453, 450, 1, 0, 0, 0, 454, 457, 1, 0, 0, 0, 455, 453, 1, 0, 0,
		0, 455, 456, 1, 0, 0, 0, 456, 47, 1, 0, 0, 0, 457, 455, 1, 0, 0, 0, 458,
		459, 5, 32, 0, 0, 459, 462, 5, 39, 0, 0, 460, 462, 5, 37, 0, 0, 461, 458,
		1, 0, 0, 0, 461, 460, 1, 0, 0, 0, 462, 49, 1, 0, 0, 0, 463, 469, 5, 6,
		0, 0, 464, 465, 5, 1, 0, 0, 465, 466, 3, 56, 28, 0, 466, 467, 5, 3, 0,
		0, 467, 469, 1, 0, 0, 0, 468, 463, 1, 0, 0, 0, 468, 464, 1, 0, 0, 0, 469,
		51, 1, 0, 0, 0, 470, 472, 8, 7, 0, 0, 471, 470, 1, 0, 0, 0, 472, 475, 1,
		0, 0, 0, 473, 471, 1, 0, 0, 0, 473, 474, 1, 0, 0, 0, 474, 53, 1, 0, 0,
		0, 475, 473, 1, 0, 0, 0, 476, 481, 3, 56, 28, 0, 477, 478, 5, 2, 0, 0,
		478, 480, 3, 56, 28, 0, 479, 477, 1, 0, 0, 0, 480, 483, 1, 0, 0, 0, 481,
		479, 1, 0, 0, 0, 481, 482, 1, 0, 0, 0, 482, 55, 1, 0, 0, 0, 483, 481, 1,
		0, 0, 0, 484, 485, 6, 28, -1, 0, 485, 486, 7, 8, 0, 0, 486, 498, 3, 56,
		28, 13, 487, 498, 5, 65, 0, 0, 488, 498, 5, 64, 0, 0, 489, 498, 5, 66,
		0, 0, 490, 498, 5, 14, 0, 0, 491, 498, 5, 15, 0, 0, 492, 493, 3, 62, 31,
		0, 493, 494, 3, 60, 30, 0, 494, 498, 1, 0, 0, 0, 495, 498, 5, 67, 0, 0,
		496, 498, 3, 58, 29, 0, 497, 484, 1, 0, 0, 0, 497, 487, 1, 0, 0, 0, 497,
		488, 1, 0, 0, 0, 497, 489, 1, 0, 0, 0, 497, 490, 1, 0, 0, 0, 497, 491,
		1, 0, 0, 0, 497, 492, 1, 0, 0, 0, 497, 495, 1, 0, 0, 0, 497, 496, 1, 0,
		0, 0, 498, 516, 1, 0, 0, 0, 499, 500, 10, 14, 0, 0, 500, 501, 5, 7, 0,
		0, 501, 515, 3, 56, 28, 14, 502, 503, 10, 12, 0, 0, 503, 504, 7, 9, 0,
		0, 504, 515, 3, 56, 28, 13, 505, 506, 10, 11, 0, 0, 506, 507, 7, 10, 0,
		0, 507, 515, 3, 56, 28, 12, 508, 509, 10, 10, 0, 0, 509, 510, 5, 12, 0,
		0, 510, 515, 3, 56, 28, 11, 511, 512, 10, 9, 0, 0, 512, 513, 5, 13, 0,
		0, 513, 515, 3, 56, 28, 10, 514, 499, 1, 0, 0, 0, 514, 502, 1, 0, 0, 0,
		514, 505, 1, 0, 0, 0, 514, 508, 1, 0, 0, 0, 514, 511, 1, 0, 0, 0, 515,
		518, 1, 0, 0, 0, 516, 514, 1, 0, 0, 0, 516, 517, 1, 0, 0, 0, 517, 57, 1,
		0, 0, 0, 518, 516, 1, 0, 0, 0, 519, 520, 5, 1, 0, 0, 520, 521, 3, 56, 28,
		0, 521, 522, 5, 3, 0, 0, 522, 59, 1, 0, 0, 0, 523, 542, 5, 1, 0, 0, 524,
		525, 3, 62, 31, 0, 525, 526, 5, 4, 0, 0, 526, 528, 1, 0, 0, 0, 527, 524,
		1, 0, 0, 0, 527, 528, 1, 0, 0, 0, 528, 529, 1, 0, 0, 0, 529, 539, 3, 56,
		28, 0, 530, 534, 5, 2, 0, 0, 531, 532, 3, 62, 31, 0, 532, 533, 5, 4, 0,
		0, 533, 535, 1, 0, 0, 0, 534, 531, 1, 0, 0, 0, 534, 535, 1, 0, 0, 0, 535,
		536, 1, 0, 0, 0, 536, 538, 3, 56, 28, 0, 537, 530, 1, 0, 0, 0, 538, 541,
		1, 0, 0, 0, 539, 537, 1, 0, 0, 0, 539, 540, 1, 0, 0, 0, 540, 543, 1, 0,
		0, 0, 541, 539, 1, 0, 0, 0, 542, 527, 1, 0, 0, 0, 542, 543, 1, 0, 0, 0,
		543, 544, 1, 0, 0, 0, 544, 545, 5, 3, 0, 0, 545, 61, 1, 0, 0, 0, 546, 547,
		5, 67, 0, 0, 547, 63, 1, 0, 0, 0, 76, 83, 85, 94, 109, 111, 128, 130, 141,
		143, 154, 156, 163, 171, 177, 182, 188, 191, 196, 201, 205, 208, 224, 226,
		230, 232, 237, 239, 243, 245, 250, 252, 256, 258, 263, 265, 269, 271, 283,
		286, 289, 296, 303, 308, 316, 323, 330, 343, 345, 351, 355, 371, 373, 383,
		390, 393, 400, 414, 420, 424, 426, 431, 442, 444, 453, 455, 461, 468, 473,
		481, 497, 514, 516, 527, 534, 539, 542,
	}
	deserializer := antlr.NewATNDeserializer(nil)
	staticData.atn = deserializer.Deserialize(staticData.serializedATN)
	atn := staticData.atn
	staticData.decisionToDFA = make([]*antlr.DFA, len(atn.DecisionToState))
	decisionToDFA := staticData.decisionToDFA
	for index, state := range atn.DecisionToState {
		decisionToDFA[index] = antlr.NewDFA(state, index)
	}
}

// FortranParserInit initializes any static state used to implement FortranParser. By default the
// static state used to implement the parser is lazily initialized during the first call to
// NewFortranParser(). You can call this function if you wish to initialize the static state ahead
// of time.
func FortranParserInit() {
	staticData := &FortranParserStaticData
	staticData.once.Do(fortranParserInit)
}

// NewFortranParser produces a new parser instance for the optional input antlr.TokenStream.
func NewFortranParser(input antlr.TokenStream) *FortranParser {
	FortranParserInit()
	this := new(FortranParser)
	this.BaseParser = antlr.NewBaseParser(input)
	staticData := &FortranParserStaticData
	this.Interpreter = antlr.NewParserATNSimulator(this, staticData.atn, staticData.decisionToDFA, staticData.PredictionContextCache)
	this.RuleNames = staticData.RuleNames
	this.LiteralNames = staticData.LiteralNames
	this.SymbolicNames = staticData.SymbolicNames
	this.GrammarFileName = "Fortran.g4"

	return this
}

// FortranParser tokens.
const (
	FortranParserEOF            = antlr.TokenEOF
	FortranParserT__0           = 1
	FortranParserT__1           = 2
	FortranParserT__2           = 3
	FortranParserT__3           = 4
	FortranParserT__4           = 5
	FortranParserT__5           = 6
	FortranParserT__6           = 7
	FortranParserT__7           = 8
	FortranParserT__8           = 9
	FortranParserT__9           = 10
	FortranParserT__10          = 11
	FortranParserREL_OP         = 12
	FortranParserLOGICAL_OP     = 13
	FortranParserDOT_TRUE       = 14
	FortranParserDOT_FALSE      = 15
	FortranParserDOT_AND        = 16
	FortranParserDOT_OR         = 17
	FortranParserDOT_NOT        = 18
	FortranParserDOT_EQV        = 19
	FortranParserDOT_NEQV       = 20
	FortranParserDOT_EQ         = 21
	FortranParserDOT_NE         = 22
	FortranParserDOT_LT         = 23
	FortranParserDOT_LE         = 24
	FortranParserDOT_GT         = 25
	FortranParserDOT_GE         = 26
	FortranParserPROGRAM        = 27
	FortranParserMODULE         = 28
	FortranParserSUBROUTINE     = 29
	FortranParserFUNCTION       = 30
	FortranParserCONTAINS       = 31
	FortranParserEND            = 32
	FortranParserENDPROGRAM     = 33
	FortranParserENDMODULE      = 34
	FortranParserENDSUBROUTINE  = 35
	FortranParserENDFUNCTION    = 36
	FortranParserENDIF          = 37
	FortranParserENDDO          = 38
	FortranParserIF             = 39
	FortranParserTHEN           = 40
	FortranParserELSEIF         = 41
	FortranParserELSE           = 42
	FortranParserDO             = 43
	FortranParserWHILE          = 44
	FortranParserPRINT          = 45
	FortranParserWRITE          = 46
	FortranParserREAD           = 47
	FortranParserCALL           = 48
	FortranParserRETURN         = 49
	FortranParserUSE            = 50
	FortranParserIMPLICIT       = 51
	FortranParserINTEGER        = 52
	FortranParserREAL           = 53
	FortranParserLOGICAL        = 54
	FortranParserCHARACTER      = 55
	FortranParserDOUBLE         = 56
	FortranParserTYPE           = 57
	FortranParserCLASS          = 58
	FortranParserPROCEDURE      = 59
	FortranParserRESULT         = 60
	FortranParserRECURSIVE      = 61
	FortranParserPURE           = 62
	FortranParserELEMENTAL      = 63
	FortranParserREAL_LITERAL   = 64
	FortranParserINT_LITERAL    = 65
	FortranParserSTRING_LITERAL = 66
	FortranParserID             = 67
	FortranParserCOMMENT        = 68
	FortranParserWS             = 69
	FortranParserNL             = 70
	FortranParserLINE_CONT      = 71
	FortranParserLEAD_CONT      = 72
	FortranParserOTHER          = 73
	FortranParserSEMI           = 74
)

// FortranParser rules.
const (
	FortranParserRULE_translation_unit         = 0
	FortranParserRULE_unmatched_end            = 1
	FortranParserRULE_program                  = 2
	FortranParserRULE_module                   = 3
	FortranParserRULE_subroutine               = 4
	FortranParserRULE_function                 = 5
	FortranParserRULE_program_statement        = 6
	FortranParserRULE_module_statement         = 7
	FortranParserRULE_subroutine_statement     = 8
	FortranParserRULE_function_statement       = 9
	FortranParserRULE_parameters               = 10
	FortranParserRULE_keyword_argument         = 11
	FortranParserRULE_function_result          = 12
	FortranParserRULE_end_program_statement    = 13
	FortranParserRULE_end_module_statement     = 14
	FortranParserRULE_end_subroutine_statement = 15
	FortranParserRULE_end_function_statement   = 16
	FortranParserRULE_statement                = 17
	FortranParserRULE_do_statement             = 18
	FortranParserRULE_while_statement          = 19
	FortranParserRULE_loop_control_expression  = 20
	FortranParserRULE_end_do_loop_statement    = 21
	FortranParserRULE_elseif_clause            = 22
	FortranParserRULE_else_clause              = 23
	FortranParserRULE_end_if_statement         = 24
	FortranParserRULE_format_identifier        = 25
	FortranParserRULE_control_list             = 26
	FortranParserRULE_output_item_list         = 27
	FortranParserRULE_expression               = 28
	FortranParserRULE_parenthesized_expression = 29
	FortranParserRULE_argument_list            = 30
	FortranParserRULE_ident                    = 31
)

// ITranslation_unitContext is an interface to support dynamic dispatch.
type ITranslation_unitContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	EOF() antlr.TerminalNode
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode
	AllProgram() []IProgramContext
	Program(i int) IProgramContext
	AllModule() []IModuleContext
	Module(i int) IModuleContext
	AllSubroutine() []ISubroutineContext
	Subroutine(i int) ISubroutineContext
	AllFunction() []IFunctionContext
	Function(i int) IFunctionContext
	AllStatement() []IStatementContext
	Statement(i int) IStatementContext
	AllUnmatched_end() []IUnmatched_endContext
	Unmatched_end(i int) IUnmatched_endContext

	// IsTranslation_unitContext differentiates from other interfaces.
	IsTranslation_unitContext()
}

type Translation_unitContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyTranslation_unitContext() *Translation_unitContext {
	var p = new(Translation_unitContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_translation_unit
	return p
}

func InitEmptyTranslation_unitContext(p *Translation_unitContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_translation_unit
}

func (*Translation_unitContext) IsTranslation_unitContext() {}

func NewTranslation_unitContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Translation_unitContext {
	var p = new(Translation_unitContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_translation_unit

	return p
}

func (s *Translation_unitContext) GetParser() antlr.Parser { return s.parser }

func (s *Translation_unitContext) EOF() antlr.TerminalNode {
	return s.GetToken(FortranParserEOF, 0)
}

func (s *Translation_unitContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *Translation_unitContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

func (s *Translation_unitContext) AllProgram() []IProgramContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IProgramContext); ok {
			len++
		}
	}

	tst := make([]IProgramContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IProgramContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Translation_unitContext) Program(i int) IProgramContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IProgramContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Translation_unitContext) AllModule() []IModuleContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IModuleContext); ok {
			len++
		}
	}

	tst := make([]IModuleContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IModuleContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Translation_unitContext) Module(i int) IModuleContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IModuleContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Translation_unitContext) AllSubroutine() []ISubroutineContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(ISubroutineContext); ok {
			len++
		}
	}

	tst := make([]ISubroutineContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(ISubroutineContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Translation_unitContext) Subroutine(i int) ISubroutineContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(ISubroutineContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Translation_unitContext) AllFunction() []IFunctionContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IFunctionContext); ok {
			len++
		}
	}

	tst := make([]IFunctionContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IFunctionContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Translation_unitContext) Function(i int) IFunctionContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IFunctionContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Translation_unitContext) AllStatement() []IStatementContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IStatementContext); ok {
			len++
		}
	}

	tst := make([]IStatementContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IStatementContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Translation_unitContext) Statement(i int) IStatementContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IStatementContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Translation_unitContext) AllUnmatched_end() []IUnmatched_endContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IUnmatched_endContext); ok {
			len++
		}
	}

	tst := make([]IUnmatched_endContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IUnmatched_endContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Translation_unitContext) Unmatched_end(i int) IUnmatched_endContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IUnmatched_endContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Translation_unitContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Translation_unitContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Translation_unit() (localctx ITranslation_unitContext) {
	this := p
	_ = this

	localctx = NewTranslation_unitContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 0, FortranParserRULE_translation_unit)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(85)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&2047) != 0) {
		p.SetState(83)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}

		switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 0, p.GetParserRuleContext()) {
		case 1:
			{
				p.SetState(64)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 2:
			{
				p.SetState(65)
				p.Program()
			}
			{
				p.SetState(66)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 3:
			{
				p.SetState(68)
				p.Module()
			}
			{
				p.SetState(69)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 4:
			{
				p.SetState(71)
				p.Subroutine()
			}
			{
				p.SetState(72)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 5:
			{
				p.SetState(74)
				p.Function()
			}
			{
				p.SetState(75)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 6:
			{
				p.SetState(77)
				p.Statement()
			}
			{
				p.SetState(78)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 7:
			{
				p.SetState(80)
				p.Unmatched_end()
			}
			{
				p.SetState(81)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case antlr.ATNInvalidAltNumber:
			goto errorExit
		}

		p.SetState(87)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(88)
		p.MatchFast(FortranParserEOF)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IUnmatched_endContext is an interface to support dynamic dispatch.
type IUnmatched_endContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	END() antlr.TerminalNode
	ENDPROGRAM() antlr.TerminalNode
	ENDMODULE() antlr.TerminalNode
	ENDSUBROUTINE() antlr.TerminalNode
	ENDFUNCTION() antlr.TerminalNode
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode

	// IsUnmatched_endContext differentiates from other interfaces.
	IsUnmatched_endContext()
}

type Unmatched_endContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyUnmatched_endContext() *Unmatched_endContext {
	var p = new(Unmatched_endContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_unmatched_end
	return p
}

func InitEmptyUnmatched_endContext(p *Unmatched_endContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_unmatched_end
}

func (*Unmatched_endContext) IsUnmatched_endContext() {}

func NewUnmatched_endContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Unmatched_endContext {
	var p = new(Unmatched_endContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_unmatched_end

	return p
}

func (s *Unmatched_endContext) GetParser() antlr.Parser { return s.parser }

func (s *Unmatched_endContext) END() antlr.TerminalNode {
	return s.GetToken(FortranParserEND, 0)
}

func (s *Unmatched_endContext) ENDPROGRAM() antlr.TerminalNode {
	return s.GetToken(FortranParserENDPROGRAM, 0)
}

func (s *Unmatched_endContext) ENDMODULE() antlr.TerminalNode {
	return s.GetToken(FortranParserENDMODULE, 0)
}

func (s *Unmatched_endContext) ENDSUBROUTINE() antlr.TerminalNode {
	return s.GetToken(FortranParserENDSUBROUTINE, 0)
}

func (s *Unmatched_endContext) ENDFUNCTION() antlr.TerminalNode {
	return s.GetToken(FortranParserENDFUNCTION, 0)
}

func (s *Unmatched_endContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *Unmatched_endContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

func (s *Unmatched_endContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Unmatched_endContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Unmatched_end() (localctx IUnmatched_endContext) {
	this := p
	_ = this

	localctx = NewUnmatched_endContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 2, FortranParserRULE_unmatched_end)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(90)
		_la = p.GetTokenStream().LA(1)

		if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&133143986176) != 0) {
			p.GetErrorHandler().RecoverInline(p)
		} else {
			p.GetErrorHandler().ReportMatch(p)
			p.Consume()
		}
	}
	p.SetState(94)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&1983) != 0) {
		{
			p.SetState(91)
			_la = p.GetTokenStream().LA(1)

			if _la <= 0 || _la == FortranParserNL {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(96)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IProgramContext is an interface to support dynamic dispatch.
type IProgramContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Program_statement() IProgram_statementContext
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode
	End_program_statement() IEnd_program_statementContext
	AllSubroutine() []ISubroutineContext
	Subroutine(i int) ISubroutineContext
	AllFunction() []IFunctionContext
	Function(i int) IFunctionContext
	AllStatement() []IStatementContext
	Statement(i int) IStatementContext

	// IsProgramContext differentiates from other interfaces.
	IsProgramContext()
}

type ProgramContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyProgramContext() *ProgramContext {
	var p = new(ProgramContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_program
	return p
}

func InitEmptyProgramContext(p *ProgramContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_program
}

func (*ProgramContext) IsProgramContext() {}

func NewProgramContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *ProgramContext {
	var p = new(ProgramContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_program

	return p
}

func (s *ProgramContext) GetParser() antlr.Parser { return s.parser }

func (s *ProgramContext) Program_statement() IProgram_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IProgram_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *ProgramContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *ProgramContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

func (s *ProgramContext) End_program_statement() IEnd_program_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IEnd_program_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *ProgramContext) AllSubroutine() []ISubroutineContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(ISubroutineContext); ok {
			len++
		}
	}

	tst := make([]ISubroutineContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(ISubroutineContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *ProgramContext) Subroutine(i int) ISubroutineContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(ISubroutineContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *ProgramContext) AllFunction() []IFunctionContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IFunctionContext); ok {
			len++
		}
	}

	tst := make([]IFunctionContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IFunctionContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *ProgramContext) Function(i int) IFunctionContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IFunctionContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *ProgramContext) AllStatement() []IStatementContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IStatementContext); ok {
			len++
		}
	}

	tst := make([]IStatementContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IStatementContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *ProgramContext) Statement(i int) IStatementContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IStatementContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *ProgramContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *ProgramContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Program() (localctx IProgramContext) {
	this := p
	_ = this

	localctx = NewProgramContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 4, FortranParserRULE_program)
	var _alt int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(97)
		p.Program_statement()
	}
	{
		p.SetState(98)
		p.MatchFast(FortranParserNL)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(111)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 4, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			p.SetState(109)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 3, p.GetParserRuleContext()) {
			case 1:
				{
					p.SetState(99)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 2:
				{
					p.SetState(100)
					p.Subroutine()
				}
				{
					p.SetState(101)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 3:
				{
					p.SetState(103)
					p.Function()
				}
				{
					p.SetState(104)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 4:
				{
					p.SetState(106)
					p.Statement()
				}
				{
					p.SetState(107)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

		}
		p.SetState(113)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 4, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}
	{
		p.SetState(114)
		p.End_program_statement()
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IModuleContext is an interface to support dynamic dispatch.
type IModuleContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Module_statement() IModule_statementContext
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode
	End_module_statement() IEnd_module_statementContext
	AllSubroutine() []ISubroutineContext
	Subroutine(i int) ISubroutineContext
	AllFunction() []IFunctionContext
	Function(i int) IFunctionContext
	AllStatement() []IStatementContext
	Statement(i int) IStatementContext

	// IsModuleContext differentiates from other interfaces.
	IsModuleContext()
}

type ModuleContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyModuleContext() *ModuleContext {
	var p = new(ModuleContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_module
	return p
}

func InitEmptyModuleContext(p *ModuleContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_module
}

func (*ModuleContext) IsModuleContext() {}

func NewModuleContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *ModuleContext {
	var p = new(ModuleContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_module

	return p
}

func (s *ModuleContext) GetParser() antlr.Parser { return s.parser }

func (s *ModuleContext) Module_statement() IModule_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IModule_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *ModuleContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *ModuleContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

func (s *ModuleContext) End_module_statement() IEnd_module_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IEnd_module_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *ModuleContext) AllSubroutine() []ISubroutineContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(ISubroutineContext); ok {
			len++
		}
	}

	tst := make([]ISubroutineContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(ISubroutineContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *ModuleContext) Subroutine(i int) ISubroutineContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(ISubroutineContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *ModuleContext) AllFunction() []IFunctionContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IFunctionContext); ok {
			len++
		}
	}

	tst := make([]IFunctionContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IFunctionContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *ModuleContext) Function(i int) IFunctionContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IFunctionContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *ModuleContext) AllStatement() []IStatementContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IStatementContext); ok {
			len++
		}
	}

	tst := make([]IStatementContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IStatementContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *ModuleContext) Statement(i int) IStatementContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IStatementContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *ModuleContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *ModuleContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Module() (localctx IModuleContext) {
	this := p
	_ = this

	localctx = NewModuleContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 6, FortranParserRULE_module)
	var _alt int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(116)
		p.Module_statement()
	}
	{
		p.SetState(117)
		p.MatchFast(FortranParserNL)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(130)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 6, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			p.SetState(128)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 5, p.GetParserRuleContext()) {
			case 1:
				{
					p.SetState(118)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 2:
				{
					p.SetState(119)
					p.Subroutine()
				}
				{
					p.SetState(120)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 3:
				{
					p.SetState(122)
					p.Function()
				}
				{
					p.SetState(123)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 4:
				{
					p.SetState(125)
					p.Statement()
				}
				{
					p.SetState(126)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

		}
		p.SetState(132)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 6, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}
	{
		p.SetState(133)
		p.End_module_statement()
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// ISubroutineContext is an interface to support dynamic dispatch.
type ISubroutineContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Subroutine_statement() ISubroutine_statementContext
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode
	End_subroutine_statement() IEnd_subroutine_statementContext
	AllStatement() []IStatementContext
	Statement(i int) IStatementContext

	// IsSubroutineContext differentiates from other interfaces.
	IsSubroutineContext()
}

type SubroutineContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptySubroutineContext() *SubroutineContext {
	var p = new(SubroutineContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_subroutine
	return p
}

func InitEmptySubroutineContext(p *SubroutineContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_subroutine
}

func (*SubroutineContext) IsSubroutineContext() {}

func NewSubroutineContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *SubroutineContext {
	var p = new(SubroutineContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_subroutine

	return p
}

func (s *SubroutineContext) GetParser() antlr.Parser { return s.parser }

func (s *SubroutineContext) Subroutine_statement() ISubroutine_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(ISubroutine_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *SubroutineContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *SubroutineContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

func (s *SubroutineContext) End_subroutine_statement() IEnd_subroutine_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IEnd_subroutine_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *SubroutineContext) AllStatement() []IStatementContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IStatementContext); ok {
			len++
		}
	}

	tst := make([]IStatementContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IStatementContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *SubroutineContext) Statement(i int) IStatementContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IStatementContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *SubroutineContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *SubroutineContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Subroutine() (localctx ISubroutineContext) {
	this := p
	_ = this

	localctx = NewSubroutineContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 8, FortranParserRULE_subroutine)
	var _alt int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(135)
		p.Subroutine_statement()
	}
	{
		p.SetState(136)
		p.MatchFast(FortranParserNL)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(143)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 8, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			p.SetState(141)
			{
				_lookahead := p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				switch _lookahead {
				case FortranParserNL:
					{
						p.SetState(137)
						p.MatchFast(FortranParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				case FortranParserT__0, FortranParserT__1, FortranParserT__2, FortranParserT__3, FortranParserT__4, FortranParserT__5, FortranParserT__6, FortranParserT__7, FortranParserT__8, FortranParserT__9, FortranParserT__10, FortranParserREL_OP, FortranParserLOGICAL_OP, FortranParserDOT_TRUE, FortranParserDOT_FALSE, FortranParserDOT_AND, FortranParserDOT_OR, FortranParserDOT_NOT, FortranParserDOT_EQV, FortranParserDOT_NEQV, FortranParserDOT_EQ, FortranParserDOT_NE, FortranParserDOT_LT, FortranParserDOT_LE, FortranParserDOT_GT, FortranParserDOT_GE, FortranParserPROGRAM, FortranParserMODULE, FortranParserSUBROUTINE, FortranParserFUNCTION, FortranParserCONTAINS, FortranParserEND, FortranParserENDIF, FortranParserENDDO, FortranParserIF, FortranParserTHEN, FortranParserELSEIF, FortranParserELSE, FortranParserDO, FortranParserWHILE, FortranParserPRINT, FortranParserWRITE, FortranParserREAD, FortranParserCALL, FortranParserRETURN, FortranParserUSE, FortranParserIMPLICIT, FortranParserINTEGER, FortranParserREAL, FortranParserLOGICAL, FortranParserCHARACTER, FortranParserDOUBLE, FortranParserTYPE, FortranParserCLASS, FortranParserPROCEDURE, FortranParserRESULT, FortranParserRECURSIVE, FortranParserPURE, FortranParserELEMENTAL, FortranParserREAL_LITERAL, FortranParserINT_LITERAL, FortranParserSTRING_LITERAL, FortranParserID, FortranParserCOMMENT, FortranParserWS, FortranParserLINE_CONT, FortranParserLEAD_CONT, FortranParserOTHER, FortranParserSEMI:
					{
						p.SetState(138)
						p.Statement()
					}
					{
						p.SetState(139)
						p.MatchFast(FortranParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				default:
					p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
					goto errorExit
				}
			}

		}
		p.SetState(145)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 8, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}
	{
		p.SetState(146)
		p.End_subroutine_statement()
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IFunctionContext is an interface to support dynamic dispatch.
type IFunctionContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Function_statement() IFunction_statementContext
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode
	End_function_statement() IEnd_function_statementContext
	AllStatement() []IStatementContext
	Statement(i int) IStatementContext

	// IsFunctionContext differentiates from other interfaces.
	IsFunctionContext()
}

type FunctionContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyFunctionContext() *FunctionContext {
	var p = new(FunctionContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_function
	return p
}

func InitEmptyFunctionContext(p *FunctionContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_function
}

func (*FunctionContext) IsFunctionContext() {}

func NewFunctionContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *FunctionContext {
	var p = new(FunctionContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_function

	return p
}

func (s *FunctionContext) GetParser() antlr.Parser { return s.parser }

func (s *FunctionContext) Function_statement() IFunction_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IFunction_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *FunctionContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *FunctionContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

func (s *FunctionContext) End_function_statement() IEnd_function_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IEnd_function_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *FunctionContext) AllStatement() []IStatementContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IStatementContext); ok {
			len++
		}
	}

	tst := make([]IStatementContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IStatementContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *FunctionContext) Statement(i int) IStatementContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IStatementContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *FunctionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *FunctionContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Function() (localctx IFunctionContext) {
	this := p
	_ = this

	localctx = NewFunctionContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 10, FortranParserRULE_function)
	var _alt int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(148)
		p.Function_statement()
	}
	{
		p.SetState(149)
		p.MatchFast(FortranParserNL)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(156)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 10, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			p.SetState(154)
			{
				_lookahead := p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				switch _lookahead {
				case FortranParserNL:
					{
						p.SetState(150)
						p.MatchFast(FortranParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				case FortranParserT__0, FortranParserT__1, FortranParserT__2, FortranParserT__3, FortranParserT__4, FortranParserT__5, FortranParserT__6, FortranParserT__7, FortranParserT__8, FortranParserT__9, FortranParserT__10, FortranParserREL_OP, FortranParserLOGICAL_OP, FortranParserDOT_TRUE, FortranParserDOT_FALSE, FortranParserDOT_AND, FortranParserDOT_OR, FortranParserDOT_NOT, FortranParserDOT_EQV, FortranParserDOT_NEQV, FortranParserDOT_EQ, FortranParserDOT_NE, FortranParserDOT_LT, FortranParserDOT_LE, FortranParserDOT_GT, FortranParserDOT_GE, FortranParserPROGRAM, FortranParserMODULE, FortranParserSUBROUTINE, FortranParserFUNCTION, FortranParserCONTAINS, FortranParserEND, FortranParserENDIF, FortranParserENDDO, FortranParserIF, FortranParserTHEN, FortranParserELSEIF, FortranParserELSE, FortranParserDO, FortranParserWHILE, FortranParserPRINT, FortranParserWRITE, FortranParserREAD, FortranParserCALL, FortranParserRETURN, FortranParserUSE, FortranParserIMPLICIT, FortranParserINTEGER, FortranParserREAL, FortranParserLOGICAL, FortranParserCHARACTER, FortranParserDOUBLE, FortranParserTYPE, FortranParserCLASS, FortranParserPROCEDURE, FortranParserRESULT, FortranParserRECURSIVE, FortranParserPURE, FortranParserELEMENTAL, FortranParserREAL_LITERAL, FortranParserINT_LITERAL, FortranParserSTRING_LITERAL, FortranParserID, FortranParserCOMMENT, FortranParserWS, FortranParserLINE_CONT, FortranParserLEAD_CONT, FortranParserOTHER, FortranParserSEMI:
					{
						p.SetState(151)
						p.Statement()
					}
					{
						p.SetState(152)
						p.MatchFast(FortranParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				default:
					p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
					goto errorExit
				}
			}

		}
		p.SetState(158)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 10, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}
	{
		p.SetState(159)
		p.End_function_statement()
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IProgram_statementContext is an interface to support dynamic dispatch.
type IProgram_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	PROGRAM() antlr.TerminalNode
	Ident() IIdentContext

	// IsProgram_statementContext differentiates from other interfaces.
	IsProgram_statementContext()
}

type Program_statementContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyProgram_statementContext() *Program_statementContext {
	var p = new(Program_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_program_statement
	return p
}

func InitEmptyProgram_statementContext(p *Program_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_program_statement
}

func (*Program_statementContext) IsProgram_statementContext() {}

func NewProgram_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Program_statementContext {
	var p = new(Program_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_program_statement

	return p
}

func (s *Program_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *Program_statementContext) PROGRAM() antlr.TerminalNode {
	return s.GetToken(FortranParserPROGRAM, 0)
}

func (s *Program_statementContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *Program_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Program_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Program_statement() (localctx IProgram_statementContext) {
	this := p
	_ = this

	localctx = NewProgram_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 12, FortranParserRULE_program_statement)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(161)
		p.MatchFast(FortranParserPROGRAM)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(163)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserID {
		{
			p.SetState(162)
			p.Ident()
		}

	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IModule_statementContext is an interface to support dynamic dispatch.
type IModule_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	MODULE() antlr.TerminalNode
	Ident() IIdentContext

	// IsModule_statementContext differentiates from other interfaces.
	IsModule_statementContext()
}

type Module_statementContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyModule_statementContext() *Module_statementContext {
	var p = new(Module_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_module_statement
	return p
}

func InitEmptyModule_statementContext(p *Module_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_module_statement
}

func (*Module_statementContext) IsModule_statementContext() {}

func NewModule_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Module_statementContext {
	var p = new(Module_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_module_statement

	return p
}

func (s *Module_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *Module_statementContext) MODULE() antlr.TerminalNode {
	return s.GetToken(FortranParserMODULE, 0)
}

func (s *Module_statementContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *Module_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Module_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Module_statement() (localctx IModule_statementContext) {
	this := p
	_ = this

	localctx = NewModule_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 14, FortranParserRULE_module_statement)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(165)
		p.MatchFast(FortranParserMODULE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(166)
		p.Ident()
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// ISubroutine_statementContext is an interface to support dynamic dispatch.
type ISubroutine_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetName returns the name rule contexts.
	GetName() IIdentContext

	// SetName sets the name rule contexts.
	SetName(IIdentContext)

	// Getter signatures
	SUBROUTINE() antlr.TerminalNode
	Ident() IIdentContext
	Parameters() IParametersContext
	AllRECURSIVE() []antlr.TerminalNode
	RECURSIVE(i int) antlr.TerminalNode
	AllPURE() []antlr.TerminalNode
	PURE(i int) antlr.TerminalNode
	AllELEMENTAL() []antlr.TerminalNode
	ELEMENTAL(i int) antlr.TerminalNode

	// IsSubroutine_statementContext differentiates from other interfaces.
	IsSubroutine_statementContext()
}

type Subroutine_statementContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
	name   IIdentContext
}

func NewEmptySubroutine_statementContext() *Subroutine_statementContext {
	var p = new(Subroutine_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_subroutine_statement
	return p
}

func InitEmptySubroutine_statementContext(p *Subroutine_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_subroutine_statement
}

func (*Subroutine_statementContext) IsSubroutine_statementContext() {}

func NewSubroutine_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Subroutine_statementContext {
	var p = new(Subroutine_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_subroutine_statement

	return p
}

func (s *Subroutine_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *Subroutine_statementContext) GetName() IIdentContext { return s.name }

func (s *Subroutine_statementContext) SetName(v IIdentContext) { s.name = v }

func (s *Subroutine_statementContext) SUBROUTINE() antlr.TerminalNode {
	return s.GetToken(FortranParserSUBROUTINE, 0)
}

func (s *Subroutine_statementContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *Subroutine_statementContext) Parameters() IParametersContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IParametersContext); ok {
			return child
		}
	}
	return nil
}

func (s *Subroutine_statementContext) AllRECURSIVE() []antlr.TerminalNode {
	return s.GetTokens(FortranParserRECURSIVE)
}

func (s *Subroutine_statementContext) RECURSIVE(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserRECURSIVE, i)
}

func (s *Subroutine_statementContext) AllPURE() []antlr.TerminalNode {
	return s.GetTokens(FortranParserPURE)
}

func (s *Subroutine_statementContext) PURE(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserPURE, i)
}

func (s *Subroutine_statementContext) AllELEMENTAL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserELEMENTAL)
}

func (s *Subroutine_statementContext) ELEMENTAL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserELEMENTAL, i)
}

func (s *Subroutine_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Subroutine_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Subroutine_statement() (localctx ISubroutine_statementContext) {
	this := p
	_ = this

	localctx = NewSubroutine_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 16, FortranParserRULE_subroutine_statement)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(171)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for (int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2305843009213693952) != 0 {
		{
			p.SetState(168)
			_la = p.GetTokenStream().LA(1)

			if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2305843009213693952) != 0) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(173)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(174)
		p.MatchFast(FortranParserSUBROUTINE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(175)

		var _x = p.Ident()

		localctx.(*Subroutine_statementContext).name = _x
	}
	p.SetState(177)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserT__0 {
		{
			p.SetState(176)
			p.Parameters()
		}

	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IFunction_statementContext is an interface to support dynamic dispatch.
type IFunction_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetName returns the name rule contexts.
	GetName() IIdentContext

	// SetName sets the name rule contexts.
	SetName(IIdentContext)

	// Getter signatures
	FUNCTION() antlr.TerminalNode
	Ident() IIdentContext
	Parameters() IParametersContext
	Function_result() IFunction_resultContext
	AllRECURSIVE() []antlr.TerminalNode
	RECURSIVE(i int) antlr.TerminalNode
	AllPURE() []antlr.TerminalNode
	PURE(i int) antlr.TerminalNode
	AllELEMENTAL() []antlr.TerminalNode
	ELEMENTAL(i int) antlr.TerminalNode
	AllINTEGER() []antlr.TerminalNode
	INTEGER(i int) antlr.TerminalNode
	AllREAL() []antlr.TerminalNode
	REAL(i int) antlr.TerminalNode
	AllLOGICAL() []antlr.TerminalNode
	LOGICAL(i int) antlr.TerminalNode
	AllCHARACTER() []antlr.TerminalNode
	CHARACTER(i int) antlr.TerminalNode
	AllDOUBLE() []antlr.TerminalNode
	DOUBLE(i int) antlr.TerminalNode

	// IsFunction_statementContext differentiates from other interfaces.
	IsFunction_statementContext()
}

type Function_statementContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
	name   IIdentContext
}

func NewEmptyFunction_statementContext() *Function_statementContext {
	var p = new(Function_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_function_statement
	return p
}

func InitEmptyFunction_statementContext(p *Function_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_function_statement
}

func (*Function_statementContext) IsFunction_statementContext() {}

func NewFunction_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Function_statementContext {
	var p = new(Function_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_function_statement

	return p
}

func (s *Function_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *Function_statementContext) GetName() IIdentContext { return s.name }

func (s *Function_statementContext) SetName(v IIdentContext) { s.name = v }

func (s *Function_statementContext) FUNCTION() antlr.TerminalNode {
	return s.GetToken(FortranParserFUNCTION, 0)
}

func (s *Function_statementContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *Function_statementContext) Parameters() IParametersContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IParametersContext); ok {
			return child
		}
	}
	return nil
}

func (s *Function_statementContext) Function_result() IFunction_resultContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IFunction_resultContext); ok {
			return child
		}
	}
	return nil
}

func (s *Function_statementContext) AllRECURSIVE() []antlr.TerminalNode {
	return s.GetTokens(FortranParserRECURSIVE)
}

func (s *Function_statementContext) RECURSIVE(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserRECURSIVE, i)
}

func (s *Function_statementContext) AllPURE() []antlr.TerminalNode {
	return s.GetTokens(FortranParserPURE)
}

func (s *Function_statementContext) PURE(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserPURE, i)
}

func (s *Function_statementContext) AllELEMENTAL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserELEMENTAL)
}

func (s *Function_statementContext) ELEMENTAL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserELEMENTAL, i)
}

func (s *Function_statementContext) AllINTEGER() []antlr.TerminalNode {
	return s.GetTokens(FortranParserINTEGER)
}

func (s *Function_statementContext) INTEGER(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserINTEGER, i)
}

func (s *Function_statementContext) AllREAL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserREAL)
}

func (s *Function_statementContext) REAL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserREAL, i)
}

func (s *Function_statementContext) AllLOGICAL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserLOGICAL)
}

func (s *Function_statementContext) LOGICAL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserLOGICAL, i)
}

func (s *Function_statementContext) AllCHARACTER() []antlr.TerminalNode {
	return s.GetTokens(FortranParserCHARACTER)
}

func (s *Function_statementContext) CHARACTER(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserCHARACTER, i)
}

func (s *Function_statementContext) AllDOUBLE() []antlr.TerminalNode {
	return s.GetTokens(FortranParserDOUBLE)
}

func (s *Function_statementContext) DOUBLE(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserDOUBLE, i)
}

func (s *Function_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Function_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Function_statement() (localctx IFunction_statementContext) {
	this := p
	_ = this

	localctx = NewFunction_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 18, FortranParserRULE_function_statement)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(182)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for (int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2166231420765208576) != 0 {
		{
			p.SetState(179)
			_la = p.GetTokenStream().LA(1)

			if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2166231420765208576) != 0) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(184)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(185)
		p.MatchFast(FortranParserFUNCTION)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(186)

		var _x = p.Ident()

		localctx.(*Function_statementContext).name = _x
	}
	p.SetState(188)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserT__0 {
		{
			p.SetState(187)
			p.Parameters()
		}

	}
	p.SetState(191)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserRESULT {
		{
			p.SetState(190)
			p.Function_result()
		}

	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IParametersContext is an interface to support dynamic dispatch.
type IParametersContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllKeyword_argument() []IKeyword_argumentContext
	Keyword_argument(i int) IKeyword_argumentContext
	AllIdent() []IIdentContext
	Ident(i int) IIdentContext

	// IsParametersContext differentiates from other interfaces.
	IsParametersContext()
}

type ParametersContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyParametersContext() *ParametersContext {
	var p = new(ParametersContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_parameters
	return p
}

func InitEmptyParametersContext(p *ParametersContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_parameters
}

func (*ParametersContext) IsParametersContext() {}

func NewParametersContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *ParametersContext {
	var p = new(ParametersContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_parameters

	return p
}

func (s *ParametersContext) GetParser() antlr.Parser { return s.parser }

func (s *ParametersContext) AllKeyword_argument() []IKeyword_argumentContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IKeyword_argumentContext); ok {
			len++
		}
	}

	tst := make([]IKeyword_argumentContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IKeyword_argumentContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *ParametersContext) Keyword_argument(i int) IKeyword_argumentContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IKeyword_argumentContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *ParametersContext) AllIdent() []IIdentContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IIdentContext); ok {
			len++
		}
	}

	tst := make([]IIdentContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IIdentContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *ParametersContext) Ident(i int) IIdentContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *ParametersContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *ParametersContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Parameters() (localctx IParametersContext) {
	this := p
	_ = this

	localctx = NewParametersContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 20, FortranParserRULE_parameters)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(193)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(208)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserID {
		p.SetState(196)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}

		switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 17, p.GetParserRuleContext()) {
		case 1:
			{
				p.SetState(194)
				p.Keyword_argument()
			}

		case 2:
			{
				p.SetState(195)
				p.Ident()
			}

		case antlr.ATNInvalidAltNumber:
			goto errorExit
		}
		p.SetState(205)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == FortranParserT__1 {
			{
				p.SetState(198)
				p.MatchFast(FortranParserT__1)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(201)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 18, p.GetParserRuleContext()) {
			case 1:
				{
					p.SetState(199)
					p.Keyword_argument()
				}

			case 2:
				{
					p.SetState(200)
					p.Ident()
				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

			p.SetState(207)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	}
	{
		p.SetState(210)
		p.MatchFast(FortranParserT__2)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IKeyword_argumentContext is an interface to support dynamic dispatch.
type IKeyword_argumentContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetName returns the name rule contexts.
	GetName() IIdentContext

	// SetName sets the name rule contexts.
	SetName(IIdentContext)

	// Getter signatures
	Expression() IExpressionContext
	Ident() IIdentContext

	// IsKeyword_argumentContext differentiates from other interfaces.
	IsKeyword_argumentContext()
}

type Keyword_argumentContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
	name   IIdentContext
}

func NewEmptyKeyword_argumentContext() *Keyword_argumentContext {
	var p = new(Keyword_argumentContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_keyword_argument
	return p
}

func InitEmptyKeyword_argumentContext(p *Keyword_argumentContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_keyword_argument
}

func (*Keyword_argumentContext) IsKeyword_argumentContext() {}

func NewKeyword_argumentContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Keyword_argumentContext {
	var p = new(Keyword_argumentContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_keyword_argument

	return p
}

func (s *Keyword_argumentContext) GetParser() antlr.Parser { return s.parser }

func (s *Keyword_argumentContext) GetName() IIdentContext { return s.name }

func (s *Keyword_argumentContext) SetName(v IIdentContext) { s.name = v }

func (s *Keyword_argumentContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Keyword_argumentContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *Keyword_argumentContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Keyword_argumentContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Keyword_argument() (localctx IKeyword_argumentContext) {
	this := p
	_ = this

	localctx = NewKeyword_argumentContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 22, FortranParserRULE_keyword_argument)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(212)

		var _x = p.Ident()

		localctx.(*Keyword_argumentContext).name = _x
	}
	{
		p.SetState(213)
		p.MatchFast(FortranParserT__3)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(214)
		p.expression(0)
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IFunction_resultContext is an interface to support dynamic dispatch.
type IFunction_resultContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	RESULT() antlr.TerminalNode
	Ident() IIdentContext

	// IsFunction_resultContext differentiates from other interfaces.
	IsFunction_resultContext()
}

type Function_resultContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyFunction_resultContext() *Function_resultContext {
	var p = new(Function_resultContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_function_result
	return p
}

func InitEmptyFunction_resultContext(p *Function_resultContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_function_result
}

func (*Function_resultContext) IsFunction_resultContext() {}

func NewFunction_resultContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Function_resultContext {
	var p = new(Function_resultContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_function_result

	return p
}

func (s *Function_resultContext) GetParser() antlr.Parser { return s.parser }

func (s *Function_resultContext) RESULT() antlr.TerminalNode {
	return s.GetToken(FortranParserRESULT, 0)
}

func (s *Function_resultContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *Function_resultContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Function_resultContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Function_result() (localctx IFunction_resultContext) {
	this := p
	_ = this

	localctx = NewFunction_resultContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 24, FortranParserRULE_function_result)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(216)
		p.MatchFast(FortranParserRESULT)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(217)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(218)
		p.Ident()
	}
	{
		p.SetState(219)
		p.MatchFast(FortranParserT__2)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IEnd_program_statementContext is an interface to support dynamic dispatch.
type IEnd_program_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	END() antlr.TerminalNode
	PROGRAM() antlr.TerminalNode
	Ident() IIdentContext
	ENDPROGRAM() antlr.TerminalNode

	// IsEnd_program_statementContext differentiates from other interfaces.
	IsEnd_program_statementContext()
}

type End_program_statementContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyEnd_program_statementContext() *End_program_statementContext {
	var p = new(End_program_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_end_program_statement
	return p
}

func InitEmptyEnd_program_statementContext(p *End_program_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_end_program_statement
}

func (*End_program_statementContext) IsEnd_program_statementContext() {}

func NewEnd_program_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *End_program_statementContext {
	var p = new(End_program_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_end_program_statement

	return p
}

func (s *End_program_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *End_program_statementContext) END() antlr.TerminalNode {
	return s.GetToken(FortranParserEND, 0)
}

func (s *End_program_statementContext) PROGRAM() antlr.TerminalNode {
	return s.GetToken(FortranParserPROGRAM, 0)
}

func (s *End_program_statementContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *End_program_statementContext) ENDPROGRAM() antlr.TerminalNode {
	return s.GetToken(FortranParserENDPROGRAM, 0)
}

func (s *End_program_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *End_program_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) End_program_statement() (localctx IEnd_program_statementContext) {
	this := p
	_ = this

	localctx = NewEnd_program_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 26, FortranParserRULE_end_program_statement)
	var _la int

	p.SetState(232)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(221)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(226)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserPROGRAM {
				{
					p.SetState(222)
					p.MatchFast(FortranParserPROGRAM)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				p.SetState(224)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				if _la == FortranParserID {
					{
						p.SetState(223)
						p.Ident()
					}

				}

			}

		case FortranParserENDPROGRAM:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(228)
				p.MatchFast(FortranParserENDPROGRAM)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(230)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserID {
				{
					p.SetState(229)
					p.Ident()
				}

			}

		default:
			p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
			goto errorExit
		}
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IEnd_module_statementContext is an interface to support dynamic dispatch.
type IEnd_module_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	END() antlr.TerminalNode
	MODULE() antlr.TerminalNode
	Ident() IIdentContext
	ENDMODULE() antlr.TerminalNode

	// IsEnd_module_statementContext differentiates from other interfaces.
	IsEnd_module_statementContext()
}

type End_module_statementContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyEnd_module_statementContext() *End_module_statementContext {
	var p = new(End_module_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_end_module_statement
	return p
}

func InitEmptyEnd_module_statementContext(p *End_module_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_end_module_statement
}

func (*End_module_statementContext) IsEnd_module_statementContext() {}

func NewEnd_module_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *End_module_statementContext {
	var p = new(End_module_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_end_module_statement

	return p
}

func (s *End_module_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *End_module_statementContext) END() antlr.TerminalNode {
	return s.GetToken(FortranParserEND, 0)
}

func (s *End_module_statementContext) MODULE() antlr.TerminalNode {
	return s.GetToken(FortranParserMODULE, 0)
}

func (s *End_module_statementContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *End_module_statementContext) ENDMODULE() antlr.TerminalNode {
	return s.GetToken(FortranParserENDMODULE, 0)
}

func (s *End_module_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *End_module_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) End_module_statement() (localctx IEnd_module_statementContext) {
	this := p
	_ = this

	localctx = NewEnd_module_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 28, FortranParserRULE_end_module_statement)
	var _la int

	p.SetState(245)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(234)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(239)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserMODULE {
				{
					p.SetState(235)
					p.MatchFast(FortranParserMODULE)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				p.SetState(237)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				if _la == FortranParserID {
					{
						p.SetState(236)
						p.Ident()
					}

				}

			}

		case FortranParserENDMODULE:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(241)
				p.MatchFast(FortranParserENDMODULE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(243)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserID {
				{
					p.SetState(242)
					p.Ident()
				}

			}

		default:
			p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
			goto errorExit
		}
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IEnd_subroutine_statementContext is an interface to support dynamic dispatch.
type IEnd_subroutine_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	END() antlr.TerminalNode
	SUBROUTINE() antlr.TerminalNode
	Ident() IIdentContext
	ENDSUBROUTINE() antlr.TerminalNode

	// IsEnd_subroutine_statementContext differentiates from other interfaces.
	IsEnd_subroutine_statementContext()
}

type End_subroutine_statementContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyEnd_subroutine_statementContext() *End_subroutine_statementContext {
	var p = new(End_subroutine_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_end_subroutine_statement
	return p
}

func InitEmptyEnd_subroutine_statementContext(p *End_subroutine_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_end_subroutine_statement
}

func (*End_subroutine_statementContext) IsEnd_subroutine_statementContext() {}

func NewEnd_subroutine_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *End_subroutine_statementContext {
	var p = new(End_subroutine_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_end_subroutine_statement

	return p
}

func (s *End_subroutine_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *End_subroutine_statementContext) END() antlr.TerminalNode {
	return s.GetToken(FortranParserEND, 0)
}

func (s *End_subroutine_statementContext) SUBROUTINE() antlr.TerminalNode {
	return s.GetToken(FortranParserSUBROUTINE, 0)
}

func (s *End_subroutine_statementContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *End_subroutine_statementContext) ENDSUBROUTINE() antlr.TerminalNode {
	return s.GetToken(FortranParserENDSUBROUTINE, 0)
}

func (s *End_subroutine_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *End_subroutine_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) End_subroutine_statement() (localctx IEnd_subroutine_statementContext) {
	this := p
	_ = this

	localctx = NewEnd_subroutine_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 30, FortranParserRULE_end_subroutine_statement)
	var _la int

	p.SetState(258)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(247)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(252)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserSUBROUTINE {
				{
					p.SetState(248)
					p.MatchFast(FortranParserSUBROUTINE)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				p.SetState(250)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				if _la == FortranParserID {
					{
						p.SetState(249)
						p.Ident()
					}

				}

			}

		case FortranParserENDSUBROUTINE:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(254)
				p.MatchFast(FortranParserENDSUBROUTINE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(256)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserID {
				{
					p.SetState(255)
					p.Ident()
				}

			}

		default:
			p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
			goto errorExit
		}
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IEnd_function_statementContext is an interface to support dynamic dispatch.
type IEnd_function_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	END() antlr.TerminalNode
	FUNCTION() antlr.TerminalNode
	Ident() IIdentContext
	ENDFUNCTION() antlr.TerminalNode

	// IsEnd_function_statementContext differentiates from other interfaces.
	IsEnd_function_statementContext()
}

type End_function_statementContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyEnd_function_statementContext() *End_function_statementContext {
	var p = new(End_function_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_end_function_statement
	return p
}

func InitEmptyEnd_function_statementContext(p *End_function_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_end_function_statement
}

func (*End_function_statementContext) IsEnd_function_statementContext() {}

func NewEnd_function_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *End_function_statementContext {
	var p = new(End_function_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_end_function_statement

	return p
}

func (s *End_function_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *End_function_statementContext) END() antlr.TerminalNode {
	return s.GetToken(FortranParserEND, 0)
}

func (s *End_function_statementContext) FUNCTION() antlr.TerminalNode {
	return s.GetToken(FortranParserFUNCTION, 0)
}

func (s *End_function_statementContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *End_function_statementContext) ENDFUNCTION() antlr.TerminalNode {
	return s.GetToken(FortranParserENDFUNCTION, 0)
}

func (s *End_function_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *End_function_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) End_function_statement() (localctx IEnd_function_statementContext) {
	this := p
	_ = this

	localctx = NewEnd_function_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 32, FortranParserRULE_end_function_statement)
	var _la int

	p.SetState(271)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(260)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(265)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserFUNCTION {
				{
					p.SetState(261)
					p.MatchFast(FortranParserFUNCTION)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				p.SetState(263)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				if _la == FortranParserID {
					{
						p.SetState(262)
						p.Ident()
					}

				}

			}

		case FortranParserENDFUNCTION:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(267)
				p.MatchFast(FortranParserENDFUNCTION)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(269)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserID {
				{
					p.SetState(268)
					p.Ident()
				}

			}

		default:
			p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
			goto errorExit
		}
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IStatementContext is an interface to support dynamic dispatch.
type IStatementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser
	// IsStatementContext differentiates from other interfaces.
	IsStatementContext()
}

type StatementContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyStatementContext() *StatementContext {
	var p = new(StatementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_statement
	return p
}

func InitEmptyStatementContext(p *StatementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_statement
}

func (*StatementContext) IsStatementContext() {}

func NewStatementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *StatementContext {
	var p = new(StatementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_statement

	return p
}

func (s *StatementContext) GetParser() antlr.Parser { return s.parser }

func (s *StatementContext) CopyAll(ctx *StatementContext) {
	s.CopyFrom(&ctx.BaseParserRuleContext)
}

func (s *StatementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *StatementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

type Call_statementContext struct {
	StatementContext
	sub_name  IIdentContext
	arguments IArgument_listContext
}

func NewCall_statementContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Call_statementContext {
	p := &Call_statementContext{StatementContext: *ctx.(*StatementContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_statement)
	p.parser = parser

	return p
}

func (s *Call_statementContext) GetSub_name() IIdentContext { return s.sub_name }

func (s *Call_statementContext) GetArguments() IArgument_listContext { return s.arguments }

func (s *Call_statementContext) SetSub_name(v IIdentContext) { s.sub_name = v }

func (s *Call_statementContext) SetArguments(v IArgument_listContext) { s.arguments = v }

func (s *Call_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Call_statementContext) CALL() antlr.TerminalNode {
	return s.GetToken(FortranParserCALL, 0)
}

func (s *Call_statementContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *Call_statementContext) Argument_list() IArgument_listContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IArgument_listContext); ok {
			return child
		}
	}
	return nil
}

type Variable_declarationContext struct {
	StatementContext
}

func NewVariable_declarationContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Variable_declarationContext {
	p := &Variable_declarationContext{StatementContext: *ctx.(*StatementContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_statement)
	p.parser = parser

	return p
}

func (s *Variable_declarationContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Variable_declarationContext) INTEGER() antlr.TerminalNode {
	return s.GetToken(FortranParserINTEGER, 0)
}

func (s *Variable_declarationContext) REAL() antlr.TerminalNode {
	return s.GetToken(FortranParserREAL, 0)
}

func (s *Variable_declarationContext) LOGICAL() antlr.TerminalNode {
	return s.GetToken(FortranParserLOGICAL, 0)
}

func (s *Variable_declarationContext) CHARACTER() antlr.TerminalNode {
	return s.GetToken(FortranParserCHARACTER, 0)
}

func (s *Variable_declarationContext) DOUBLE() antlr.TerminalNode {
	return s.GetToken(FortranParserDOUBLE, 0)
}

func (s *Variable_declarationContext) TYPE() antlr.TerminalNode {
	return s.GetToken(FortranParserTYPE, 0)
}

func (s *Variable_declarationContext) CLASS() antlr.TerminalNode {
	return s.GetToken(FortranParserCLASS, 0)
}

func (s *Variable_declarationContext) PROCEDURE() antlr.TerminalNode {
	return s.GetToken(FortranParserPROCEDURE, 0)
}

func (s *Variable_declarationContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *Variable_declarationContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

type Other_statementContext struct {
	StatementContext
}

func NewOther_statementContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Other_statementContext {
	p := &Other_statementContext{StatementContext: *ctx.(*StatementContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_statement)
	p.parser = parser

	return p
}

func (s *Other_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Other_statementContext) END() antlr.TerminalNode {
	return s.GetToken(FortranParserEND, 0)
}

func (s *Other_statementContext) TYPE() antlr.TerminalNode {
	return s.GetToken(FortranParserTYPE, 0)
}

func (s *Other_statementContext) ID() antlr.TerminalNode {
	return s.GetToken(FortranParserID, 0)
}

func (s *Other_statementContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *Other_statementContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

func (s *Other_statementContext) ENDPROGRAM() antlr.TerminalNode {
	return s.GetToken(FortranParserENDPROGRAM, 0)
}

func (s *Other_statementContext) ENDMODULE() antlr.TerminalNode {
	return s.GetToken(FortranParserENDMODULE, 0)
}

func (s *Other_statementContext) ENDSUBROUTINE() antlr.TerminalNode {
	return s.GetToken(FortranParserENDSUBROUTINE, 0)
}

func (s *Other_statementContext) ENDFUNCTION() antlr.TerminalNode {
	return s.GetToken(FortranParserENDFUNCTION, 0)
}

type Assignment_statementContext struct {
	StatementContext
	left  IIdentContext
	right IExpressionContext
}

func NewAssignment_statementContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Assignment_statementContext {
	p := &Assignment_statementContext{StatementContext: *ctx.(*StatementContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_statement)
	p.parser = parser

	return p
}

func (s *Assignment_statementContext) GetLeft() IIdentContext { return s.left }

func (s *Assignment_statementContext) GetRight() IExpressionContext { return s.right }

func (s *Assignment_statementContext) SetLeft(v IIdentContext) { s.left = v }

func (s *Assignment_statementContext) SetRight(v IExpressionContext) { s.right = v }

func (s *Assignment_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Assignment_statementContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *Assignment_statementContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

type Implicit_statementContext struct {
	StatementContext
}

func NewImplicit_statementContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Implicit_statementContext {
	p := &Implicit_statementContext{StatementContext: *ctx.(*StatementContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_statement)
	p.parser = parser

	return p
}

func (s *Implicit_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Implicit_statementContext) IMPLICIT() antlr.TerminalNode {
	return s.GetToken(FortranParserIMPLICIT, 0)
}

func (s *Implicit_statementContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *Implicit_statementContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

type Print_statementContext struct {
	StatementContext
}

func NewPrint_statementContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Print_statementContext {
	p := &Print_statementContext{StatementContext: *ctx.(*StatementContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_statement)
	p.parser = parser

	return p
}

func (s *Print_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Print_statementContext) PRINT() antlr.TerminalNode {
	return s.GetToken(FortranParserPRINT, 0)
}

func (s *Print_statementContext) Format_identifier() IFormat_identifierContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IFormat_identifierContext); ok {
			return child
		}
	}
	return nil
}

func (s *Print_statementContext) Output_item_list() IOutput_item_listContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IOutput_item_listContext); ok {
			return child
		}
	}
	return nil
}

type Pointer_assignment_statementContext struct {
	StatementContext
	left  IIdentContext
	right IExpressionContext
}

func NewPointer_assignment_statementContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Pointer_assignment_statementContext {
	p := &Pointer_assignment_statementContext{StatementContext: *ctx.(*StatementContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_statement)
	p.parser = parser

	return p
}

func (s *Pointer_assignment_statementContext) GetLeft() IIdentContext { return s.left }

func (s *Pointer_assignment_statementContext) GetRight() IExpressionContext { return s.right }

func (s *Pointer_assignment_statementContext) SetLeft(v IIdentContext) { s.left = v }

func (s *Pointer_assignment_statementContext) SetRight(v IExpressionContext) { s.right = v }

func (s *Pointer_assignment_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Pointer_assignment_statementContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *Pointer_assignment_statementContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

type Read_statementContext struct {
	StatementContext
}

func NewRead_statementContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Read_statementContext {
	p := &Read_statementContext{StatementContext: *ctx.(*StatementContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_statement)
	p.parser = parser

	return p
}

func (s *Read_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Read_statementContext) READ() antlr.TerminalNode {
	return s.GetToken(FortranParserREAD, 0)
}

func (s *Read_statementContext) Control_list() IControl_listContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IControl_listContext); ok {
			return child
		}
	}
	return nil
}

func (s *Read_statementContext) Output_item_list() IOutput_item_listContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IOutput_item_listContext); ok {
			return child
		}
	}
	return nil
}

type Contains_statementContext struct {
	StatementContext
}

func NewContains_statementContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Contains_statementContext {
	p := &Contains_statementContext{StatementContext: *ctx.(*StatementContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_statement)
	p.parser = parser

	return p
}

func (s *Contains_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Contains_statementContext) CONTAINS() antlr.TerminalNode {
	return s.GetToken(FortranParserCONTAINS, 0)
}

type Use_statementContext struct {
	StatementContext
}

func NewUse_statementContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Use_statementContext {
	p := &Use_statementContext{StatementContext: *ctx.(*StatementContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_statement)
	p.parser = parser

	return p
}

func (s *Use_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Use_statementContext) USE() antlr.TerminalNode {
	return s.GetToken(FortranParserUSE, 0)
}

func (s *Use_statementContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *Use_statementContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

type If_statementContext struct {
	StatementContext
	condition IExpressionContext
}

func NewIf_statementContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *If_statementContext {
	p := &If_statementContext{StatementContext: *ctx.(*StatementContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_statement)
	p.parser = parser

	return p
}

func (s *If_statementContext) GetCondition() IExpressionContext { return s.condition }

func (s *If_statementContext) SetCondition(v IExpressionContext) { s.condition = v }

func (s *If_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *If_statementContext) IF() antlr.TerminalNode {
	return s.GetToken(FortranParserIF, 0)
}

func (s *If_statementContext) THEN() antlr.TerminalNode {
	return s.GetToken(FortranParserTHEN, 0)
}

func (s *If_statementContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *If_statementContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

func (s *If_statementContext) End_if_statement() IEnd_if_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IEnd_if_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *If_statementContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *If_statementContext) AllStatement() []IStatementContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IStatementContext); ok {
			len++
		}
	}

	tst := make([]IStatementContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IStatementContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *If_statementContext) Statement(i int) IStatementContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IStatementContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *If_statementContext) AllElseif_clause() []IElseif_clauseContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IElseif_clauseContext); ok {
			len++
		}
	}

	tst := make([]IElseif_clauseContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IElseif_clauseContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *If_statementContext) Elseif_clause(i int) IElseif_clauseContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IElseif_clauseContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *If_statementContext) Else_clause() IElse_clauseContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IElse_clauseContext); ok {
			return child
		}
	}
	return nil
}

type Write_statementContext struct {
	StatementContext
}

func NewWrite_statementContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Write_statementContext {
	p := &Write_statementContext{StatementContext: *ctx.(*StatementContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_statement)
	p.parser = parser

	return p
}

func (s *Write_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Write_statementContext) WRITE() antlr.TerminalNode {
	return s.GetToken(FortranParserWRITE, 0)
}

func (s *Write_statementContext) Control_list() IControl_listContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IControl_listContext); ok {
			return child
		}
	}
	return nil
}

func (s *Write_statementContext) Output_item_list() IOutput_item_listContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IOutput_item_listContext); ok {
			return child
		}
	}
	return nil
}

type Do_loopContext struct {
	StatementContext
}

func NewDo_loopContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Do_loopContext {
	p := &Do_loopContext{StatementContext: *ctx.(*StatementContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_statement)
	p.parser = parser

	return p
}

func (s *Do_loopContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Do_loopContext) Do_statement() IDo_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IDo_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *Do_loopContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *Do_loopContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

func (s *Do_loopContext) End_do_loop_statement() IEnd_do_loop_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IEnd_do_loop_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *Do_loopContext) AllStatement() []IStatementContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IStatementContext); ok {
			len++
		}
	}

	tst := make([]IStatementContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IStatementContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Do_loopContext) Statement(i int) IStatementContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IStatementContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

type Return_statementContext struct {
	StatementContext
}

func NewReturn_statementContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Return_statementContext {
	p := &Return_statementContext{StatementContext: *ctx.(*StatementContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_statement)
	p.parser = parser

	return p
}

func (s *Return_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Return_statementContext) RETURN() antlr.TerminalNode {
	return s.GetToken(FortranParserRETURN, 0)
}

func (p *FortranParser) Statement() (localctx IStatementContext) {
	this := p
	_ = this

	var _ruleEntry antlr.ParserRuleContext
	_entry, _reuseEntry := p.TakeRuleEntryContext(FortranParserRULE_statement)
	if _entry != nil {
		base := _entry.(*StatementContext)
		*base = *NewStatementContext(p, p.GetParserRuleContext(), p.GetState())
		localctx = base
	} else {
		localctx = NewStatementContext(p, p.GetParserRuleContext(), p.GetState())
	}
	if _reuseEntry {
		_ruleEntry = localctx
	}

	p.EnterRule(localctx, 34, FortranParserRULE_statement)
	var _la int

	var _alt int

	p.SetState(393)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 54, p.GetParserRuleContext()) {
	case 1:
		localctx = NewAssignment_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 1)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(273)

			var _x = p.Ident()

			localctx.(*Assignment_statementContext).left = _x
		}
		{
			p.SetState(274)
			p.MatchFast(FortranParserT__3)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(275)

			var _x = p.expression(0)

			localctx.(*Assignment_statementContext).right = _x
		}

	case 2:
		localctx = NewPointer_assignment_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 2)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(277)

			var _x = p.Ident()

			localctx.(*Pointer_assignment_statementContext).left = _x
		}
		{
			p.SetState(278)
			p.MatchFast(FortranParserT__4)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(279)

			var _x = p.expression(0)

			localctx.(*Pointer_assignment_statementContext).right = _x
		}

	case 3:
		localctx = NewPrint_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 3)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(281)
			p.MatchFast(FortranParserPRINT)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(283)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 37, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(282)
				p.Format_identifier()
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}
		p.SetState(289)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&312070) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&15) != 0) {
			p.SetState(286)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserT__1 {
				{
					p.SetState(285)
					p.MatchFast(FortranParserT__1)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			}
			{
				p.SetState(288)
				p.Output_item_list()
			}

		}

	case 4:
		localctx = NewWrite_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 4)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(291)
			p.MatchFast(FortranParserWRITE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(292)
			p.MatchFast(FortranParserT__0)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(293)
			p.Control_list()
		}
		{
			p.SetState(294)
			p.MatchFast(FortranParserT__2)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(296)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&312066) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&15) != 0) {
			{
				p.SetState(295)
				p.Output_item_list()
			}

		}

	case 5:
		localctx = NewRead_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 5)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(298)
			p.MatchFast(FortranParserREAD)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(299)
			p.MatchFast(FortranParserT__0)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(300)
			p.Control_list()
		}
		{
			p.SetState(301)
			p.MatchFast(FortranParserT__2)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(303)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&312066) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&15) != 0) {
			{
				p.SetState(302)
				p.Output_item_list()
			}

		}

	case 6:
		localctx = NewCall_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 6)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(305)
			p.MatchFast(FortranParserCALL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(306)

			var _x = p.Ident()

			localctx.(*Call_statementContext).sub_name = _x
		}
		p.SetState(308)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if _la == FortranParserT__0 {
			{
				p.SetState(307)

				var _x = p.Argument_list()

				localctx.(*Call_statementContext).arguments = _x
			}

		}

	case 7:
		localctx = NewReturn_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 7)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(310)
			p.MatchFast(FortranParserRETURN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 8:
		localctx = NewContains_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 8)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(311)
			p.MatchFast(FortranParserCONTAINS)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 9:
		localctx = NewUse_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 9)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(312)
			p.MatchFast(FortranParserUSE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(316)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&1983) != 0) {
			{
				p.SetState(313)
				_la = p.GetTokenStream().LA(1)

				if _la <= 0 || _la == FortranParserNL {
					p.GetErrorHandler().RecoverInline(p)
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}

			p.SetState(318)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	case 10:
		localctx = NewImplicit_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 10)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(319)
			p.MatchFast(FortranParserIMPLICIT)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(323)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&1983) != 0) {
			{
				p.SetState(320)
				_la = p.GetTokenStream().LA(1)

				if _la <= 0 || _la == FortranParserNL {
					p.GetErrorHandler().RecoverInline(p)
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}

			p.SetState(325)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	case 11:
		localctx = NewVariable_declarationContext(p, localctx)
		p.EnterOuterAlt(localctx, 11)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(326)
			_la = p.GetTokenStream().LA(1)

			if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&1148417904979476480) != 0) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}
		p.SetState(330)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&1983) != 0) {
			{
				p.SetState(327)
				_la = p.GetTokenStream().LA(1)

				if _la <= 0 || _la == FortranParserNL {
					p.GetErrorHandler().RecoverInline(p)
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}

			p.SetState(332)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	case 12:
		localctx = NewIf_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 12)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(333)
			p.MatchFast(FortranParserIF)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(334)
			p.MatchFast(FortranParserT__0)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(335)

			var _x = p.expression(0)

			localctx.(*If_statementContext).condition = _x
		}
		{
			p.SetState(336)
			p.MatchFast(FortranParserT__2)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(337)
			p.MatchFast(FortranParserTHEN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(338)
			p.MatchFast(FortranParserNL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(345)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 47, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
		for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
			if _alt == 1 {
				p.SetState(343)
				{
					_lookahead := p.SyncLA1For(p)
					if p.HasError() {
						goto errorExit
					}

					switch _lookahead {
					case FortranParserNL:
						{
							p.SetState(339)
							p.MatchFast(FortranParserNL)
							if p.HasError() {
								// Recognition error - abort rule
								goto errorExit
							}
						}

					case FortranParserT__0, FortranParserT__1, FortranParserT__2, FortranParserT__3, FortranParserT__4, FortranParserT__5, FortranParserT__6, FortranParserT__7, FortranParserT__8, FortranParserT__9, FortranParserT__10, FortranParserREL_OP, FortranParserLOGICAL_OP, FortranParserDOT_TRUE, FortranParserDOT_FALSE, FortranParserDOT_AND, FortranParserDOT_OR, FortranParserDOT_NOT, FortranParserDOT_EQV, FortranParserDOT_NEQV, FortranParserDOT_EQ, FortranParserDOT_NE, FortranParserDOT_LT, FortranParserDOT_LE, FortranParserDOT_GT, FortranParserDOT_GE, FortranParserPROGRAM, FortranParserMODULE, FortranParserSUBROUTINE, FortranParserFUNCTION, FortranParserCONTAINS, FortranParserEND, FortranParserENDIF, FortranParserENDDO, FortranParserIF, FortranParserTHEN, FortranParserELSEIF, FortranParserELSE, FortranParserDO, FortranParserWHILE, FortranParserPRINT, FortranParserWRITE, FortranParserREAD, FortranParserCALL, FortranParserRETURN, FortranParserUSE, FortranParserIMPLICIT, FortranParserINTEGER, FortranParserREAL, FortranParserLOGICAL, FortranParserCHARACTER, FortranParserDOUBLE, FortranParserTYPE, FortranParserCLASS, FortranParserPROCEDURE, FortranParserRESULT, FortranParserRECURSIVE, FortranParserPURE, FortranParserELEMENTAL, FortranParserREAL_LITERAL, FortranParserINT_LITERAL, FortranParserSTRING_LITERAL, FortranParserID, FortranParserCOMMENT, FortranParserWS, FortranParserLINE_CONT, FortranParserLEAD_CONT, FortranParserOTHER, FortranParserSEMI:
						{
							p.SetState(340)
							p.Statement()
						}
						{
							p.SetState(341)
							p.MatchFast(FortranParserNL)
							if p.HasError() {
								// Recognition error - abort rule
								goto errorExit
							}
						}

					default:
						p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
						goto errorExit
					}
				}

			}
			p.SetState(347)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 47, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}
		p.SetState(351)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 48, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
		for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
			if _alt == 1 {
				{
					p.SetState(348)
					p.Elseif_clause()
				}

			}
			p.SetState(353)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 48, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}
		p.SetState(355)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if _la == FortranParserELSE {
			{
				p.SetState(354)
				p.Else_clause()
			}

		}
		{
			p.SetState(357)
			p.End_if_statement()
		}

	case 13:
		localctx = NewIf_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 13)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(359)
			p.MatchFast(FortranParserIF)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(360)
			p.MatchFast(FortranParserT__0)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(361)

			var _x = p.expression(0)

			localctx.(*If_statementContext).condition = _x
		}
		{
			p.SetState(362)
			p.MatchFast(FortranParserT__2)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(363)
			p.Statement()
		}

	case 14:
		localctx = NewDo_loopContext(p, localctx)
		p.EnterOuterAlt(localctx, 14)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(365)
			p.Do_statement()
		}
		{
			p.SetState(366)
			p.MatchFast(FortranParserNL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(373)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 51, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
		for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
			if _alt == 1 {
				p.SetState(371)
				{
					_lookahead := p.SyncLA1For(p)
					if p.HasError() {
						goto errorExit
					}

					switch _lookahead {
					case FortranParserNL:
						{
							p.SetState(367)
							p.MatchFast(FortranParserNL)
							if p.HasError() {
								// Recognition error - abort rule
								goto errorExit
							}
						}

					case FortranParserT__0, FortranParserT__1, FortranParserT__2, FortranParserT__3, FortranParserT__4, FortranParserT__5, FortranParserT__6, FortranParserT__7, FortranParserT__8, FortranParserT__9, FortranParserT__10, FortranParserREL_OP, FortranParserLOGICAL_OP, FortranParserDOT_TRUE, FortranParserDOT_FALSE, FortranParserDOT_AND, FortranParserDOT_OR, FortranParserDOT_NOT, FortranParserDOT_EQV, FortranParserDOT_NEQV, FortranParserDOT_EQ, FortranParserDOT_NE, FortranParserDOT_LT, FortranParserDOT_LE, FortranParserDOT_GT, FortranParserDOT_GE, FortranParserPROGRAM, FortranParserMODULE, FortranParserSUBROUTINE, FortranParserFUNCTION, FortranParserCONTAINS, FortranParserEND, FortranParserENDIF, FortranParserENDDO, FortranParserIF, FortranParserTHEN, FortranParserELSEIF, FortranParserELSE, FortranParserDO, FortranParserWHILE, FortranParserPRINT, FortranParserWRITE, FortranParserREAD, FortranParserCALL, FortranParserRETURN, FortranParserUSE, FortranParserIMPLICIT, FortranParserINTEGER, FortranParserREAL, FortranParserLOGICAL, FortranParserCHARACTER, FortranParserDOUBLE, FortranParserTYPE, FortranParserCLASS, FortranParserPROCEDURE, FortranParserRESULT, FortranParserRECURSIVE, FortranParserPURE, FortranParserELEMENTAL, FortranParserREAL_LITERAL, FortranParserINT_LITERAL, FortranParserSTRING_LITERAL, FortranParserID, FortranParserCOMMENT, FortranParserWS, FortranParserLINE_CONT, FortranParserLEAD_CONT, FortranParserOTHER, FortranParserSEMI:
						{
							p.SetState(368)
							p.Statement()
						}
						{
							p.SetState(369)
							p.MatchFast(FortranParserNL)
							if p.HasError() {
								// Recognition error - abort rule
								goto errorExit
							}
						}

					default:
						p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
						goto errorExit
					}
				}

			}
			p.SetState(375)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 51, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}
		{
			p.SetState(376)
			p.End_do_loop_statement()
		}

	case 15:
		localctx = NewOther_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 15)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(378)
			p.MatchFast(FortranParserEND)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(379)
			_la = p.GetTokenStream().LA(1)

			if !(_la == FortranParserTYPE || _la == FortranParserID) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}
		p.SetState(383)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&1983) != 0) {
			{
				p.SetState(380)
				_la = p.GetTokenStream().LA(1)

				if _la <= 0 || _la == FortranParserNL {
					p.GetErrorHandler().RecoverInline(p)
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}

			p.SetState(385)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	case 16:
		localctx = NewOther_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 16)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(386)
			_la = p.GetTokenStream().LA(1)

			if _la <= 0 || ((int64((_la-32)) & ^0x3f) == 0 && ((int64(1)<<(_la-32))&274877906975) != 0) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}
		p.SetState(390)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&1983) != 0) {
			{
				p.SetState(387)
				_la = p.GetTokenStream().LA(1)

				if _la <= 0 || _la == FortranParserNL {
					p.GetErrorHandler().RecoverInline(p)
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}

			p.SetState(392)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	case antlr.ATNInvalidAltNumber:
		goto errorExit
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IDo_statementContext is an interface to support dynamic dispatch.
type IDo_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	DO() antlr.TerminalNode
	Loop_control_expression() ILoop_control_expressionContext
	While_statement() IWhile_statementContext

	// IsDo_statementContext differentiates from other interfaces.
	IsDo_statementContext()
}

type Do_statementContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyDo_statementContext() *Do_statementContext {
	var p = new(Do_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_do_statement
	return p
}

func InitEmptyDo_statementContext(p *Do_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_do_statement
}

func (*Do_statementContext) IsDo_statementContext() {}

func NewDo_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Do_statementContext {
	var p = new(Do_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_do_statement

	return p
}

func (s *Do_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *Do_statementContext) DO() antlr.TerminalNode {
	return s.GetToken(FortranParserDO, 0)
}

func (s *Do_statementContext) Loop_control_expression() ILoop_control_expressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(ILoop_control_expressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Do_statementContext) While_statement() IWhile_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IWhile_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *Do_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Do_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Do_statement() (localctx IDo_statementContext) {
	this := p
	_ = this

	localctx = NewDo_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 36, FortranParserRULE_do_statement)
	p.SetState(400)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 55, p.GetParserRuleContext()) {
	case 1:
		p.EnterOuterAlt(localctx, 1)
		{
			p.SetState(395)
			p.MatchFast(FortranParserDO)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(396)
			p.Loop_control_expression()
		}

	case 2:
		p.EnterOuterAlt(localctx, 2)
		{
			p.SetState(397)
			p.MatchFast(FortranParserDO)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(398)
			p.While_statement()
		}

	case 3:
		p.EnterOuterAlt(localctx, 3)
		{
			p.SetState(399)
			p.MatchFast(FortranParserDO)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case antlr.ATNInvalidAltNumber:
		goto errorExit
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IWhile_statementContext is an interface to support dynamic dispatch.
type IWhile_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetCondition returns the condition rule contexts.
	GetCondition() IExpressionContext

	// SetCondition sets the condition rule contexts.
	SetCondition(IExpressionContext)

	// Getter signatures
	WHILE() antlr.TerminalNode
	Expression() IExpressionContext

	// IsWhile_statementContext differentiates from other interfaces.
	IsWhile_statementContext()
}

type While_statementContext struct {
	antlr.BaseParserRuleContext
	parser    antlr.Parser
	condition IExpressionContext
}

func NewEmptyWhile_statementContext() *While_statementContext {
	var p = new(While_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_while_statement
	return p
}

func InitEmptyWhile_statementContext(p *While_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_while_statement
}

func (*While_statementContext) IsWhile_statementContext() {}

func NewWhile_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *While_statementContext {
	var p = new(While_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_while_statement

	return p
}

func (s *While_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *While_statementContext) GetCondition() IExpressionContext { return s.condition }

func (s *While_statementContext) SetCondition(v IExpressionContext) { s.condition = v }

func (s *While_statementContext) WHILE() antlr.TerminalNode {
	return s.GetToken(FortranParserWHILE, 0)
}

func (s *While_statementContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *While_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *While_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) While_statement() (localctx IWhile_statementContext) {
	this := p
	_ = this

	localctx = NewWhile_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 38, FortranParserRULE_while_statement)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(402)
		p.MatchFast(FortranParserWHILE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(403)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(404)

		var _x = p.expression(0)

		localctx.(*While_statementContext).condition = _x
	}
	{
		p.SetState(405)
		p.MatchFast(FortranParserT__2)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// ILoop_control_expressionContext is an interface to support dynamic dispatch.
type ILoop_control_expressionContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Ident() IIdentContext
	AllExpression() []IExpressionContext
	Expression(i int) IExpressionContext

	// IsLoop_control_expressionContext differentiates from other interfaces.
	IsLoop_control_expressionContext()
}

type Loop_control_expressionContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyLoop_control_expressionContext() *Loop_control_expressionContext {
	var p = new(Loop_control_expressionContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_loop_control_expression
	return p
}

func InitEmptyLoop_control_expressionContext(p *Loop_control_expressionContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_loop_control_expression
}

func (*Loop_control_expressionContext) IsLoop_control_expressionContext() {}

func NewLoop_control_expressionContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Loop_control_expressionContext {
	var p = new(Loop_control_expressionContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_loop_control_expression

	return p
}

func (s *Loop_control_expressionContext) GetParser() antlr.Parser { return s.parser }

func (s *Loop_control_expressionContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *Loop_control_expressionContext) AllExpression() []IExpressionContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IExpressionContext); ok {
			len++
		}
	}

	tst := make([]IExpressionContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IExpressionContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Loop_control_expressionContext) Expression(i int) IExpressionContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Loop_control_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Loop_control_expressionContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Loop_control_expression() (localctx ILoop_control_expressionContext) {
	this := p
	_ = this

	localctx = NewLoop_control_expressionContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 40, FortranParserRULE_loop_control_expression)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(407)
		p.Ident()
	}
	{
		p.SetState(408)
		p.MatchFast(FortranParserT__3)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(409)
		p.expression(0)
	}
	p.SetState(414)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == FortranParserT__1 {
		{
			p.SetState(410)
			p.MatchFast(FortranParserT__1)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(411)
			p.expression(0)
		}

		p.SetState(416)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IEnd_do_loop_statementContext is an interface to support dynamic dispatch.
type IEnd_do_loop_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	END() antlr.TerminalNode
	DO() antlr.TerminalNode
	Ident() IIdentContext
	ENDDO() antlr.TerminalNode

	// IsEnd_do_loop_statementContext differentiates from other interfaces.
	IsEnd_do_loop_statementContext()
}

type End_do_loop_statementContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyEnd_do_loop_statementContext() *End_do_loop_statementContext {
	var p = new(End_do_loop_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_end_do_loop_statement
	return p
}

func InitEmptyEnd_do_loop_statementContext(p *End_do_loop_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_end_do_loop_statement
}

func (*End_do_loop_statementContext) IsEnd_do_loop_statementContext() {}

func NewEnd_do_loop_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *End_do_loop_statementContext {
	var p = new(End_do_loop_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_end_do_loop_statement

	return p
}

func (s *End_do_loop_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *End_do_loop_statementContext) END() antlr.TerminalNode {
	return s.GetToken(FortranParserEND, 0)
}

func (s *End_do_loop_statementContext) DO() antlr.TerminalNode {
	return s.GetToken(FortranParserDO, 0)
}

func (s *End_do_loop_statementContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *End_do_loop_statementContext) ENDDO() antlr.TerminalNode {
	return s.GetToken(FortranParserENDDO, 0)
}

func (s *End_do_loop_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *End_do_loop_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) End_do_loop_statement() (localctx IEnd_do_loop_statementContext) {
	this := p
	_ = this

	localctx = NewEnd_do_loop_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 42, FortranParserRULE_end_do_loop_statement)
	var _la int

	p.SetState(426)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(417)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(418)
				p.MatchFast(FortranParserDO)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(420)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserID {
				{
					p.SetState(419)
					p.Ident()
				}

			}

		case FortranParserENDDO:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(422)
				p.MatchFast(FortranParserENDDO)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(424)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserID {
				{
					p.SetState(423)
					p.Ident()
				}

			}

		default:
			p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
			goto errorExit
		}
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IElseif_clauseContext is an interface to support dynamic dispatch.
type IElseif_clauseContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetCondition returns the condition rule contexts.
	GetCondition() IExpressionContext

	// SetCondition sets the condition rule contexts.
	SetCondition(IExpressionContext)

	// Getter signatures
	THEN() antlr.TerminalNode
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode
	Expression() IExpressionContext
	ELSEIF() antlr.TerminalNode
	ELSE() antlr.TerminalNode
	IF() antlr.TerminalNode
	AllStatement() []IStatementContext
	Statement(i int) IStatementContext

	// IsElseif_clauseContext differentiates from other interfaces.
	IsElseif_clauseContext()
}

type Elseif_clauseContext struct {
	antlr.BaseParserRuleContext
	parser    antlr.Parser
	condition IExpressionContext
}

func NewEmptyElseif_clauseContext() *Elseif_clauseContext {
	var p = new(Elseif_clauseContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_elseif_clause
	return p
}

func InitEmptyElseif_clauseContext(p *Elseif_clauseContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_elseif_clause
}

func (*Elseif_clauseContext) IsElseif_clauseContext() {}

func NewElseif_clauseContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Elseif_clauseContext {
	var p = new(Elseif_clauseContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_elseif_clause

	return p
}

func (s *Elseif_clauseContext) GetParser() antlr.Parser { return s.parser }

func (s *Elseif_clauseContext) GetCondition() IExpressionContext { return s.condition }

func (s *Elseif_clauseContext) SetCondition(v IExpressionContext) { s.condition = v }

func (s *Elseif_clauseContext) THEN() antlr.TerminalNode {
	return s.GetToken(FortranParserTHEN, 0)
}

func (s *Elseif_clauseContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *Elseif_clauseContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

func (s *Elseif_clauseContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Elseif_clauseContext) ELSEIF() antlr.TerminalNode {
	return s.GetToken(FortranParserELSEIF, 0)
}

func (s *Elseif_clauseContext) ELSE() antlr.TerminalNode {
	return s.GetToken(FortranParserELSE, 0)
}

func (s *Elseif_clauseContext) IF() antlr.TerminalNode {
	return s.GetToken(FortranParserIF, 0)
}

func (s *Elseif_clauseContext) AllStatement() []IStatementContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IStatementContext); ok {
			len++
		}
	}

	tst := make([]IStatementContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IStatementContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Elseif_clauseContext) Statement(i int) IStatementContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IStatementContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Elseif_clauseContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Elseif_clauseContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Elseif_clause() (localctx IElseif_clauseContext) {
	this := p
	_ = this

	localctx = NewElseif_clauseContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 44, FortranParserRULE_elseif_clause)
	var _alt int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(431)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserELSEIF:
			{
				p.SetState(428)
				p.MatchFast(FortranParserELSEIF)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case FortranParserELSE:
			{
				p.SetState(429)
				p.MatchFast(FortranParserELSE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(430)
				p.MatchFast(FortranParserIF)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		default:
			p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
			goto errorExit
		}
	}

	{
		p.SetState(433)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(434)

		var _x = p.expression(0)

		localctx.(*Elseif_clauseContext).condition = _x
	}
	{
		p.SetState(435)
		p.MatchFast(FortranParserT__2)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(436)
		p.MatchFast(FortranParserTHEN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(437)
		p.MatchFast(FortranParserNL)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(444)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 62, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			p.SetState(442)
			{
				_lookahead := p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				switch _lookahead {
				case FortranParserNL:
					{
						p.SetState(438)
						p.MatchFast(FortranParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				case FortranParserT__0, FortranParserT__1, FortranParserT__2, FortranParserT__3, FortranParserT__4, FortranParserT__5, FortranParserT__6, FortranParserT__7, FortranParserT__8, FortranParserT__9, FortranParserT__10, FortranParserREL_OP, FortranParserLOGICAL_OP, FortranParserDOT_TRUE, FortranParserDOT_FALSE, FortranParserDOT_AND, FortranParserDOT_OR, FortranParserDOT_NOT, FortranParserDOT_EQV, FortranParserDOT_NEQV, FortranParserDOT_EQ, FortranParserDOT_NE, FortranParserDOT_LT, FortranParserDOT_LE, FortranParserDOT_GT, FortranParserDOT_GE, FortranParserPROGRAM, FortranParserMODULE, FortranParserSUBROUTINE, FortranParserFUNCTION, FortranParserCONTAINS, FortranParserEND, FortranParserENDIF, FortranParserENDDO, FortranParserIF, FortranParserTHEN, FortranParserELSEIF, FortranParserELSE, FortranParserDO, FortranParserWHILE, FortranParserPRINT, FortranParserWRITE, FortranParserREAD, FortranParserCALL, FortranParserRETURN, FortranParserUSE, FortranParserIMPLICIT, FortranParserINTEGER, FortranParserREAL, FortranParserLOGICAL, FortranParserCHARACTER, FortranParserDOUBLE, FortranParserTYPE, FortranParserCLASS, FortranParserPROCEDURE, FortranParserRESULT, FortranParserRECURSIVE, FortranParserPURE, FortranParserELEMENTAL, FortranParserREAL_LITERAL, FortranParserINT_LITERAL, FortranParserSTRING_LITERAL, FortranParserID, FortranParserCOMMENT, FortranParserWS, FortranParserLINE_CONT, FortranParserLEAD_CONT, FortranParserOTHER, FortranParserSEMI:
					{
						p.SetState(439)
						p.Statement()
					}
					{
						p.SetState(440)
						p.MatchFast(FortranParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				default:
					p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
					goto errorExit
				}
			}

		}
		p.SetState(446)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 62, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IElse_clauseContext is an interface to support dynamic dispatch.
type IElse_clauseContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	ELSE() antlr.TerminalNode
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode
	AllStatement() []IStatementContext
	Statement(i int) IStatementContext

	// IsElse_clauseContext differentiates from other interfaces.
	IsElse_clauseContext()
}

type Else_clauseContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyElse_clauseContext() *Else_clauseContext {
	var p = new(Else_clauseContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_else_clause
	return p
}

func InitEmptyElse_clauseContext(p *Else_clauseContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_else_clause
}

func (*Else_clauseContext) IsElse_clauseContext() {}

func NewElse_clauseContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Else_clauseContext {
	var p = new(Else_clauseContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_else_clause

	return p
}

func (s *Else_clauseContext) GetParser() antlr.Parser { return s.parser }

func (s *Else_clauseContext) ELSE() antlr.TerminalNode {
	return s.GetToken(FortranParserELSE, 0)
}

func (s *Else_clauseContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *Else_clauseContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

func (s *Else_clauseContext) AllStatement() []IStatementContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IStatementContext); ok {
			len++
		}
	}

	tst := make([]IStatementContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IStatementContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Else_clauseContext) Statement(i int) IStatementContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IStatementContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Else_clauseContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Else_clauseContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Else_clause() (localctx IElse_clauseContext) {
	this := p
	_ = this

	localctx = NewElse_clauseContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 46, FortranParserRULE_else_clause)
	var _alt int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(447)
		p.MatchFast(FortranParserELSE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(448)
		p.MatchFast(FortranParserNL)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(455)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 64, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			p.SetState(453)
			{
				_lookahead := p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				switch _lookahead {
				case FortranParserNL:
					{
						p.SetState(449)
						p.MatchFast(FortranParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				case FortranParserT__0, FortranParserT__1, FortranParserT__2, FortranParserT__3, FortranParserT__4, FortranParserT__5, FortranParserT__6, FortranParserT__7, FortranParserT__8, FortranParserT__9, FortranParserT__10, FortranParserREL_OP, FortranParserLOGICAL_OP, FortranParserDOT_TRUE, FortranParserDOT_FALSE, FortranParserDOT_AND, FortranParserDOT_OR, FortranParserDOT_NOT, FortranParserDOT_EQV, FortranParserDOT_NEQV, FortranParserDOT_EQ, FortranParserDOT_NE, FortranParserDOT_LT, FortranParserDOT_LE, FortranParserDOT_GT, FortranParserDOT_GE, FortranParserPROGRAM, FortranParserMODULE, FortranParserSUBROUTINE, FortranParserFUNCTION, FortranParserCONTAINS, FortranParserEND, FortranParserENDIF, FortranParserENDDO, FortranParserIF, FortranParserTHEN, FortranParserELSEIF, FortranParserELSE, FortranParserDO, FortranParserWHILE, FortranParserPRINT, FortranParserWRITE, FortranParserREAD, FortranParserCALL, FortranParserRETURN, FortranParserUSE, FortranParserIMPLICIT, FortranParserINTEGER, FortranParserREAL, FortranParserLOGICAL, FortranParserCHARACTER, FortranParserDOUBLE, FortranParserTYPE, FortranParserCLASS, FortranParserPROCEDURE, FortranParserRESULT, FortranParserRECURSIVE, FortranParserPURE, FortranParserELEMENTAL, FortranParserREAL_LITERAL, FortranParserINT_LITERAL, FortranParserSTRING_LITERAL, FortranParserID, FortranParserCOMMENT, FortranParserWS, FortranParserLINE_CONT, FortranParserLEAD_CONT, FortranParserOTHER, FortranParserSEMI:
					{
						p.SetState(450)
						p.Statement()
					}
					{
						p.SetState(451)
						p.MatchFast(FortranParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				default:
					p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
					goto errorExit
				}
			}

		}
		p.SetState(457)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 64, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IEnd_if_statementContext is an interface to support dynamic dispatch.
type IEnd_if_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	END() antlr.TerminalNode
	IF() antlr.TerminalNode
	ENDIF() antlr.TerminalNode

	// IsEnd_if_statementContext differentiates from other interfaces.
	IsEnd_if_statementContext()
}

type End_if_statementContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyEnd_if_statementContext() *End_if_statementContext {
	var p = new(End_if_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_end_if_statement
	return p
}

func InitEmptyEnd_if_statementContext(p *End_if_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_end_if_statement
}

func (*End_if_statementContext) IsEnd_if_statementContext() {}

func NewEnd_if_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *End_if_statementContext {
	var p = new(End_if_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_end_if_statement

	return p
}

func (s *End_if_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *End_if_statementContext) END() antlr.TerminalNode {
	return s.GetToken(FortranParserEND, 0)
}

func (s *End_if_statementContext) IF() antlr.TerminalNode {
	return s.GetToken(FortranParserIF, 0)
}

func (s *End_if_statementContext) ENDIF() antlr.TerminalNode {
	return s.GetToken(FortranParserENDIF, 0)
}

func (s *End_if_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *End_if_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) End_if_statement() (localctx IEnd_if_statementContext) {
	this := p
	_ = this

	localctx = NewEnd_if_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 48, FortranParserRULE_end_if_statement)
	p.SetState(461)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(458)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(459)
				p.MatchFast(FortranParserIF)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case FortranParserENDIF:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(460)
				p.MatchFast(FortranParserENDIF)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		default:
			p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
			goto errorExit
		}
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IFormat_identifierContext is an interface to support dynamic dispatch.
type IFormat_identifierContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Expression() IExpressionContext

	// IsFormat_identifierContext differentiates from other interfaces.
	IsFormat_identifierContext()
}

type Format_identifierContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyFormat_identifierContext() *Format_identifierContext {
	var p = new(Format_identifierContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_format_identifier
	return p
}

func InitEmptyFormat_identifierContext(p *Format_identifierContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_format_identifier
}

func (*Format_identifierContext) IsFormat_identifierContext() {}

func NewFormat_identifierContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Format_identifierContext {
	var p = new(Format_identifierContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_format_identifier

	return p
}

func (s *Format_identifierContext) GetParser() antlr.Parser { return s.parser }

func (s *Format_identifierContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Format_identifierContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Format_identifierContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Format_identifier() (localctx IFormat_identifierContext) {
	this := p
	_ = this

	localctx = NewFormat_identifierContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 50, FortranParserRULE_format_identifier)
	p.SetState(468)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserT__5:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(463)
				p.MatchFast(FortranParserT__5)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case FortranParserT__0:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(464)
				p.MatchFast(FortranParserT__0)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(465)
				p.expression(0)
			}
			{
				p.SetState(466)
				p.MatchFast(FortranParserT__2)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		default:
			p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
			goto errorExit
		}
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IControl_listContext is an interface to support dynamic dispatch.
type IControl_listContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode
	AllEOF() []antlr.TerminalNode
	EOF(i int) antlr.TerminalNode

	// IsControl_listContext differentiates from other interfaces.
	IsControl_listContext()
}

type Control_listContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyControl_listContext() *Control_listContext {
	var p = new(Control_listContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_control_list
	return p
}

func InitEmptyControl_listContext(p *Control_listContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_control_list
}

func (*Control_listContext) IsControl_listContext() {}

func NewControl_listContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Control_listContext {
	var p = new(Control_listContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_control_list

	return p
}

func (s *Control_listContext) GetParser() antlr.Parser { return s.parser }

func (s *Control_listContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *Control_listContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

func (s *Control_listContext) AllEOF() []antlr.TerminalNode {
	return s.GetTokens(FortranParserEOF)
}

func (s *Control_listContext) EOF(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserEOF, i)
}

func (s *Control_listContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Control_listContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Control_list() (localctx IControl_listContext) {
	this := p
	_ = this

	localctx = NewControl_listContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 52, FortranParserRULE_control_list)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(473)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-10) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&1983) != 0) {
		{
			p.SetState(470)
			_la = p.GetTokenStream().LA(1)

			if _la <= 0 || _la == FortranParserEOF || _la == FortranParserT__2 || _la == FortranParserNL {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(475)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IOutput_item_listContext is an interface to support dynamic dispatch.
type IOutput_item_listContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllExpression() []IExpressionContext
	Expression(i int) IExpressionContext

	// IsOutput_item_listContext differentiates from other interfaces.
	IsOutput_item_listContext()
}

type Output_item_listContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyOutput_item_listContext() *Output_item_listContext {
	var p = new(Output_item_listContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_output_item_list
	return p
}

func InitEmptyOutput_item_listContext(p *Output_item_listContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_output_item_list
}

func (*Output_item_listContext) IsOutput_item_listContext() {}

func NewOutput_item_listContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Output_item_listContext {
	var p = new(Output_item_listContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_output_item_list

	return p
}

func (s *Output_item_listContext) GetParser() antlr.Parser { return s.parser }

func (s *Output_item_listContext) AllExpression() []IExpressionContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IExpressionContext); ok {
			len++
		}
	}

	tst := make([]IExpressionContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IExpressionContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Output_item_listContext) Expression(i int) IExpressionContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Output_item_listContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Output_item_listContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Output_item_list() (localctx IOutput_item_listContext) {
	this := p
	_ = this

	localctx = NewOutput_item_listContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 54, FortranParserRULE_output_item_list)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(476)
		p.expression(0)
	}
	p.SetState(481)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == FortranParserT__1 {
		{
			p.SetState(477)
			p.MatchFast(FortranParserT__1)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(478)
			p.expression(0)
		}

		p.SetState(483)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IExpressionContext is an interface to support dynamic dispatch.
type IExpressionContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser
	// IsExpressionContext differentiates from other interfaces.
	IsExpressionContext()
}

type ExpressionContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyExpressionContext() *ExpressionContext {
	var p = new(ExpressionContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_expression
	return p
}

func InitEmptyExpressionContext(p *ExpressionContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_expression
}

func (*ExpressionContext) IsExpressionContext() {}

func NewExpressionContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *ExpressionContext {
	var p = new(ExpressionContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_expression

	return p
}

func (s *ExpressionContext) GetParser() antlr.Parser { return s.parser }

func (s *ExpressionContext) CopyAll(ctx *ExpressionContext) {
	s.CopyFrom(&ctx.BaseParserRuleContext)
}

func (s *ExpressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *ExpressionContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

type String_literalContext struct {
	ExpressionContext
}

func NewString_literalContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *String_literalContext {
	p := &String_literalContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_expression)
	p.parser = parser

	return p
}

func (s *String_literalContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *String_literalContext) STRING_LITERAL() antlr.TerminalNode {
	return s.GetToken(FortranParserSTRING_LITERAL, 0)
}

type IdentifierContext struct {
	ExpressionContext
}

func NewIdentifierContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *IdentifierContext {
	p := &IdentifierContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_expression)
	p.parser = parser

	return p
}

func (s *IdentifierContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *IdentifierContext) ID() antlr.TerminalNode {
	return s.GetToken(FortranParserID, 0)
}

type Function_callContext struct {
	ExpressionContext
	func_name IIdentContext
	arguments IArgument_listContext
}

func NewFunction_callContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Function_callContext {
	p := &Function_callContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Function_callContext) GetFunc_name() IIdentContext { return s.func_name }

func (s *Function_callContext) GetArguments() IArgument_listContext { return s.arguments }

func (s *Function_callContext) SetFunc_name(v IIdentContext) { s.func_name = v }

func (s *Function_callContext) SetArguments(v IArgument_listContext) { s.arguments = v }

func (s *Function_callContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Function_callContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *Function_callContext) Argument_list() IArgument_listContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IArgument_listContext); ok {
			return child
		}
	}
	return nil
}

type Paren_expressionContext struct {
	ExpressionContext
}

func NewParen_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Paren_expressionContext {
	p := &Paren_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Paren_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Paren_expressionContext) Parenthesized_expression() IParenthesized_expressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IParenthesized_expressionContext); ok {
			return child
		}
	}
	return nil
}

type Math_expressionContext struct {
	ExpressionContext
	left     IExpressionContext
	operator antlr.Token
	right    IExpressionContext
}

func NewMath_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Math_expressionContext {
	p := &Math_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Math_expressionContext) GetOperator() antlr.Token { return s.operator }

func (s *Math_expressionContext) SetOperator(v antlr.Token) { s.operator = v }

func (s *Math_expressionContext) GetLeft() IExpressionContext { return s.left }

func (s *Math_expressionContext) GetRight() IExpressionContext { return s.right }

func (s *Math_expressionContext) SetLeft(v IExpressionContext) { s.left = v }

func (s *Math_expressionContext) SetRight(v IExpressionContext) { s.right = v }

func (s *Math_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Math_expressionContext) AllExpression() []IExpressionContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IExpressionContext); ok {
			len++
		}
	}

	tst := make([]IExpressionContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IExpressionContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Math_expressionContext) Expression(i int) IExpressionContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

type Number_literalContext struct {
	ExpressionContext
}

func NewNumber_literalContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Number_literalContext {
	p := &Number_literalContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Number_literalContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Number_literalContext) INT_LITERAL() antlr.TerminalNode {
	return s.GetToken(FortranParserINT_LITERAL, 0)
}

func (s *Number_literalContext) REAL_LITERAL() antlr.TerminalNode {
	return s.GetToken(FortranParserREAL_LITERAL, 0)
}

type Boolean_literalContext struct {
	ExpressionContext
}

func NewBoolean_literalContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Boolean_literalContext {
	p := &Boolean_literalContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Boolean_literalContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Boolean_literalContext) DOT_TRUE() antlr.TerminalNode {
	return s.GetToken(FortranParserDOT_TRUE, 0)
}

func (s *Boolean_literalContext) DOT_FALSE() antlr.TerminalNode {
	return s.GetToken(FortranParserDOT_FALSE, 0)
}

type Logical_expressionContext struct {
	ExpressionContext
	left     IExpressionContext
	operator antlr.Token
	right    IExpressionContext
}

func NewLogical_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Logical_expressionContext {
	p := &Logical_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Logical_expressionContext) GetOperator() antlr.Token { return s.operator }

func (s *Logical_expressionContext) SetOperator(v antlr.Token) { s.operator = v }

func (s *Logical_expressionContext) GetLeft() IExpressionContext { return s.left }

func (s *Logical_expressionContext) GetRight() IExpressionContext { return s.right }

func (s *Logical_expressionContext) SetLeft(v IExpressionContext) { s.left = v }

func (s *Logical_expressionContext) SetRight(v IExpressionContext) { s.right = v }

func (s *Logical_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Logical_expressionContext) AllExpression() []IExpressionContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IExpressionContext); ok {
			len++
		}
	}

	tst := make([]IExpressionContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IExpressionContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Logical_expressionContext) Expression(i int) IExpressionContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Logical_expressionContext) LOGICAL_OP() antlr.TerminalNode {
	return s.GetToken(FortranParserLOGICAL_OP, 0)
}

type Relational_expressionContext struct {
	ExpressionContext
	left     IExpressionContext
	operator antlr.Token
	right    IExpressionContext
}

func NewRelational_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Relational_expressionContext {
	p := &Relational_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Relational_expressionContext) GetOperator() antlr.Token { return s.operator }

func (s *Relational_expressionContext) SetOperator(v antlr.Token) { s.operator = v }

func (s *Relational_expressionContext) GetLeft() IExpressionContext { return s.left }

func (s *Relational_expressionContext) GetRight() IExpressionContext { return s.right }

func (s *Relational_expressionContext) SetLeft(v IExpressionContext) { s.left = v }

func (s *Relational_expressionContext) SetRight(v IExpressionContext) { s.right = v }

func (s *Relational_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Relational_expressionContext) AllExpression() []IExpressionContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IExpressionContext); ok {
			len++
		}
	}

	tst := make([]IExpressionContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IExpressionContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Relational_expressionContext) Expression(i int) IExpressionContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Relational_expressionContext) REL_OP() antlr.TerminalNode {
	return s.GetToken(FortranParserREL_OP, 0)
}

type Unary_expressionContext struct {
	ExpressionContext
	operator antlr.Token
	argument IExpressionContext
}

func NewUnary_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Unary_expressionContext {
	p := &Unary_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Unary_expressionContext) GetOperator() antlr.Token { return s.operator }

func (s *Unary_expressionContext) SetOperator(v antlr.Token) { s.operator = v }

func (s *Unary_expressionContext) GetArgument() IExpressionContext { return s.argument }

func (s *Unary_expressionContext) SetArgument(v IExpressionContext) { s.argument = v }

func (s *Unary_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Unary_expressionContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Unary_expressionContext) DOT_NOT() antlr.TerminalNode {
	return s.GetToken(FortranParserDOT_NOT, 0)
}

func (p *FortranParser) Expression() (localctx IExpressionContext) {
	return p.expression(0)
}

func (p *FortranParser) expression(_p int) (localctx IExpressionContext) {
	this := p
	_ = this

	var _parentctx antlr.ParserRuleContext = p.GetParserRuleContext()

	_parentState := p.GetState()
	var _ruleEntry antlr.ParserRuleContext
	_entry, _reuseEntry := p.TakeRuleEntryContext(FortranParserRULE_expression)
	if _entry != nil {
		base := _entry.(*ExpressionContext)
		*base = *NewExpressionContext(p, _parentctx, _parentState)
		localctx = base
	} else {
		localctx = NewExpressionContext(p, _parentctx, _parentState)
	}
	if _reuseEntry {
		_ruleEntry = localctx
	}

	var _prevctx IExpressionContext = localctx
	var _ antlr.ParserRuleContext = _prevctx // TODO: To prevent unused variable warning.
	_startState := 56
	p.EnterRecursionRule(localctx, 56, FortranParserRULE_expression, _p)
	var _la int

	var _alt int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(497)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 69, p.GetParserRuleContext()) {
	case 1:
		localctx = NewUnary_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx

		{
			p.SetState(485)

			var _lt = p.GetTokenStream().LT(1)

			localctx.(*Unary_expressionContext).operator = _lt

			_la = p.GetTokenStream().LA(1)

			if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&262912) != 0) {
				var _ri = p.GetErrorHandler().RecoverInline(p)

				localctx.(*Unary_expressionContext).operator = _ri
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}
		{
			p.SetState(486)

			var _x = p.expression(13)

			localctx.(*Unary_expressionContext).argument = _x
		}

	case 2:
		localctx = NewNumber_literalContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(487)
			p.MatchFast(FortranParserINT_LITERAL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 3:
		localctx = NewNumber_literalContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(488)
			p.MatchFast(FortranParserREAL_LITERAL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 4:
		localctx = NewString_literalContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(489)
			p.MatchFast(FortranParserSTRING_LITERAL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 5:
		localctx = NewBoolean_literalContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(490)
			p.MatchFast(FortranParserDOT_TRUE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 6:
		localctx = NewBoolean_literalContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(491)
			p.MatchFast(FortranParserDOT_FALSE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 7:
		localctx = NewFunction_callContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(492)

			var _x = p.Ident()

			localctx.(*Function_callContext).func_name = _x
		}
		{
			p.SetState(493)

			var _x = p.Argument_list()

			localctx.(*Function_callContext).arguments = _x
		}

	case 8:
		localctx = NewIdentifierContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(495)
			p.MatchFast(FortranParserID)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 9:
		localctx = NewParen_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(496)
			p.Parenthesized_expression()
		}

	case antlr.ATNInvalidAltNumber:
		goto errorExit
	}
	p.GetParserRuleContext().SetStop(p.GetTokenStream().LT(-1))
	p.SetState(516)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 71, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			if len(p.GetParseListeners()) != 0 {
				p.TriggerExitRuleEvent()
			}
			_prevctx = localctx
			p.SetState(514)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 70, p.GetParserRuleContext()) {
			case 1:
				localctx = func() *Math_expressionContext {
					return NewMath_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Math_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(499)

				if !(p.Precpred(p.GetParserRuleContext(), 14)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 14)", ""))
					goto errorExit
				}
				{
					p.SetState(500)

					var _m = p.MatchFast(FortranParserT__6)

					localctx.(*Math_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(501)

					var _x = p.expression(14)

					localctx.(*Math_expressionContext).right = _x
				}

			case 2:
				localctx = func() *Math_expressionContext {
					return NewMath_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Math_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(502)

				if !(p.Precpred(p.GetParserRuleContext(), 12)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 12)", ""))
					goto errorExit
				}
				{
					p.SetState(503)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Math_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&3136) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Math_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(504)

					var _x = p.expression(13)

					localctx.(*Math_expressionContext).right = _x
				}

			case 3:
				localctx = func() *Math_expressionContext {
					return NewMath_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Math_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(505)

				if !(p.Precpred(p.GetParserRuleContext(), 11)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 11)", ""))
					goto errorExit
				}
				{
					p.SetState(506)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Math_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !(_la == FortranParserT__7 || _la == FortranParserT__8) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Math_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(507)

					var _x = p.expression(12)

					localctx.(*Math_expressionContext).right = _x
				}

			case 4:
				localctx = func() *Relational_expressionContext {
					return NewRelational_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Relational_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(508)

				if !(p.Precpred(p.GetParserRuleContext(), 10)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 10)", ""))
					goto errorExit
				}
				{
					p.SetState(509)

					var _m = p.MatchFast(FortranParserREL_OP)

					localctx.(*Relational_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(510)

					var _x = p.expression(11)

					localctx.(*Relational_expressionContext).right = _x
				}

			case 5:
				localctx = func() *Logical_expressionContext {
					return NewLogical_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Logical_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(511)

				if !(p.Precpred(p.GetParserRuleContext(), 9)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 9)", ""))
					goto errorExit
				}
				{
					p.SetState(512)

					var _m = p.MatchFast(FortranParserLOGICAL_OP)

					localctx.(*Logical_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(513)

					var _x = p.expression(10)

					localctx.(*Logical_expressionContext).right = _x
				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

		}
		p.SetState(518)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 71, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.UnrollRecursionContexts(_parentctx)
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IParenthesized_expressionContext is an interface to support dynamic dispatch.
type IParenthesized_expressionContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Expression() IExpressionContext

	// IsParenthesized_expressionContext differentiates from other interfaces.
	IsParenthesized_expressionContext()
}

type Parenthesized_expressionContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyParenthesized_expressionContext() *Parenthesized_expressionContext {
	var p = new(Parenthesized_expressionContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_parenthesized_expression
	return p
}

func InitEmptyParenthesized_expressionContext(p *Parenthesized_expressionContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_parenthesized_expression
}

func (*Parenthesized_expressionContext) IsParenthesized_expressionContext() {}

func NewParenthesized_expressionContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Parenthesized_expressionContext {
	var p = new(Parenthesized_expressionContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_parenthesized_expression

	return p
}

func (s *Parenthesized_expressionContext) GetParser() antlr.Parser { return s.parser }

func (s *Parenthesized_expressionContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Parenthesized_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Parenthesized_expressionContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Parenthesized_expression() (localctx IParenthesized_expressionContext) {
	this := p
	_ = this

	localctx = NewParenthesized_expressionContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 58, FortranParserRULE_parenthesized_expression)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(519)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(520)
		p.expression(0)
	}
	{
		p.SetState(521)
		p.MatchFast(FortranParserT__2)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IArgument_listContext is an interface to support dynamic dispatch.
type IArgument_listContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllExpression() []IExpressionContext
	Expression(i int) IExpressionContext
	AllIdent() []IIdentContext
	Ident(i int) IIdentContext

	// IsArgument_listContext differentiates from other interfaces.
	IsArgument_listContext()
}

type Argument_listContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyArgument_listContext() *Argument_listContext {
	var p = new(Argument_listContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_argument_list
	return p
}

func InitEmptyArgument_listContext(p *Argument_listContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_argument_list
}

func (*Argument_listContext) IsArgument_listContext() {}

func NewArgument_listContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Argument_listContext {
	var p = new(Argument_listContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_argument_list

	return p
}

func (s *Argument_listContext) GetParser() antlr.Parser { return s.parser }

func (s *Argument_listContext) AllExpression() []IExpressionContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IExpressionContext); ok {
			len++
		}
	}

	tst := make([]IExpressionContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IExpressionContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Argument_listContext) Expression(i int) IExpressionContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Argument_listContext) AllIdent() []IIdentContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IIdentContext); ok {
			len++
		}
	}

	tst := make([]IIdentContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IIdentContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Argument_listContext) Ident(i int) IIdentContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Argument_listContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Argument_listContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Argument_list() (localctx IArgument_listContext) {
	this := p
	_ = this

	localctx = NewArgument_listContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 60, FortranParserRULE_argument_list)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(523)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(542)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&312066) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&15) != 0) {
		p.SetState(527)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 72, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(524)
				p.Ident()
			}
			{
				p.SetState(525)
				p.MatchFast(FortranParserT__3)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}
		{
			p.SetState(529)
			p.expression(0)
		}
		p.SetState(539)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == FortranParserT__1 {
			{
				p.SetState(530)
				p.MatchFast(FortranParserT__1)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(534)
			p.SyncParser(p)

			if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 73, p.GetParserRuleContext()) == 1 {
				{
					p.SetState(531)
					p.Ident()
				}
				{
					p.SetState(532)
					p.MatchFast(FortranParserT__3)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			} else if p.HasError() { // JIM
				goto errorExit
			}
			{
				p.SetState(536)
				p.expression(0)
			}

			p.SetState(541)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	}
	{
		p.SetState(544)
		p.MatchFast(FortranParserT__2)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

// IIdentContext is an interface to support dynamic dispatch.
type IIdentContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	ID() antlr.TerminalNode

	// IsIdentContext differentiates from other interfaces.
	IsIdentContext()
}

type IdentContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyIdentContext() *IdentContext {
	var p = new(IdentContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_ident
	return p
}

func InitEmptyIdentContext(p *IdentContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_ident
}

func (*IdentContext) IsIdentContext() {}

func NewIdentContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *IdentContext {
	var p = new(IdentContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_ident

	return p
}

func (s *IdentContext) GetParser() antlr.Parser { return s.parser }

func (s *IdentContext) ID() antlr.TerminalNode {
	return s.GetToken(FortranParserID, 0)
}

func (s *IdentContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *IdentContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Ident() (localctx IIdentContext) {
	this := p
	_ = this

	localctx = NewIdentContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 62, FortranParserRULE_ident)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(546)
		p.MatchFast(FortranParserID)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}

errorExit:
	if p.HasError() {
		v := p.GetError()
		localctx.SetException(v)
		p.GetErrorHandler().ReportError(p, v)
		p.GetErrorHandler().Recover(p, v)
		p.SetError(nil)
	}
	p.ExitRule()
	return localctx
	goto errorExit // Trick to prevent compiler error if the label is not used
}

func (p *FortranParser) Sempred(localctx antlr.RuleContext, ruleIndex, predIndex int) bool {
	switch ruleIndex {
	case 28:
		var t *ExpressionContext = nil
		if localctx != nil {
			t = localctx.(*ExpressionContext)
		}
		return p.Expression_Sempred(t, predIndex)

	default:
		panic("No predicate with index: " + fmt.Sprint(ruleIndex))
	}
}

func (p *FortranParser) Expression_Sempred(localctx antlr.RuleContext, predIndex int) bool {
	this := p
	_ = this

	switch predIndex {
	case 0:
		return p.Precpred(p.GetParserRuleContext(), 14)

	case 1:
		return p.Precpred(p.GetParserRuleContext(), 12)

	case 2:
		return p.Precpred(p.GetParserRuleContext(), 11)

	case 3:
		return p.Precpred(p.GetParserRuleContext(), 10)

	case 4:
		return p.Precpred(p.GetParserRuleContext(), 9)

	default:
		panic("No predicate with index: " + fmt.Sprint(predIndex))
	}
}
