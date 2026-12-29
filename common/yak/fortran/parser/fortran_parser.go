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
		"", "'('", "','", "')'", "'='", "'=>'", "'::'", "'*'", "'**'", "'+'",
		"'-'", "'/'", "'%'", "", "", "'.true.'", "'.false.'", "'.and.'", "'.or.'",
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
		"", "", "", "", "", "", "", "", "", "", "", "", "", "REL_OP", "LOGICAL_OP",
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
		"end_function_statement", "statement", "init_decl_item", "do_statement",
		"while_statement", "loop_control_expression", "end_do_loop_statement",
		"elseif_clause", "else_clause", "end_if_statement", "format_identifier",
		"control_list", "output_item_list", "expression", "parenthesized_expression",
		"argument_list", "ident",
	}
	staticData.PredictionContextCache = antlr.NewPredictionContextCache()
	staticData.serializedATN = []int32{
		4, 1, 75, 568, 2, 0, 7, 0, 2, 1, 7, 1, 2, 2, 7, 2, 2, 3, 7, 3, 2, 4, 7,
		4, 2, 5, 7, 5, 2, 6, 7, 6, 2, 7, 7, 7, 2, 8, 7, 8, 2, 9, 7, 9, 2, 10, 7,
		10, 2, 11, 7, 11, 2, 12, 7, 12, 2, 13, 7, 13, 2, 14, 7, 14, 2, 15, 7, 15,
		2, 16, 7, 16, 2, 17, 7, 17, 2, 18, 7, 18, 2, 19, 7, 19, 2, 20, 7, 20, 2,
		21, 7, 21, 2, 22, 7, 22, 2, 23, 7, 23, 2, 24, 7, 24, 2, 25, 7, 25, 2, 26,
		7, 26, 2, 27, 7, 27, 2, 28, 7, 28, 2, 29, 7, 29, 2, 30, 7, 30, 2, 31, 7,
		31, 2, 32, 7, 32, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0,
		1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 5, 0, 86, 8,
		0, 10, 0, 12, 0, 89, 9, 0, 1, 0, 1, 0, 1, 1, 1, 1, 5, 1, 95, 8, 1, 10,
		1, 12, 1, 98, 9, 1, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1,
		2, 1, 2, 1, 2, 1, 2, 5, 2, 112, 8, 2, 10, 2, 12, 2, 115, 9, 2, 1, 2, 1,
		2, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 1,
		3, 5, 3, 131, 8, 3, 10, 3, 12, 3, 134, 9, 3, 1, 3, 1, 3, 1, 4, 1, 4, 1,
		4, 1, 4, 1, 4, 1, 4, 5, 4, 144, 8, 4, 10, 4, 12, 4, 147, 9, 4, 1, 4, 1,
		4, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 5, 5, 157, 8, 5, 10, 5, 12, 5, 160,
		9, 5, 1, 5, 1, 5, 1, 6, 1, 6, 3, 6, 166, 8, 6, 1, 7, 1, 7, 1, 7, 1, 8,
		5, 8, 172, 8, 8, 10, 8, 12, 8, 175, 9, 8, 1, 8, 1, 8, 1, 8, 3, 8, 180,
		8, 8, 1, 9, 5, 9, 183, 8, 9, 10, 9, 12, 9, 186, 9, 9, 1, 9, 1, 9, 1, 9,
		3, 9, 191, 8, 9, 1, 9, 3, 9, 194, 8, 9, 1, 10, 1, 10, 1, 10, 3, 10, 199,
		8, 10, 1, 10, 1, 10, 1, 10, 3, 10, 204, 8, 10, 5, 10, 206, 8, 10, 10, 10,
		12, 10, 209, 9, 10, 3, 10, 211, 8, 10, 1, 10, 1, 10, 1, 11, 1, 11, 1, 11,
		1, 11, 1, 12, 1, 12, 1, 12, 1, 12, 1, 12, 1, 13, 1, 13, 1, 13, 3, 13, 227,
		8, 13, 3, 13, 229, 8, 13, 1, 13, 1, 13, 3, 13, 233, 8, 13, 3, 13, 235,
		8, 13, 1, 14, 1, 14, 1, 14, 3, 14, 240, 8, 14, 3, 14, 242, 8, 14, 1, 14,
		1, 14, 3, 14, 246, 8, 14, 3, 14, 248, 8, 14, 1, 15, 1, 15, 1, 15, 3, 15,
		253, 8, 15, 3, 15, 255, 8, 15, 1, 15, 1, 15, 3, 15, 259, 8, 15, 3, 15,
		261, 8, 15, 1, 16, 1, 16, 1, 16, 3, 16, 266, 8, 16, 3, 16, 268, 8, 16,
		1, 16, 1, 16, 3, 16, 272, 8, 16, 3, 16, 274, 8, 16, 1, 17, 1, 17, 1, 17,
		1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 3, 17, 286, 8, 17, 1,
		17, 3, 17, 289, 8, 17, 1, 17, 3, 17, 292, 8, 17, 1, 17, 1, 17, 1, 17, 1,
		17, 1, 17, 3, 17, 299, 8, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 3, 17,
		306, 8, 17, 1, 17, 1, 17, 1, 17, 3, 17, 311, 8, 17, 1, 17, 1, 17, 1, 17,
		1, 17, 5, 17, 317, 8, 17, 10, 17, 12, 17, 320, 9, 17, 1, 17, 1, 17, 5,
		17, 324, 8, 17, 10, 17, 12, 17, 327, 9, 17, 1, 17, 1, 17, 3, 17, 331, 8,
		17, 1, 17, 1, 17, 1, 17, 5, 17, 336, 8, 17, 10, 17, 12, 17, 339, 9, 17,
		1, 17, 1, 17, 5, 17, 343, 8, 17, 10, 17, 12, 17, 346, 9, 17, 1, 17, 1,
		17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 5, 17, 358,
		8, 17, 10, 17, 12, 17, 361, 9, 17, 1, 17, 5, 17, 364, 8, 17, 10, 17, 12,
		17, 367, 9, 17, 1, 17, 3, 17, 370, 8, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1,
		17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 5, 17,
		386, 8, 17, 10, 17, 12, 17, 389, 9, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1,
		17, 5, 17, 396, 8, 17, 10, 17, 12, 17, 399, 9, 17, 1, 17, 1, 17, 5, 17,
		403, 8, 17, 10, 17, 12, 17, 406, 9, 17, 3, 17, 408, 8, 17, 1, 18, 1, 18,
		1, 18, 3, 18, 413, 8, 18, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 3, 19, 420,
		8, 19, 1, 20, 1, 20, 1, 20, 1, 20, 1, 20, 1, 21, 1, 21, 1, 21, 1, 21, 1,
		21, 5, 21, 432, 8, 21, 10, 21, 12, 21, 435, 9, 21, 1, 22, 1, 22, 1, 22,
		3, 22, 440, 8, 22, 1, 22, 1, 22, 3, 22, 444, 8, 22, 3, 22, 446, 8, 22,
		1, 23, 1, 23, 1, 23, 3, 23, 451, 8, 23, 1, 23, 1, 23, 1, 23, 1, 23, 1,
		23, 1, 23, 1, 23, 1, 23, 1, 23, 5, 23, 462, 8, 23, 10, 23, 12, 23, 465,
		9, 23, 1, 24, 1, 24, 1, 24, 1, 24, 1, 24, 1, 24, 5, 24, 473, 8, 24, 10,
		24, 12, 24, 476, 9, 24, 1, 25, 1, 25, 1, 25, 3, 25, 481, 8, 25, 1, 26,
		1, 26, 1, 26, 1, 26, 1, 26, 3, 26, 488, 8, 26, 1, 27, 5, 27, 491, 8, 27,
		10, 27, 12, 27, 494, 9, 27, 1, 28, 1, 28, 1, 28, 5, 28, 499, 8, 28, 10,
		28, 12, 28, 502, 9, 28, 1, 29, 1, 29, 1, 29, 1, 29, 1, 29, 1, 29, 1, 29,
		1, 29, 1, 29, 1, 29, 1, 29, 1, 29, 1, 29, 3, 29, 517, 8, 29, 1, 29, 1,
		29, 1, 29, 1, 29, 1, 29, 1, 29, 1, 29, 1, 29, 1, 29, 1, 29, 1, 29, 1, 29,
		1, 29, 1, 29, 1, 29, 5, 29, 534, 8, 29, 10, 29, 12, 29, 537, 9, 29, 1,
		30, 1, 30, 1, 30, 1, 30, 1, 31, 1, 31, 1, 31, 1, 31, 3, 31, 547, 8, 31,
		1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 3, 31, 554, 8, 31, 1, 31, 5, 31, 557,
		8, 31, 10, 31, 12, 31, 560, 9, 31, 3, 31, 562, 8, 31, 1, 31, 1, 31, 1,
		32, 1, 32, 1, 32, 4, 359, 387, 463, 474, 1, 58, 33, 0, 2, 4, 6, 8, 10,
		12, 14, 16, 18, 20, 22, 24, 26, 28, 30, 32, 34, 36, 38, 40, 42, 44, 46,
		48, 50, 52, 54, 56, 58, 60, 62, 64, 0, 12, 1, 0, 33, 37, 1, 0, 71, 71,
		1, 0, 62, 64, 2, 0, 53, 57, 62, 64, 1, 0, 53, 57, 1, 0, 53, 60, 2, 0, 58,
		58, 68, 68, 2, 0, 33, 37, 71, 71, 2, 1, 3, 3, 71, 71, 2, 0, 9, 10, 19,
		19, 2, 0, 7, 7, 11, 12, 1, 0, 9, 10, 648, 0, 87, 1, 0, 0, 0, 2, 92, 1,
		0, 0, 0, 4, 99, 1, 0, 0, 0, 6, 118, 1, 0, 0, 0, 8, 137, 1, 0, 0, 0, 10,
		150, 1, 0, 0, 0, 12, 163, 1, 0, 0, 0, 14, 167, 1, 0, 0, 0, 16, 173, 1,
		0, 0, 0, 18, 184, 1, 0, 0, 0, 20, 195, 1, 0, 0, 0, 22, 214, 1, 0, 0, 0,
		24, 218, 1, 0, 0, 0, 26, 234, 1, 0, 0, 0, 28, 247, 1, 0, 0, 0, 30, 260,
		1, 0, 0, 0, 32, 273, 1, 0, 0, 0, 34, 407, 1, 0, 0, 0, 36, 409, 1, 0, 0,
		0, 38, 419, 1, 0, 0, 0, 40, 421, 1, 0, 0, 0, 42, 426, 1, 0, 0, 0, 44, 445,
		1, 0, 0, 0, 46, 450, 1, 0, 0, 0, 48, 466, 1, 0, 0, 0, 50, 480, 1, 0, 0,
		0, 52, 487, 1, 0, 0, 0, 54, 492, 1, 0, 0, 0, 56, 495, 1, 0, 0, 0, 58, 516,
		1, 0, 0, 0, 60, 538, 1, 0, 0, 0, 62, 542, 1, 0, 0, 0, 64, 565, 1, 0, 0,
		0, 66, 86, 5, 71, 0, 0, 67, 68, 3, 4, 2, 0, 68, 69, 5, 71, 0, 0, 69, 86,
		1, 0, 0, 0, 70, 71, 3, 6, 3, 0, 71, 72, 5, 71, 0, 0, 72, 86, 1, 0, 0, 0,
		73, 74, 3, 8, 4, 0, 74, 75, 5, 71, 0, 0, 75, 86, 1, 0, 0, 0, 76, 77, 3,
		10, 5, 0, 77, 78, 5, 71, 0, 0, 78, 86, 1, 0, 0, 0, 79, 80, 3, 34, 17, 0,
		80, 81, 5, 71, 0, 0, 81, 86, 1, 0, 0, 0, 82, 83, 3, 2, 1, 0, 83, 84, 5,
		71, 0, 0, 84, 86, 1, 0, 0, 0, 85, 66, 1, 0, 0, 0, 85, 67, 1, 0, 0, 0, 85,
		70, 1, 0, 0, 0, 85, 73, 1, 0, 0, 0, 85, 76, 1, 0, 0, 0, 85, 79, 1, 0, 0,
		0, 85, 82, 1, 0, 0, 0, 86, 89, 1, 0, 0, 0, 87, 85, 1, 0, 0, 0, 87, 88,
		1, 0, 0, 0, 88, 90, 1, 0, 0, 0, 89, 87, 1, 0, 0, 0, 90, 91, 5, 0, 0, 1,
		91, 1, 1, 0, 0, 0, 92, 96, 7, 0, 0, 0, 93, 95, 8, 1, 0, 0, 94, 93, 1, 0,
		0, 0, 95, 98, 1, 0, 0, 0, 96, 94, 1, 0, 0, 0, 96, 97, 1, 0, 0, 0, 97, 3,
		1, 0, 0, 0, 98, 96, 1, 0, 0, 0, 99, 100, 3, 12, 6, 0, 100, 113, 5, 71,
		0, 0, 101, 112, 5, 71, 0, 0, 102, 103, 3, 8, 4, 0, 103, 104, 5, 71, 0,
		0, 104, 112, 1, 0, 0, 0, 105, 106, 3, 10, 5, 0, 106, 107, 5, 71, 0, 0,
		107, 112, 1, 0, 0, 0, 108, 109, 3, 34, 17, 0, 109, 110, 5, 71, 0, 0, 110,
		112, 1, 0, 0, 0, 111, 101, 1, 0, 0, 0, 111, 102, 1, 0, 0, 0, 111, 105,
		1, 0, 0, 0, 111, 108, 1, 0, 0, 0, 112, 115, 1, 0, 0, 0, 113, 111, 1, 0,
		0, 0, 113, 114, 1, 0, 0, 0, 114, 116, 1, 0, 0, 0, 115, 113, 1, 0, 0, 0,
		116, 117, 3, 26, 13, 0, 117, 5, 1, 0, 0, 0, 118, 119, 3, 14, 7, 0, 119,
		132, 5, 71, 0, 0, 120, 131, 5, 71, 0, 0, 121, 122, 3, 8, 4, 0, 122, 123,
		5, 71, 0, 0, 123, 131, 1, 0, 0, 0, 124, 125, 3, 10, 5, 0, 125, 126, 5,
		71, 0, 0, 126, 131, 1, 0, 0, 0, 127, 128, 3, 34, 17, 0, 128, 129, 5, 71,
		0, 0, 129, 131, 1, 0, 0, 0, 130, 120, 1, 0, 0, 0, 130, 121, 1, 0, 0, 0,
		130, 124, 1, 0, 0, 0, 130, 127, 1, 0, 0, 0, 131, 134, 1, 0, 0, 0, 132,
		130, 1, 0, 0, 0, 132, 133, 1, 0, 0, 0, 133, 135, 1, 0, 0, 0, 134, 132,
		1, 0, 0, 0, 135, 136, 3, 28, 14, 0, 136, 7, 1, 0, 0, 0, 137, 138, 3, 16,
		8, 0, 138, 145, 5, 71, 0, 0, 139, 144, 5, 71, 0, 0, 140, 141, 3, 34, 17,
		0, 141, 142, 5, 71, 0, 0, 142, 144, 1, 0, 0, 0, 143, 139, 1, 0, 0, 0, 143,
		140, 1, 0, 0, 0, 144, 147, 1, 0, 0, 0, 145, 143, 1, 0, 0, 0, 145, 146,
		1, 0, 0, 0, 146, 148, 1, 0, 0, 0, 147, 145, 1, 0, 0, 0, 148, 149, 3, 30,
		15, 0, 149, 9, 1, 0, 0, 0, 150, 151, 3, 18, 9, 0, 151, 158, 5, 71, 0, 0,
		152, 157, 5, 71, 0, 0, 153, 154, 3, 34, 17, 0, 154, 155, 5, 71, 0, 0, 155,
		157, 1, 0, 0, 0, 156, 152, 1, 0, 0, 0, 156, 153, 1, 0, 0, 0, 157, 160,
		1, 0, 0, 0, 158, 156, 1, 0, 0, 0, 158, 159, 1, 0, 0, 0, 159, 161, 1, 0,
		0, 0, 160, 158, 1, 0, 0, 0, 161, 162, 3, 32, 16, 0, 162, 11, 1, 0, 0, 0,
		163, 165, 5, 28, 0, 0, 164, 166, 3, 64, 32, 0, 165, 164, 1, 0, 0, 0, 165,
		166, 1, 0, 0, 0, 166, 13, 1, 0, 0, 0, 167, 168, 5, 29, 0, 0, 168, 169,
		3, 64, 32, 0, 169, 15, 1, 0, 0, 0, 170, 172, 7, 2, 0, 0, 171, 170, 1, 0,
		0, 0, 172, 175, 1, 0, 0, 0, 173, 171, 1, 0, 0, 0, 173, 174, 1, 0, 0, 0,
		174, 176, 1, 0, 0, 0, 175, 173, 1, 0, 0, 0, 176, 177, 5, 30, 0, 0, 177,
		179, 3, 64, 32, 0, 178, 180, 3, 20, 10, 0, 179, 178, 1, 0, 0, 0, 179, 180,
		1, 0, 0, 0, 180, 17, 1, 0, 0, 0, 181, 183, 7, 3, 0, 0, 182, 181, 1, 0,
		0, 0, 183, 186, 1, 0, 0, 0, 184, 182, 1, 0, 0, 0, 184, 185, 1, 0, 0, 0,
		185, 187, 1, 0, 0, 0, 186, 184, 1, 0, 0, 0, 187, 188, 5, 31, 0, 0, 188,
		190, 3, 64, 32, 0, 189, 191, 3, 20, 10, 0, 190, 189, 1, 0, 0, 0, 190, 191,
		1, 0, 0, 0, 191, 193, 1, 0, 0, 0, 192, 194, 3, 24, 12, 0, 193, 192, 1,
		0, 0, 0, 193, 194, 1, 0, 0, 0, 194, 19, 1, 0, 0, 0, 195, 210, 5, 1, 0,
		0, 196, 199, 3, 22, 11, 0, 197, 199, 3, 64, 32, 0, 198, 196, 1, 0, 0, 0,
		198, 197, 1, 0, 0, 0, 199, 207, 1, 0, 0, 0, 200, 203, 5, 2, 0, 0, 201,
		204, 3, 22, 11, 0, 202, 204, 3, 64, 32, 0, 203, 201, 1, 0, 0, 0, 203, 202,
		1, 0, 0, 0, 204, 206, 1, 0, 0, 0, 205, 200, 1, 0, 0, 0, 206, 209, 1, 0,
		0, 0, 207, 205, 1, 0, 0, 0, 207, 208, 1, 0, 0, 0, 208, 211, 1, 0, 0, 0,
		209, 207, 1, 0, 0, 0, 210, 198, 1, 0, 0, 0, 210, 211, 1, 0, 0, 0, 211,
		212, 1, 0, 0, 0, 212, 213, 5, 3, 0, 0, 213, 21, 1, 0, 0, 0, 214, 215, 3,
		64, 32, 0, 215, 216, 5, 4, 0, 0, 216, 217, 3, 58, 29, 0, 217, 23, 1, 0,
		0, 0, 218, 219, 5, 61, 0, 0, 219, 220, 5, 1, 0, 0, 220, 221, 3, 64, 32,
		0, 221, 222, 5, 3, 0, 0, 222, 25, 1, 0, 0, 0, 223, 228, 5, 33, 0, 0, 224,
		226, 5, 28, 0, 0, 225, 227, 3, 64, 32, 0, 226, 225, 1, 0, 0, 0, 226, 227,
		1, 0, 0, 0, 227, 229, 1, 0, 0, 0, 228, 224, 1, 0, 0, 0, 228, 229, 1, 0,
		0, 0, 229, 235, 1, 0, 0, 0, 230, 232, 5, 34, 0, 0, 231, 233, 3, 64, 32,
		0, 232, 231, 1, 0, 0, 0, 232, 233, 1, 0, 0, 0, 233, 235, 1, 0, 0, 0, 234,
		223, 1, 0, 0, 0, 234, 230, 1, 0, 0, 0, 235, 27, 1, 0, 0, 0, 236, 241, 5,
		33, 0, 0, 237, 239, 5, 29, 0, 0, 238, 240, 3, 64, 32, 0, 239, 238, 1, 0,
		0, 0, 239, 240, 1, 0, 0, 0, 240, 242, 1, 0, 0, 0, 241, 237, 1, 0, 0, 0,
		241, 242, 1, 0, 0, 0, 242, 248, 1, 0, 0, 0, 243, 245, 5, 35, 0, 0, 244,
		246, 3, 64, 32, 0, 245, 244, 1, 0, 0, 0, 245, 246, 1, 0, 0, 0, 246, 248,
		1, 0, 0, 0, 247, 236, 1, 0, 0, 0, 247, 243, 1, 0, 0, 0, 248, 29, 1, 0,
		0, 0, 249, 254, 5, 33, 0, 0, 250, 252, 5, 30, 0, 0, 251, 253, 3, 64, 32,
		0, 252, 251, 1, 0, 0, 0, 252, 253, 1, 0, 0, 0, 253, 255, 1, 0, 0, 0, 254,
		250, 1, 0, 0, 0, 254, 255, 1, 0, 0, 0, 255, 261, 1, 0, 0, 0, 256, 258,
		5, 36, 0, 0, 257, 259, 3, 64, 32, 0, 258, 257, 1, 0, 0, 0, 258, 259, 1,
		0, 0, 0, 259, 261, 1, 0, 0, 0, 260, 249, 1, 0, 0, 0, 260, 256, 1, 0, 0,
		0, 261, 31, 1, 0, 0, 0, 262, 267, 5, 33, 0, 0, 263, 265, 5, 31, 0, 0, 264,
		266, 3, 64, 32, 0, 265, 264, 1, 0, 0, 0, 265, 266, 1, 0, 0, 0, 266, 268,
		1, 0, 0, 0, 267, 263, 1, 0, 0, 0, 267, 268, 1, 0, 0, 0, 268, 274, 1, 0,
		0, 0, 269, 271, 5, 37, 0, 0, 270, 272, 3, 64, 32, 0, 271, 270, 1, 0, 0,
		0, 271, 272, 1, 0, 0, 0, 272, 274, 1, 0, 0, 0, 273, 262, 1, 0, 0, 0, 273,
		269, 1, 0, 0, 0, 274, 33, 1, 0, 0, 0, 275, 276, 3, 64, 32, 0, 276, 277,
		5, 4, 0, 0, 277, 278, 3, 58, 29, 0, 278, 408, 1, 0, 0, 0, 279, 280, 3,
		64, 32, 0, 280, 281, 5, 5, 0, 0, 281, 282, 3, 58, 29, 0, 282, 408, 1, 0,
		0, 0, 283, 285, 5, 46, 0, 0, 284, 286, 3, 52, 26, 0, 285, 284, 1, 0, 0,
		0, 285, 286, 1, 0, 0, 0, 286, 291, 1, 0, 0, 0, 287, 289, 5, 2, 0, 0, 288,
		287, 1, 0, 0, 0, 288, 289, 1, 0, 0, 0, 289, 290, 1, 0, 0, 0, 290, 292,
		3, 56, 28, 0, 291, 288, 1, 0, 0, 0, 291, 292, 1, 0, 0, 0, 292, 408, 1,
		0, 0, 0, 293, 294, 5, 47, 0, 0, 294, 295, 5, 1, 0, 0, 295, 296, 3, 54,
		27, 0, 296, 298, 5, 3, 0, 0, 297, 299, 3, 56, 28, 0, 298, 297, 1, 0, 0,
		0, 298, 299, 1, 0, 0, 0, 299, 408, 1, 0, 0, 0, 300, 301, 5, 48, 0, 0, 301,
		302, 5, 1, 0, 0, 302, 303, 3, 54, 27, 0, 303, 305, 5, 3, 0, 0, 304, 306,
		3, 56, 28, 0, 305, 304, 1, 0, 0, 0, 305, 306, 1, 0, 0, 0, 306, 408, 1,
		0, 0, 0, 307, 308, 5, 49, 0, 0, 308, 310, 3, 64, 32, 0, 309, 311, 3, 62,
		31, 0, 310, 309, 1, 0, 0, 0, 310, 311, 1, 0, 0, 0, 311, 408, 1, 0, 0, 0,
		312, 408, 5, 50, 0, 0, 313, 408, 5, 32, 0, 0, 314, 318, 5, 51, 0, 0, 315,
		317, 8, 1, 0, 0, 316, 315, 1, 0, 0, 0, 317, 320, 1, 0, 0, 0, 318, 316,
		1, 0, 0, 0, 318, 319, 1, 0, 0, 0, 319, 408, 1, 0, 0, 0, 320, 318, 1, 0,
		0, 0, 321, 325, 5, 52, 0, 0, 322, 324, 8, 1, 0, 0, 323, 322, 1, 0, 0, 0,
		324, 327, 1, 0, 0, 0, 325, 323, 1, 0, 0, 0, 325, 326, 1, 0, 0, 0, 326,
		408, 1, 0, 0, 0, 327, 325, 1, 0, 0, 0, 328, 330, 7, 4, 0, 0, 329, 331,
		5, 6, 0, 0, 330, 329, 1, 0, 0, 0, 330, 331, 1, 0, 0, 0, 331, 332, 1, 0,
		0, 0, 332, 337, 3, 36, 18, 0, 333, 334, 5, 2, 0, 0, 334, 336, 3, 36, 18,
		0, 335, 333, 1, 0, 0, 0, 336, 339, 1, 0, 0, 0, 337, 335, 1, 0, 0, 0, 337,
		338, 1, 0, 0, 0, 338, 408, 1, 0, 0, 0, 339, 337, 1, 0, 0, 0, 340, 344,
		7, 5, 0, 0, 341, 343, 8, 1, 0, 0, 342, 341, 1, 0, 0, 0, 343, 346, 1, 0,
		0, 0, 344, 342, 1, 0, 0, 0, 344, 345, 1, 0, 0, 0, 345, 408, 1, 0, 0, 0,
		346, 344, 1, 0, 0, 0, 347, 348, 5, 40, 0, 0, 348, 349, 5, 1, 0, 0, 349,
		350, 3, 58, 29, 0, 350, 351, 5, 3, 0, 0, 351, 352, 5, 41, 0, 0, 352, 359,
		5, 71, 0, 0, 353, 358, 5, 71, 0, 0, 354, 355, 3, 34, 17, 0, 355, 356, 5,
		71, 0, 0, 356, 358, 1, 0, 0, 0, 357, 353, 1, 0, 0, 0, 357, 354, 1, 0, 0,
		0, 358, 361, 1, 0, 0, 0, 359, 360, 1, 0, 0, 0, 359, 357, 1, 0, 0, 0, 360,
		365, 1, 0, 0, 0, 361, 359, 1, 0, 0, 0, 362, 364, 3, 46, 23, 0, 363, 362,
		1, 0, 0, 0, 364, 367, 1, 0, 0, 0, 365, 363, 1, 0, 0, 0, 365, 366, 1, 0,
		0, 0, 366, 369, 1, 0, 0, 0, 367, 365, 1, 0, 0, 0, 368, 370, 3, 48, 24,
		0, 369, 368, 1, 0, 0, 0, 369, 370, 1, 0, 0, 0, 370, 371, 1, 0, 0, 0, 371,
		372, 3, 50, 25, 0, 372, 408, 1, 0, 0, 0, 373, 374, 5, 40, 0, 0, 374, 375,
		5, 1, 0, 0, 375, 376, 3, 58, 29, 0, 376, 377, 5, 3, 0, 0, 377, 378, 3,
		34, 17, 0, 378, 408, 1, 0, 0, 0, 379, 380, 3, 38, 19, 0, 380, 387, 5, 71,
		0, 0, 381, 386, 5, 71, 0, 0, 382, 383, 3, 34, 17, 0, 383, 384, 5, 71, 0,
		0, 384, 386, 1, 0, 0, 0, 385, 381, 1, 0, 0, 0, 385, 382, 1, 0, 0, 0, 386,
		389, 1, 0, 0, 0, 387, 388, 1, 0, 0, 0, 387, 385, 1, 0, 0, 0, 388, 390,
		1, 0, 0, 0, 389, 387, 1, 0, 0, 0, 390, 391, 3, 44, 22, 0, 391, 408, 1,
		0, 0, 0, 392, 393, 5, 33, 0, 0, 393, 397, 7, 6, 0, 0, 394, 396, 8, 1, 0,
		0, 395, 394, 1, 0, 0, 0, 396, 399, 1, 0, 0, 0, 397, 395, 1, 0, 0, 0, 397,
		398, 1, 0, 0, 0, 398, 408, 1, 0, 0, 0, 399, 397, 1, 0, 0, 0, 400, 404,
		8, 7, 0, 0, 401, 403, 8, 1, 0, 0, 402, 401, 1, 0, 0, 0, 403, 406, 1, 0,
		0, 0, 404, 402, 1, 0, 0, 0, 404, 405, 1, 0, 0, 0, 405, 408, 1, 0, 0, 0,
		406, 404, 1, 0, 0, 0, 407, 275, 1, 0, 0, 0, 407, 279, 1, 0, 0, 0, 407,
		283, 1, 0, 0, 0, 407, 293, 1, 0, 0, 0, 407, 300, 1, 0, 0, 0, 407, 307,
		1, 0, 0, 0, 407, 312, 1, 0, 0, 0, 407, 313, 1, 0, 0, 0, 407, 314, 1, 0,
		0, 0, 407, 321, 1, 0, 0, 0, 407, 328, 1, 0, 0, 0, 407, 340, 1, 0, 0, 0,
		407, 347, 1, 0, 0, 0, 407, 373, 1, 0, 0, 0, 407, 379, 1, 0, 0, 0, 407,
		392, 1, 0, 0, 0, 407, 400, 1, 0, 0, 0, 408, 35, 1, 0, 0, 0, 409, 412, 3,
		64, 32, 0, 410, 411, 5, 4, 0, 0, 411, 413, 3, 58, 29, 0, 412, 410, 1, 0,
		0, 0, 412, 413, 1, 0, 0, 0, 413, 37, 1, 0, 0, 0, 414, 415, 5, 44, 0, 0,
		415, 420, 3, 42, 21, 0, 416, 417, 5, 44, 0, 0, 417, 420, 3, 40, 20, 0,
		418, 420, 5, 44, 0, 0, 419, 414, 1, 0, 0, 0, 419, 416, 1, 0, 0, 0, 419,
		418, 1, 0, 0, 0, 420, 39, 1, 0, 0, 0, 421, 422, 5, 45, 0, 0, 422, 423,
		5, 1, 0, 0, 423, 424, 3, 58, 29, 0, 424, 425, 5, 3, 0, 0, 425, 41, 1, 0,
		0, 0, 426, 427, 3, 64, 32, 0, 427, 428, 5, 4, 0, 0, 428, 433, 3, 58, 29,
		0, 429, 430, 5, 2, 0, 0, 430, 432, 3, 58, 29, 0, 431, 429, 1, 0, 0, 0,
		432, 435, 1, 0, 0, 0, 433, 431, 1, 0, 0, 0, 433, 434, 1, 0, 0, 0, 434,
		43, 1, 0, 0, 0, 435, 433, 1, 0, 0, 0, 436, 437, 5, 33, 0, 0, 437, 439,
		5, 44, 0, 0, 438, 440, 3, 64, 32, 0, 439, 438, 1, 0, 0, 0, 439, 440, 1,
		0, 0, 0, 440, 446, 1, 0, 0, 0, 441, 443, 5, 39, 0, 0, 442, 444, 3, 64,
		32, 0, 443, 442, 1, 0, 0, 0, 443, 444, 1, 0, 0, 0, 444, 446, 1, 0, 0, 0,
		445, 436, 1, 0, 0, 0, 445, 441, 1, 0, 0, 0, 446, 45, 1, 0, 0, 0, 447, 451,
		5, 42, 0, 0, 448, 449, 5, 43, 0, 0, 449, 451, 5, 40, 0, 0, 450, 447, 1,
		0, 0, 0, 450, 448, 1, 0, 0, 0, 451, 452, 1, 0, 0, 0, 452, 453, 5, 1, 0,
		0, 453, 454, 3, 58, 29, 0, 454, 455, 5, 3, 0, 0, 455, 456, 5, 41, 0, 0,
		456, 463, 5, 71, 0, 0, 457, 462, 5, 71, 0, 0, 458, 459, 3, 34, 17, 0, 459,
		460, 5, 71, 0, 0, 460, 462, 1, 0, 0, 0, 461, 457, 1, 0, 0, 0, 461, 458,
		1, 0, 0, 0, 462, 465, 1, 0, 0, 0, 463, 464, 1, 0, 0, 0, 463, 461, 1, 0,
		0, 0, 464, 47, 1, 0, 0, 0, 465, 463, 1, 0, 0, 0, 466, 467, 5, 43, 0, 0,
		467, 474, 5, 71, 0, 0, 468, 473, 5, 71, 0, 0, 469, 470, 3, 34, 17, 0, 470,
		471, 5, 71, 0, 0, 471, 473, 1, 0, 0, 0, 472, 468, 1, 0, 0, 0, 472, 469,
		1, 0, 0, 0, 473, 476, 1, 0, 0, 0, 474, 475, 1, 0, 0, 0, 474, 472, 1, 0,
		0, 0, 475, 49, 1, 0, 0, 0, 476, 474, 1, 0, 0, 0, 477, 478, 5, 33, 0, 0,
		478, 481, 5, 40, 0, 0, 479, 481, 5, 38, 0, 0, 480, 477, 1, 0, 0, 0, 480,
		479, 1, 0, 0, 0, 481, 51, 1, 0, 0, 0, 482, 488, 5, 7, 0, 0, 483, 484, 5,
		1, 0, 0, 484, 485, 3, 58, 29, 0, 485, 486, 5, 3, 0, 0, 486, 488, 1, 0,
		0, 0, 487, 482, 1, 0, 0, 0, 487, 483, 1, 0, 0, 0, 488, 53, 1, 0, 0, 0,
		489, 491, 8, 8, 0, 0, 490, 489, 1, 0, 0, 0, 491, 494, 1, 0, 0, 0, 492,
		490, 1, 0, 0, 0, 492, 493, 1, 0, 0, 0, 493, 55, 1, 0, 0, 0, 494, 492, 1,
		0, 0, 0, 495, 500, 3, 58, 29, 0, 496, 497, 5, 2, 0, 0, 497, 499, 3, 58,
		29, 0, 498, 496, 1, 0, 0, 0, 499, 502, 1, 0, 0, 0, 500, 498, 1, 0, 0, 0,
		500, 501, 1, 0, 0, 0, 501, 57, 1, 0, 0, 0, 502, 500, 1, 0, 0, 0, 503, 504,
		6, 29, -1, 0, 504, 505, 7, 9, 0, 0, 505, 517, 3, 58, 29, 13, 506, 517,
		5, 66, 0, 0, 507, 517, 5, 65, 0, 0, 508, 517, 5, 67, 0, 0, 509, 517, 5,
		15, 0, 0, 510, 517, 5, 16, 0, 0, 511, 512, 3, 64, 32, 0, 512, 513, 3, 62,
		31, 0, 513, 517, 1, 0, 0, 0, 514, 517, 5, 68, 0, 0, 515, 517, 3, 60, 30,
		0, 516, 503, 1, 0, 0, 0, 516, 506, 1, 0, 0, 0, 516, 507, 1, 0, 0, 0, 516,
		508, 1, 0, 0, 0, 516, 509, 1, 0, 0, 0, 516, 510, 1, 0, 0, 0, 516, 511,
		1, 0, 0, 0, 516, 514, 1, 0, 0, 0, 516, 515, 1, 0, 0, 0, 517, 535, 1, 0,
		0, 0, 518, 519, 10, 14, 0, 0, 519, 520, 5, 8, 0, 0, 520, 534, 3, 58, 29,
		14, 521, 522, 10, 12, 0, 0, 522, 523, 7, 10, 0, 0, 523, 534, 3, 58, 29,
		13, 524, 525, 10, 11, 0, 0, 525, 526, 7, 11, 0, 0, 526, 534, 3, 58, 29,
		12, 527, 528, 10, 10, 0, 0, 528, 529, 5, 13, 0, 0, 529, 534, 3, 58, 29,
		11, 530, 531, 10, 9, 0, 0, 531, 532, 5, 14, 0, 0, 532, 534, 3, 58, 29,
		10, 533, 518, 1, 0, 0, 0, 533, 521, 1, 0, 0, 0, 533, 524, 1, 0, 0, 0, 533,
		527, 1, 0, 0, 0, 533, 530, 1, 0, 0, 0, 534, 537, 1, 0, 0, 0, 535, 533,
		1, 0, 0, 0, 535, 536, 1, 0, 0, 0, 536, 59, 1, 0, 0, 0, 537, 535, 1, 0,
		0, 0, 538, 539, 5, 1, 0, 0, 539, 540, 3, 58, 29, 0, 540, 541, 5, 3, 0,
		0, 541, 61, 1, 0, 0, 0, 542, 561, 5, 1, 0, 0, 543, 544, 3, 64, 32, 0, 544,
		545, 5, 4, 0, 0, 545, 547, 1, 0, 0, 0, 546, 543, 1, 0, 0, 0, 546, 547,
		1, 0, 0, 0, 547, 548, 1, 0, 0, 0, 548, 558, 3, 58, 29, 0, 549, 553, 5,
		2, 0, 0, 550, 551, 3, 64, 32, 0, 551, 552, 5, 4, 0, 0, 552, 554, 1, 0,
		0, 0, 553, 550, 1, 0, 0, 0, 553, 554, 1, 0, 0, 0, 554, 555, 1, 0, 0, 0,
		555, 557, 3, 58, 29, 0, 556, 549, 1, 0, 0, 0, 557, 560, 1, 0, 0, 0, 558,
		556, 1, 0, 0, 0, 558, 559, 1, 0, 0, 0, 559, 562, 1, 0, 0, 0, 560, 558,
		1, 0, 0, 0, 561, 546, 1, 0, 0, 0, 561, 562, 1, 0, 0, 0, 562, 563, 1, 0,
		0, 0, 563, 564, 5, 3, 0, 0, 564, 63, 1, 0, 0, 0, 565, 566, 5, 68, 0, 0,
		566, 65, 1, 0, 0, 0, 79, 85, 87, 96, 111, 113, 130, 132, 143, 145, 156,
		158, 165, 173, 179, 184, 190, 193, 198, 203, 207, 210, 226, 228, 232, 234,
		239, 241, 245, 247, 252, 254, 258, 260, 265, 267, 271, 273, 285, 288, 291,
		298, 305, 310, 318, 325, 330, 337, 344, 357, 359, 365, 369, 385, 387, 397,
		404, 407, 412, 419, 433, 439, 443, 445, 450, 461, 463, 472, 474, 480, 487,
		492, 500, 516, 533, 535, 546, 553, 558, 561,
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
	FortranParserT__11          = 12
	FortranParserREL_OP         = 13
	FortranParserLOGICAL_OP     = 14
	FortranParserDOT_TRUE       = 15
	FortranParserDOT_FALSE      = 16
	FortranParserDOT_AND        = 17
	FortranParserDOT_OR         = 18
	FortranParserDOT_NOT        = 19
	FortranParserDOT_EQV        = 20
	FortranParserDOT_NEQV       = 21
	FortranParserDOT_EQ         = 22
	FortranParserDOT_NE         = 23
	FortranParserDOT_LT         = 24
	FortranParserDOT_LE         = 25
	FortranParserDOT_GT         = 26
	FortranParserDOT_GE         = 27
	FortranParserPROGRAM        = 28
	FortranParserMODULE         = 29
	FortranParserSUBROUTINE     = 30
	FortranParserFUNCTION       = 31
	FortranParserCONTAINS       = 32
	FortranParserEND            = 33
	FortranParserENDPROGRAM     = 34
	FortranParserENDMODULE      = 35
	FortranParserENDSUBROUTINE  = 36
	FortranParserENDFUNCTION    = 37
	FortranParserENDIF          = 38
	FortranParserENDDO          = 39
	FortranParserIF             = 40
	FortranParserTHEN           = 41
	FortranParserELSEIF         = 42
	FortranParserELSE           = 43
	FortranParserDO             = 44
	FortranParserWHILE          = 45
	FortranParserPRINT          = 46
	FortranParserWRITE          = 47
	FortranParserREAD           = 48
	FortranParserCALL           = 49
	FortranParserRETURN         = 50
	FortranParserUSE            = 51
	FortranParserIMPLICIT       = 52
	FortranParserINTEGER        = 53
	FortranParserREAL           = 54
	FortranParserLOGICAL        = 55
	FortranParserCHARACTER      = 56
	FortranParserDOUBLE         = 57
	FortranParserTYPE           = 58
	FortranParserCLASS          = 59
	FortranParserPROCEDURE      = 60
	FortranParserRESULT         = 61
	FortranParserRECURSIVE      = 62
	FortranParserPURE           = 63
	FortranParserELEMENTAL      = 64
	FortranParserREAL_LITERAL   = 65
	FortranParserINT_LITERAL    = 66
	FortranParserSTRING_LITERAL = 67
	FortranParserID             = 68
	FortranParserCOMMENT        = 69
	FortranParserWS             = 70
	FortranParserNL             = 71
	FortranParserLINE_CONT      = 72
	FortranParserLEAD_CONT      = 73
	FortranParserOTHER          = 74
	FortranParserSEMI           = 75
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
	FortranParserRULE_init_decl_item           = 18
	FortranParserRULE_do_statement             = 19
	FortranParserRULE_while_statement          = 20
	FortranParserRULE_loop_control_expression  = 21
	FortranParserRULE_end_do_loop_statement    = 22
	FortranParserRULE_elseif_clause            = 23
	FortranParserRULE_else_clause              = 24
	FortranParserRULE_end_if_statement         = 25
	FortranParserRULE_format_identifier        = 26
	FortranParserRULE_control_list             = 27
	FortranParserRULE_output_item_list         = 28
	FortranParserRULE_expression               = 29
	FortranParserRULE_parenthesized_expression = 30
	FortranParserRULE_argument_list            = 31
	FortranParserRULE_ident                    = 32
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
	p.SetState(87)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&4095) != 0) {
		p.SetState(85)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}

		switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 0, p.GetParserRuleContext()) {
		case 1:
			{
				p.SetState(66)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 2:
			{
				p.SetState(67)
				p.Program()
			}
			{
				p.SetState(68)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 3:
			{
				p.SetState(70)
				p.Module()
			}
			{
				p.SetState(71)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 4:
			{
				p.SetState(73)
				p.Subroutine()
			}
			{
				p.SetState(74)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 5:
			{
				p.SetState(76)
				p.Function()
			}
			{
				p.SetState(77)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 6:
			{
				p.SetState(79)
				p.Statement()
			}
			{
				p.SetState(80)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 7:
			{
				p.SetState(82)
				p.Unmatched_end()
			}
			{
				p.SetState(83)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case antlr.ATNInvalidAltNumber:
			goto errorExit
		}

		p.SetState(89)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(90)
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
		p.SetState(92)
		_la = p.GetTokenStream().LA(1)

		if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&266287972352) != 0) {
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

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&3967) != 0) {
		{
			p.SetState(93)
			_la = p.GetTokenStream().LA(1)

			if _la <= 0 || _la == FortranParserNL {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(98)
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
		p.SetState(99)
		p.Program_statement()
	}
	{
		p.SetState(100)
		p.MatchFast(FortranParserNL)
		if p.HasError() {
			// Recognition error - abort rule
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
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			p.SetState(111)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 3, p.GetParserRuleContext()) {
			case 1:
				{
					p.SetState(101)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 2:
				{
					p.SetState(102)
					p.Subroutine()
				}
				{
					p.SetState(103)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 3:
				{
					p.SetState(105)
					p.Function()
				}
				{
					p.SetState(106)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 4:
				{
					p.SetState(108)
					p.Statement()
				}
				{
					p.SetState(109)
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
		p.SetState(115)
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
		p.SetState(116)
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
		p.SetState(118)
		p.Module_statement()
	}
	{
		p.SetState(119)
		p.MatchFast(FortranParserNL)
		if p.HasError() {
			// Recognition error - abort rule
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
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			p.SetState(130)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 5, p.GetParserRuleContext()) {
			case 1:
				{
					p.SetState(120)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 2:
				{
					p.SetState(121)
					p.Subroutine()
				}
				{
					p.SetState(122)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 3:
				{
					p.SetState(124)
					p.Function()
				}
				{
					p.SetState(125)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 4:
				{
					p.SetState(127)
					p.Statement()
				}
				{
					p.SetState(128)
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
		p.SetState(134)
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
		p.SetState(135)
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
		p.SetState(137)
		p.Subroutine_statement()
	}
	{
		p.SetState(138)
		p.MatchFast(FortranParserNL)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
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
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			p.SetState(143)
			{
				_lookahead := p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				switch _lookahead {
				case FortranParserNL:
					{
						p.SetState(139)
						p.MatchFast(FortranParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				case FortranParserT__0, FortranParserT__1, FortranParserT__2, FortranParserT__3, FortranParserT__4, FortranParserT__5, FortranParserT__6, FortranParserT__7, FortranParserT__8, FortranParserT__9, FortranParserT__10, FortranParserT__11, FortranParserREL_OP, FortranParserLOGICAL_OP, FortranParserDOT_TRUE, FortranParserDOT_FALSE, FortranParserDOT_AND, FortranParserDOT_OR, FortranParserDOT_NOT, FortranParserDOT_EQV, FortranParserDOT_NEQV, FortranParserDOT_EQ, FortranParserDOT_NE, FortranParserDOT_LT, FortranParserDOT_LE, FortranParserDOT_GT, FortranParserDOT_GE, FortranParserPROGRAM, FortranParserMODULE, FortranParserSUBROUTINE, FortranParserFUNCTION, FortranParserCONTAINS, FortranParserEND, FortranParserENDIF, FortranParserENDDO, FortranParserIF, FortranParserTHEN, FortranParserELSEIF, FortranParserELSE, FortranParserDO, FortranParserWHILE, FortranParserPRINT, FortranParserWRITE, FortranParserREAD, FortranParserCALL, FortranParserRETURN, FortranParserUSE, FortranParserIMPLICIT, FortranParserINTEGER, FortranParserREAL, FortranParserLOGICAL, FortranParserCHARACTER, FortranParserDOUBLE, FortranParserTYPE, FortranParserCLASS, FortranParserPROCEDURE, FortranParserRESULT, FortranParserRECURSIVE, FortranParserPURE, FortranParserELEMENTAL, FortranParserREAL_LITERAL, FortranParserINT_LITERAL, FortranParserSTRING_LITERAL, FortranParserID, FortranParserCOMMENT, FortranParserWS, FortranParserLINE_CONT, FortranParserLEAD_CONT, FortranParserOTHER, FortranParserSEMI:
					{
						p.SetState(140)
						p.Statement()
					}
					{
						p.SetState(141)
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
		p.SetState(147)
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
		p.SetState(148)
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
		p.SetState(150)
		p.Function_statement()
	}
	{
		p.SetState(151)
		p.MatchFast(FortranParserNL)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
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
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			p.SetState(156)
			{
				_lookahead := p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				switch _lookahead {
				case FortranParserNL:
					{
						p.SetState(152)
						p.MatchFast(FortranParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				case FortranParserT__0, FortranParserT__1, FortranParserT__2, FortranParserT__3, FortranParserT__4, FortranParserT__5, FortranParserT__6, FortranParserT__7, FortranParserT__8, FortranParserT__9, FortranParserT__10, FortranParserT__11, FortranParserREL_OP, FortranParserLOGICAL_OP, FortranParserDOT_TRUE, FortranParserDOT_FALSE, FortranParserDOT_AND, FortranParserDOT_OR, FortranParserDOT_NOT, FortranParserDOT_EQV, FortranParserDOT_NEQV, FortranParserDOT_EQ, FortranParserDOT_NE, FortranParserDOT_LT, FortranParserDOT_LE, FortranParserDOT_GT, FortranParserDOT_GE, FortranParserPROGRAM, FortranParserMODULE, FortranParserSUBROUTINE, FortranParserFUNCTION, FortranParserCONTAINS, FortranParserEND, FortranParserENDIF, FortranParserENDDO, FortranParserIF, FortranParserTHEN, FortranParserELSEIF, FortranParserELSE, FortranParserDO, FortranParserWHILE, FortranParserPRINT, FortranParserWRITE, FortranParserREAD, FortranParserCALL, FortranParserRETURN, FortranParserUSE, FortranParserIMPLICIT, FortranParserINTEGER, FortranParserREAL, FortranParserLOGICAL, FortranParserCHARACTER, FortranParserDOUBLE, FortranParserTYPE, FortranParserCLASS, FortranParserPROCEDURE, FortranParserRESULT, FortranParserRECURSIVE, FortranParserPURE, FortranParserELEMENTAL, FortranParserREAL_LITERAL, FortranParserINT_LITERAL, FortranParserSTRING_LITERAL, FortranParserID, FortranParserCOMMENT, FortranParserWS, FortranParserLINE_CONT, FortranParserLEAD_CONT, FortranParserOTHER, FortranParserSEMI:
					{
						p.SetState(153)
						p.Statement()
					}
					{
						p.SetState(154)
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
		p.SetState(160)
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
		p.SetState(161)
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
		p.SetState(163)
		p.MatchFast(FortranParserPROGRAM)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(165)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserID {
		{
			p.SetState(164)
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
		p.SetState(167)
		p.MatchFast(FortranParserMODULE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(168)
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
	p.SetState(173)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for (int64((_la-62)) & ^0x3f) == 0 && ((int64(1)<<(_la-62))&7) != 0 {
		{
			p.SetState(170)
			_la = p.GetTokenStream().LA(1)

			if !((int64((_la-62)) & ^0x3f) == 0 && ((int64(1)<<(_la-62))&7) != 0) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(175)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(176)
		p.MatchFast(FortranParserSUBROUTINE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(177)

		var _x = p.Ident()

		localctx.(*Subroutine_statementContext).name = _x
	}
	p.SetState(179)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserT__0 {
		{
			p.SetState(178)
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
	p.SetState(184)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for (int64((_la-53)) & ^0x3f) == 0 && ((int64(1)<<(_la-53))&3615) != 0 {
		{
			p.SetState(181)
			_la = p.GetTokenStream().LA(1)

			if !((int64((_la-53)) & ^0x3f) == 0 && ((int64(1)<<(_la-53))&3615) != 0) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(186)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(187)
		p.MatchFast(FortranParserFUNCTION)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(188)

		var _x = p.Ident()

		localctx.(*Function_statementContext).name = _x
	}
	p.SetState(190)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserT__0 {
		{
			p.SetState(189)
			p.Parameters()
		}

	}
	p.SetState(193)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserRESULT {
		{
			p.SetState(192)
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
		p.SetState(195)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(210)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserID {
		p.SetState(198)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}

		switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 17, p.GetParserRuleContext()) {
		case 1:
			{
				p.SetState(196)
				p.Keyword_argument()
			}

		case 2:
			{
				p.SetState(197)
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

		for _la == FortranParserT__1 {
			{
				p.SetState(200)
				p.MatchFast(FortranParserT__1)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(203)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 18, p.GetParserRuleContext()) {
			case 1:
				{
					p.SetState(201)
					p.Keyword_argument()
				}

			case 2:
				{
					p.SetState(202)
					p.Ident()
				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

			p.SetState(209)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	}
	{
		p.SetState(212)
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
		p.SetState(214)

		var _x = p.Ident()

		localctx.(*Keyword_argumentContext).name = _x
	}
	{
		p.SetState(215)
		p.MatchFast(FortranParserT__3)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(216)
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
		p.SetState(218)
		p.MatchFast(FortranParserRESULT)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(219)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(220)
		p.Ident()
	}
	{
		p.SetState(221)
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

	p.SetState(234)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(223)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(228)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserPROGRAM {
				{
					p.SetState(224)
					p.MatchFast(FortranParserPROGRAM)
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

				if _la == FortranParserID {
					{
						p.SetState(225)
						p.Ident()
					}

				}

			}

		case FortranParserENDPROGRAM:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(230)
				p.MatchFast(FortranParserENDPROGRAM)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(232)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserID {
				{
					p.SetState(231)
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

	p.SetState(247)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(236)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(241)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserMODULE {
				{
					p.SetState(237)
					p.MatchFast(FortranParserMODULE)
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

				if _la == FortranParserID {
					{
						p.SetState(238)
						p.Ident()
					}

				}

			}

		case FortranParserENDMODULE:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(243)
				p.MatchFast(FortranParserENDMODULE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(245)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserID {
				{
					p.SetState(244)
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

	p.SetState(260)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(249)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(254)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserSUBROUTINE {
				{
					p.SetState(250)
					p.MatchFast(FortranParserSUBROUTINE)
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

				if _la == FortranParserID {
					{
						p.SetState(251)
						p.Ident()
					}

				}

			}

		case FortranParserENDSUBROUTINE:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(256)
				p.MatchFast(FortranParserENDSUBROUTINE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(258)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserID {
				{
					p.SetState(257)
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

	p.SetState(273)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(262)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(267)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserFUNCTION {
				{
					p.SetState(263)
					p.MatchFast(FortranParserFUNCTION)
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

				if _la == FortranParserID {
					{
						p.SetState(264)
						p.Ident()
					}

				}

			}

		case FortranParserENDFUNCTION:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(269)
				p.MatchFast(FortranParserENDFUNCTION)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(271)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserID {
				{
					p.SetState(270)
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

type Initialized_declaration_statementContext struct {
	StatementContext
}

func NewInitialized_declaration_statementContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Initialized_declaration_statementContext {
	p := &Initialized_declaration_statementContext{StatementContext: *ctx.(*StatementContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_statement)
	p.parser = parser

	return p
}

func (s *Initialized_declaration_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Initialized_declaration_statementContext) AllInit_decl_item() []IInit_decl_itemContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IInit_decl_itemContext); ok {
			len++
		}
	}

	tst := make([]IInit_decl_itemContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IInit_decl_itemContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Initialized_declaration_statementContext) Init_decl_item(i int) IInit_decl_itemContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IInit_decl_itemContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Initialized_declaration_statementContext) INTEGER() antlr.TerminalNode {
	return s.GetToken(FortranParserINTEGER, 0)
}

func (s *Initialized_declaration_statementContext) REAL() antlr.TerminalNode {
	return s.GetToken(FortranParserREAL, 0)
}

func (s *Initialized_declaration_statementContext) LOGICAL() antlr.TerminalNode {
	return s.GetToken(FortranParserLOGICAL, 0)
}

func (s *Initialized_declaration_statementContext) CHARACTER() antlr.TerminalNode {
	return s.GetToken(FortranParserCHARACTER, 0)
}

func (s *Initialized_declaration_statementContext) DOUBLE() antlr.TerminalNode {
	return s.GetToken(FortranParserDOUBLE, 0)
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

	p.SetState(407)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 56, p.GetParserRuleContext()) {
	case 1:
		localctx = NewAssignment_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 1)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(275)

			var _x = p.Ident()

			localctx.(*Assignment_statementContext).left = _x
		}
		{
			p.SetState(276)
			p.MatchFast(FortranParserT__3)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(277)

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
			p.SetState(279)

			var _x = p.Ident()

			localctx.(*Pointer_assignment_statementContext).left = _x
		}
		{
			p.SetState(280)
			p.MatchFast(FortranParserT__4)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(281)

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
			p.SetState(283)
			p.MatchFast(FortranParserPRINT)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(285)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 37, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(284)
				p.Format_identifier()
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}
		p.SetState(291)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&624134) != 0) || ((int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&15) != 0) {
			p.SetState(288)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserT__1 {
				{
					p.SetState(287)
					p.MatchFast(FortranParserT__1)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			}
			{
				p.SetState(290)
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
			p.SetState(293)
			p.MatchFast(FortranParserWRITE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(294)
			p.MatchFast(FortranParserT__0)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(295)
			p.Control_list()
		}
		{
			p.SetState(296)
			p.MatchFast(FortranParserT__2)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(298)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&624130) != 0) || ((int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&15) != 0) {
			{
				p.SetState(297)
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
			p.SetState(300)
			p.MatchFast(FortranParserREAD)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(301)
			p.MatchFast(FortranParserT__0)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(302)
			p.Control_list()
		}
		{
			p.SetState(303)
			p.MatchFast(FortranParserT__2)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(305)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&624130) != 0) || ((int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&15) != 0) {
			{
				p.SetState(304)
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
			p.SetState(307)
			p.MatchFast(FortranParserCALL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(308)

			var _x = p.Ident()

			localctx.(*Call_statementContext).sub_name = _x
		}
		p.SetState(310)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if _la == FortranParserT__0 {
			{
				p.SetState(309)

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
			p.SetState(312)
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
			p.SetState(313)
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
			p.SetState(314)
			p.MatchFast(FortranParserUSE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(318)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&3967) != 0) {
			{
				p.SetState(315)
				_la = p.GetTokenStream().LA(1)

				if _la <= 0 || _la == FortranParserNL {
					p.GetErrorHandler().RecoverInline(p)
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}

			p.SetState(320)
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
			p.SetState(321)
			p.MatchFast(FortranParserIMPLICIT)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(325)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&3967) != 0) {
			{
				p.SetState(322)
				_la = p.GetTokenStream().LA(1)

				if _la <= 0 || _la == FortranParserNL {
					p.GetErrorHandler().RecoverInline(p)
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}

			p.SetState(327)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	case 11:
		localctx = NewInitialized_declaration_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 11)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(328)
			_la = p.GetTokenStream().LA(1)

			if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&279223176896970752) != 0) {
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

		if _la == FortranParserT__5 {
			{
				p.SetState(329)
				p.MatchFast(FortranParserT__5)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		}
		{
			p.SetState(332)
			p.Init_decl_item()
		}
		p.SetState(337)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == FortranParserT__1 {
			{
				p.SetState(333)
				p.MatchFast(FortranParserT__1)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(334)
				p.Init_decl_item()
			}

			p.SetState(339)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	case 12:
		localctx = NewVariable_declarationContext(p, localctx)
		p.EnterOuterAlt(localctx, 12)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(340)
			_la = p.GetTokenStream().LA(1)

			if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&2296835809958952960) != 0) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}
		p.SetState(344)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&3967) != 0) {
			{
				p.SetState(341)
				_la = p.GetTokenStream().LA(1)

				if _la <= 0 || _la == FortranParserNL {
					p.GetErrorHandler().RecoverInline(p)
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}

			p.SetState(346)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	case 13:
		localctx = NewIf_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 13)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(347)
			p.MatchFast(FortranParserIF)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(348)
			p.MatchFast(FortranParserT__0)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(349)

			var _x = p.expression(0)

			localctx.(*If_statementContext).condition = _x
		}
		{
			p.SetState(350)
			p.MatchFast(FortranParserT__2)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(351)
			p.MatchFast(FortranParserTHEN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(352)
			p.MatchFast(FortranParserNL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(359)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 49, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
		for _alt != 1 && _alt != antlr.ATNInvalidAltNumber {
			if _alt == 1+1 {
				p.SetState(357)
				{
					_lookahead := p.SyncLA1For(p)
					if p.HasError() {
						goto errorExit
					}

					switch _lookahead {
					case FortranParserNL:
						{
							p.SetState(353)
							p.MatchFast(FortranParserNL)
							if p.HasError() {
								// Recognition error - abort rule
								goto errorExit
							}
						}

					case FortranParserT__0, FortranParserT__1, FortranParserT__2, FortranParserT__3, FortranParserT__4, FortranParserT__5, FortranParserT__6, FortranParserT__7, FortranParserT__8, FortranParserT__9, FortranParserT__10, FortranParserT__11, FortranParserREL_OP, FortranParserLOGICAL_OP, FortranParserDOT_TRUE, FortranParserDOT_FALSE, FortranParserDOT_AND, FortranParserDOT_OR, FortranParserDOT_NOT, FortranParserDOT_EQV, FortranParserDOT_NEQV, FortranParserDOT_EQ, FortranParserDOT_NE, FortranParserDOT_LT, FortranParserDOT_LE, FortranParserDOT_GT, FortranParserDOT_GE, FortranParserPROGRAM, FortranParserMODULE, FortranParserSUBROUTINE, FortranParserFUNCTION, FortranParserCONTAINS, FortranParserEND, FortranParserENDIF, FortranParserENDDO, FortranParserIF, FortranParserTHEN, FortranParserELSEIF, FortranParserELSE, FortranParserDO, FortranParserWHILE, FortranParserPRINT, FortranParserWRITE, FortranParserREAD, FortranParserCALL, FortranParserRETURN, FortranParserUSE, FortranParserIMPLICIT, FortranParserINTEGER, FortranParserREAL, FortranParserLOGICAL, FortranParserCHARACTER, FortranParserDOUBLE, FortranParserTYPE, FortranParserCLASS, FortranParserPROCEDURE, FortranParserRESULT, FortranParserRECURSIVE, FortranParserPURE, FortranParserELEMENTAL, FortranParserREAL_LITERAL, FortranParserINT_LITERAL, FortranParserSTRING_LITERAL, FortranParserID, FortranParserCOMMENT, FortranParserWS, FortranParserLINE_CONT, FortranParserLEAD_CONT, FortranParserOTHER, FortranParserSEMI:
						{
							p.SetState(354)
							p.Statement()
						}
						{
							p.SetState(355)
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
			p.SetState(361)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 49, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}
		p.SetState(365)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 50, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
		for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
			if _alt == 1 {
				{
					p.SetState(362)
					p.Elseif_clause()
				}

			}
			p.SetState(367)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 50, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}
		p.SetState(369)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if _la == FortranParserELSE {
			{
				p.SetState(368)
				p.Else_clause()
			}

		}
		{
			p.SetState(371)
			p.End_if_statement()
		}

	case 14:
		localctx = NewIf_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 14)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(373)
			p.MatchFast(FortranParserIF)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(374)
			p.MatchFast(FortranParserT__0)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(375)

			var _x = p.expression(0)

			localctx.(*If_statementContext).condition = _x
		}
		{
			p.SetState(376)
			p.MatchFast(FortranParserT__2)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(377)
			p.Statement()
		}

	case 15:
		localctx = NewDo_loopContext(p, localctx)
		p.EnterOuterAlt(localctx, 15)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(379)
			p.Do_statement()
		}
		{
			p.SetState(380)
			p.MatchFast(FortranParserNL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(387)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 53, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
		for _alt != 1 && _alt != antlr.ATNInvalidAltNumber {
			if _alt == 1+1 {
				p.SetState(385)
				{
					_lookahead := p.SyncLA1For(p)
					if p.HasError() {
						goto errorExit
					}

					switch _lookahead {
					case FortranParserNL:
						{
							p.SetState(381)
							p.MatchFast(FortranParserNL)
							if p.HasError() {
								// Recognition error - abort rule
								goto errorExit
							}
						}

					case FortranParserT__0, FortranParserT__1, FortranParserT__2, FortranParserT__3, FortranParserT__4, FortranParserT__5, FortranParserT__6, FortranParserT__7, FortranParserT__8, FortranParserT__9, FortranParserT__10, FortranParserT__11, FortranParserREL_OP, FortranParserLOGICAL_OP, FortranParserDOT_TRUE, FortranParserDOT_FALSE, FortranParserDOT_AND, FortranParserDOT_OR, FortranParserDOT_NOT, FortranParserDOT_EQV, FortranParserDOT_NEQV, FortranParserDOT_EQ, FortranParserDOT_NE, FortranParserDOT_LT, FortranParserDOT_LE, FortranParserDOT_GT, FortranParserDOT_GE, FortranParserPROGRAM, FortranParserMODULE, FortranParserSUBROUTINE, FortranParserFUNCTION, FortranParserCONTAINS, FortranParserEND, FortranParserENDIF, FortranParserENDDO, FortranParserIF, FortranParserTHEN, FortranParserELSEIF, FortranParserELSE, FortranParserDO, FortranParserWHILE, FortranParserPRINT, FortranParserWRITE, FortranParserREAD, FortranParserCALL, FortranParserRETURN, FortranParserUSE, FortranParserIMPLICIT, FortranParserINTEGER, FortranParserREAL, FortranParserLOGICAL, FortranParserCHARACTER, FortranParserDOUBLE, FortranParserTYPE, FortranParserCLASS, FortranParserPROCEDURE, FortranParserRESULT, FortranParserRECURSIVE, FortranParserPURE, FortranParserELEMENTAL, FortranParserREAL_LITERAL, FortranParserINT_LITERAL, FortranParserSTRING_LITERAL, FortranParserID, FortranParserCOMMENT, FortranParserWS, FortranParserLINE_CONT, FortranParserLEAD_CONT, FortranParserOTHER, FortranParserSEMI:
						{
							p.SetState(382)
							p.Statement()
						}
						{
							p.SetState(383)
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
			p.SetState(389)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 53, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}
		{
			p.SetState(390)
			p.End_do_loop_statement()
		}

	case 16:
		localctx = NewOther_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 16)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(392)
			p.MatchFast(FortranParserEND)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(393)
			_la = p.GetTokenStream().LA(1)

			if !(_la == FortranParserTYPE || _la == FortranParserID) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}
		p.SetState(397)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&3967) != 0) {
			{
				p.SetState(394)
				_la = p.GetTokenStream().LA(1)

				if _la <= 0 || _la == FortranParserNL {
					p.GetErrorHandler().RecoverInline(p)
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}

			p.SetState(399)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	case 17:
		localctx = NewOther_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 17)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(400)
			_la = p.GetTokenStream().LA(1)

			if _la <= 0 || ((int64((_la-33)) & ^0x3f) == 0 && ((int64(1)<<(_la-33))&274877906975) != 0) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}
		p.SetState(404)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&3967) != 0) {
			{
				p.SetState(401)
				_la = p.GetTokenStream().LA(1)

				if _la <= 0 || _la == FortranParserNL {
					p.GetErrorHandler().RecoverInline(p)
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}

			p.SetState(406)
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

// IInit_decl_itemContext is an interface to support dynamic dispatch.
type IInit_decl_itemContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetName returns the name rule contexts.
	GetName() IIdentContext

	// GetValue returns the value rule contexts.
	GetValue() IExpressionContext

	// SetName sets the name rule contexts.
	SetName(IIdentContext)

	// SetValue sets the value rule contexts.
	SetValue(IExpressionContext)

	// Getter signatures
	Ident() IIdentContext
	Expression() IExpressionContext

	// IsInit_decl_itemContext differentiates from other interfaces.
	IsInit_decl_itemContext()
}

type Init_decl_itemContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
	name   IIdentContext
	value  IExpressionContext
}

func NewEmptyInit_decl_itemContext() *Init_decl_itemContext {
	var p = new(Init_decl_itemContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_init_decl_item
	return p
}

func InitEmptyInit_decl_itemContext(p *Init_decl_itemContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_init_decl_item
}

func (*Init_decl_itemContext) IsInit_decl_itemContext() {}

func NewInit_decl_itemContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Init_decl_itemContext {
	var p = new(Init_decl_itemContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_init_decl_item

	return p
}

func (s *Init_decl_itemContext) GetParser() antlr.Parser { return s.parser }

func (s *Init_decl_itemContext) GetName() IIdentContext { return s.name }

func (s *Init_decl_itemContext) GetValue() IExpressionContext { return s.value }

func (s *Init_decl_itemContext) SetName(v IIdentContext) { s.name = v }

func (s *Init_decl_itemContext) SetValue(v IExpressionContext) { s.value = v }

func (s *Init_decl_itemContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *Init_decl_itemContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Init_decl_itemContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Init_decl_itemContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Init_decl_item() (localctx IInit_decl_itemContext) {
	this := p
	_ = this

	localctx = NewInit_decl_itemContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 36, FortranParserRULE_init_decl_item)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(409)

		var _x = p.Ident()

		localctx.(*Init_decl_itemContext).name = _x
	}
	p.SetState(412)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserT__3 {
		{
			p.SetState(410)
			p.MatchFast(FortranParserT__3)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(411)

			var _x = p.expression(0)

			localctx.(*Init_decl_itemContext).value = _x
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

	p.EnterRule(localctx, 38, FortranParserRULE_do_statement)
	p.SetState(419)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 58, p.GetParserRuleContext()) {
	case 1:
		p.EnterOuterAlt(localctx, 1)
		{
			p.SetState(414)
			p.MatchFast(FortranParserDO)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(415)
			p.Loop_control_expression()
		}

	case 2:
		p.EnterOuterAlt(localctx, 2)
		{
			p.SetState(416)
			p.MatchFast(FortranParserDO)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(417)
			p.While_statement()
		}

	case 3:
		p.EnterOuterAlt(localctx, 3)
		{
			p.SetState(418)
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

	p.EnterRule(localctx, 40, FortranParserRULE_while_statement)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(421)
		p.MatchFast(FortranParserWHILE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(422)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(423)

		var _x = p.expression(0)

		localctx.(*While_statementContext).condition = _x
	}
	{
		p.SetState(424)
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

	p.EnterRule(localctx, 42, FortranParserRULE_loop_control_expression)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(426)
		p.Ident()
	}
	{
		p.SetState(427)
		p.MatchFast(FortranParserT__3)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(428)
		p.expression(0)
	}
	p.SetState(433)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == FortranParserT__1 {
		{
			p.SetState(429)
			p.MatchFast(FortranParserT__1)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(430)
			p.expression(0)
		}

		p.SetState(435)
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

	p.EnterRule(localctx, 44, FortranParserRULE_end_do_loop_statement)
	var _la int

	p.SetState(445)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(436)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(437)
				p.MatchFast(FortranParserDO)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(439)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserID {
				{
					p.SetState(438)
					p.Ident()
				}

			}

		case FortranParserENDDO:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(441)
				p.MatchFast(FortranParserENDDO)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(443)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserID {
				{
					p.SetState(442)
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

	p.EnterRule(localctx, 46, FortranParserRULE_elseif_clause)
	var _alt int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(450)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserELSEIF:
			{
				p.SetState(447)
				p.MatchFast(FortranParserELSEIF)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case FortranParserELSE:
			{
				p.SetState(448)
				p.MatchFast(FortranParserELSE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(449)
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
		p.SetState(452)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(453)

		var _x = p.expression(0)

		localctx.(*Elseif_clauseContext).condition = _x
	}
	{
		p.SetState(454)
		p.MatchFast(FortranParserT__2)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(455)
		p.MatchFast(FortranParserTHEN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(456)
		p.MatchFast(FortranParserNL)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(463)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 65, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 1 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1+1 {
			p.SetState(461)
			{
				_lookahead := p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				switch _lookahead {
				case FortranParserNL:
					{
						p.SetState(457)
						p.MatchFast(FortranParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				case FortranParserT__0, FortranParserT__1, FortranParserT__2, FortranParserT__3, FortranParserT__4, FortranParserT__5, FortranParserT__6, FortranParserT__7, FortranParserT__8, FortranParserT__9, FortranParserT__10, FortranParserT__11, FortranParserREL_OP, FortranParserLOGICAL_OP, FortranParserDOT_TRUE, FortranParserDOT_FALSE, FortranParserDOT_AND, FortranParserDOT_OR, FortranParserDOT_NOT, FortranParserDOT_EQV, FortranParserDOT_NEQV, FortranParserDOT_EQ, FortranParserDOT_NE, FortranParserDOT_LT, FortranParserDOT_LE, FortranParserDOT_GT, FortranParserDOT_GE, FortranParserPROGRAM, FortranParserMODULE, FortranParserSUBROUTINE, FortranParserFUNCTION, FortranParserCONTAINS, FortranParserEND, FortranParserENDIF, FortranParserENDDO, FortranParserIF, FortranParserTHEN, FortranParserELSEIF, FortranParserELSE, FortranParserDO, FortranParserWHILE, FortranParserPRINT, FortranParserWRITE, FortranParserREAD, FortranParserCALL, FortranParserRETURN, FortranParserUSE, FortranParserIMPLICIT, FortranParserINTEGER, FortranParserREAL, FortranParserLOGICAL, FortranParserCHARACTER, FortranParserDOUBLE, FortranParserTYPE, FortranParserCLASS, FortranParserPROCEDURE, FortranParserRESULT, FortranParserRECURSIVE, FortranParserPURE, FortranParserELEMENTAL, FortranParserREAL_LITERAL, FortranParserINT_LITERAL, FortranParserSTRING_LITERAL, FortranParserID, FortranParserCOMMENT, FortranParserWS, FortranParserLINE_CONT, FortranParserLEAD_CONT, FortranParserOTHER, FortranParserSEMI:
					{
						p.SetState(458)
						p.Statement()
					}
					{
						p.SetState(459)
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
		p.SetState(465)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 65, p.GetParserRuleContext())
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

	p.EnterRule(localctx, 48, FortranParserRULE_else_clause)
	var _alt int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(466)
		p.MatchFast(FortranParserELSE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(467)
		p.MatchFast(FortranParserNL)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(474)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 67, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 1 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1+1 {
			p.SetState(472)
			{
				_lookahead := p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				switch _lookahead {
				case FortranParserNL:
					{
						p.SetState(468)
						p.MatchFast(FortranParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				case FortranParserT__0, FortranParserT__1, FortranParserT__2, FortranParserT__3, FortranParserT__4, FortranParserT__5, FortranParserT__6, FortranParserT__7, FortranParserT__8, FortranParserT__9, FortranParserT__10, FortranParserT__11, FortranParserREL_OP, FortranParserLOGICAL_OP, FortranParserDOT_TRUE, FortranParserDOT_FALSE, FortranParserDOT_AND, FortranParserDOT_OR, FortranParserDOT_NOT, FortranParserDOT_EQV, FortranParserDOT_NEQV, FortranParserDOT_EQ, FortranParserDOT_NE, FortranParserDOT_LT, FortranParserDOT_LE, FortranParserDOT_GT, FortranParserDOT_GE, FortranParserPROGRAM, FortranParserMODULE, FortranParserSUBROUTINE, FortranParserFUNCTION, FortranParserCONTAINS, FortranParserEND, FortranParserENDIF, FortranParserENDDO, FortranParserIF, FortranParserTHEN, FortranParserELSEIF, FortranParserELSE, FortranParserDO, FortranParserWHILE, FortranParserPRINT, FortranParserWRITE, FortranParserREAD, FortranParserCALL, FortranParserRETURN, FortranParserUSE, FortranParserIMPLICIT, FortranParserINTEGER, FortranParserREAL, FortranParserLOGICAL, FortranParserCHARACTER, FortranParserDOUBLE, FortranParserTYPE, FortranParserCLASS, FortranParserPROCEDURE, FortranParserRESULT, FortranParserRECURSIVE, FortranParserPURE, FortranParserELEMENTAL, FortranParserREAL_LITERAL, FortranParserINT_LITERAL, FortranParserSTRING_LITERAL, FortranParserID, FortranParserCOMMENT, FortranParserWS, FortranParserLINE_CONT, FortranParserLEAD_CONT, FortranParserOTHER, FortranParserSEMI:
					{
						p.SetState(469)
						p.Statement()
					}
					{
						p.SetState(470)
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
		p.SetState(476)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 67, p.GetParserRuleContext())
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

	p.EnterRule(localctx, 50, FortranParserRULE_end_if_statement)
	p.SetState(480)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(477)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(478)
				p.MatchFast(FortranParserIF)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case FortranParserENDIF:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(479)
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

	p.EnterRule(localctx, 52, FortranParserRULE_format_identifier)
	p.SetState(487)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserT__6:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(482)
				p.MatchFast(FortranParserT__6)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case FortranParserT__0:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(483)
				p.MatchFast(FortranParserT__0)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(484)
				p.expression(0)
			}
			{
				p.SetState(485)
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

	p.EnterRule(localctx, 54, FortranParserRULE_control_list)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(492)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-10) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&3967) != 0) {
		{
			p.SetState(489)
			_la = p.GetTokenStream().LA(1)

			if _la <= 0 || _la == FortranParserEOF || _la == FortranParserT__2 || _la == FortranParserNL {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(494)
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

	p.EnterRule(localctx, 56, FortranParserRULE_output_item_list)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(495)
		p.expression(0)
	}
	p.SetState(500)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == FortranParserT__1 {
		{
			p.SetState(496)
			p.MatchFast(FortranParserT__1)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(497)
			p.expression(0)
		}

		p.SetState(502)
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
	_startState := 58
	p.EnterRecursionRule(localctx, 58, FortranParserRULE_expression, _p)
	var _la int

	var _alt int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(516)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 72, p.GetParserRuleContext()) {
	case 1:
		localctx = NewUnary_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx

		{
			p.SetState(504)

			var _lt = p.GetTokenStream().LT(1)

			localctx.(*Unary_expressionContext).operator = _lt

			_la = p.GetTokenStream().LA(1)

			if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&525824) != 0) {
				var _ri = p.GetErrorHandler().RecoverInline(p)

				localctx.(*Unary_expressionContext).operator = _ri
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}
		{
			p.SetState(505)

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
			p.SetState(506)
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
			p.SetState(507)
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
			p.SetState(508)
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
			p.SetState(509)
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
			p.SetState(510)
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
			p.SetState(511)

			var _x = p.Ident()

			localctx.(*Function_callContext).func_name = _x
		}
		{
			p.SetState(512)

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
			p.SetState(514)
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
			p.SetState(515)
			p.Parenthesized_expression()
		}

	case antlr.ATNInvalidAltNumber:
		goto errorExit
	}
	p.GetParserRuleContext().SetStop(p.GetTokenStream().LT(-1))
	p.SetState(535)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 74, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			if len(p.GetParseListeners()) != 0 {
				p.TriggerExitRuleEvent()
			}
			_prevctx = localctx
			p.SetState(533)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 73, p.GetParserRuleContext()) {
			case 1:
				localctx = func() *Math_expressionContext {
					return NewMath_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Math_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(518)

				if !(p.Precpred(p.GetParserRuleContext(), 14)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 14)", ""))
					goto errorExit
				}
				{
					p.SetState(519)

					var _m = p.MatchFast(FortranParserT__7)

					localctx.(*Math_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(520)

					var _x = p.expression(14)

					localctx.(*Math_expressionContext).right = _x
				}

			case 2:
				localctx = func() *Math_expressionContext {
					return NewMath_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Math_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(521)

				if !(p.Precpred(p.GetParserRuleContext(), 12)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 12)", ""))
					goto errorExit
				}
				{
					p.SetState(522)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Math_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&6272) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Math_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(523)

					var _x = p.expression(13)

					localctx.(*Math_expressionContext).right = _x
				}

			case 3:
				localctx = func() *Math_expressionContext {
					return NewMath_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Math_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(524)

				if !(p.Precpred(p.GetParserRuleContext(), 11)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 11)", ""))
					goto errorExit
				}
				{
					p.SetState(525)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Math_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !(_la == FortranParserT__8 || _la == FortranParserT__9) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Math_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(526)

					var _x = p.expression(12)

					localctx.(*Math_expressionContext).right = _x
				}

			case 4:
				localctx = func() *Relational_expressionContext {
					return NewRelational_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Relational_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(527)

				if !(p.Precpred(p.GetParserRuleContext(), 10)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 10)", ""))
					goto errorExit
				}
				{
					p.SetState(528)

					var _m = p.MatchFast(FortranParserREL_OP)

					localctx.(*Relational_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(529)

					var _x = p.expression(11)

					localctx.(*Relational_expressionContext).right = _x
				}

			case 5:
				localctx = func() *Logical_expressionContext {
					return NewLogical_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Logical_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(530)

				if !(p.Precpred(p.GetParserRuleContext(), 9)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 9)", ""))
					goto errorExit
				}
				{
					p.SetState(531)

					var _m = p.MatchFast(FortranParserLOGICAL_OP)

					localctx.(*Logical_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(532)

					var _x = p.expression(10)

					localctx.(*Logical_expressionContext).right = _x
				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

		}
		p.SetState(537)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 74, p.GetParserRuleContext())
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

	p.EnterRule(localctx, 60, FortranParserRULE_parenthesized_expression)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(538)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(539)
		p.expression(0)
	}
	{
		p.SetState(540)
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

	p.EnterRule(localctx, 62, FortranParserRULE_argument_list)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(542)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(561)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&624130) != 0) || ((int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&15) != 0) {
		p.SetState(546)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 75, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(543)
				p.Ident()
			}
			{
				p.SetState(544)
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
			p.SetState(548)
			p.expression(0)
		}
		p.SetState(558)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == FortranParserT__1 {
			{
				p.SetState(549)
				p.MatchFast(FortranParserT__1)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(553)
			p.SyncParser(p)

			if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 76, p.GetParserRuleContext()) == 1 {
				{
					p.SetState(550)
					p.Ident()
				}
				{
					p.SetState(551)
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
				p.SetState(555)
				p.expression(0)
			}

			p.SetState(560)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	}
	{
		p.SetState(563)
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

	p.EnterRule(localctx, 64, FortranParserRULE_ident)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(565)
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
	case 29:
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
