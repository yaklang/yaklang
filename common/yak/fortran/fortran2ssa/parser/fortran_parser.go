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
		"translation_unit", "fallback_file", "anyLine", "unknownLine", "program",
		"module", "subroutine", "function", "program_statement", "module_statement",
		"subroutine_statement", "function_statement", "parameters", "keyword_argument",
		"function_result", "end_program_statement", "end_module_statement",
		"end_subroutine_statement", "end_function_statement", "contains_statement",
		"statement", "do_statement", "while_statement", "loop_control_expression",
		"end_do_loop_statement", "elseif_clause", "else_clause", "end_if_statement",
		"format_identifier", "control_list", "output_item_list", "expression",
		"parenthesized_expression", "argument_list", "ident",
	}
	staticData.PredictionContextCache = antlr.NewPredictionContextCache()
	staticData.serializedATN = []int32{
		4, 1, 74, 695, 2, 0, 7, 0, 2, 1, 7, 1, 2, 2, 7, 2, 2, 3, 7, 3, 2, 4, 7,
		4, 2, 5, 7, 5, 2, 6, 7, 6, 2, 7, 7, 7, 2, 8, 7, 8, 2, 9, 7, 9, 2, 10, 7,
		10, 2, 11, 7, 11, 2, 12, 7, 12, 2, 13, 7, 13, 2, 14, 7, 14, 2, 15, 7, 15,
		2, 16, 7, 16, 2, 17, 7, 17, 2, 18, 7, 18, 2, 19, 7, 19, 2, 20, 7, 20, 2,
		21, 7, 21, 2, 22, 7, 22, 2, 23, 7, 23, 2, 24, 7, 24, 2, 25, 7, 25, 2, 26,
		7, 26, 2, 27, 7, 27, 2, 28, 7, 28, 2, 29, 7, 29, 2, 30, 7, 30, 2, 31, 7,
		31, 2, 32, 7, 32, 2, 33, 7, 33, 2, 34, 7, 34, 1, 0, 5, 0, 72, 8, 0, 10,
		0, 12, 0, 75, 9, 0, 1, 0, 1, 0, 5, 0, 79, 8, 0, 10, 0, 12, 0, 82, 9, 0,
		1, 0, 1, 0, 5, 0, 86, 8, 0, 10, 0, 12, 0, 89, 9, 0, 1, 0, 1, 0, 5, 0, 93,
		8, 0, 10, 0, 12, 0, 96, 9, 0, 1, 0, 1, 0, 5, 0, 100, 8, 0, 10, 0, 12, 0,
		103, 9, 0, 1, 0, 1, 0, 5, 0, 107, 8, 0, 10, 0, 12, 0, 110, 9, 0, 5, 0,
		112, 8, 0, 10, 0, 12, 0, 115, 9, 0, 1, 0, 1, 0, 1, 1, 5, 1, 120, 8, 1,
		10, 1, 12, 1, 123, 9, 1, 1, 1, 5, 1, 126, 8, 1, 10, 1, 12, 1, 129, 9, 1,
		1, 1, 1, 1, 1, 2, 4, 2, 134, 8, 2, 11, 2, 12, 2, 135, 1, 2, 3, 2, 139,
		8, 2, 1, 3, 1, 3, 5, 3, 143, 8, 3, 10, 3, 12, 3, 146, 9, 3, 1, 3, 3, 3,
		149, 8, 3, 1, 4, 1, 4, 5, 4, 153, 8, 4, 10, 4, 12, 4, 156, 9, 4, 1, 4,
		1, 4, 5, 4, 160, 8, 4, 10, 4, 12, 4, 163, 9, 4, 1, 4, 1, 4, 5, 4, 167,
		8, 4, 10, 4, 12, 4, 170, 9, 4, 1, 4, 1, 4, 5, 4, 174, 8, 4, 10, 4, 12,
		4, 177, 9, 4, 1, 4, 1, 4, 5, 4, 181, 8, 4, 10, 4, 12, 4, 184, 9, 4, 1,
		4, 1, 4, 5, 4, 188, 8, 4, 10, 4, 12, 4, 191, 9, 4, 5, 4, 193, 8, 4, 10,
		4, 12, 4, 196, 9, 4, 1, 4, 3, 4, 199, 8, 4, 1, 4, 5, 4, 202, 8, 4, 10,
		4, 12, 4, 205, 9, 4, 1, 5, 1, 5, 5, 5, 209, 8, 5, 10, 5, 12, 5, 212, 9,
		5, 1, 5, 1, 5, 5, 5, 216, 8, 5, 10, 5, 12, 5, 219, 9, 5, 1, 5, 1, 5, 5,
		5, 223, 8, 5, 10, 5, 12, 5, 226, 9, 5, 1, 5, 1, 5, 5, 5, 230, 8, 5, 10,
		5, 12, 5, 233, 9, 5, 1, 5, 1, 5, 5, 5, 237, 8, 5, 10, 5, 12, 5, 240, 9,
		5, 5, 5, 242, 8, 5, 10, 5, 12, 5, 245, 9, 5, 1, 5, 3, 5, 248, 8, 5, 1,
		5, 5, 5, 251, 8, 5, 10, 5, 12, 5, 254, 9, 5, 1, 6, 1, 6, 5, 6, 258, 8,
		6, 10, 6, 12, 6, 261, 9, 6, 1, 6, 1, 6, 5, 6, 265, 8, 6, 10, 6, 12, 6,
		268, 9, 6, 5, 6, 270, 8, 6, 10, 6, 12, 6, 273, 9, 6, 1, 6, 3, 6, 276, 8,
		6, 1, 6, 5, 6, 279, 8, 6, 10, 6, 12, 6, 282, 9, 6, 1, 7, 1, 7, 5, 7, 286,
		8, 7, 10, 7, 12, 7, 289, 9, 7, 1, 7, 1, 7, 5, 7, 293, 8, 7, 10, 7, 12,
		7, 296, 9, 7, 5, 7, 298, 8, 7, 10, 7, 12, 7, 301, 9, 7, 1, 7, 3, 7, 304,
		8, 7, 1, 7, 5, 7, 307, 8, 7, 10, 7, 12, 7, 310, 9, 7, 1, 8, 1, 8, 3, 8,
		314, 8, 8, 1, 9, 1, 9, 1, 9, 1, 10, 5, 10, 320, 8, 10, 10, 10, 12, 10,
		323, 9, 10, 1, 10, 1, 10, 1, 10, 3, 10, 328, 8, 10, 1, 11, 5, 11, 331,
		8, 11, 10, 11, 12, 11, 334, 9, 11, 1, 11, 1, 11, 1, 11, 3, 11, 339, 8,
		11, 1, 11, 3, 11, 342, 8, 11, 1, 12, 1, 12, 1, 12, 3, 12, 347, 8, 12, 1,
		12, 1, 12, 1, 12, 3, 12, 352, 8, 12, 5, 12, 354, 8, 12, 10, 12, 12, 12,
		357, 9, 12, 3, 12, 359, 8, 12, 1, 12, 1, 12, 1, 13, 1, 13, 1, 13, 1, 13,
		1, 14, 1, 14, 1, 14, 1, 14, 1, 14, 1, 15, 1, 15, 1, 15, 3, 15, 375, 8,
		15, 1, 15, 1, 15, 3, 15, 379, 8, 15, 3, 15, 381, 8, 15, 1, 16, 1, 16, 1,
		16, 3, 16, 386, 8, 16, 1, 16, 1, 16, 3, 16, 390, 8, 16, 3, 16, 392, 8,
		16, 1, 17, 1, 17, 1, 17, 3, 17, 397, 8, 17, 1, 17, 1, 17, 3, 17, 401, 8,
		17, 3, 17, 403, 8, 17, 1, 18, 1, 18, 1, 18, 3, 18, 408, 8, 18, 1, 18, 1,
		18, 3, 18, 412, 8, 18, 3, 18, 414, 8, 18, 1, 19, 1, 19, 1, 20, 1, 20, 1,
		20, 1, 20, 1, 20, 1, 20, 1, 20, 1, 20, 1, 20, 1, 20, 3, 20, 428, 8, 20,
		1, 20, 3, 20, 431, 8, 20, 1, 20, 3, 20, 434, 8, 20, 1, 20, 1, 20, 1, 20,
		1, 20, 1, 20, 3, 20, 441, 8, 20, 1, 20, 1, 20, 1, 20, 1, 20, 1, 20, 3,
		20, 448, 8, 20, 1, 20, 1, 20, 1, 20, 3, 20, 453, 8, 20, 1, 20, 1, 20, 1,
		20, 5, 20, 458, 8, 20, 10, 20, 12, 20, 461, 9, 20, 1, 20, 1, 20, 5, 20,
		465, 8, 20, 10, 20, 12, 20, 468, 9, 20, 1, 20, 1, 20, 5, 20, 472, 8, 20,
		10, 20, 12, 20, 475, 9, 20, 1, 20, 1, 20, 1, 20, 1, 20, 1, 20, 1, 20, 5,
		20, 483, 8, 20, 10, 20, 12, 20, 486, 9, 20, 1, 20, 1, 20, 5, 20, 490, 8,
		20, 10, 20, 12, 20, 493, 9, 20, 5, 20, 495, 8, 20, 10, 20, 12, 20, 498,
		9, 20, 1, 20, 5, 20, 501, 8, 20, 10, 20, 12, 20, 504, 9, 20, 1, 20, 3,
		20, 507, 8, 20, 1, 20, 1, 20, 1, 20, 1, 20, 1, 20, 1, 20, 1, 20, 1, 20,
		1, 20, 1, 20, 5, 20, 519, 8, 20, 10, 20, 12, 20, 522, 9, 20, 1, 20, 1,
		20, 5, 20, 526, 8, 20, 10, 20, 12, 20, 529, 9, 20, 5, 20, 531, 8, 20, 10,
		20, 12, 20, 534, 9, 20, 1, 20, 1, 20, 3, 20, 538, 8, 20, 1, 21, 1, 21,
		1, 21, 1, 21, 1, 21, 3, 21, 545, 8, 21, 1, 22, 1, 22, 1, 22, 1, 22, 1,
		22, 1, 23, 1, 23, 1, 23, 1, 23, 1, 23, 5, 23, 557, 8, 23, 10, 23, 12, 23,
		560, 9, 23, 1, 24, 1, 24, 1, 24, 3, 24, 565, 8, 24, 1, 24, 1, 24, 3, 24,
		569, 8, 24, 3, 24, 571, 8, 24, 1, 25, 1, 25, 1, 25, 1, 25, 1, 25, 1, 25,
		5, 25, 579, 8, 25, 10, 25, 12, 25, 582, 9, 25, 1, 25, 1, 25, 5, 25, 586,
		8, 25, 10, 25, 12, 25, 589, 9, 25, 5, 25, 591, 8, 25, 10, 25, 12, 25, 594,
		9, 25, 1, 26, 1, 26, 5, 26, 598, 8, 26, 10, 26, 12, 26, 601, 9, 26, 1,
		26, 1, 26, 5, 26, 605, 8, 26, 10, 26, 12, 26, 608, 9, 26, 5, 26, 610, 8,
		26, 10, 26, 12, 26, 613, 9, 26, 1, 27, 1, 27, 1, 27, 3, 27, 618, 8, 27,
		1, 28, 1, 28, 1, 28, 1, 28, 1, 28, 3, 28, 625, 8, 28, 1, 29, 5, 29, 628,
		8, 29, 10, 29, 12, 29, 631, 9, 29, 1, 30, 1, 30, 1, 30, 5, 30, 636, 8,
		30, 10, 30, 12, 30, 639, 9, 30, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31,
		1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 3, 31, 654, 8, 31, 1,
		31, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31,
		1, 31, 1, 31, 1, 31, 1, 31, 5, 31, 671, 8, 31, 10, 31, 12, 31, 674, 9,
		31, 1, 32, 1, 32, 1, 32, 1, 32, 1, 33, 1, 33, 1, 33, 1, 33, 5, 33, 684,
		8, 33, 10, 33, 12, 33, 687, 9, 33, 3, 33, 689, 8, 33, 1, 33, 1, 33, 1,
		34, 1, 34, 1, 34, 0, 1, 62, 35, 0, 2, 4, 6, 8, 10, 12, 14, 16, 18, 20,
		22, 24, 26, 28, 30, 32, 34, 36, 38, 40, 42, 44, 46, 48, 50, 52, 54, 56,
		58, 60, 62, 64, 66, 68, 0, 11, 0, 1, 1, 1, 70, 70, 2, 1, 32, 38, 70, 70,
		1, 0, 61, 63, 2, 0, 52, 56, 61, 63, 1, 0, 70, 70, 1, 0, 52, 59, 2, 1, 3,
		3, 70, 70, 2, 0, 8, 9, 18, 18, 2, 0, 6, 6, 10, 11, 1, 0, 8, 9, 792, 0,
		73, 1, 0, 0, 0, 2, 121, 1, 0, 0, 0, 4, 133, 1, 0, 0, 0, 6, 140, 1, 0, 0,
		0, 8, 150, 1, 0, 0, 0, 10, 206, 1, 0, 0, 0, 12, 255, 1, 0, 0, 0, 14, 283,
		1, 0, 0, 0, 16, 311, 1, 0, 0, 0, 18, 315, 1, 0, 0, 0, 20, 321, 1, 0, 0,
		0, 22, 332, 1, 0, 0, 0, 24, 343, 1, 0, 0, 0, 26, 362, 1, 0, 0, 0, 28, 366,
		1, 0, 0, 0, 30, 380, 1, 0, 0, 0, 32, 391, 1, 0, 0, 0, 34, 402, 1, 0, 0,
		0, 36, 413, 1, 0, 0, 0, 38, 415, 1, 0, 0, 0, 40, 537, 1, 0, 0, 0, 42, 544,
		1, 0, 0, 0, 44, 546, 1, 0, 0, 0, 46, 551, 1, 0, 0, 0, 48, 570, 1, 0, 0,
		0, 50, 572, 1, 0, 0, 0, 52, 595, 1, 0, 0, 0, 54, 617, 1, 0, 0, 0, 56, 624,
		1, 0, 0, 0, 58, 629, 1, 0, 0, 0, 60, 632, 1, 0, 0, 0, 62, 653, 1, 0, 0,
		0, 64, 675, 1, 0, 0, 0, 66, 679, 1, 0, 0, 0, 68, 692, 1, 0, 0, 0, 70, 72,
		5, 70, 0, 0, 71, 70, 1, 0, 0, 0, 72, 75, 1, 0, 0, 0, 73, 71, 1, 0, 0, 0,
		73, 74, 1, 0, 0, 0, 74, 113, 1, 0, 0, 0, 75, 73, 1, 0, 0, 0, 76, 80, 3,
		8, 4, 0, 77, 79, 5, 70, 0, 0, 78, 77, 1, 0, 0, 0, 79, 82, 1, 0, 0, 0, 80,
		78, 1, 0, 0, 0, 80, 81, 1, 0, 0, 0, 81, 112, 1, 0, 0, 0, 82, 80, 1, 0,
		0, 0, 83, 87, 3, 10, 5, 0, 84, 86, 5, 70, 0, 0, 85, 84, 1, 0, 0, 0, 86,
		89, 1, 0, 0, 0, 87, 85, 1, 0, 0, 0, 87, 88, 1, 0, 0, 0, 88, 112, 1, 0,
		0, 0, 89, 87, 1, 0, 0, 0, 90, 94, 3, 12, 6, 0, 91, 93, 5, 70, 0, 0, 92,
		91, 1, 0, 0, 0, 93, 96, 1, 0, 0, 0, 94, 92, 1, 0, 0, 0, 94, 95, 1, 0, 0,
		0, 95, 112, 1, 0, 0, 0, 96, 94, 1, 0, 0, 0, 97, 101, 3, 14, 7, 0, 98, 100,
		5, 70, 0, 0, 99, 98, 1, 0, 0, 0, 100, 103, 1, 0, 0, 0, 101, 99, 1, 0, 0,
		0, 101, 102, 1, 0, 0, 0, 102, 112, 1, 0, 0, 0, 103, 101, 1, 0, 0, 0, 104,
		108, 3, 40, 20, 0, 105, 107, 5, 70, 0, 0, 106, 105, 1, 0, 0, 0, 107, 110,
		1, 0, 0, 0, 108, 106, 1, 0, 0, 0, 108, 109, 1, 0, 0, 0, 109, 112, 1, 0,
		0, 0, 110, 108, 1, 0, 0, 0, 111, 76, 1, 0, 0, 0, 111, 83, 1, 0, 0, 0, 111,
		90, 1, 0, 0, 0, 111, 97, 1, 0, 0, 0, 111, 104, 1, 0, 0, 0, 112, 115, 1,
		0, 0, 0, 113, 111, 1, 0, 0, 0, 113, 114, 1, 0, 0, 0, 114, 116, 1, 0, 0,
		0, 115, 113, 1, 0, 0, 0, 116, 117, 5, 0, 0, 1, 117, 1, 1, 0, 0, 0, 118,
		120, 5, 70, 0, 0, 119, 118, 1, 0, 0, 0, 120, 123, 1, 0, 0, 0, 121, 119,
		1, 0, 0, 0, 121, 122, 1, 0, 0, 0, 122, 127, 1, 0, 0, 0, 123, 121, 1, 0,
		0, 0, 124, 126, 8, 0, 0, 0, 125, 124, 1, 0, 0, 0, 126, 129, 1, 0, 0, 0,
		127, 125, 1, 0, 0, 0, 127, 128, 1, 0, 0, 0, 128, 130, 1, 0, 0, 0, 129,
		127, 1, 0, 0, 0, 130, 131, 5, 0, 0, 1, 131, 3, 1, 0, 0, 0, 132, 134, 8,
		1, 0, 0, 133, 132, 1, 0, 0, 0, 134, 135, 1, 0, 0, 0, 135, 133, 1, 0, 0,
		0, 135, 136, 1, 0, 0, 0, 136, 138, 1, 0, 0, 0, 137, 139, 5, 70, 0, 0, 138,
		137, 1, 0, 0, 0, 138, 139, 1, 0, 0, 0, 139, 5, 1, 0, 0, 0, 140, 144, 8,
		2, 0, 0, 141, 143, 8, 1, 0, 0, 142, 141, 1, 0, 0, 0, 143, 146, 1, 0, 0,
		0, 144, 142, 1, 0, 0, 0, 144, 145, 1, 0, 0, 0, 145, 148, 1, 0, 0, 0, 146,
		144, 1, 0, 0, 0, 147, 149, 7, 1, 0, 0, 148, 147, 1, 0, 0, 0, 148, 149,
		1, 0, 0, 0, 149, 7, 1, 0, 0, 0, 150, 154, 3, 16, 8, 0, 151, 153, 5, 70,
		0, 0, 152, 151, 1, 0, 0, 0, 153, 156, 1, 0, 0, 0, 154, 152, 1, 0, 0, 0,
		154, 155, 1, 0, 0, 0, 155, 194, 1, 0, 0, 0, 156, 154, 1, 0, 0, 0, 157,
		161, 3, 40, 20, 0, 158, 160, 5, 70, 0, 0, 159, 158, 1, 0, 0, 0, 160, 163,
		1, 0, 0, 0, 161, 159, 1, 0, 0, 0, 161, 162, 1, 0, 0, 0, 162, 193, 1, 0,
		0, 0, 163, 161, 1, 0, 0, 0, 164, 168, 3, 12, 6, 0, 165, 167, 5, 70, 0,
		0, 166, 165, 1, 0, 0, 0, 167, 170, 1, 0, 0, 0, 168, 166, 1, 0, 0, 0, 168,
		169, 1, 0, 0, 0, 169, 193, 1, 0, 0, 0, 170, 168, 1, 0, 0, 0, 171, 175,
		3, 14, 7, 0, 172, 174, 5, 70, 0, 0, 173, 172, 1, 0, 0, 0, 174, 177, 1,
		0, 0, 0, 175, 173, 1, 0, 0, 0, 175, 176, 1, 0, 0, 0, 176, 193, 1, 0, 0,
		0, 177, 175, 1, 0, 0, 0, 178, 182, 3, 10, 5, 0, 179, 181, 5, 70, 0, 0,
		180, 179, 1, 0, 0, 0, 181, 184, 1, 0, 0, 0, 182, 180, 1, 0, 0, 0, 182,
		183, 1, 0, 0, 0, 183, 193, 1, 0, 0, 0, 184, 182, 1, 0, 0, 0, 185, 189,
		3, 38, 19, 0, 186, 188, 5, 70, 0, 0, 187, 186, 1, 0, 0, 0, 188, 191, 1,
		0, 0, 0, 189, 187, 1, 0, 0, 0, 189, 190, 1, 0, 0, 0, 190, 193, 1, 0, 0,
		0, 191, 189, 1, 0, 0, 0, 192, 157, 1, 0, 0, 0, 192, 164, 1, 0, 0, 0, 192,
		171, 1, 0, 0, 0, 192, 178, 1, 0, 0, 0, 192, 185, 1, 0, 0, 0, 193, 196,
		1, 0, 0, 0, 194, 192, 1, 0, 0, 0, 194, 195, 1, 0, 0, 0, 195, 198, 1, 0,
		0, 0, 196, 194, 1, 0, 0, 0, 197, 199, 3, 30, 15, 0, 198, 197, 1, 0, 0,
		0, 198, 199, 1, 0, 0, 0, 199, 203, 1, 0, 0, 0, 200, 202, 5, 70, 0, 0, 201,
		200, 1, 0, 0, 0, 202, 205, 1, 0, 0, 0, 203, 201, 1, 0, 0, 0, 203, 204,
		1, 0, 0, 0, 204, 9, 1, 0, 0, 0, 205, 203, 1, 0, 0, 0, 206, 210, 3, 18,
		9, 0, 207, 209, 5, 70, 0, 0, 208, 207, 1, 0, 0, 0, 209, 212, 1, 0, 0, 0,
		210, 208, 1, 0, 0, 0, 210, 211, 1, 0, 0, 0, 211, 243, 1, 0, 0, 0, 212,
		210, 1, 0, 0, 0, 213, 217, 3, 40, 20, 0, 214, 216, 5, 70, 0, 0, 215, 214,
		1, 0, 0, 0, 216, 219, 1, 0, 0, 0, 217, 215, 1, 0, 0, 0, 217, 218, 1, 0,
		0, 0, 218, 242, 1, 0, 0, 0, 219, 217, 1, 0, 0, 0, 220, 224, 3, 12, 6, 0,
		221, 223, 5, 70, 0, 0, 222, 221, 1, 0, 0, 0, 223, 226, 1, 0, 0, 0, 224,
		222, 1, 0, 0, 0, 224, 225, 1, 0, 0, 0, 225, 242, 1, 0, 0, 0, 226, 224,
		1, 0, 0, 0, 227, 231, 3, 14, 7, 0, 228, 230, 5, 70, 0, 0, 229, 228, 1,
		0, 0, 0, 230, 233, 1, 0, 0, 0, 231, 229, 1, 0, 0, 0, 231, 232, 1, 0, 0,
		0, 232, 242, 1, 0, 0, 0, 233, 231, 1, 0, 0, 0, 234, 238, 3, 38, 19, 0,
		235, 237, 5, 70, 0, 0, 236, 235, 1, 0, 0, 0, 237, 240, 1, 0, 0, 0, 238,
		236, 1, 0, 0, 0, 238, 239, 1, 0, 0, 0, 239, 242, 1, 0, 0, 0, 240, 238,
		1, 0, 0, 0, 241, 213, 1, 0, 0, 0, 241, 220, 1, 0, 0, 0, 241, 227, 1, 0,
		0, 0, 241, 234, 1, 0, 0, 0, 242, 245, 1, 0, 0, 0, 243, 241, 1, 0, 0, 0,
		243, 244, 1, 0, 0, 0, 244, 247, 1, 0, 0, 0, 245, 243, 1, 0, 0, 0, 246,
		248, 3, 32, 16, 0, 247, 246, 1, 0, 0, 0, 247, 248, 1, 0, 0, 0, 248, 252,
		1, 0, 0, 0, 249, 251, 5, 70, 0, 0, 250, 249, 1, 0, 0, 0, 251, 254, 1, 0,
		0, 0, 252, 250, 1, 0, 0, 0, 252, 253, 1, 0, 0, 0, 253, 11, 1, 0, 0, 0,
		254, 252, 1, 0, 0, 0, 255, 259, 3, 20, 10, 0, 256, 258, 5, 70, 0, 0, 257,
		256, 1, 0, 0, 0, 258, 261, 1, 0, 0, 0, 259, 257, 1, 0, 0, 0, 259, 260,
		1, 0, 0, 0, 260, 271, 1, 0, 0, 0, 261, 259, 1, 0, 0, 0, 262, 266, 3, 40,
		20, 0, 263, 265, 5, 70, 0, 0, 264, 263, 1, 0, 0, 0, 265, 268, 1, 0, 0,
		0, 266, 264, 1, 0, 0, 0, 266, 267, 1, 0, 0, 0, 267, 270, 1, 0, 0, 0, 268,
		266, 1, 0, 0, 0, 269, 262, 1, 0, 0, 0, 270, 273, 1, 0, 0, 0, 271, 269,
		1, 0, 0, 0, 271, 272, 1, 0, 0, 0, 272, 275, 1, 0, 0, 0, 273, 271, 1, 0,
		0, 0, 274, 276, 3, 34, 17, 0, 275, 274, 1, 0, 0, 0, 275, 276, 1, 0, 0,
		0, 276, 280, 1, 0, 0, 0, 277, 279, 5, 70, 0, 0, 278, 277, 1, 0, 0, 0, 279,
		282, 1, 0, 0, 0, 280, 278, 1, 0, 0, 0, 280, 281, 1, 0, 0, 0, 281, 13, 1,
		0, 0, 0, 282, 280, 1, 0, 0, 0, 283, 287, 3, 22, 11, 0, 284, 286, 5, 70,
		0, 0, 285, 284, 1, 0, 0, 0, 286, 289, 1, 0, 0, 0, 287, 285, 1, 0, 0, 0,
		287, 288, 1, 0, 0, 0, 288, 299, 1, 0, 0, 0, 289, 287, 1, 0, 0, 0, 290,
		294, 3, 40, 20, 0, 291, 293, 5, 70, 0, 0, 292, 291, 1, 0, 0, 0, 293, 296,
		1, 0, 0, 0, 294, 292, 1, 0, 0, 0, 294, 295, 1, 0, 0, 0, 295, 298, 1, 0,
		0, 0, 296, 294, 1, 0, 0, 0, 297, 290, 1, 0, 0, 0, 298, 301, 1, 0, 0, 0,
		299, 297, 1, 0, 0, 0, 299, 300, 1, 0, 0, 0, 300, 303, 1, 0, 0, 0, 301,
		299, 1, 0, 0, 0, 302, 304, 3, 36, 18, 0, 303, 302, 1, 0, 0, 0, 303, 304,
		1, 0, 0, 0, 304, 308, 1, 0, 0, 0, 305, 307, 5, 70, 0, 0, 306, 305, 1, 0,
		0, 0, 307, 310, 1, 0, 0, 0, 308, 306, 1, 0, 0, 0, 308, 309, 1, 0, 0, 0,
		309, 15, 1, 0, 0, 0, 310, 308, 1, 0, 0, 0, 311, 313, 5, 27, 0, 0, 312,
		314, 3, 68, 34, 0, 313, 312, 1, 0, 0, 0, 313, 314, 1, 0, 0, 0, 314, 17,
		1, 0, 0, 0, 315, 316, 5, 28, 0, 0, 316, 317, 3, 68, 34, 0, 317, 19, 1,
		0, 0, 0, 318, 320, 7, 3, 0, 0, 319, 318, 1, 0, 0, 0, 320, 323, 1, 0, 0,
		0, 321, 319, 1, 0, 0, 0, 321, 322, 1, 0, 0, 0, 322, 324, 1, 0, 0, 0, 323,
		321, 1, 0, 0, 0, 324, 325, 5, 29, 0, 0, 325, 327, 3, 68, 34, 0, 326, 328,
		3, 24, 12, 0, 327, 326, 1, 0, 0, 0, 327, 328, 1, 0, 0, 0, 328, 21, 1, 0,
		0, 0, 329, 331, 7, 4, 0, 0, 330, 329, 1, 0, 0, 0, 331, 334, 1, 0, 0, 0,
		332, 330, 1, 0, 0, 0, 332, 333, 1, 0, 0, 0, 333, 335, 1, 0, 0, 0, 334,
		332, 1, 0, 0, 0, 335, 336, 5, 30, 0, 0, 336, 338, 3, 68, 34, 0, 337, 339,
		3, 24, 12, 0, 338, 337, 1, 0, 0, 0, 338, 339, 1, 0, 0, 0, 339, 341, 1,
		0, 0, 0, 340, 342, 3, 28, 14, 0, 341, 340, 1, 0, 0, 0, 341, 342, 1, 0,
		0, 0, 342, 23, 1, 0, 0, 0, 343, 358, 5, 1, 0, 0, 344, 347, 3, 26, 13, 0,
		345, 347, 3, 68, 34, 0, 346, 344, 1, 0, 0, 0, 346, 345, 1, 0, 0, 0, 347,
		355, 1, 0, 0, 0, 348, 351, 5, 2, 0, 0, 349, 352, 3, 26, 13, 0, 350, 352,
		3, 68, 34, 0, 351, 349, 1, 0, 0, 0, 351, 350, 1, 0, 0, 0, 352, 354, 1,
		0, 0, 0, 353, 348, 1, 0, 0, 0, 354, 357, 1, 0, 0, 0, 355, 353, 1, 0, 0,
		0, 355, 356, 1, 0, 0, 0, 356, 359, 1, 0, 0, 0, 357, 355, 1, 0, 0, 0, 358,
		346, 1, 0, 0, 0, 358, 359, 1, 0, 0, 0, 359, 360, 1, 0, 0, 0, 360, 361,
		5, 3, 0, 0, 361, 25, 1, 0, 0, 0, 362, 363, 3, 68, 34, 0, 363, 364, 5, 4,
		0, 0, 364, 365, 3, 62, 31, 0, 365, 27, 1, 0, 0, 0, 366, 367, 5, 60, 0,
		0, 367, 368, 5, 1, 0, 0, 368, 369, 3, 68, 34, 0, 369, 370, 5, 3, 0, 0,
		370, 29, 1, 0, 0, 0, 371, 372, 5, 32, 0, 0, 372, 374, 5, 27, 0, 0, 373,
		375, 3, 68, 34, 0, 374, 373, 1, 0, 0, 0, 374, 375, 1, 0, 0, 0, 375, 381,
		1, 0, 0, 0, 376, 378, 5, 33, 0, 0, 377, 379, 3, 68, 34, 0, 378, 377, 1,
		0, 0, 0, 378, 379, 1, 0, 0, 0, 379, 381, 1, 0, 0, 0, 380, 371, 1, 0, 0,
		0, 380, 376, 1, 0, 0, 0, 381, 31, 1, 0, 0, 0, 382, 383, 5, 32, 0, 0, 383,
		385, 5, 28, 0, 0, 384, 386, 3, 68, 34, 0, 385, 384, 1, 0, 0, 0, 385, 386,
		1, 0, 0, 0, 386, 392, 1, 0, 0, 0, 387, 389, 5, 34, 0, 0, 388, 390, 3, 68,
		34, 0, 389, 388, 1, 0, 0, 0, 389, 390, 1, 0, 0, 0, 390, 392, 1, 0, 0, 0,
		391, 382, 1, 0, 0, 0, 391, 387, 1, 0, 0, 0, 392, 33, 1, 0, 0, 0, 393, 394,
		5, 32, 0, 0, 394, 396, 5, 29, 0, 0, 395, 397, 3, 68, 34, 0, 396, 395, 1,
		0, 0, 0, 396, 397, 1, 0, 0, 0, 397, 403, 1, 0, 0, 0, 398, 400, 5, 35, 0,
		0, 399, 401, 3, 68, 34, 0, 400, 399, 1, 0, 0, 0, 400, 401, 1, 0, 0, 0,
		401, 403, 1, 0, 0, 0, 402, 393, 1, 0, 0, 0, 402, 398, 1, 0, 0, 0, 403,
		35, 1, 0, 0, 0, 404, 405, 5, 32, 0, 0, 405, 407, 5, 30, 0, 0, 406, 408,
		3, 68, 34, 0, 407, 406, 1, 0, 0, 0, 407, 408, 1, 0, 0, 0, 408, 414, 1,
		0, 0, 0, 409, 411, 5, 36, 0, 0, 410, 412, 3, 68, 34, 0, 411, 410, 1, 0,
		0, 0, 411, 412, 1, 0, 0, 0, 412, 414, 1, 0, 0, 0, 413, 404, 1, 0, 0, 0,
		413, 409, 1, 0, 0, 0, 414, 37, 1, 0, 0, 0, 415, 416, 5, 31, 0, 0, 416,
		39, 1, 0, 0, 0, 417, 418, 3, 68, 34, 0, 418, 419, 5, 4, 0, 0, 419, 420,
		3, 62, 31, 0, 420, 538, 1, 0, 0, 0, 421, 422, 3, 68, 34, 0, 422, 423, 5,
		5, 0, 0, 423, 424, 3, 62, 31, 0, 424, 538, 1, 0, 0, 0, 425, 427, 5, 45,
		0, 0, 426, 428, 3, 56, 28, 0, 427, 426, 1, 0, 0, 0, 427, 428, 1, 0, 0,
		0, 428, 433, 1, 0, 0, 0, 429, 431, 5, 2, 0, 0, 430, 429, 1, 0, 0, 0, 430,
		431, 1, 0, 0, 0, 431, 432, 1, 0, 0, 0, 432, 434, 3, 60, 30, 0, 433, 430,
		1, 0, 0, 0, 433, 434, 1, 0, 0, 0, 434, 538, 1, 0, 0, 0, 435, 436, 5, 46,
		0, 0, 436, 437, 5, 1, 0, 0, 437, 438, 3, 58, 29, 0, 438, 440, 5, 3, 0,
		0, 439, 441, 3, 60, 30, 0, 440, 439, 1, 0, 0, 0, 440, 441, 1, 0, 0, 0,
		441, 538, 1, 0, 0, 0, 442, 443, 5, 47, 0, 0, 443, 444, 5, 1, 0, 0, 444,
		445, 3, 58, 29, 0, 445, 447, 5, 3, 0, 0, 446, 448, 3, 60, 30, 0, 447, 446,
		1, 0, 0, 0, 447, 448, 1, 0, 0, 0, 448, 538, 1, 0, 0, 0, 449, 450, 5, 48,
		0, 0, 450, 452, 3, 68, 34, 0, 451, 453, 3, 66, 33, 0, 452, 451, 1, 0, 0,
		0, 452, 453, 1, 0, 0, 0, 453, 538, 1, 0, 0, 0, 454, 538, 5, 49, 0, 0, 455,
		459, 5, 50, 0, 0, 456, 458, 8, 5, 0, 0, 457, 456, 1, 0, 0, 0, 458, 461,
		1, 0, 0, 0, 459, 457, 1, 0, 0, 0, 459, 460, 1, 0, 0, 0, 460, 538, 1, 0,
		0, 0, 461, 459, 1, 0, 0, 0, 462, 466, 5, 51, 0, 0, 463, 465, 8, 5, 0, 0,
		464, 463, 1, 0, 0, 0, 465, 468, 1, 0, 0, 0, 466, 464, 1, 0, 0, 0, 466,
		467, 1, 0, 0, 0, 467, 538, 1, 0, 0, 0, 468, 466, 1, 0, 0, 0, 469, 473,
		7, 6, 0, 0, 470, 472, 8, 5, 0, 0, 471, 470, 1, 0, 0, 0, 472, 475, 1, 0,
		0, 0, 473, 471, 1, 0, 0, 0, 473, 474, 1, 0, 0, 0, 474, 538, 1, 0, 0, 0,
		475, 473, 1, 0, 0, 0, 476, 477, 5, 39, 0, 0, 477, 478, 5, 1, 0, 0, 478,
		479, 3, 62, 31, 0, 479, 480, 5, 3, 0, 0, 480, 484, 5, 40, 0, 0, 481, 483,
		5, 70, 0, 0, 482, 481, 1, 0, 0, 0, 483, 486, 1, 0, 0, 0, 484, 482, 1, 0,
		0, 0, 484, 485, 1, 0, 0, 0, 485, 496, 1, 0, 0, 0, 486, 484, 1, 0, 0, 0,
		487, 491, 3, 40, 20, 0, 488, 490, 5, 70, 0, 0, 489, 488, 1, 0, 0, 0, 490,
		493, 1, 0, 0, 0, 491, 489, 1, 0, 0, 0, 491, 492, 1, 0, 0, 0, 492, 495,
		1, 0, 0, 0, 493, 491, 1, 0, 0, 0, 494, 487, 1, 0, 0, 0, 495, 498, 1, 0,
		0, 0, 496, 494, 1, 0, 0, 0, 496, 497, 1, 0, 0, 0, 497, 502, 1, 0, 0, 0,
		498, 496, 1, 0, 0, 0, 499, 501, 3, 50, 25, 0, 500, 499, 1, 0, 0, 0, 501,
		504, 1, 0, 0, 0, 502, 500, 1, 0, 0, 0, 502, 503, 1, 0, 0, 0, 503, 506,
		1, 0, 0, 0, 504, 502, 1, 0, 0, 0, 505, 507, 3, 52, 26, 0, 506, 505, 1,
		0, 0, 0, 506, 507, 1, 0, 0, 0, 507, 508, 1, 0, 0, 0, 508, 509, 3, 54, 27,
		0, 509, 538, 1, 0, 0, 0, 510, 511, 5, 39, 0, 0, 511, 512, 5, 1, 0, 0, 512,
		513, 3, 62, 31, 0, 513, 514, 5, 3, 0, 0, 514, 515, 3, 40, 20, 0, 515, 538,
		1, 0, 0, 0, 516, 520, 3, 42, 21, 0, 517, 519, 5, 70, 0, 0, 518, 517, 1,
		0, 0, 0, 519, 522, 1, 0, 0, 0, 520, 518, 1, 0, 0, 0, 520, 521, 1, 0, 0,
		0, 521, 532, 1, 0, 0, 0, 522, 520, 1, 0, 0, 0, 523, 527, 3, 40, 20, 0,
		524, 526, 5, 70, 0, 0, 525, 524, 1, 0, 0, 0, 526, 529, 1, 0, 0, 0, 527,
		525, 1, 0, 0, 0, 527, 528, 1, 0, 0, 0, 528, 531, 1, 0, 0, 0, 529, 527,
		1, 0, 0, 0, 530, 523, 1, 0, 0, 0, 531, 534, 1, 0, 0, 0, 532, 530, 1, 0,
		0, 0, 532, 533, 1, 0, 0, 0, 533, 535, 1, 0, 0, 0, 534, 532, 1, 0, 0, 0,
		535, 536, 3, 48, 24, 0, 536, 538, 1, 0, 0, 0, 537, 417, 1, 0, 0, 0, 537,
		421, 1, 0, 0, 0, 537, 425, 1, 0, 0, 0, 537, 435, 1, 0, 0, 0, 537, 442,
		1, 0, 0, 0, 537, 449, 1, 0, 0, 0, 537, 454, 1, 0, 0, 0, 537, 455, 1, 0,
		0, 0, 537, 462, 1, 0, 0, 0, 537, 469, 1, 0, 0, 0, 537, 476, 1, 0, 0, 0,
		537, 510, 1, 0, 0, 0, 537, 516, 1, 0, 0, 0, 538, 41, 1, 0, 0, 0, 539, 540,
		5, 43, 0, 0, 540, 545, 3, 46, 23, 0, 541, 542, 5, 43, 0, 0, 542, 545, 3,
		44, 22, 0, 543, 545, 5, 43, 0, 0, 544, 539, 1, 0, 0, 0, 544, 541, 1, 0,
		0, 0, 544, 543, 1, 0, 0, 0, 545, 43, 1, 0, 0, 0, 546, 547, 5, 44, 0, 0,
		547, 548, 5, 1, 0, 0, 548, 549, 3, 62, 31, 0, 549, 550, 5, 3, 0, 0, 550,
		45, 1, 0, 0, 0, 551, 552, 3, 68, 34, 0, 552, 553, 5, 4, 0, 0, 553, 558,
		3, 62, 31, 0, 554, 555, 5, 2, 0, 0, 555, 557, 3, 62, 31, 0, 556, 554, 1,
		0, 0, 0, 557, 560, 1, 0, 0, 0, 558, 556, 1, 0, 0, 0, 558, 559, 1, 0, 0,
		0, 559, 47, 1, 0, 0, 0, 560, 558, 1, 0, 0, 0, 561, 562, 5, 32, 0, 0, 562,
		564, 5, 43, 0, 0, 563, 565, 3, 68, 34, 0, 564, 563, 1, 0, 0, 0, 564, 565,
		1, 0, 0, 0, 565, 571, 1, 0, 0, 0, 566, 568, 5, 38, 0, 0, 567, 569, 3, 68,
		34, 0, 568, 567, 1, 0, 0, 0, 568, 569, 1, 0, 0, 0, 569, 571, 1, 0, 0, 0,
		570, 561, 1, 0, 0, 0, 570, 566, 1, 0, 0, 0, 571, 49, 1, 0, 0, 0, 572, 573,
		5, 41, 0, 0, 573, 574, 5, 1, 0, 0, 574, 575, 3, 62, 31, 0, 575, 576, 5,
		3, 0, 0, 576, 580, 5, 40, 0, 0, 577, 579, 5, 70, 0, 0, 578, 577, 1, 0,
		0, 0, 579, 582, 1, 0, 0, 0, 580, 578, 1, 0, 0, 0, 580, 581, 1, 0, 0, 0,
		581, 592, 1, 0, 0, 0, 582, 580, 1, 0, 0, 0, 583, 587, 3, 40, 20, 0, 584,
		586, 5, 70, 0, 0, 585, 584, 1, 0, 0, 0, 586, 589, 1, 0, 0, 0, 587, 585,
		1, 0, 0, 0, 587, 588, 1, 0, 0, 0, 588, 591, 1, 0, 0, 0, 589, 587, 1, 0,
		0, 0, 590, 583, 1, 0, 0, 0, 591, 594, 1, 0, 0, 0, 592, 590, 1, 0, 0, 0,
		592, 593, 1, 0, 0, 0, 593, 51, 1, 0, 0, 0, 594, 592, 1, 0, 0, 0, 595, 599,
		5, 42, 0, 0, 596, 598, 5, 70, 0, 0, 597, 596, 1, 0, 0, 0, 598, 601, 1,
		0, 0, 0, 599, 597, 1, 0, 0, 0, 599, 600, 1, 0, 0, 0, 600, 611, 1, 0, 0,
		0, 601, 599, 1, 0, 0, 0, 602, 606, 3, 40, 20, 0, 603, 605, 5, 70, 0, 0,
		604, 603, 1, 0, 0, 0, 605, 608, 1, 0, 0, 0, 606, 604, 1, 0, 0, 0, 606,
		607, 1, 0, 0, 0, 607, 610, 1, 0, 0, 0, 608, 606, 1, 0, 0, 0, 609, 602,
		1, 0, 0, 0, 610, 613, 1, 0, 0, 0, 611, 609, 1, 0, 0, 0, 611, 612, 1, 0,
		0, 0, 612, 53, 1, 0, 0, 0, 613, 611, 1, 0, 0, 0, 614, 615, 5, 32, 0, 0,
		615, 618, 5, 39, 0, 0, 616, 618, 5, 37, 0, 0, 617, 614, 1, 0, 0, 0, 617,
		616, 1, 0, 0, 0, 618, 55, 1, 0, 0, 0, 619, 625, 5, 6, 0, 0, 620, 621, 5,
		1, 0, 0, 621, 622, 3, 62, 31, 0, 622, 623, 5, 3, 0, 0, 623, 625, 1, 0,
		0, 0, 624, 619, 1, 0, 0, 0, 624, 620, 1, 0, 0, 0, 625, 57, 1, 0, 0, 0,
		626, 628, 8, 7, 0, 0, 627, 626, 1, 0, 0, 0, 628, 631, 1, 0, 0, 0, 629,
		627, 1, 0, 0, 0, 629, 630, 1, 0, 0, 0, 630, 59, 1, 0, 0, 0, 631, 629, 1,
		0, 0, 0, 632, 637, 3, 62, 31, 0, 633, 634, 5, 2, 0, 0, 634, 636, 3, 62,
		31, 0, 635, 633, 1, 0, 0, 0, 636, 639, 1, 0, 0, 0, 637, 635, 1, 0, 0, 0,
		637, 638, 1, 0, 0, 0, 638, 61, 1, 0, 0, 0, 639, 637, 1, 0, 0, 0, 640, 641,
		6, 31, -1, 0, 641, 642, 7, 8, 0, 0, 642, 654, 3, 62, 31, 13, 643, 654,
		5, 65, 0, 0, 644, 654, 5, 64, 0, 0, 645, 654, 5, 66, 0, 0, 646, 654, 5,
		14, 0, 0, 647, 654, 5, 15, 0, 0, 648, 649, 3, 68, 34, 0, 649, 650, 3, 66,
		33, 0, 650, 654, 1, 0, 0, 0, 651, 654, 5, 67, 0, 0, 652, 654, 3, 64, 32,
		0, 653, 640, 1, 0, 0, 0, 653, 643, 1, 0, 0, 0, 653, 644, 1, 0, 0, 0, 653,
		645, 1, 0, 0, 0, 653, 646, 1, 0, 0, 0, 653, 647, 1, 0, 0, 0, 653, 648,
		1, 0, 0, 0, 653, 651, 1, 0, 0, 0, 653, 652, 1, 0, 0, 0, 654, 672, 1, 0,
		0, 0, 655, 656, 10, 14, 0, 0, 656, 657, 5, 7, 0, 0, 657, 671, 3, 62, 31,
		14, 658, 659, 10, 12, 0, 0, 659, 660, 7, 9, 0, 0, 660, 671, 3, 62, 31,
		13, 661, 662, 10, 11, 0, 0, 662, 663, 7, 10, 0, 0, 663, 671, 3, 62, 31,
		12, 664, 665, 10, 10, 0, 0, 665, 666, 5, 12, 0, 0, 666, 671, 3, 62, 31,
		11, 667, 668, 10, 9, 0, 0, 668, 669, 5, 13, 0, 0, 669, 671, 3, 62, 31,
		10, 670, 655, 1, 0, 0, 0, 670, 658, 1, 0, 0, 0, 670, 661, 1, 0, 0, 0, 670,
		664, 1, 0, 0, 0, 670, 667, 1, 0, 0, 0, 671, 674, 1, 0, 0, 0, 672, 670,
		1, 0, 0, 0, 672, 673, 1, 0, 0, 0, 673, 63, 1, 0, 0, 0, 674, 672, 1, 0,
		0, 0, 675, 676, 5, 1, 0, 0, 676, 677, 3, 62, 31, 0, 677, 678, 5, 3, 0,
		0, 678, 65, 1, 0, 0, 0, 679, 688, 5, 1, 0, 0, 680, 685, 3, 62, 31, 0, 681,
		682, 5, 2, 0, 0, 682, 684, 3, 62, 31, 0, 683, 681, 1, 0, 0, 0, 684, 687,
		1, 0, 0, 0, 685, 683, 1, 0, 0, 0, 685, 686, 1, 0, 0, 0, 686, 689, 1, 0,
		0, 0, 687, 685, 1, 0, 0, 0, 688, 680, 1, 0, 0, 0, 688, 689, 1, 0, 0, 0,
		689, 690, 1, 0, 0, 0, 690, 691, 5, 3, 0, 0, 691, 67, 1, 0, 0, 0, 692, 693,
		5, 67, 0, 0, 693, 69, 1, 0, 0, 0, 103, 73, 80, 87, 94, 101, 108, 111, 113,
		121, 127, 135, 138, 144, 148, 154, 161, 168, 175, 182, 189, 192, 194, 198,
		203, 210, 217, 224, 231, 238, 241, 243, 247, 252, 259, 266, 271, 275, 280,
		287, 294, 299, 303, 308, 313, 321, 327, 332, 338, 341, 346, 351, 355, 358,
		374, 378, 380, 385, 389, 391, 396, 400, 402, 407, 411, 413, 427, 430, 433,
		440, 447, 452, 459, 466, 473, 484, 491, 496, 502, 506, 520, 527, 532, 537,
		544, 558, 564, 568, 570, 580, 587, 592, 599, 606, 611, 617, 624, 629, 637,
		653, 670, 672, 685, 688,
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
	FortranParserRULE_fallback_file            = 1
	FortranParserRULE_anyLine                  = 2
	FortranParserRULE_unknownLine              = 3
	FortranParserRULE_program                  = 4
	FortranParserRULE_module                   = 5
	FortranParserRULE_subroutine               = 6
	FortranParserRULE_function                 = 7
	FortranParserRULE_program_statement        = 8
	FortranParserRULE_module_statement         = 9
	FortranParserRULE_subroutine_statement     = 10
	FortranParserRULE_function_statement       = 11
	FortranParserRULE_parameters               = 12
	FortranParserRULE_keyword_argument         = 13
	FortranParserRULE_function_result          = 14
	FortranParserRULE_end_program_statement    = 15
	FortranParserRULE_end_module_statement     = 16
	FortranParserRULE_end_subroutine_statement = 17
	FortranParserRULE_end_function_statement   = 18
	FortranParserRULE_contains_statement       = 19
	FortranParserRULE_statement                = 20
	FortranParserRULE_do_statement             = 21
	FortranParserRULE_while_statement          = 22
	FortranParserRULE_loop_control_expression  = 23
	FortranParserRULE_end_do_loop_statement    = 24
	FortranParserRULE_elseif_clause            = 25
	FortranParserRULE_else_clause              = 26
	FortranParserRULE_end_if_statement         = 27
	FortranParserRULE_format_identifier        = 28
	FortranParserRULE_control_list             = 29
	FortranParserRULE_output_item_list         = 30
	FortranParserRULE_expression               = 31
	FortranParserRULE_parenthesized_expression = 32
	FortranParserRULE_argument_list            = 33
	FortranParserRULE_ident                    = 34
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
	p.SetState(73)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == FortranParserNL {
		{
			p.SetState(70)
			p.MatchFast(FortranParserNL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

		p.SetState(75)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	p.SetState(113)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for (int64((_la-27)) & ^0x3f) == 0 && ((int64(1)<<(_la-27))&1228360454159) != 0 {
		p.SetState(111)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}

		switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 6, p.GetParserRuleContext()) {
		case 1:
			{
				p.SetState(76)
				p.Program()
			}
			p.SetState(80)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			for _la == FortranParserNL {
				{
					p.SetState(77)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

				p.SetState(82)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

			}

		case 2:
			{
				p.SetState(83)
				p.Module()
			}
			p.SetState(87)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			for _la == FortranParserNL {
				{
					p.SetState(84)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

				p.SetState(89)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

			}

		case 3:
			{
				p.SetState(90)
				p.Subroutine()
			}
			p.SetState(94)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			for _la == FortranParserNL {
				{
					p.SetState(91)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

				p.SetState(96)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

			}

		case 4:
			{
				p.SetState(97)
				p.Function()
			}
			p.SetState(101)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			for _la == FortranParserNL {
				{
					p.SetState(98)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

				p.SetState(103)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

			}

		case 5:
			{
				p.SetState(104)
				p.Statement()
			}
			p.SetState(108)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			for _la == FortranParserNL {
				{
					p.SetState(105)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

				p.SetState(110)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

			}

		case antlr.ATNInvalidAltNumber:
			goto errorExit
		}

		p.SetState(115)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(116)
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

// IFallback_fileContext is an interface to support dynamic dispatch.
type IFallback_fileContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllEOF() []antlr.TerminalNode
	EOF(i int) antlr.TerminalNode
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode

	// IsFallback_fileContext differentiates from other interfaces.
	IsFallback_fileContext()
}

type Fallback_fileContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyFallback_fileContext() *Fallback_fileContext {
	var p = new(Fallback_fileContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_fallback_file
	return p
}

func InitEmptyFallback_fileContext(p *Fallback_fileContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_fallback_file
}

func (*Fallback_fileContext) IsFallback_fileContext() {}

func NewFallback_fileContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Fallback_fileContext {
	var p = new(Fallback_fileContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_fallback_file

	return p
}

func (s *Fallback_fileContext) GetParser() antlr.Parser { return s.parser }

func (s *Fallback_fileContext) AllEOF() []antlr.TerminalNode {
	return s.GetTokens(FortranParserEOF)
}

func (s *Fallback_fileContext) EOF(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserEOF, i)
}

func (s *Fallback_fileContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *Fallback_fileContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

func (s *Fallback_fileContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Fallback_fileContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Fallback_file() (localctx IFallback_fileContext) {
	this := p
	_ = this

	localctx = NewFallback_fileContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 2, FortranParserRULE_fallback_file)
	var _la int

	var _alt int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(121)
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
			{
				p.SetState(118)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		}
		p.SetState(123)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 8, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}
	p.SetState(127)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&2047) != 0) {
		{
			p.SetState(124)
			_la = p.GetTokenStream().LA(1)

			if _la <= 0 || _la == FortranParserEOF {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(129)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(130)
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

// IAnyLineContext is an interface to support dynamic dispatch.
type IAnyLineContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode
	AllEOF() []antlr.TerminalNode
	EOF(i int) antlr.TerminalNode

	// IsAnyLineContext differentiates from other interfaces.
	IsAnyLineContext()
}

type AnyLineContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyAnyLineContext() *AnyLineContext {
	var p = new(AnyLineContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_anyLine
	return p
}

func InitEmptyAnyLineContext(p *AnyLineContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_anyLine
}

func (*AnyLineContext) IsAnyLineContext() {}

func NewAnyLineContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *AnyLineContext {
	var p = new(AnyLineContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_anyLine

	return p
}

func (s *AnyLineContext) GetParser() antlr.Parser { return s.parser }

func (s *AnyLineContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *AnyLineContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

func (s *AnyLineContext) AllEOF() []antlr.TerminalNode {
	return s.GetTokens(FortranParserEOF)
}

func (s *AnyLineContext) EOF(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserEOF, i)
}

func (s *AnyLineContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *AnyLineContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) AnyLine() (localctx IAnyLineContext) {
	this := p
	_ = this

	localctx = NewAnyLineContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 4, FortranParserRULE_anyLine)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(133)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ok := true; ok; ok = ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&1983) != 0) {
		{
			p.SetState(132)
			_la = p.GetTokenStream().LA(1)

			if _la <= 0 || _la == FortranParserEOF || _la == FortranParserNL {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(135)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	p.SetState(138)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserNL {
		{
			p.SetState(137)
			p.MatchFast(FortranParserNL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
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

// IUnknownLineContext is an interface to support dynamic dispatch.
type IUnknownLineContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	END() antlr.TerminalNode
	ENDPROGRAM() antlr.TerminalNode
	ENDMODULE() antlr.TerminalNode
	ENDSUBROUTINE() antlr.TerminalNode
	ENDFUNCTION() antlr.TerminalNode
	ENDIF() antlr.TerminalNode
	ENDDO() antlr.TerminalNode
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode
	AllEOF() []antlr.TerminalNode
	EOF(i int) antlr.TerminalNode

	// IsUnknownLineContext differentiates from other interfaces.
	IsUnknownLineContext()
}

type UnknownLineContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyUnknownLineContext() *UnknownLineContext {
	var p = new(UnknownLineContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_unknownLine
	return p
}

func InitEmptyUnknownLineContext(p *UnknownLineContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_unknownLine
}

func (*UnknownLineContext) IsUnknownLineContext() {}

func NewUnknownLineContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *UnknownLineContext {
	var p = new(UnknownLineContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_unknownLine

	return p
}

func (s *UnknownLineContext) GetParser() antlr.Parser { return s.parser }

func (s *UnknownLineContext) END() antlr.TerminalNode {
	return s.GetToken(FortranParserEND, 0)
}

func (s *UnknownLineContext) ENDPROGRAM() antlr.TerminalNode {
	return s.GetToken(FortranParserENDPROGRAM, 0)
}

func (s *UnknownLineContext) ENDMODULE() antlr.TerminalNode {
	return s.GetToken(FortranParserENDMODULE, 0)
}

func (s *UnknownLineContext) ENDSUBROUTINE() antlr.TerminalNode {
	return s.GetToken(FortranParserENDSUBROUTINE, 0)
}

func (s *UnknownLineContext) ENDFUNCTION() antlr.TerminalNode {
	return s.GetToken(FortranParserENDFUNCTION, 0)
}

func (s *UnknownLineContext) ENDIF() antlr.TerminalNode {
	return s.GetToken(FortranParserENDIF, 0)
}

func (s *UnknownLineContext) ENDDO() antlr.TerminalNode {
	return s.GetToken(FortranParserENDDO, 0)
}

func (s *UnknownLineContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *UnknownLineContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

func (s *UnknownLineContext) AllEOF() []antlr.TerminalNode {
	return s.GetTokens(FortranParserEOF)
}

func (s *UnknownLineContext) EOF(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserEOF, i)
}

func (s *UnknownLineContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *UnknownLineContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) UnknownLine() (localctx IUnknownLineContext) {
	this := p
	_ = this

	localctx = NewUnknownLineContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 6, FortranParserRULE_unknownLine)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(140)
		_la = p.GetTokenStream().LA(1)

		if _la <= 0 || ((int64((_la - -1)) & ^0x3f) == 0 && ((int64(1)<<(_la - -1))&1090921693185) != 0) || _la == FortranParserNL {
			p.GetErrorHandler().RecoverInline(p)
		} else {
			p.GetErrorHandler().ReportMatch(p)
			p.Consume()
		}
	}
	p.SetState(144)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&1983) != 0) {
		{
			p.SetState(141)
			_la = p.GetTokenStream().LA(1)

			if _la <= 0 || _la == FortranParserEOF || _la == FortranParserNL {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(146)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	p.SetState(148)
	p.SyncParser(p)

	if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 13, p.GetParserRuleContext()) == 1 {
		{
			p.SetState(147)
			_la = p.GetTokenStream().LA(1)

			if !(_la == FortranParserEOF || _la == FortranParserNL) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

	} else if p.HasError() { // JIM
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

// IProgramContext is an interface to support dynamic dispatch.
type IProgramContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Program_statement() IProgram_statementContext
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode
	AllStatement() []IStatementContext
	Statement(i int) IStatementContext
	AllSubroutine() []ISubroutineContext
	Subroutine(i int) ISubroutineContext
	AllFunction() []IFunctionContext
	Function(i int) IFunctionContext
	AllModule() []IModuleContext
	Module(i int) IModuleContext
	AllContains_statement() []IContains_statementContext
	Contains_statement(i int) IContains_statementContext
	End_program_statement() IEnd_program_statementContext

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

func (s *ProgramContext) AllModule() []IModuleContext {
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

func (s *ProgramContext) Module(i int) IModuleContext {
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

func (s *ProgramContext) AllContains_statement() []IContains_statementContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IContains_statementContext); ok {
			len++
		}
	}

	tst := make([]IContains_statementContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IContains_statementContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *ProgramContext) Contains_statement(i int) IContains_statementContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IContains_statementContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *ProgramContext) End_program_statement() IEnd_program_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IEnd_program_statementContext); ok {
			return child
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

	p.EnterRule(localctx, 8, FortranParserRULE_program)
	var _la int

	var _alt int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(150)
		p.Program_statement()
	}
	p.SetState(154)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 14, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			{
				p.SetState(151)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		}
		p.SetState(156)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 14, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}
	p.SetState(194)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 21, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			p.SetState(192)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 20, p.GetParserRuleContext()) {
			case 1:
				{
					p.SetState(157)
					p.Statement()
				}
				p.SetState(161)
				p.SyncParser(p)
				if p.HasError() {
					goto errorExit
				}
				_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 15, p.GetParserRuleContext())
				if p.HasError() {
					goto errorExit
				}
				for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
					if _alt == 1 {
						{
							p.SetState(158)
							p.MatchFast(FortranParserNL)
							if p.HasError() {
								// Recognition error - abort rule
								goto errorExit
							}
						}

					}
					p.SetState(163)
					p.SyncParser(p)
					if p.HasError() {
						goto errorExit
					}
					_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 15, p.GetParserRuleContext())
					if p.HasError() {
						goto errorExit
					}
				}

			case 2:
				{
					p.SetState(164)
					p.Subroutine()
				}
				p.SetState(168)
				p.SyncParser(p)
				if p.HasError() {
					goto errorExit
				}
				_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 16, p.GetParserRuleContext())
				if p.HasError() {
					goto errorExit
				}
				for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
					if _alt == 1 {
						{
							p.SetState(165)
							p.MatchFast(FortranParserNL)
							if p.HasError() {
								// Recognition error - abort rule
								goto errorExit
							}
						}

					}
					p.SetState(170)
					p.SyncParser(p)
					if p.HasError() {
						goto errorExit
					}
					_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 16, p.GetParserRuleContext())
					if p.HasError() {
						goto errorExit
					}
				}

			case 3:
				{
					p.SetState(171)
					p.Function()
				}
				p.SetState(175)
				p.SyncParser(p)
				if p.HasError() {
					goto errorExit
				}
				_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 17, p.GetParserRuleContext())
				if p.HasError() {
					goto errorExit
				}
				for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
					if _alt == 1 {
						{
							p.SetState(172)
							p.MatchFast(FortranParserNL)
							if p.HasError() {
								// Recognition error - abort rule
								goto errorExit
							}
						}

					}
					p.SetState(177)
					p.SyncParser(p)
					if p.HasError() {
						goto errorExit
					}
					_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 17, p.GetParserRuleContext())
					if p.HasError() {
						goto errorExit
					}
				}

			case 4:
				{
					p.SetState(178)
					p.Module()
				}
				p.SetState(182)
				p.SyncParser(p)
				if p.HasError() {
					goto errorExit
				}
				_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 18, p.GetParserRuleContext())
				if p.HasError() {
					goto errorExit
				}
				for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
					if _alt == 1 {
						{
							p.SetState(179)
							p.MatchFast(FortranParserNL)
							if p.HasError() {
								// Recognition error - abort rule
								goto errorExit
							}
						}

					}
					p.SetState(184)
					p.SyncParser(p)
					if p.HasError() {
						goto errorExit
					}
					_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 18, p.GetParserRuleContext())
					if p.HasError() {
						goto errorExit
					}
				}

			case 5:
				{
					p.SetState(185)
					p.Contains_statement()
				}
				p.SetState(189)
				p.SyncParser(p)
				if p.HasError() {
					goto errorExit
				}
				_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 19, p.GetParserRuleContext())
				if p.HasError() {
					goto errorExit
				}
				for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
					if _alt == 1 {
						{
							p.SetState(186)
							p.MatchFast(FortranParserNL)
							if p.HasError() {
								// Recognition error - abort rule
								goto errorExit
							}
						}

					}
					p.SetState(191)
					p.SyncParser(p)
					if p.HasError() {
						goto errorExit
					}
					_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 19, p.GetParserRuleContext())
					if p.HasError() {
						goto errorExit
					}
				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

		}
		p.SetState(196)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 21, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}
	p.SetState(198)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserEND || _la == FortranParserENDPROGRAM {
		{
			p.SetState(197)
			p.End_program_statement()
		}

	}
	p.SetState(203)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 23, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			{
				p.SetState(200)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		}
		p.SetState(205)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 23, p.GetParserRuleContext())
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

// IModuleContext is an interface to support dynamic dispatch.
type IModuleContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Module_statement() IModule_statementContext
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode
	AllStatement() []IStatementContext
	Statement(i int) IStatementContext
	AllSubroutine() []ISubroutineContext
	Subroutine(i int) ISubroutineContext
	AllFunction() []IFunctionContext
	Function(i int) IFunctionContext
	AllContains_statement() []IContains_statementContext
	Contains_statement(i int) IContains_statementContext
	End_module_statement() IEnd_module_statementContext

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

func (s *ModuleContext) AllContains_statement() []IContains_statementContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IContains_statementContext); ok {
			len++
		}
	}

	tst := make([]IContains_statementContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IContains_statementContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *ModuleContext) Contains_statement(i int) IContains_statementContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IContains_statementContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *ModuleContext) End_module_statement() IEnd_module_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IEnd_module_statementContext); ok {
			return child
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

	p.EnterRule(localctx, 10, FortranParserRULE_module)
	var _alt int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(206)
		p.Module_statement()
	}
	p.SetState(210)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 24, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			{
				p.SetState(207)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		}
		p.SetState(212)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 24, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}
	p.SetState(243)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 30, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			p.SetState(241)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 29, p.GetParserRuleContext()) {
			case 1:
				{
					p.SetState(213)
					p.Statement()
				}
				p.SetState(217)
				p.SyncParser(p)
				if p.HasError() {
					goto errorExit
				}
				_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 25, p.GetParserRuleContext())
				if p.HasError() {
					goto errorExit
				}
				for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
					if _alt == 1 {
						{
							p.SetState(214)
							p.MatchFast(FortranParserNL)
							if p.HasError() {
								// Recognition error - abort rule
								goto errorExit
							}
						}

					}
					p.SetState(219)
					p.SyncParser(p)
					if p.HasError() {
						goto errorExit
					}
					_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 25, p.GetParserRuleContext())
					if p.HasError() {
						goto errorExit
					}
				}

			case 2:
				{
					p.SetState(220)
					p.Subroutine()
				}
				p.SetState(224)
				p.SyncParser(p)
				if p.HasError() {
					goto errorExit
				}
				_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 26, p.GetParserRuleContext())
				if p.HasError() {
					goto errorExit
				}
				for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
					if _alt == 1 {
						{
							p.SetState(221)
							p.MatchFast(FortranParserNL)
							if p.HasError() {
								// Recognition error - abort rule
								goto errorExit
							}
						}

					}
					p.SetState(226)
					p.SyncParser(p)
					if p.HasError() {
						goto errorExit
					}
					_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 26, p.GetParserRuleContext())
					if p.HasError() {
						goto errorExit
					}
				}

			case 3:
				{
					p.SetState(227)
					p.Function()
				}
				p.SetState(231)
				p.SyncParser(p)
				if p.HasError() {
					goto errorExit
				}
				_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 27, p.GetParserRuleContext())
				if p.HasError() {
					goto errorExit
				}
				for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
					if _alt == 1 {
						{
							p.SetState(228)
							p.MatchFast(FortranParserNL)
							if p.HasError() {
								// Recognition error - abort rule
								goto errorExit
							}
						}

					}
					p.SetState(233)
					p.SyncParser(p)
					if p.HasError() {
						goto errorExit
					}
					_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 27, p.GetParserRuleContext())
					if p.HasError() {
						goto errorExit
					}
				}

			case 4:
				{
					p.SetState(234)
					p.Contains_statement()
				}
				p.SetState(238)
				p.SyncParser(p)
				if p.HasError() {
					goto errorExit
				}
				_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 28, p.GetParserRuleContext())
				if p.HasError() {
					goto errorExit
				}
				for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
					if _alt == 1 {
						{
							p.SetState(235)
							p.MatchFast(FortranParserNL)
							if p.HasError() {
								// Recognition error - abort rule
								goto errorExit
							}
						}

					}
					p.SetState(240)
					p.SyncParser(p)
					if p.HasError() {
						goto errorExit
					}
					_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 28, p.GetParserRuleContext())
					if p.HasError() {
						goto errorExit
					}
				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

		}
		p.SetState(245)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 30, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}
	p.SetState(247)
	p.SyncParser(p)

	if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 31, p.GetParserRuleContext()) == 1 {
		{
			p.SetState(246)
			p.End_module_statement()
		}

	} else if p.HasError() { // JIM
		goto errorExit
	}
	p.SetState(252)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 32, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			{
				p.SetState(249)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		}
		p.SetState(254)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 32, p.GetParserRuleContext())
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

// ISubroutineContext is an interface to support dynamic dispatch.
type ISubroutineContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Subroutine_statement() ISubroutine_statementContext
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode
	AllStatement() []IStatementContext
	Statement(i int) IStatementContext
	End_subroutine_statement() IEnd_subroutine_statementContext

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

func (s *SubroutineContext) End_subroutine_statement() IEnd_subroutine_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IEnd_subroutine_statementContext); ok {
			return child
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

	p.EnterRule(localctx, 12, FortranParserRULE_subroutine)
	var _alt int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(255)
		p.Subroutine_statement()
	}
	p.SetState(259)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 33, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			{
				p.SetState(256)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		}
		p.SetState(261)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 33, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}
	p.SetState(271)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 35, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			{
				p.SetState(262)
				p.Statement()
			}
			p.SetState(266)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 34, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
			for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
				if _alt == 1 {
					{
						p.SetState(263)
						p.MatchFast(FortranParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				}
				p.SetState(268)
				p.SyncParser(p)
				if p.HasError() {
					goto errorExit
				}
				_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 34, p.GetParserRuleContext())
				if p.HasError() {
					goto errorExit
				}
			}

		}
		p.SetState(273)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 35, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}
	p.SetState(275)
	p.SyncParser(p)

	if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 36, p.GetParserRuleContext()) == 1 {
		{
			p.SetState(274)
			p.End_subroutine_statement()
		}

	} else if p.HasError() { // JIM
		goto errorExit
	}
	p.SetState(280)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 37, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			{
				p.SetState(277)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		}
		p.SetState(282)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 37, p.GetParserRuleContext())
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

// IFunctionContext is an interface to support dynamic dispatch.
type IFunctionContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Function_statement() IFunction_statementContext
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode
	AllStatement() []IStatementContext
	Statement(i int) IStatementContext
	End_function_statement() IEnd_function_statementContext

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

func (s *FunctionContext) End_function_statement() IEnd_function_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IEnd_function_statementContext); ok {
			return child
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

	p.EnterRule(localctx, 14, FortranParserRULE_function)
	var _alt int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(283)
		p.Function_statement()
	}
	p.SetState(287)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 38, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			{
				p.SetState(284)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		}
		p.SetState(289)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 38, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}
	p.SetState(299)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 40, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			{
				p.SetState(290)
				p.Statement()
			}
			p.SetState(294)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 39, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
			for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
				if _alt == 1 {
					{
						p.SetState(291)
						p.MatchFast(FortranParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				}
				p.SetState(296)
				p.SyncParser(p)
				if p.HasError() {
					goto errorExit
				}
				_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 39, p.GetParserRuleContext())
				if p.HasError() {
					goto errorExit
				}
			}

		}
		p.SetState(301)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 40, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}
	p.SetState(303)
	p.SyncParser(p)

	if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 41, p.GetParserRuleContext()) == 1 {
		{
			p.SetState(302)
			p.End_function_statement()
		}

	} else if p.HasError() { // JIM
		goto errorExit
	}
	p.SetState(308)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 42, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			{
				p.SetState(305)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		}
		p.SetState(310)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 42, p.GetParserRuleContext())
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

	p.EnterRule(localctx, 16, FortranParserRULE_program_statement)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(311)
		p.MatchFast(FortranParserPROGRAM)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(313)
	p.SyncParser(p)

	if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 43, p.GetParserRuleContext()) == 1 {
		{
			p.SetState(312)
			p.Ident()
		}

	} else if p.HasError() { // JIM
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

	p.EnterRule(localctx, 18, FortranParserRULE_module_statement)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(315)
		p.MatchFast(FortranParserMODULE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(316)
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

	p.EnterRule(localctx, 20, FortranParserRULE_subroutine_statement)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(321)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for (int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2305843009213693952) != 0 {
		{
			p.SetState(318)
			_la = p.GetTokenStream().LA(1)

			if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2305843009213693952) != 0) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(323)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(324)
		p.MatchFast(FortranParserSUBROUTINE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(325)

		var _x = p.Ident()

		localctx.(*Subroutine_statementContext).name = _x
	}
	p.SetState(327)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserT__0 {
		{
			p.SetState(326)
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

	p.EnterRule(localctx, 22, FortranParserRULE_function_statement)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(332)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for (int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2166231420765208576) != 0 {
		{
			p.SetState(329)
			_la = p.GetTokenStream().LA(1)

			if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2166231420765208576) != 0) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(334)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(335)
		p.MatchFast(FortranParserFUNCTION)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(336)

		var _x = p.Ident()

		localctx.(*Function_statementContext).name = _x
	}
	p.SetState(338)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserT__0 {
		{
			p.SetState(337)
			p.Parameters()
		}

	}
	p.SetState(341)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserRESULT {
		{
			p.SetState(340)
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

	p.EnterRule(localctx, 24, FortranParserRULE_parameters)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(343)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(358)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserID {
		p.SetState(346)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}

		switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 49, p.GetParserRuleContext()) {
		case 1:
			{
				p.SetState(344)
				p.Keyword_argument()
			}

		case 2:
			{
				p.SetState(345)
				p.Ident()
			}

		case antlr.ATNInvalidAltNumber:
			goto errorExit
		}
		p.SetState(355)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == FortranParserT__1 {
			{
				p.SetState(348)
				p.MatchFast(FortranParserT__1)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(351)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 50, p.GetParserRuleContext()) {
			case 1:
				{
					p.SetState(349)
					p.Keyword_argument()
				}

			case 2:
				{
					p.SetState(350)
					p.Ident()
				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

			p.SetState(357)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	}
	{
		p.SetState(360)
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

	p.EnterRule(localctx, 26, FortranParserRULE_keyword_argument)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(362)

		var _x = p.Ident()

		localctx.(*Keyword_argumentContext).name = _x
	}
	{
		p.SetState(363)
		p.MatchFast(FortranParserT__3)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(364)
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

	p.EnterRule(localctx, 28, FortranParserRULE_function_result)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(366)
		p.MatchFast(FortranParserRESULT)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(367)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(368)
		p.Ident()
	}
	{
		p.SetState(369)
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

	p.EnterRule(localctx, 30, FortranParserRULE_end_program_statement)
	p.SetState(380)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(371)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(372)
				p.MatchFast(FortranParserPROGRAM)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(374)
			p.SyncParser(p)

			if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 53, p.GetParserRuleContext()) == 1 {
				{
					p.SetState(373)
					p.Ident()
				}

			} else if p.HasError() { // JIM
				goto errorExit
			}

		case FortranParserENDPROGRAM:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(376)
				p.MatchFast(FortranParserENDPROGRAM)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(378)
			p.SyncParser(p)

			if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 54, p.GetParserRuleContext()) == 1 {
				{
					p.SetState(377)
					p.Ident()
				}

			} else if p.HasError() { // JIM
				goto errorExit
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

	p.EnterRule(localctx, 32, FortranParserRULE_end_module_statement)
	p.SetState(391)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(382)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(383)
				p.MatchFast(FortranParserMODULE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(385)
			p.SyncParser(p)

			if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 56, p.GetParserRuleContext()) == 1 {
				{
					p.SetState(384)
					p.Ident()
				}

			} else if p.HasError() { // JIM
				goto errorExit
			}

		case FortranParserENDMODULE:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(387)
				p.MatchFast(FortranParserENDMODULE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(389)
			p.SyncParser(p)

			if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 57, p.GetParserRuleContext()) == 1 {
				{
					p.SetState(388)
					p.Ident()
				}

			} else if p.HasError() { // JIM
				goto errorExit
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

	p.EnterRule(localctx, 34, FortranParserRULE_end_subroutine_statement)
	p.SetState(402)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(393)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(394)
				p.MatchFast(FortranParserSUBROUTINE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(396)
			p.SyncParser(p)

			if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 59, p.GetParserRuleContext()) == 1 {
				{
					p.SetState(395)
					p.Ident()
				}

			} else if p.HasError() { // JIM
				goto errorExit
			}

		case FortranParserENDSUBROUTINE:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(398)
				p.MatchFast(FortranParserENDSUBROUTINE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(400)
			p.SyncParser(p)

			if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 60, p.GetParserRuleContext()) == 1 {
				{
					p.SetState(399)
					p.Ident()
				}

			} else if p.HasError() { // JIM
				goto errorExit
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

	p.EnterRule(localctx, 36, FortranParserRULE_end_function_statement)
	p.SetState(413)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(404)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(405)
				p.MatchFast(FortranParserFUNCTION)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(407)
			p.SyncParser(p)

			if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 62, p.GetParserRuleContext()) == 1 {
				{
					p.SetState(406)
					p.Ident()
				}

			} else if p.HasError() { // JIM
				goto errorExit
			}

		case FortranParserENDFUNCTION:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(409)
				p.MatchFast(FortranParserENDFUNCTION)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(411)
			p.SyncParser(p)

			if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 63, p.GetParserRuleContext()) == 1 {
				{
					p.SetState(410)
					p.Ident()
				}

			} else if p.HasError() { // JIM
				goto errorExit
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

// IContains_statementContext is an interface to support dynamic dispatch.
type IContains_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	CONTAINS() antlr.TerminalNode

	// IsContains_statementContext differentiates from other interfaces.
	IsContains_statementContext()
}

type Contains_statementContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyContains_statementContext() *Contains_statementContext {
	var p = new(Contains_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_contains_statement
	return p
}

func InitEmptyContains_statementContext(p *Contains_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_contains_statement
}

func (*Contains_statementContext) IsContains_statementContext() {}

func NewContains_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Contains_statementContext {
	var p = new(Contains_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_contains_statement

	return p
}

func (s *Contains_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *Contains_statementContext) CONTAINS() antlr.TerminalNode {
	return s.GetToken(FortranParserCONTAINS, 0)
}

func (s *Contains_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Contains_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Contains_statement() (localctx IContains_statementContext) {
	this := p
	_ = this

	localctx = NewContains_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 38, FortranParserRULE_contains_statement)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(415)
		p.MatchFast(FortranParserCONTAINS)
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

func (s *If_statementContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *If_statementContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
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

func (s *Do_loopContext) End_do_loop_statement() IEnd_do_loop_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IEnd_do_loop_statementContext); ok {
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

	p.EnterRule(localctx, 40, FortranParserRULE_statement)
	var _la int

	var _alt int

	p.SetState(537)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 82, p.GetParserRuleContext()) {
	case 1:
		localctx = NewAssignment_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 1)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(417)

			var _x = p.Ident()

			localctx.(*Assignment_statementContext).left = _x
		}
		{
			p.SetState(418)
			p.MatchFast(FortranParserT__3)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(419)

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
			p.SetState(421)

			var _x = p.Ident()

			localctx.(*Pointer_assignment_statementContext).left = _x
		}
		{
			p.SetState(422)
			p.MatchFast(FortranParserT__4)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(423)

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
			p.SetState(425)
			p.MatchFast(FortranParserPRINT)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(427)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 65, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(426)
				p.Format_identifier()
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}
		p.SetState(433)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 67, p.GetParserRuleContext()) == 1 {
			p.SetState(430)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserT__1 {
				{
					p.SetState(429)
					p.MatchFast(FortranParserT__1)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			}
			{
				p.SetState(432)
				p.Output_item_list()
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}

	case 4:
		localctx = NewWrite_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 4)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(435)
			p.MatchFast(FortranParserWRITE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(436)
			p.MatchFast(FortranParserT__0)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(437)
			p.Control_list()
		}
		{
			p.SetState(438)
			p.MatchFast(FortranParserT__2)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(440)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 68, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(439)
				p.Output_item_list()
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}

	case 5:
		localctx = NewRead_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 5)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(442)
			p.MatchFast(FortranParserREAD)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(443)
			p.MatchFast(FortranParserT__0)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(444)
			p.Control_list()
		}
		{
			p.SetState(445)
			p.MatchFast(FortranParserT__2)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(447)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 69, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(446)
				p.Output_item_list()
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}

	case 6:
		localctx = NewCall_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 6)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(449)
			p.MatchFast(FortranParserCALL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(450)

			var _x = p.Ident()

			localctx.(*Call_statementContext).sub_name = _x
		}
		p.SetState(452)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if _la == FortranParserT__0 {
			{
				p.SetState(451)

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
			p.SetState(454)
			p.MatchFast(FortranParserRETURN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 8:
		localctx = NewUse_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 8)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(455)
			p.MatchFast(FortranParserUSE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(459)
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
				{
					p.SetState(456)
					_la = p.GetTokenStream().LA(1)

					if _la <= 0 || _la == FortranParserNL {
						p.GetErrorHandler().RecoverInline(p)
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}

			}
			p.SetState(461)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 71, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}

	case 9:
		localctx = NewImplicit_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 9)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(462)
			p.MatchFast(FortranParserIMPLICIT)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(466)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 72, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
		for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
			if _alt == 1 {
				{
					p.SetState(463)
					_la = p.GetTokenStream().LA(1)

					if _la <= 0 || _la == FortranParserNL {
						p.GetErrorHandler().RecoverInline(p)
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}

			}
			p.SetState(468)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 72, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}

	case 10:
		localctx = NewVariable_declarationContext(p, localctx)
		p.EnterOuterAlt(localctx, 10)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(469)
			_la = p.GetTokenStream().LA(1)

			if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&1148417904979476480) != 0) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}
		p.SetState(473)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 73, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
		for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
			if _alt == 1 {
				{
					p.SetState(470)
					_la = p.GetTokenStream().LA(1)

					if _la <= 0 || _la == FortranParserNL {
						p.GetErrorHandler().RecoverInline(p)
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}

			}
			p.SetState(475)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 73, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}

	case 11:
		localctx = NewIf_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 11)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(476)
			p.MatchFast(FortranParserIF)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(477)
			p.MatchFast(FortranParserT__0)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(478)

			var _x = p.expression(0)

			localctx.(*If_statementContext).condition = _x
		}
		{
			p.SetState(479)
			p.MatchFast(FortranParserT__2)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(480)
			p.MatchFast(FortranParserTHEN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(484)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == FortranParserNL {
			{
				p.SetState(481)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

			p.SetState(486)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}
		p.SetState(496)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for (int64((_la-39)) & ^0x3f) == 0 && ((int64(1)<<(_la-39))&270532561) != 0 {
			{
				p.SetState(487)
				p.Statement()
			}
			p.SetState(491)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			for _la == FortranParserNL {
				{
					p.SetState(488)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

				p.SetState(493)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

			}

			p.SetState(498)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}
		p.SetState(502)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == FortranParserELSEIF {
			{
				p.SetState(499)
				p.Elseif_clause()
			}

			p.SetState(504)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}
		p.SetState(506)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if _la == FortranParserELSE {
			{
				p.SetState(505)
				p.Else_clause()
			}

		}
		{
			p.SetState(508)
			p.End_if_statement()
		}

	case 12:
		localctx = NewIf_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 12)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(510)
			p.MatchFast(FortranParserIF)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(511)
			p.MatchFast(FortranParserT__0)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(512)

			var _x = p.expression(0)

			localctx.(*If_statementContext).condition = _x
		}
		{
			p.SetState(513)
			p.MatchFast(FortranParserT__2)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(514)
			p.Statement()
		}

	case 13:
		localctx = NewDo_loopContext(p, localctx)
		p.EnterOuterAlt(localctx, 13)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(516)
			p.Do_statement()
		}
		p.SetState(520)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == FortranParserNL {
			{
				p.SetState(517)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

			p.SetState(522)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}
		p.SetState(532)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for (int64((_la-39)) & ^0x3f) == 0 && ((int64(1)<<(_la-39))&270532561) != 0 {
			{
				p.SetState(523)
				p.Statement()
			}
			p.SetState(527)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			for _la == FortranParserNL {
				{
					p.SetState(524)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

				p.SetState(529)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

			}

			p.SetState(534)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}
		{
			p.SetState(535)
			p.End_do_loop_statement()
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

	p.EnterRule(localctx, 42, FortranParserRULE_do_statement)
	p.SetState(544)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 83, p.GetParserRuleContext()) {
	case 1:
		p.EnterOuterAlt(localctx, 1)
		{
			p.SetState(539)
			p.MatchFast(FortranParserDO)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(540)
			p.Loop_control_expression()
		}

	case 2:
		p.EnterOuterAlt(localctx, 2)
		{
			p.SetState(541)
			p.MatchFast(FortranParserDO)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(542)
			p.While_statement()
		}

	case 3:
		p.EnterOuterAlt(localctx, 3)
		{
			p.SetState(543)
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

	p.EnterRule(localctx, 44, FortranParserRULE_while_statement)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(546)
		p.MatchFast(FortranParserWHILE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(547)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(548)

		var _x = p.expression(0)

		localctx.(*While_statementContext).condition = _x
	}
	{
		p.SetState(549)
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

	p.EnterRule(localctx, 46, FortranParserRULE_loop_control_expression)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(551)
		p.Ident()
	}
	{
		p.SetState(552)
		p.MatchFast(FortranParserT__3)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(553)
		p.expression(0)
	}
	p.SetState(558)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == FortranParserT__1 {
		{
			p.SetState(554)
			p.MatchFast(FortranParserT__1)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(555)
			p.expression(0)
		}

		p.SetState(560)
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

	p.EnterRule(localctx, 48, FortranParserRULE_end_do_loop_statement)
	p.SetState(570)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(561)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(562)
				p.MatchFast(FortranParserDO)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(564)
			p.SyncParser(p)

			if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 85, p.GetParserRuleContext()) == 1 {
				{
					p.SetState(563)
					p.Ident()
				}

			} else if p.HasError() { // JIM
				goto errorExit
			}

		case FortranParserENDDO:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(566)
				p.MatchFast(FortranParserENDDO)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(568)
			p.SyncParser(p)

			if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 86, p.GetParserRuleContext()) == 1 {
				{
					p.SetState(567)
					p.Ident()
				}

			} else if p.HasError() { // JIM
				goto errorExit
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
	ELSEIF() antlr.TerminalNode
	THEN() antlr.TerminalNode
	Expression() IExpressionContext
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode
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

func (s *Elseif_clauseContext) ELSEIF() antlr.TerminalNode {
	return s.GetToken(FortranParserELSEIF, 0)
}

func (s *Elseif_clauseContext) THEN() antlr.TerminalNode {
	return s.GetToken(FortranParserTHEN, 0)
}

func (s *Elseif_clauseContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Elseif_clauseContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *Elseif_clauseContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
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

	p.EnterRule(localctx, 50, FortranParserRULE_elseif_clause)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(572)
		p.MatchFast(FortranParserELSEIF)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(573)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(574)

		var _x = p.expression(0)

		localctx.(*Elseif_clauseContext).condition = _x
	}
	{
		p.SetState(575)
		p.MatchFast(FortranParserT__2)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(576)
		p.MatchFast(FortranParserTHEN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(580)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == FortranParserNL {
		{
			p.SetState(577)
			p.MatchFast(FortranParserNL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

		p.SetState(582)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	p.SetState(592)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for (int64((_la-39)) & ^0x3f) == 0 && ((int64(1)<<(_la-39))&270532561) != 0 {
		{
			p.SetState(583)
			p.Statement()
		}
		p.SetState(587)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == FortranParserNL {
			{
				p.SetState(584)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

			p.SetState(589)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

		p.SetState(594)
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

	p.EnterRule(localctx, 52, FortranParserRULE_else_clause)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(595)
		p.MatchFast(FortranParserELSE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(599)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == FortranParserNL {
		{
			p.SetState(596)
			p.MatchFast(FortranParserNL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

		p.SetState(601)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	p.SetState(611)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for (int64((_la-39)) & ^0x3f) == 0 && ((int64(1)<<(_la-39))&270532561) != 0 {
		{
			p.SetState(602)
			p.Statement()
		}
		p.SetState(606)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == FortranParserNL {
			{
				p.SetState(603)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

			p.SetState(608)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

		p.SetState(613)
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

	p.EnterRule(localctx, 54, FortranParserRULE_end_if_statement)
	p.SetState(617)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(614)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(615)
				p.MatchFast(FortranParserIF)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case FortranParserENDIF:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(616)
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

	p.EnterRule(localctx, 56, FortranParserRULE_format_identifier)
	p.SetState(624)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserT__5:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(619)
				p.MatchFast(FortranParserT__5)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case FortranParserT__0:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(620)
				p.MatchFast(FortranParserT__0)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(621)
				p.expression(0)
			}
			{
				p.SetState(622)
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

	p.EnterRule(localctx, 58, FortranParserRULE_control_list)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(629)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-10) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&1983) != 0) {
		{
			p.SetState(626)
			_la = p.GetTokenStream().LA(1)

			if _la <= 0 || _la == FortranParserEOF || _la == FortranParserT__2 || _la == FortranParserNL {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(631)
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

	p.EnterRule(localctx, 60, FortranParserRULE_output_item_list)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(632)
		p.expression(0)
	}
	p.SetState(637)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == FortranParserT__1 {
		{
			p.SetState(633)
			p.MatchFast(FortranParserT__1)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(634)
			p.expression(0)
		}

		p.SetState(639)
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
	_startState := 62
	p.EnterRecursionRule(localctx, 62, FortranParserRULE_expression, _p)
	var _la int

	var _alt int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(653)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 98, p.GetParserRuleContext()) {
	case 1:
		localctx = NewUnary_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx

		{
			p.SetState(641)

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
			p.SetState(642)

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
			p.SetState(643)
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
			p.SetState(644)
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
			p.SetState(645)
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
			p.SetState(646)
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
			p.SetState(647)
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
			p.SetState(648)

			var _x = p.Ident()

			localctx.(*Function_callContext).func_name = _x
		}
		{
			p.SetState(649)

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
			p.SetState(651)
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
			p.SetState(652)
			p.Parenthesized_expression()
		}

	case antlr.ATNInvalidAltNumber:
		goto errorExit
	}
	p.GetParserRuleContext().SetStop(p.GetTokenStream().LT(-1))
	p.SetState(672)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 100, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			if len(p.GetParseListeners()) != 0 {
				p.TriggerExitRuleEvent()
			}
			_prevctx = localctx
			p.SetState(670)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 99, p.GetParserRuleContext()) {
			case 1:
				localctx = func() *Math_expressionContext {
					return NewMath_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Math_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(655)

				if !(p.Precpred(p.GetParserRuleContext(), 14)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 14)", ""))
					goto errorExit
				}
				{
					p.SetState(656)

					var _m = p.MatchFast(FortranParserT__6)

					localctx.(*Math_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(657)

					var _x = p.expression(14)

					localctx.(*Math_expressionContext).right = _x
				}

			case 2:
				localctx = func() *Math_expressionContext {
					return NewMath_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Math_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(658)

				if !(p.Precpred(p.GetParserRuleContext(), 12)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 12)", ""))
					goto errorExit
				}
				{
					p.SetState(659)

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
					p.SetState(660)

					var _x = p.expression(13)

					localctx.(*Math_expressionContext).right = _x
				}

			case 3:
				localctx = func() *Math_expressionContext {
					return NewMath_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Math_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(661)

				if !(p.Precpred(p.GetParserRuleContext(), 11)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 11)", ""))
					goto errorExit
				}
				{
					p.SetState(662)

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
					p.SetState(663)

					var _x = p.expression(12)

					localctx.(*Math_expressionContext).right = _x
				}

			case 4:
				localctx = func() *Relational_expressionContext {
					return NewRelational_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Relational_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(664)

				if !(p.Precpred(p.GetParserRuleContext(), 10)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 10)", ""))
					goto errorExit
				}
				{
					p.SetState(665)

					var _m = p.MatchFast(FortranParserREL_OP)

					localctx.(*Relational_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(666)

					var _x = p.expression(11)

					localctx.(*Relational_expressionContext).right = _x
				}

			case 5:
				localctx = func() *Logical_expressionContext {
					return NewLogical_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Logical_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(667)

				if !(p.Precpred(p.GetParserRuleContext(), 9)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 9)", ""))
					goto errorExit
				}
				{
					p.SetState(668)

					var _m = p.MatchFast(FortranParserLOGICAL_OP)

					localctx.(*Logical_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(669)

					var _x = p.expression(10)

					localctx.(*Logical_expressionContext).right = _x
				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

		}
		p.SetState(674)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 100, p.GetParserRuleContext())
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

	p.EnterRule(localctx, 64, FortranParserRULE_parenthesized_expression)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(675)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(676)
		p.expression(0)
	}
	{
		p.SetState(677)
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

	p.EnterRule(localctx, 66, FortranParserRULE_argument_list)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(679)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(688)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&312066) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&15) != 0) {
		{
			p.SetState(680)
			p.expression(0)
		}
		p.SetState(685)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == FortranParserT__1 {
			{
				p.SetState(681)
				p.MatchFast(FortranParserT__1)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(682)
				p.expression(0)
			}

			p.SetState(687)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	}
	{
		p.SetState(690)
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

	p.EnterRule(localctx, 68, FortranParserRULE_ident)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(692)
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
	case 31:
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
