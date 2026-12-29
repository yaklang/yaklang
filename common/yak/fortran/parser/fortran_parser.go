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
		"", "'('", "','", "')'", "'='", "'::'", "'=>'", "'%'", "'*'", "'**'",
		"'+'", "'-'", "'/'", "", "", "'.true.'", "'.false.'", "'.and.'", "'.or.'",
		"'.not.'", "'.eqv.'", "'.neqv.'", "'.eq.'", "'.ne.'", "'.lt.'", "'.le.'",
		"'.gt.'", "'.ge.'", "'program'", "'module'", "'subroutine'", "'function'",
		"'contains'", "'end'", "'endprogram'", "'endmodule'", "'endsubroutine'",
		"'endfunction'", "'endif'", "'enddo'", "'if'", "'then'", "'elseif'",
		"'else'", "'do'", "'while'", "'print'", "'write'", "'read'", "'call'",
		"'return'", "'use'", "'implicit'", "'integer'", "'real'", "'logical'",
		"'character'", "'double'", "'type'", "'class'", "'procedure'", "'result'",
		"'recursive'", "'pure'", "'elemental'", "'select'", "'case'", "'default'",
		"'endselect'", "", "", "", "", "", "", "", "", "", "", "';'",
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
		"ELEMENTAL", "SELECT", "CASE", "DEFAULT", "ENDSELECT", "REAL_LITERAL",
		"INT_LITERAL", "STRING_LITERAL", "ID", "COMMENT", "WS", "NL", "LINE_CONT",
		"LEAD_CONT", "OTHER", "SEMI",
	}
	staticData.RuleNames = []string{
		"translation_unit", "unmatched_end", "program", "module", "subroutine",
		"function", "program_statement", "module_statement", "subroutine_statement",
		"function_statement", "parameters", "keyword_argument", "function_result",
		"end_program_statement", "end_module_statement", "end_subroutine_statement",
		"end_function_statement", "statement", "component_ref", "case_clause",
		"init_decl_item", "do_statement", "while_statement", "loop_control_expression",
		"end_do_loop_statement", "elseif_clause", "else_clause", "end_if_statement",
		"format_identifier", "control_list", "output_item_list", "expression",
		"parenthesized_expression", "argument_list", "ident",
	}
	staticData.PredictionContextCache = antlr.NewPredictionContextCache()
	staticData.serializedATN = []int32{
		4, 1, 79, 646, 2, 0, 7, 0, 2, 1, 7, 1, 2, 2, 7, 2, 2, 3, 7, 3, 2, 4, 7,
		4, 2, 5, 7, 5, 2, 6, 7, 6, 2, 7, 7, 7, 2, 8, 7, 8, 2, 9, 7, 9, 2, 10, 7,
		10, 2, 11, 7, 11, 2, 12, 7, 12, 2, 13, 7, 13, 2, 14, 7, 14, 2, 15, 7, 15,
		2, 16, 7, 16, 2, 17, 7, 17, 2, 18, 7, 18, 2, 19, 7, 19, 2, 20, 7, 20, 2,
		21, 7, 21, 2, 22, 7, 22, 2, 23, 7, 23, 2, 24, 7, 24, 2, 25, 7, 25, 2, 26,
		7, 26, 2, 27, 7, 27, 2, 28, 7, 28, 2, 29, 7, 29, 2, 30, 7, 30, 2, 31, 7,
		31, 2, 32, 7, 32, 2, 33, 7, 33, 2, 34, 7, 34, 1, 0, 1, 0, 1, 0, 1, 0, 1,
		0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1,
		0, 1, 0, 1, 0, 5, 0, 90, 8, 0, 10, 0, 12, 0, 93, 9, 0, 1, 0, 1, 0, 1, 1,
		1, 1, 5, 1, 99, 8, 1, 10, 1, 12, 1, 102, 9, 1, 1, 2, 1, 2, 1, 2, 1, 2,
		1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 5, 2, 116, 8, 2, 10, 2,
		12, 2, 119, 9, 2, 1, 2, 1, 2, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3,
		1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 5, 3, 135, 8, 3, 10, 3, 12, 3, 138, 9, 3,
		1, 3, 1, 3, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 5, 4, 148, 8, 4, 10, 4,
		12, 4, 151, 9, 4, 1, 4, 1, 4, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 5, 5,
		161, 8, 5, 10, 5, 12, 5, 164, 9, 5, 1, 5, 1, 5, 1, 6, 1, 6, 3, 6, 170,
		8, 6, 1, 7, 1, 7, 1, 7, 1, 8, 5, 8, 176, 8, 8, 10, 8, 12, 8, 179, 9, 8,
		1, 8, 1, 8, 1, 8, 3, 8, 184, 8, 8, 1, 9, 5, 9, 187, 8, 9, 10, 9, 12, 9,
		190, 9, 9, 1, 9, 1, 9, 1, 9, 3, 9, 195, 8, 9, 1, 9, 3, 9, 198, 8, 9, 1,
		10, 1, 10, 1, 10, 3, 10, 203, 8, 10, 1, 10, 1, 10, 1, 10, 3, 10, 208, 8,
		10, 5, 10, 210, 8, 10, 10, 10, 12, 10, 213, 9, 10, 3, 10, 215, 8, 10, 1,
		10, 1, 10, 1, 11, 1, 11, 1, 11, 1, 11, 1, 12, 1, 12, 1, 12, 1, 12, 1, 12,
		1, 13, 1, 13, 1, 13, 3, 13, 231, 8, 13, 3, 13, 233, 8, 13, 1, 13, 1, 13,
		3, 13, 237, 8, 13, 3, 13, 239, 8, 13, 1, 14, 1, 14, 1, 14, 3, 14, 244,
		8, 14, 3, 14, 246, 8, 14, 1, 14, 1, 14, 3, 14, 250, 8, 14, 3, 14, 252,
		8, 14, 1, 15, 1, 15, 1, 15, 3, 15, 257, 8, 15, 3, 15, 259, 8, 15, 1, 15,
		1, 15, 3, 15, 263, 8, 15, 3, 15, 265, 8, 15, 1, 16, 1, 16, 1, 16, 3, 16,
		270, 8, 16, 3, 16, 272, 8, 16, 1, 16, 1, 16, 3, 16, 276, 8, 16, 3, 16,
		278, 8, 16, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1,
		17, 1, 17, 1, 17, 1, 17, 1, 17, 3, 17, 293, 8, 17, 1, 17, 1, 17, 1, 17,
		5, 17, 298, 8, 17, 10, 17, 12, 17, 301, 9, 17, 1, 17, 1, 17, 1, 17, 1,
		17, 1, 17, 1, 17, 3, 17, 309, 8, 17, 1, 17, 3, 17, 312, 8, 17, 1, 17, 3,
		17, 315, 8, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 3, 17, 322, 8, 17, 1,
		17, 1, 17, 1, 17, 1, 17, 1, 17, 3, 17, 329, 8, 17, 1, 17, 1, 17, 1, 17,
		3, 17, 334, 8, 17, 1, 17, 1, 17, 1, 17, 1, 17, 5, 17, 340, 8, 17, 10, 17,
		12, 17, 343, 9, 17, 1, 17, 1, 17, 5, 17, 347, 8, 17, 10, 17, 12, 17, 350,
		9, 17, 1, 17, 1, 17, 3, 17, 354, 8, 17, 1, 17, 1, 17, 1, 17, 5, 17, 359,
		8, 17, 10, 17, 12, 17, 362, 9, 17, 1, 17, 1, 17, 5, 17, 366, 8, 17, 10,
		17, 12, 17, 369, 9, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17,
		1, 17, 1, 17, 1, 17, 5, 17, 381, 8, 17, 10, 17, 12, 17, 384, 9, 17, 1,
		17, 5, 17, 387, 8, 17, 10, 17, 12, 17, 390, 9, 17, 1, 17, 3, 17, 393, 8,
		17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17,
		1, 17, 1, 17, 1, 17, 1, 17, 5, 17, 409, 8, 17, 10, 17, 12, 17, 412, 9,
		17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 1, 17, 5, 17,
		423, 8, 17, 10, 17, 12, 17, 426, 9, 17, 1, 17, 4, 17, 429, 8, 17, 11, 17,
		12, 17, 430, 1, 17, 1, 17, 1, 17, 3, 17, 436, 8, 17, 1, 17, 1, 17, 1, 17,
		5, 17, 441, 8, 17, 10, 17, 12, 17, 444, 9, 17, 1, 17, 1, 17, 5, 17, 448,
		8, 17, 10, 17, 12, 17, 451, 9, 17, 3, 17, 453, 8, 17, 1, 18, 1, 18, 1,
		18, 4, 18, 458, 8, 18, 11, 18, 12, 18, 459, 1, 19, 1, 19, 1, 19, 1, 19,
		1, 19, 1, 19, 5, 19, 468, 8, 19, 10, 19, 12, 19, 471, 9, 19, 1, 19, 1,
		19, 3, 19, 475, 8, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 5, 19, 482, 8,
		19, 10, 19, 12, 19, 485, 9, 19, 1, 20, 1, 20, 1, 20, 3, 20, 490, 8, 20,
		1, 21, 1, 21, 1, 21, 1, 21, 1, 21, 3, 21, 497, 8, 21, 1, 22, 1, 22, 1,
		22, 1, 22, 1, 22, 1, 23, 1, 23, 1, 23, 1, 23, 1, 23, 5, 23, 509, 8, 23,
		10, 23, 12, 23, 512, 9, 23, 1, 24, 1, 24, 1, 24, 3, 24, 517, 8, 24, 1,
		24, 1, 24, 3, 24, 521, 8, 24, 3, 24, 523, 8, 24, 1, 25, 1, 25, 1, 25, 3,
		25, 528, 8, 25, 1, 25, 1, 25, 1, 25, 1, 25, 1, 25, 1, 25, 1, 25, 1, 25,
		1, 25, 5, 25, 539, 8, 25, 10, 25, 12, 25, 542, 9, 25, 1, 26, 1, 26, 1,
		26, 1, 26, 1, 26, 1, 26, 5, 26, 550, 8, 26, 10, 26, 12, 26, 553, 9, 26,
		1, 27, 1, 27, 1, 27, 3, 27, 558, 8, 27, 1, 28, 1, 28, 1, 28, 1, 28, 1,
		28, 3, 28, 565, 8, 28, 1, 29, 5, 29, 568, 8, 29, 10, 29, 12, 29, 571, 9,
		29, 1, 30, 1, 30, 1, 30, 5, 30, 576, 8, 30, 10, 30, 12, 30, 579, 9, 30,
		1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1,
		31, 1, 31, 1, 31, 1, 31, 3, 31, 595, 8, 31, 1, 31, 1, 31, 1, 31, 1, 31,
		1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1, 31, 1,
		31, 5, 31, 612, 8, 31, 10, 31, 12, 31, 615, 9, 31, 1, 32, 1, 32, 1, 32,
		1, 32, 1, 33, 1, 33, 1, 33, 1, 33, 3, 33, 625, 8, 33, 1, 33, 1, 33, 1,
		33, 1, 33, 1, 33, 3, 33, 632, 8, 33, 1, 33, 5, 33, 635, 8, 33, 10, 33,
		12, 33, 638, 9, 33, 3, 33, 640, 8, 33, 1, 33, 1, 33, 1, 34, 1, 34, 1, 34,
		5, 382, 410, 483, 540, 551, 1, 62, 35, 0, 2, 4, 6, 8, 10, 12, 14, 16, 18,
		20, 22, 24, 26, 28, 30, 32, 34, 36, 38, 40, 42, 44, 46, 48, 50, 52, 54,
		56, 58, 60, 62, 64, 66, 68, 0, 13, 1, 0, 33, 37, 1, 0, 75, 75, 1, 0, 62,
		64, 2, 0, 53, 57, 62, 64, 1, 0, 53, 57, 1, 0, 53, 60, 3, 0, 58, 58, 65,
		65, 72, 72, 2, 0, 33, 37, 75, 75, 2, 1, 3, 3, 75, 75, 2, 0, 10, 11, 19,
		19, 2, 0, 8, 8, 12, 12, 1, 0, 10, 11, 2, 0, 65, 68, 72, 72, 738, 0, 91,
		1, 0, 0, 0, 2, 96, 1, 0, 0, 0, 4, 103, 1, 0, 0, 0, 6, 122, 1, 0, 0, 0,
		8, 141, 1, 0, 0, 0, 10, 154, 1, 0, 0, 0, 12, 167, 1, 0, 0, 0, 14, 171,
		1, 0, 0, 0, 16, 177, 1, 0, 0, 0, 18, 188, 1, 0, 0, 0, 20, 199, 1, 0, 0,
		0, 22, 218, 1, 0, 0, 0, 24, 222, 1, 0, 0, 0, 26, 238, 1, 0, 0, 0, 28, 251,
		1, 0, 0, 0, 30, 264, 1, 0, 0, 0, 32, 277, 1, 0, 0, 0, 34, 452, 1, 0, 0,
		0, 36, 454, 1, 0, 0, 0, 38, 461, 1, 0, 0, 0, 40, 486, 1, 0, 0, 0, 42, 496,
		1, 0, 0, 0, 44, 498, 1, 0, 0, 0, 46, 503, 1, 0, 0, 0, 48, 522, 1, 0, 0,
		0, 50, 527, 1, 0, 0, 0, 52, 543, 1, 0, 0, 0, 54, 557, 1, 0, 0, 0, 56, 564,
		1, 0, 0, 0, 58, 569, 1, 0, 0, 0, 60, 572, 1, 0, 0, 0, 62, 594, 1, 0, 0,
		0, 64, 616, 1, 0, 0, 0, 66, 620, 1, 0, 0, 0, 68, 643, 1, 0, 0, 0, 70, 90,
		5, 75, 0, 0, 71, 72, 3, 4, 2, 0, 72, 73, 5, 75, 0, 0, 73, 90, 1, 0, 0,
		0, 74, 75, 3, 6, 3, 0, 75, 76, 5, 75, 0, 0, 76, 90, 1, 0, 0, 0, 77, 78,
		3, 8, 4, 0, 78, 79, 5, 75, 0, 0, 79, 90, 1, 0, 0, 0, 80, 81, 3, 10, 5,
		0, 81, 82, 5, 75, 0, 0, 82, 90, 1, 0, 0, 0, 83, 84, 3, 34, 17, 0, 84, 85,
		5, 75, 0, 0, 85, 90, 1, 0, 0, 0, 86, 87, 3, 2, 1, 0, 87, 88, 5, 75, 0,
		0, 88, 90, 1, 0, 0, 0, 89, 70, 1, 0, 0, 0, 89, 71, 1, 0, 0, 0, 89, 74,
		1, 0, 0, 0, 89, 77, 1, 0, 0, 0, 89, 80, 1, 0, 0, 0, 89, 83, 1, 0, 0, 0,
		89, 86, 1, 0, 0, 0, 90, 93, 1, 0, 0, 0, 91, 89, 1, 0, 0, 0, 91, 92, 1,
		0, 0, 0, 92, 94, 1, 0, 0, 0, 93, 91, 1, 0, 0, 0, 94, 95, 5, 0, 0, 1, 95,
		1, 1, 0, 0, 0, 96, 100, 7, 0, 0, 0, 97, 99, 8, 1, 0, 0, 98, 97, 1, 0, 0,
		0, 99, 102, 1, 0, 0, 0, 100, 98, 1, 0, 0, 0, 100, 101, 1, 0, 0, 0, 101,
		3, 1, 0, 0, 0, 102, 100, 1, 0, 0, 0, 103, 104, 3, 12, 6, 0, 104, 117, 5,
		75, 0, 0, 105, 116, 5, 75, 0, 0, 106, 107, 3, 8, 4, 0, 107, 108, 5, 75,
		0, 0, 108, 116, 1, 0, 0, 0, 109, 110, 3, 10, 5, 0, 110, 111, 5, 75, 0,
		0, 111, 116, 1, 0, 0, 0, 112, 113, 3, 34, 17, 0, 113, 114, 5, 75, 0, 0,
		114, 116, 1, 0, 0, 0, 115, 105, 1, 0, 0, 0, 115, 106, 1, 0, 0, 0, 115,
		109, 1, 0, 0, 0, 115, 112, 1, 0, 0, 0, 116, 119, 1, 0, 0, 0, 117, 115,
		1, 0, 0, 0, 117, 118, 1, 0, 0, 0, 118, 120, 1, 0, 0, 0, 119, 117, 1, 0,
		0, 0, 120, 121, 3, 26, 13, 0, 121, 5, 1, 0, 0, 0, 122, 123, 3, 14, 7, 0,
		123, 136, 5, 75, 0, 0, 124, 135, 5, 75, 0, 0, 125, 126, 3, 8, 4, 0, 126,
		127, 5, 75, 0, 0, 127, 135, 1, 0, 0, 0, 128, 129, 3, 10, 5, 0, 129, 130,
		5, 75, 0, 0, 130, 135, 1, 0, 0, 0, 131, 132, 3, 34, 17, 0, 132, 133, 5,
		75, 0, 0, 133, 135, 1, 0, 0, 0, 134, 124, 1, 0, 0, 0, 134, 125, 1, 0, 0,
		0, 134, 128, 1, 0, 0, 0, 134, 131, 1, 0, 0, 0, 135, 138, 1, 0, 0, 0, 136,
		134, 1, 0, 0, 0, 136, 137, 1, 0, 0, 0, 137, 139, 1, 0, 0, 0, 138, 136,
		1, 0, 0, 0, 139, 140, 3, 28, 14, 0, 140, 7, 1, 0, 0, 0, 141, 142, 3, 16,
		8, 0, 142, 149, 5, 75, 0, 0, 143, 148, 5, 75, 0, 0, 144, 145, 3, 34, 17,
		0, 145, 146, 5, 75, 0, 0, 146, 148, 1, 0, 0, 0, 147, 143, 1, 0, 0, 0, 147,
		144, 1, 0, 0, 0, 148, 151, 1, 0, 0, 0, 149, 147, 1, 0, 0, 0, 149, 150,
		1, 0, 0, 0, 150, 152, 1, 0, 0, 0, 151, 149, 1, 0, 0, 0, 152, 153, 3, 30,
		15, 0, 153, 9, 1, 0, 0, 0, 154, 155, 3, 18, 9, 0, 155, 162, 5, 75, 0, 0,
		156, 161, 5, 75, 0, 0, 157, 158, 3, 34, 17, 0, 158, 159, 5, 75, 0, 0, 159,
		161, 1, 0, 0, 0, 160, 156, 1, 0, 0, 0, 160, 157, 1, 0, 0, 0, 161, 164,
		1, 0, 0, 0, 162, 160, 1, 0, 0, 0, 162, 163, 1, 0, 0, 0, 163, 165, 1, 0,
		0, 0, 164, 162, 1, 0, 0, 0, 165, 166, 3, 32, 16, 0, 166, 11, 1, 0, 0, 0,
		167, 169, 5, 28, 0, 0, 168, 170, 3, 68, 34, 0, 169, 168, 1, 0, 0, 0, 169,
		170, 1, 0, 0, 0, 170, 13, 1, 0, 0, 0, 171, 172, 5, 29, 0, 0, 172, 173,
		3, 68, 34, 0, 173, 15, 1, 0, 0, 0, 174, 176, 7, 2, 0, 0, 175, 174, 1, 0,
		0, 0, 176, 179, 1, 0, 0, 0, 177, 175, 1, 0, 0, 0, 177, 178, 1, 0, 0, 0,
		178, 180, 1, 0, 0, 0, 179, 177, 1, 0, 0, 0, 180, 181, 5, 30, 0, 0, 181,
		183, 3, 68, 34, 0, 182, 184, 3, 20, 10, 0, 183, 182, 1, 0, 0, 0, 183, 184,
		1, 0, 0, 0, 184, 17, 1, 0, 0, 0, 185, 187, 7, 3, 0, 0, 186, 185, 1, 0,
		0, 0, 187, 190, 1, 0, 0, 0, 188, 186, 1, 0, 0, 0, 188, 189, 1, 0, 0, 0,
		189, 191, 1, 0, 0, 0, 190, 188, 1, 0, 0, 0, 191, 192, 5, 31, 0, 0, 192,
		194, 3, 68, 34, 0, 193, 195, 3, 20, 10, 0, 194, 193, 1, 0, 0, 0, 194, 195,
		1, 0, 0, 0, 195, 197, 1, 0, 0, 0, 196, 198, 3, 24, 12, 0, 197, 196, 1,
		0, 0, 0, 197, 198, 1, 0, 0, 0, 198, 19, 1, 0, 0, 0, 199, 214, 5, 1, 0,
		0, 200, 203, 3, 22, 11, 0, 201, 203, 3, 68, 34, 0, 202, 200, 1, 0, 0, 0,
		202, 201, 1, 0, 0, 0, 203, 211, 1, 0, 0, 0, 204, 207, 5, 2, 0, 0, 205,
		208, 3, 22, 11, 0, 206, 208, 3, 68, 34, 0, 207, 205, 1, 0, 0, 0, 207, 206,
		1, 0, 0, 0, 208, 210, 1, 0, 0, 0, 209, 204, 1, 0, 0, 0, 210, 213, 1, 0,
		0, 0, 211, 209, 1, 0, 0, 0, 211, 212, 1, 0, 0, 0, 212, 215, 1, 0, 0, 0,
		213, 211, 1, 0, 0, 0, 214, 202, 1, 0, 0, 0, 214, 215, 1, 0, 0, 0, 215,
		216, 1, 0, 0, 0, 216, 217, 5, 3, 0, 0, 217, 21, 1, 0, 0, 0, 218, 219, 3,
		68, 34, 0, 219, 220, 5, 4, 0, 0, 220, 221, 3, 62, 31, 0, 221, 23, 1, 0,
		0, 0, 222, 223, 5, 61, 0, 0, 223, 224, 5, 1, 0, 0, 224, 225, 3, 68, 34,
		0, 225, 226, 5, 3, 0, 0, 226, 25, 1, 0, 0, 0, 227, 232, 5, 33, 0, 0, 228,
		230, 5, 28, 0, 0, 229, 231, 3, 68, 34, 0, 230, 229, 1, 0, 0, 0, 230, 231,
		1, 0, 0, 0, 231, 233, 1, 0, 0, 0, 232, 228, 1, 0, 0, 0, 232, 233, 1, 0,
		0, 0, 233, 239, 1, 0, 0, 0, 234, 236, 5, 34, 0, 0, 235, 237, 3, 68, 34,
		0, 236, 235, 1, 0, 0, 0, 236, 237, 1, 0, 0, 0, 237, 239, 1, 0, 0, 0, 238,
		227, 1, 0, 0, 0, 238, 234, 1, 0, 0, 0, 239, 27, 1, 0, 0, 0, 240, 245, 5,
		33, 0, 0, 241, 243, 5, 29, 0, 0, 242, 244, 3, 68, 34, 0, 243, 242, 1, 0,
		0, 0, 243, 244, 1, 0, 0, 0, 244, 246, 1, 0, 0, 0, 245, 241, 1, 0, 0, 0,
		245, 246, 1, 0, 0, 0, 246, 252, 1, 0, 0, 0, 247, 249, 5, 35, 0, 0, 248,
		250, 3, 68, 34, 0, 249, 248, 1, 0, 0, 0, 249, 250, 1, 0, 0, 0, 250, 252,
		1, 0, 0, 0, 251, 240, 1, 0, 0, 0, 251, 247, 1, 0, 0, 0, 252, 29, 1, 0,
		0, 0, 253, 258, 5, 33, 0, 0, 254, 256, 5, 30, 0, 0, 255, 257, 3, 68, 34,
		0, 256, 255, 1, 0, 0, 0, 256, 257, 1, 0, 0, 0, 257, 259, 1, 0, 0, 0, 258,
		254, 1, 0, 0, 0, 258, 259, 1, 0, 0, 0, 259, 265, 1, 0, 0, 0, 260, 262,
		5, 36, 0, 0, 261, 263, 3, 68, 34, 0, 262, 261, 1, 0, 0, 0, 262, 263, 1,
		0, 0, 0, 263, 265, 1, 0, 0, 0, 264, 253, 1, 0, 0, 0, 264, 260, 1, 0, 0,
		0, 265, 31, 1, 0, 0, 0, 266, 271, 5, 33, 0, 0, 267, 269, 5, 31, 0, 0, 268,
		270, 3, 68, 34, 0, 269, 268, 1, 0, 0, 0, 269, 270, 1, 0, 0, 0, 270, 272,
		1, 0, 0, 0, 271, 267, 1, 0, 0, 0, 271, 272, 1, 0, 0, 0, 272, 278, 1, 0,
		0, 0, 273, 275, 5, 37, 0, 0, 274, 276, 3, 68, 34, 0, 275, 274, 1, 0, 0,
		0, 275, 276, 1, 0, 0, 0, 276, 278, 1, 0, 0, 0, 277, 266, 1, 0, 0, 0, 277,
		273, 1, 0, 0, 0, 278, 33, 1, 0, 0, 0, 279, 280, 3, 68, 34, 0, 280, 281,
		5, 4, 0, 0, 281, 282, 3, 62, 31, 0, 282, 453, 1, 0, 0, 0, 283, 284, 3,
		36, 18, 0, 284, 285, 5, 4, 0, 0, 285, 286, 3, 62, 31, 0, 286, 453, 1, 0,
		0, 0, 287, 288, 5, 58, 0, 0, 288, 289, 5, 1, 0, 0, 289, 290, 3, 68, 34,
		0, 290, 292, 5, 3, 0, 0, 291, 293, 5, 5, 0, 0, 292, 291, 1, 0, 0, 0, 292,
		293, 1, 0, 0, 0, 293, 294, 1, 0, 0, 0, 294, 299, 3, 68, 34, 0, 295, 296,
		5, 2, 0, 0, 296, 298, 3, 68, 34, 0, 297, 295, 1, 0, 0, 0, 298, 301, 1,
		0, 0, 0, 299, 297, 1, 0, 0, 0, 299, 300, 1, 0, 0, 0, 300, 453, 1, 0, 0,
		0, 301, 299, 1, 0, 0, 0, 302, 303, 3, 68, 34, 0, 303, 304, 5, 6, 0, 0,
		304, 305, 3, 62, 31, 0, 305, 453, 1, 0, 0, 0, 306, 308, 5, 46, 0, 0, 307,
		309, 3, 56, 28, 0, 308, 307, 1, 0, 0, 0, 308, 309, 1, 0, 0, 0, 309, 314,
		1, 0, 0, 0, 310, 312, 5, 2, 0, 0, 311, 310, 1, 0, 0, 0, 311, 312, 1, 0,
		0, 0, 312, 313, 1, 0, 0, 0, 313, 315, 3, 60, 30, 0, 314, 311, 1, 0, 0,
		0, 314, 315, 1, 0, 0, 0, 315, 453, 1, 0, 0, 0, 316, 317, 5, 47, 0, 0, 317,
		318, 5, 1, 0, 0, 318, 319, 3, 58, 29, 0, 319, 321, 5, 3, 0, 0, 320, 322,
		3, 60, 30, 0, 321, 320, 1, 0, 0, 0, 321, 322, 1, 0, 0, 0, 322, 453, 1,
		0, 0, 0, 323, 324, 5, 48, 0, 0, 324, 325, 5, 1, 0, 0, 325, 326, 3, 58,
		29, 0, 326, 328, 5, 3, 0, 0, 327, 329, 3, 60, 30, 0, 328, 327, 1, 0, 0,
		0, 328, 329, 1, 0, 0, 0, 329, 453, 1, 0, 0, 0, 330, 331, 5, 49, 0, 0, 331,
		333, 3, 68, 34, 0, 332, 334, 3, 66, 33, 0, 333, 332, 1, 0, 0, 0, 333, 334,
		1, 0, 0, 0, 334, 453, 1, 0, 0, 0, 335, 453, 5, 50, 0, 0, 336, 453, 5, 32,
		0, 0, 337, 341, 5, 51, 0, 0, 338, 340, 8, 1, 0, 0, 339, 338, 1, 0, 0, 0,
		340, 343, 1, 0, 0, 0, 341, 339, 1, 0, 0, 0, 341, 342, 1, 0, 0, 0, 342,
		453, 1, 0, 0, 0, 343, 341, 1, 0, 0, 0, 344, 348, 5, 52, 0, 0, 345, 347,
		8, 1, 0, 0, 346, 345, 1, 0, 0, 0, 347, 350, 1, 0, 0, 0, 348, 346, 1, 0,
		0, 0, 348, 349, 1, 0, 0, 0, 349, 453, 1, 0, 0, 0, 350, 348, 1, 0, 0, 0,
		351, 353, 7, 4, 0, 0, 352, 354, 5, 5, 0, 0, 353, 352, 1, 0, 0, 0, 353,
		354, 1, 0, 0, 0, 354, 355, 1, 0, 0, 0, 355, 360, 3, 40, 20, 0, 356, 357,
		5, 2, 0, 0, 357, 359, 3, 40, 20, 0, 358, 356, 1, 0, 0, 0, 359, 362, 1,
		0, 0, 0, 360, 358, 1, 0, 0, 0, 360, 361, 1, 0, 0, 0, 361, 453, 1, 0, 0,
		0, 362, 360, 1, 0, 0, 0, 363, 367, 7, 5, 0, 0, 364, 366, 8, 1, 0, 0, 365,
		364, 1, 0, 0, 0, 366, 369, 1, 0, 0, 0, 367, 365, 1, 0, 0, 0, 367, 368,
		1, 0, 0, 0, 368, 453, 1, 0, 0, 0, 369, 367, 1, 0, 0, 0, 370, 371, 5, 40,
		0, 0, 371, 372, 5, 1, 0, 0, 372, 373, 3, 62, 31, 0, 373, 374, 5, 3, 0,
		0, 374, 375, 5, 41, 0, 0, 375, 382, 5, 75, 0, 0, 376, 381, 5, 75, 0, 0,
		377, 378, 3, 34, 17, 0, 378, 379, 5, 75, 0, 0, 379, 381, 1, 0, 0, 0, 380,
		376, 1, 0, 0, 0, 380, 377, 1, 0, 0, 0, 381, 384, 1, 0, 0, 0, 382, 383,
		1, 0, 0, 0, 382, 380, 1, 0, 0, 0, 383, 388, 1, 0, 0, 0, 384, 382, 1, 0,
		0, 0, 385, 387, 3, 50, 25, 0, 386, 385, 1, 0, 0, 0, 387, 390, 1, 0, 0,
		0, 388, 386, 1, 0, 0, 0, 388, 389, 1, 0, 0, 0, 389, 392, 1, 0, 0, 0, 390,
		388, 1, 0, 0, 0, 391, 393, 3, 52, 26, 0, 392, 391, 1, 0, 0, 0, 392, 393,
		1, 0, 0, 0, 393, 394, 1, 0, 0, 0, 394, 395, 3, 54, 27, 0, 395, 453, 1,
		0, 0, 0, 396, 397, 5, 40, 0, 0, 397, 398, 5, 1, 0, 0, 398, 399, 3, 62,
		31, 0, 399, 400, 5, 3, 0, 0, 400, 401, 3, 34, 17, 0, 401, 453, 1, 0, 0,
		0, 402, 403, 3, 42, 21, 0, 403, 410, 5, 75, 0, 0, 404, 409, 5, 75, 0, 0,
		405, 406, 3, 34, 17, 0, 406, 407, 5, 75, 0, 0, 407, 409, 1, 0, 0, 0, 408,
		404, 1, 0, 0, 0, 408, 405, 1, 0, 0, 0, 409, 412, 1, 0, 0, 0, 410, 411,
		1, 0, 0, 0, 410, 408, 1, 0, 0, 0, 411, 413, 1, 0, 0, 0, 412, 410, 1, 0,
		0, 0, 413, 414, 3, 48, 24, 0, 414, 453, 1, 0, 0, 0, 415, 416, 5, 65, 0,
		0, 416, 417, 5, 66, 0, 0, 417, 418, 5, 1, 0, 0, 418, 419, 3, 62, 31, 0,
		419, 420, 5, 3, 0, 0, 420, 424, 5, 75, 0, 0, 421, 423, 5, 75, 0, 0, 422,
		421, 1, 0, 0, 0, 423, 426, 1, 0, 0, 0, 424, 422, 1, 0, 0, 0, 424, 425,
		1, 0, 0, 0, 425, 428, 1, 0, 0, 0, 426, 424, 1, 0, 0, 0, 427, 429, 3, 38,
		19, 0, 428, 427, 1, 0, 0, 0, 429, 430, 1, 0, 0, 0, 430, 428, 1, 0, 0, 0,
		430, 431, 1, 0, 0, 0, 431, 435, 1, 0, 0, 0, 432, 433, 5, 33, 0, 0, 433,
		436, 5, 65, 0, 0, 434, 436, 5, 68, 0, 0, 435, 432, 1, 0, 0, 0, 435, 434,
		1, 0, 0, 0, 436, 453, 1, 0, 0, 0, 437, 438, 5, 33, 0, 0, 438, 442, 7, 6,
		0, 0, 439, 441, 8, 1, 0, 0, 440, 439, 1, 0, 0, 0, 441, 444, 1, 0, 0, 0,
		442, 440, 1, 0, 0, 0, 442, 443, 1, 0, 0, 0, 443, 453, 1, 0, 0, 0, 444,
		442, 1, 0, 0, 0, 445, 449, 8, 7, 0, 0, 446, 448, 8, 1, 0, 0, 447, 446,
		1, 0, 0, 0, 448, 451, 1, 0, 0, 0, 449, 447, 1, 0, 0, 0, 449, 450, 1, 0,
		0, 0, 450, 453, 1, 0, 0, 0, 451, 449, 1, 0, 0, 0, 452, 279, 1, 0, 0, 0,
		452, 283, 1, 0, 0, 0, 452, 287, 1, 0, 0, 0, 452, 302, 1, 0, 0, 0, 452,
		306, 1, 0, 0, 0, 452, 316, 1, 0, 0, 0, 452, 323, 1, 0, 0, 0, 452, 330,
		1, 0, 0, 0, 452, 335, 1, 0, 0, 0, 452, 336, 1, 0, 0, 0, 452, 337, 1, 0,
		0, 0, 452, 344, 1, 0, 0, 0, 452, 351, 1, 0, 0, 0, 452, 363, 1, 0, 0, 0,
		452, 370, 1, 0, 0, 0, 452, 396, 1, 0, 0, 0, 452, 402, 1, 0, 0, 0, 452,
		415, 1, 0, 0, 0, 452, 437, 1, 0, 0, 0, 452, 445, 1, 0, 0, 0, 453, 35, 1,
		0, 0, 0, 454, 457, 3, 68, 34, 0, 455, 456, 5, 7, 0, 0, 456, 458, 3, 68,
		34, 0, 457, 455, 1, 0, 0, 0, 458, 459, 1, 0, 0, 0, 459, 457, 1, 0, 0, 0,
		459, 460, 1, 0, 0, 0, 460, 37, 1, 0, 0, 0, 461, 474, 5, 66, 0, 0, 462,
		475, 5, 67, 0, 0, 463, 464, 5, 1, 0, 0, 464, 469, 3, 62, 31, 0, 465, 466,
		5, 2, 0, 0, 466, 468, 3, 62, 31, 0, 467, 465, 1, 0, 0, 0, 468, 471, 1,
		0, 0, 0, 469, 467, 1, 0, 0, 0, 469, 470, 1, 0, 0, 0, 470, 472, 1, 0, 0,
		0, 471, 469, 1, 0, 0, 0, 472, 473, 5, 3, 0, 0, 473, 475, 1, 0, 0, 0, 474,
		462, 1, 0, 0, 0, 474, 463, 1, 0, 0, 0, 475, 476, 1, 0, 0, 0, 476, 483,
		5, 75, 0, 0, 477, 482, 5, 75, 0, 0, 478, 479, 3, 34, 17, 0, 479, 480, 5,
		75, 0, 0, 480, 482, 1, 0, 0, 0, 481, 477, 1, 0, 0, 0, 481, 478, 1, 0, 0,
		0, 482, 485, 1, 0, 0, 0, 483, 484, 1, 0, 0, 0, 483, 481, 1, 0, 0, 0, 484,
		39, 1, 0, 0, 0, 485, 483, 1, 0, 0, 0, 486, 489, 3, 68, 34, 0, 487, 488,
		5, 4, 0, 0, 488, 490, 3, 62, 31, 0, 489, 487, 1, 0, 0, 0, 489, 490, 1,
		0, 0, 0, 490, 41, 1, 0, 0, 0, 491, 492, 5, 44, 0, 0, 492, 497, 3, 46, 23,
		0, 493, 494, 5, 44, 0, 0, 494, 497, 3, 44, 22, 0, 495, 497, 5, 44, 0, 0,
		496, 491, 1, 0, 0, 0, 496, 493, 1, 0, 0, 0, 496, 495, 1, 0, 0, 0, 497,
		43, 1, 0, 0, 0, 498, 499, 5, 45, 0, 0, 499, 500, 5, 1, 0, 0, 500, 501,
		3, 62, 31, 0, 501, 502, 5, 3, 0, 0, 502, 45, 1, 0, 0, 0, 503, 504, 3, 68,
		34, 0, 504, 505, 5, 4, 0, 0, 505, 510, 3, 62, 31, 0, 506, 507, 5, 2, 0,
		0, 507, 509, 3, 62, 31, 0, 508, 506, 1, 0, 0, 0, 509, 512, 1, 0, 0, 0,
		510, 508, 1, 0, 0, 0, 510, 511, 1, 0, 0, 0, 511, 47, 1, 0, 0, 0, 512, 510,
		1, 0, 0, 0, 513, 514, 5, 33, 0, 0, 514, 516, 5, 44, 0, 0, 515, 517, 3,
		68, 34, 0, 516, 515, 1, 0, 0, 0, 516, 517, 1, 0, 0, 0, 517, 523, 1, 0,
		0, 0, 518, 520, 5, 39, 0, 0, 519, 521, 3, 68, 34, 0, 520, 519, 1, 0, 0,
		0, 520, 521, 1, 0, 0, 0, 521, 523, 1, 0, 0, 0, 522, 513, 1, 0, 0, 0, 522,
		518, 1, 0, 0, 0, 523, 49, 1, 0, 0, 0, 524, 528, 5, 42, 0, 0, 525, 526,
		5, 43, 0, 0, 526, 528, 5, 40, 0, 0, 527, 524, 1, 0, 0, 0, 527, 525, 1,
		0, 0, 0, 528, 529, 1, 0, 0, 0, 529, 530, 5, 1, 0, 0, 530, 531, 3, 62, 31,
		0, 531, 532, 5, 3, 0, 0, 532, 533, 5, 41, 0, 0, 533, 540, 5, 75, 0, 0,
		534, 539, 5, 75, 0, 0, 535, 536, 3, 34, 17, 0, 536, 537, 5, 75, 0, 0, 537,
		539, 1, 0, 0, 0, 538, 534, 1, 0, 0, 0, 538, 535, 1, 0, 0, 0, 539, 542,
		1, 0, 0, 0, 540, 541, 1, 0, 0, 0, 540, 538, 1, 0, 0, 0, 541, 51, 1, 0,
		0, 0, 542, 540, 1, 0, 0, 0, 543, 544, 5, 43, 0, 0, 544, 551, 5, 75, 0,
		0, 545, 550, 5, 75, 0, 0, 546, 547, 3, 34, 17, 0, 547, 548, 5, 75, 0, 0,
		548, 550, 1, 0, 0, 0, 549, 545, 1, 0, 0, 0, 549, 546, 1, 0, 0, 0, 550,
		553, 1, 0, 0, 0, 551, 552, 1, 0, 0, 0, 551, 549, 1, 0, 0, 0, 552, 53, 1,
		0, 0, 0, 553, 551, 1, 0, 0, 0, 554, 555, 5, 33, 0, 0, 555, 558, 5, 40,
		0, 0, 556, 558, 5, 38, 0, 0, 557, 554, 1, 0, 0, 0, 557, 556, 1, 0, 0, 0,
		558, 55, 1, 0, 0, 0, 559, 565, 5, 8, 0, 0, 560, 561, 5, 1, 0, 0, 561, 562,
		3, 62, 31, 0, 562, 563, 5, 3, 0, 0, 563, 565, 1, 0, 0, 0, 564, 559, 1,
		0, 0, 0, 564, 560, 1, 0, 0, 0, 565, 57, 1, 0, 0, 0, 566, 568, 8, 8, 0,
		0, 567, 566, 1, 0, 0, 0, 568, 571, 1, 0, 0, 0, 569, 567, 1, 0, 0, 0, 569,
		570, 1, 0, 0, 0, 570, 59, 1, 0, 0, 0, 571, 569, 1, 0, 0, 0, 572, 577, 3,
		62, 31, 0, 573, 574, 5, 2, 0, 0, 574, 576, 3, 62, 31, 0, 575, 573, 1, 0,
		0, 0, 576, 579, 1, 0, 0, 0, 577, 575, 1, 0, 0, 0, 577, 578, 1, 0, 0, 0,
		578, 61, 1, 0, 0, 0, 579, 577, 1, 0, 0, 0, 580, 581, 6, 31, -1, 0, 581,
		582, 7, 9, 0, 0, 582, 595, 3, 62, 31, 14, 583, 595, 5, 70, 0, 0, 584, 595,
		5, 69, 0, 0, 585, 595, 5, 71, 0, 0, 586, 595, 5, 15, 0, 0, 587, 595, 5,
		16, 0, 0, 588, 589, 3, 68, 34, 0, 589, 590, 3, 66, 33, 0, 590, 595, 1,
		0, 0, 0, 591, 595, 3, 36, 18, 0, 592, 595, 3, 68, 34, 0, 593, 595, 3, 64,
		32, 0, 594, 580, 1, 0, 0, 0, 594, 583, 1, 0, 0, 0, 594, 584, 1, 0, 0, 0,
		594, 585, 1, 0, 0, 0, 594, 586, 1, 0, 0, 0, 594, 587, 1, 0, 0, 0, 594,
		588, 1, 0, 0, 0, 594, 591, 1, 0, 0, 0, 594, 592, 1, 0, 0, 0, 594, 593,
		1, 0, 0, 0, 595, 613, 1, 0, 0, 0, 596, 597, 10, 15, 0, 0, 597, 598, 5,
		9, 0, 0, 598, 612, 3, 62, 31, 15, 599, 600, 10, 13, 0, 0, 600, 601, 7,
		10, 0, 0, 601, 612, 3, 62, 31, 14, 602, 603, 10, 12, 0, 0, 603, 604, 7,
		11, 0, 0, 604, 612, 3, 62, 31, 13, 605, 606, 10, 11, 0, 0, 606, 607, 5,
		13, 0, 0, 607, 612, 3, 62, 31, 12, 608, 609, 10, 10, 0, 0, 609, 610, 5,
		14, 0, 0, 610, 612, 3, 62, 31, 11, 611, 596, 1, 0, 0, 0, 611, 599, 1, 0,
		0, 0, 611, 602, 1, 0, 0, 0, 611, 605, 1, 0, 0, 0, 611, 608, 1, 0, 0, 0,
		612, 615, 1, 0, 0, 0, 613, 611, 1, 0, 0, 0, 613, 614, 1, 0, 0, 0, 614,
		63, 1, 0, 0, 0, 615, 613, 1, 0, 0, 0, 616, 617, 5, 1, 0, 0, 617, 618, 3,
		62, 31, 0, 618, 619, 5, 3, 0, 0, 619, 65, 1, 0, 0, 0, 620, 639, 5, 1, 0,
		0, 621, 622, 3, 68, 34, 0, 622, 623, 5, 4, 0, 0, 623, 625, 1, 0, 0, 0,
		624, 621, 1, 0, 0, 0, 624, 625, 1, 0, 0, 0, 625, 626, 1, 0, 0, 0, 626,
		636, 3, 62, 31, 0, 627, 631, 5, 2, 0, 0, 628, 629, 3, 68, 34, 0, 629, 630,
		5, 4, 0, 0, 630, 632, 1, 0, 0, 0, 631, 628, 1, 0, 0, 0, 631, 632, 1, 0,
		0, 0, 632, 633, 1, 0, 0, 0, 633, 635, 3, 62, 31, 0, 634, 627, 1, 0, 0,
		0, 635, 638, 1, 0, 0, 0, 636, 634, 1, 0, 0, 0, 636, 637, 1, 0, 0, 0, 637,
		640, 1, 0, 0, 0, 638, 636, 1, 0, 0, 0, 639, 624, 1, 0, 0, 0, 639, 640,
		1, 0, 0, 0, 640, 641, 1, 0, 0, 0, 641, 642, 5, 3, 0, 0, 642, 67, 1, 0,
		0, 0, 643, 644, 7, 12, 0, 0, 644, 69, 1, 0, 0, 0, 89, 89, 91, 100, 115,
		117, 134, 136, 147, 149, 160, 162, 169, 177, 183, 188, 194, 197, 202, 207,
		211, 214, 230, 232, 236, 238, 243, 245, 249, 251, 256, 258, 262, 264, 269,
		271, 275, 277, 292, 299, 308, 311, 314, 321, 328, 333, 341, 348, 353, 360,
		367, 380, 382, 388, 392, 408, 410, 424, 430, 435, 442, 449, 452, 459, 469,
		474, 481, 483, 489, 496, 510, 516, 520, 522, 527, 538, 540, 549, 551, 557,
		564, 569, 577, 594, 611, 613, 624, 631, 636, 639,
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
	FortranParserSELECT         = 65
	FortranParserCASE           = 66
	FortranParserDEFAULT        = 67
	FortranParserENDSELECT      = 68
	FortranParserREAL_LITERAL   = 69
	FortranParserINT_LITERAL    = 70
	FortranParserSTRING_LITERAL = 71
	FortranParserID             = 72
	FortranParserCOMMENT        = 73
	FortranParserWS             = 74
	FortranParserNL             = 75
	FortranParserLINE_CONT      = 76
	FortranParserLEAD_CONT      = 77
	FortranParserOTHER          = 78
	FortranParserSEMI           = 79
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
	FortranParserRULE_component_ref            = 18
	FortranParserRULE_case_clause              = 19
	FortranParserRULE_init_decl_item           = 20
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
	p.SetState(91)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&65535) != 0) {
		p.SetState(89)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}

		switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 0, p.GetParserRuleContext()) {
		case 1:
			{
				p.SetState(70)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 2:
			{
				p.SetState(71)
				p.Program()
			}
			{
				p.SetState(72)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 3:
			{
				p.SetState(74)
				p.Module()
			}
			{
				p.SetState(75)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 4:
			{
				p.SetState(77)
				p.Subroutine()
			}
			{
				p.SetState(78)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 5:
			{
				p.SetState(80)
				p.Function()
			}
			{
				p.SetState(81)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 6:
			{
				p.SetState(83)
				p.Statement()
			}
			{
				p.SetState(84)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 7:
			{
				p.SetState(86)
				p.Unmatched_end()
			}
			{
				p.SetState(87)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case antlr.ATNInvalidAltNumber:
			goto errorExit
		}

		p.SetState(93)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(94)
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
		p.SetState(96)
		_la = p.GetTokenStream().LA(1)

		if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&266287972352) != 0) {
			p.GetErrorHandler().RecoverInline(p)
		} else {
			p.GetErrorHandler().ReportMatch(p)
			p.Consume()
		}
	}
	p.SetState(100)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&63487) != 0) {
		{
			p.SetState(97)
			_la = p.GetTokenStream().LA(1)

			if _la <= 0 || _la == FortranParserNL {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(102)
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
		p.SetState(103)
		p.Program_statement()
	}
	{
		p.SetState(104)
		p.MatchFast(FortranParserNL)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(117)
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
			p.SetState(115)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 3, p.GetParserRuleContext()) {
			case 1:
				{
					p.SetState(105)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 2:
				{
					p.SetState(106)
					p.Subroutine()
				}
				{
					p.SetState(107)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 3:
				{
					p.SetState(109)
					p.Function()
				}
				{
					p.SetState(110)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 4:
				{
					p.SetState(112)
					p.Statement()
				}
				{
					p.SetState(113)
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
		p.SetState(119)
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
		p.SetState(120)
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
		p.SetState(122)
		p.Module_statement()
	}
	{
		p.SetState(123)
		p.MatchFast(FortranParserNL)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(136)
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
			p.SetState(134)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 5, p.GetParserRuleContext()) {
			case 1:
				{
					p.SetState(124)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 2:
				{
					p.SetState(125)
					p.Subroutine()
				}
				{
					p.SetState(126)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 3:
				{
					p.SetState(128)
					p.Function()
				}
				{
					p.SetState(129)
					p.MatchFast(FortranParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 4:
				{
					p.SetState(131)
					p.Statement()
				}
				{
					p.SetState(132)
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
		p.SetState(138)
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
		p.SetState(139)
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
		p.SetState(141)
		p.Subroutine_statement()
	}
	{
		p.SetState(142)
		p.MatchFast(FortranParserNL)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(149)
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
			p.SetState(147)
			{
				_lookahead := p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				switch _lookahead {
				case FortranParserNL:
					{
						p.SetState(143)
						p.MatchFast(FortranParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				case FortranParserT__0, FortranParserT__1, FortranParserT__2, FortranParserT__3, FortranParserT__4, FortranParserT__5, FortranParserT__6, FortranParserT__7, FortranParserT__8, FortranParserT__9, FortranParserT__10, FortranParserT__11, FortranParserREL_OP, FortranParserLOGICAL_OP, FortranParserDOT_TRUE, FortranParserDOT_FALSE, FortranParserDOT_AND, FortranParserDOT_OR, FortranParserDOT_NOT, FortranParserDOT_EQV, FortranParserDOT_NEQV, FortranParserDOT_EQ, FortranParserDOT_NE, FortranParserDOT_LT, FortranParserDOT_LE, FortranParserDOT_GT, FortranParserDOT_GE, FortranParserPROGRAM, FortranParserMODULE, FortranParserSUBROUTINE, FortranParserFUNCTION, FortranParserCONTAINS, FortranParserEND, FortranParserENDIF, FortranParserENDDO, FortranParserIF, FortranParserTHEN, FortranParserELSEIF, FortranParserELSE, FortranParserDO, FortranParserWHILE, FortranParserPRINT, FortranParserWRITE, FortranParserREAD, FortranParserCALL, FortranParserRETURN, FortranParserUSE, FortranParserIMPLICIT, FortranParserINTEGER, FortranParserREAL, FortranParserLOGICAL, FortranParserCHARACTER, FortranParserDOUBLE, FortranParserTYPE, FortranParserCLASS, FortranParserPROCEDURE, FortranParserRESULT, FortranParserRECURSIVE, FortranParserPURE, FortranParserELEMENTAL, FortranParserSELECT, FortranParserCASE, FortranParserDEFAULT, FortranParserENDSELECT, FortranParserREAL_LITERAL, FortranParserINT_LITERAL, FortranParserSTRING_LITERAL, FortranParserID, FortranParserCOMMENT, FortranParserWS, FortranParserLINE_CONT, FortranParserLEAD_CONT, FortranParserOTHER, FortranParserSEMI:
					{
						p.SetState(144)
						p.Statement()
					}
					{
						p.SetState(145)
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
		p.SetState(151)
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
		p.SetState(152)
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
		p.SetState(154)
		p.Function_statement()
	}
	{
		p.SetState(155)
		p.MatchFast(FortranParserNL)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(162)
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
			p.SetState(160)
			{
				_lookahead := p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				switch _lookahead {
				case FortranParserNL:
					{
						p.SetState(156)
						p.MatchFast(FortranParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				case FortranParserT__0, FortranParserT__1, FortranParserT__2, FortranParserT__3, FortranParserT__4, FortranParserT__5, FortranParserT__6, FortranParserT__7, FortranParserT__8, FortranParserT__9, FortranParserT__10, FortranParserT__11, FortranParserREL_OP, FortranParserLOGICAL_OP, FortranParserDOT_TRUE, FortranParserDOT_FALSE, FortranParserDOT_AND, FortranParserDOT_OR, FortranParserDOT_NOT, FortranParserDOT_EQV, FortranParserDOT_NEQV, FortranParserDOT_EQ, FortranParserDOT_NE, FortranParserDOT_LT, FortranParserDOT_LE, FortranParserDOT_GT, FortranParserDOT_GE, FortranParserPROGRAM, FortranParserMODULE, FortranParserSUBROUTINE, FortranParserFUNCTION, FortranParserCONTAINS, FortranParserEND, FortranParserENDIF, FortranParserENDDO, FortranParserIF, FortranParserTHEN, FortranParserELSEIF, FortranParserELSE, FortranParserDO, FortranParserWHILE, FortranParserPRINT, FortranParserWRITE, FortranParserREAD, FortranParserCALL, FortranParserRETURN, FortranParserUSE, FortranParserIMPLICIT, FortranParserINTEGER, FortranParserREAL, FortranParserLOGICAL, FortranParserCHARACTER, FortranParserDOUBLE, FortranParserTYPE, FortranParserCLASS, FortranParserPROCEDURE, FortranParserRESULT, FortranParserRECURSIVE, FortranParserPURE, FortranParserELEMENTAL, FortranParserSELECT, FortranParserCASE, FortranParserDEFAULT, FortranParserENDSELECT, FortranParserREAL_LITERAL, FortranParserINT_LITERAL, FortranParserSTRING_LITERAL, FortranParserID, FortranParserCOMMENT, FortranParserWS, FortranParserLINE_CONT, FortranParserLEAD_CONT, FortranParserOTHER, FortranParserSEMI:
					{
						p.SetState(157)
						p.Statement()
					}
					{
						p.SetState(158)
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
		p.SetState(164)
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
		p.SetState(165)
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
		p.SetState(167)
		p.MatchFast(FortranParserPROGRAM)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(169)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if (int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&143) != 0 {
		{
			p.SetState(168)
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
		p.SetState(171)
		p.MatchFast(FortranParserMODULE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(172)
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
	p.SetState(177)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for (int64((_la-62)) & ^0x3f) == 0 && ((int64(1)<<(_la-62))&7) != 0 {
		{
			p.SetState(174)
			_la = p.GetTokenStream().LA(1)

			if !((int64((_la-62)) & ^0x3f) == 0 && ((int64(1)<<(_la-62))&7) != 0) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(179)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(180)
		p.MatchFast(FortranParserSUBROUTINE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(181)

		var _x = p.Ident()

		localctx.(*Subroutine_statementContext).name = _x
	}
	p.SetState(183)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserT__0 {
		{
			p.SetState(182)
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
	p.SetState(188)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for (int64((_la-53)) & ^0x3f) == 0 && ((int64(1)<<(_la-53))&3615) != 0 {
		{
			p.SetState(185)
			_la = p.GetTokenStream().LA(1)

			if !((int64((_la-53)) & ^0x3f) == 0 && ((int64(1)<<(_la-53))&3615) != 0) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(190)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(191)
		p.MatchFast(FortranParserFUNCTION)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(192)

		var _x = p.Ident()

		localctx.(*Function_statementContext).name = _x
	}
	p.SetState(194)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserT__0 {
		{
			p.SetState(193)
			p.Parameters()
		}

	}
	p.SetState(197)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserRESULT {
		{
			p.SetState(196)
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
		p.SetState(199)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(214)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if (int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&143) != 0 {
		p.SetState(202)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}

		switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 17, p.GetParserRuleContext()) {
		case 1:
			{
				p.SetState(200)
				p.Keyword_argument()
			}

		case 2:
			{
				p.SetState(201)
				p.Ident()
			}

		case antlr.ATNInvalidAltNumber:
			goto errorExit
		}
		p.SetState(211)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == FortranParserT__1 {
			{
				p.SetState(204)
				p.MatchFast(FortranParserT__1)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(207)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 18, p.GetParserRuleContext()) {
			case 1:
				{
					p.SetState(205)
					p.Keyword_argument()
				}

			case 2:
				{
					p.SetState(206)
					p.Ident()
				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

			p.SetState(213)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	}
	{
		p.SetState(216)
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
		p.SetState(218)

		var _x = p.Ident()

		localctx.(*Keyword_argumentContext).name = _x
	}
	{
		p.SetState(219)
		p.MatchFast(FortranParserT__3)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(220)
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
		p.SetState(222)
		p.MatchFast(FortranParserRESULT)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(223)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(224)
		p.Ident()
	}
	{
		p.SetState(225)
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

	p.SetState(238)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(227)
				p.MatchFast(FortranParserEND)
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

			if _la == FortranParserPROGRAM {
				{
					p.SetState(228)
					p.MatchFast(FortranParserPROGRAM)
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

				if (int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&143) != 0 {
					{
						p.SetState(229)
						p.Ident()
					}

				}

			}

		case FortranParserENDPROGRAM:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(234)
				p.MatchFast(FortranParserENDPROGRAM)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(236)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if (int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&143) != 0 {
				{
					p.SetState(235)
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

	p.SetState(251)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(240)
				p.MatchFast(FortranParserEND)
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

			if _la == FortranParserMODULE {
				{
					p.SetState(241)
					p.MatchFast(FortranParserMODULE)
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

				if (int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&143) != 0 {
					{
						p.SetState(242)
						p.Ident()
					}

				}

			}

		case FortranParserENDMODULE:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(247)
				p.MatchFast(FortranParserENDMODULE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(249)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if (int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&143) != 0 {
				{
					p.SetState(248)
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

	p.SetState(264)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(253)
				p.MatchFast(FortranParserEND)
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

			if _la == FortranParserSUBROUTINE {
				{
					p.SetState(254)
					p.MatchFast(FortranParserSUBROUTINE)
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

				if (int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&143) != 0 {
					{
						p.SetState(255)
						p.Ident()
					}

				}

			}

		case FortranParserENDSUBROUTINE:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(260)
				p.MatchFast(FortranParserENDSUBROUTINE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(262)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if (int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&143) != 0 {
				{
					p.SetState(261)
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

	p.SetState(277)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(266)
				p.MatchFast(FortranParserEND)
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

			if _la == FortranParserFUNCTION {
				{
					p.SetState(267)
					p.MatchFast(FortranParserFUNCTION)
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

				if (int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&143) != 0 {
					{
						p.SetState(268)
						p.Ident()
					}

				}

			}

		case FortranParserENDFUNCTION:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(273)
				p.MatchFast(FortranParserENDFUNCTION)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(275)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if (int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&143) != 0 {
				{
					p.SetState(274)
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

func (s *Other_statementContext) SELECT() antlr.TerminalNode {
	return s.GetToken(FortranParserSELECT, 0)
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

type Component_assignmentContext struct {
	StatementContext
	target IComponent_refContext
	right  IExpressionContext
}

func NewComponent_assignmentContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Component_assignmentContext {
	p := &Component_assignmentContext{StatementContext: *ctx.(*StatementContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_statement)
	p.parser = parser

	return p
}

func (s *Component_assignmentContext) GetTarget() IComponent_refContext { return s.target }

func (s *Component_assignmentContext) GetRight() IExpressionContext { return s.right }

func (s *Component_assignmentContext) SetTarget(v IComponent_refContext) { s.target = v }

func (s *Component_assignmentContext) SetRight(v IExpressionContext) { s.right = v }

func (s *Component_assignmentContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Component_assignmentContext) Component_ref() IComponent_refContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IComponent_refContext); ok {
			return child
		}
	}
	return nil
}

func (s *Component_assignmentContext) Expression() IExpressionContext {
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

type Derived_declarationContext struct {
	StatementContext
	_ident IIdentContext
	names  []IIdentContext
}

func NewDerived_declarationContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Derived_declarationContext {
	p := &Derived_declarationContext{StatementContext: *ctx.(*StatementContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_statement)
	p.parser = parser

	return p
}

func (s *Derived_declarationContext) Get_ident() IIdentContext { return s._ident }

func (s *Derived_declarationContext) Set_ident(v IIdentContext) { s._ident = v }

func (s *Derived_declarationContext) GetNames() []IIdentContext { return s.names }

func (s *Derived_declarationContext) SetNames(v []IIdentContext) { s.names = v }

func (s *Derived_declarationContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Derived_declarationContext) TYPE() antlr.TerminalNode {
	return s.GetToken(FortranParserTYPE, 0)
}

func (s *Derived_declarationContext) AllIdent() []IIdentContext {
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

func (s *Derived_declarationContext) Ident(i int) IIdentContext {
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

type Select_case_statementContext struct {
	StatementContext
	selector IExpressionContext
}

func NewSelect_case_statementContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Select_case_statementContext {
	p := &Select_case_statementContext{StatementContext: *ctx.(*StatementContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_statement)
	p.parser = parser

	return p
}

func (s *Select_case_statementContext) GetSelector() IExpressionContext { return s.selector }

func (s *Select_case_statementContext) SetSelector(v IExpressionContext) { s.selector = v }

func (s *Select_case_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Select_case_statementContext) AllSELECT() []antlr.TerminalNode {
	return s.GetTokens(FortranParserSELECT)
}

func (s *Select_case_statementContext) SELECT(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserSELECT, i)
}

func (s *Select_case_statementContext) CASE() antlr.TerminalNode {
	return s.GetToken(FortranParserCASE, 0)
}

func (s *Select_case_statementContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *Select_case_statementContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

func (s *Select_case_statementContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Select_case_statementContext) END() antlr.TerminalNode {
	return s.GetToken(FortranParserEND, 0)
}

func (s *Select_case_statementContext) ENDSELECT() antlr.TerminalNode {
	return s.GetToken(FortranParserENDSELECT, 0)
}

func (s *Select_case_statementContext) AllCase_clause() []ICase_clauseContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(ICase_clauseContext); ok {
			len++
		}
	}

	tst := make([]ICase_clauseContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(ICase_clauseContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Select_case_statementContext) Case_clause(i int) ICase_clauseContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(ICase_clauseContext); ok {
			if j == i {
				return child
			}
			j++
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

	p.SetState(452)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 61, p.GetParserRuleContext()) {
	case 1:
		localctx = NewAssignment_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 1)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(279)

			var _x = p.Ident()

			localctx.(*Assignment_statementContext).left = _x
		}
		{
			p.SetState(280)
			p.MatchFast(FortranParserT__3)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(281)

			var _x = p.expression(0)

			localctx.(*Assignment_statementContext).right = _x
		}

	case 2:
		localctx = NewComponent_assignmentContext(p, localctx)
		p.EnterOuterAlt(localctx, 2)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(283)

			var _x = p.Component_ref()

			localctx.(*Component_assignmentContext).target = _x
		}
		{
			p.SetState(284)
			p.MatchFast(FortranParserT__3)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(285)

			var _x = p.expression(0)

			localctx.(*Component_assignmentContext).right = _x
		}

	case 3:
		localctx = NewDerived_declarationContext(p, localctx)
		p.EnterOuterAlt(localctx, 3)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(287)
			p.MatchFast(FortranParserTYPE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(288)
			p.MatchFast(FortranParserT__0)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(289)
			p.Ident()
		}
		{
			p.SetState(290)
			p.MatchFast(FortranParserT__2)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(292)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if _la == FortranParserT__4 {
			{
				p.SetState(291)
				p.MatchFast(FortranParserT__4)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		}
		{
			p.SetState(294)

			var _x = p.Ident()

			localctx.(*Derived_declarationContext)._ident = _x
		}
		localctx.(*Derived_declarationContext).names = append(localctx.(*Derived_declarationContext).names, localctx.(*Derived_declarationContext)._ident)
		p.SetState(299)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == FortranParserT__1 {
			{
				p.SetState(295)
				p.MatchFast(FortranParserT__1)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(296)

				var _x = p.Ident()

				localctx.(*Derived_declarationContext)._ident = _x
			}
			localctx.(*Derived_declarationContext).names = append(localctx.(*Derived_declarationContext).names, localctx.(*Derived_declarationContext)._ident)

			p.SetState(301)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	case 4:
		localctx = NewPointer_assignment_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 4)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(302)

			var _x = p.Ident()

			localctx.(*Pointer_assignment_statementContext).left = _x
		}
		{
			p.SetState(303)
			p.MatchFast(FortranParserT__5)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(304)

			var _x = p.expression(0)

			localctx.(*Pointer_assignment_statementContext).right = _x
		}

	case 5:
		localctx = NewPrint_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 5)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(306)
			p.MatchFast(FortranParserPRINT)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(308)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 39, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(307)
				p.Format_identifier()
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}
		p.SetState(314)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&625670) != 0) || ((int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&255) != 0) {
			p.SetState(311)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == FortranParserT__1 {
				{
					p.SetState(310)
					p.MatchFast(FortranParserT__1)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			}
			{
				p.SetState(313)
				p.Output_item_list()
			}

		}

	case 6:
		localctx = NewWrite_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 6)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(316)
			p.MatchFast(FortranParserWRITE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(317)
			p.MatchFast(FortranParserT__0)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(318)
			p.Control_list()
		}
		{
			p.SetState(319)
			p.MatchFast(FortranParserT__2)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(321)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&625666) != 0) || ((int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&255) != 0) {
			{
				p.SetState(320)
				p.Output_item_list()
			}

		}

	case 7:
		localctx = NewRead_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 7)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(323)
			p.MatchFast(FortranParserREAD)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(324)
			p.MatchFast(FortranParserT__0)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(325)
			p.Control_list()
		}
		{
			p.SetState(326)
			p.MatchFast(FortranParserT__2)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(328)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&625666) != 0) || ((int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&255) != 0) {
			{
				p.SetState(327)
				p.Output_item_list()
			}

		}

	case 8:
		localctx = NewCall_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 8)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(330)
			p.MatchFast(FortranParserCALL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(331)

			var _x = p.Ident()

			localctx.(*Call_statementContext).sub_name = _x
		}
		p.SetState(333)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if _la == FortranParserT__0 {
			{
				p.SetState(332)

				var _x = p.Argument_list()

				localctx.(*Call_statementContext).arguments = _x
			}

		}

	case 9:
		localctx = NewReturn_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 9)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(335)
			p.MatchFast(FortranParserRETURN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 10:
		localctx = NewContains_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 10)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(336)
			p.MatchFast(FortranParserCONTAINS)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 11:
		localctx = NewUse_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 11)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(337)
			p.MatchFast(FortranParserUSE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(341)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&63487) != 0) {
			{
				p.SetState(338)
				_la = p.GetTokenStream().LA(1)

				if _la <= 0 || _la == FortranParserNL {
					p.GetErrorHandler().RecoverInline(p)
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}

			p.SetState(343)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	case 12:
		localctx = NewImplicit_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 12)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(344)
			p.MatchFast(FortranParserIMPLICIT)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(348)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&63487) != 0) {
			{
				p.SetState(345)
				_la = p.GetTokenStream().LA(1)

				if _la <= 0 || _la == FortranParserNL {
					p.GetErrorHandler().RecoverInline(p)
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}

			p.SetState(350)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	case 13:
		localctx = NewInitialized_declaration_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 13)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(351)
			_la = p.GetTokenStream().LA(1)

			if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&279223176896970752) != 0) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}
		p.SetState(353)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if _la == FortranParserT__4 {
			{
				p.SetState(352)
				p.MatchFast(FortranParserT__4)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		}
		{
			p.SetState(355)
			p.Init_decl_item()
		}
		p.SetState(360)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == FortranParserT__1 {
			{
				p.SetState(356)
				p.MatchFast(FortranParserT__1)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(357)
				p.Init_decl_item()
			}

			p.SetState(362)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	case 14:
		localctx = NewVariable_declarationContext(p, localctx)
		p.EnterOuterAlt(localctx, 14)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(363)
			_la = p.GetTokenStream().LA(1)

			if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&2296835809958952960) != 0) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}
		p.SetState(367)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&63487) != 0) {
			{
				p.SetState(364)
				_la = p.GetTokenStream().LA(1)

				if _la <= 0 || _la == FortranParserNL {
					p.GetErrorHandler().RecoverInline(p)
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}

			p.SetState(369)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	case 15:
		localctx = NewIf_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 15)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(370)
			p.MatchFast(FortranParserIF)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(371)
			p.MatchFast(FortranParserT__0)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(372)

			var _x = p.expression(0)

			localctx.(*If_statementContext).condition = _x
		}
		{
			p.SetState(373)
			p.MatchFast(FortranParserT__2)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(374)
			p.MatchFast(FortranParserTHEN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(375)
			p.MatchFast(FortranParserNL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(382)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 51, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
		for _alt != 1 && _alt != antlr.ATNInvalidAltNumber {
			if _alt == 1+1 {
				p.SetState(380)
				{
					_lookahead := p.SyncLA1For(p)
					if p.HasError() {
						goto errorExit
					}

					switch _lookahead {
					case FortranParserNL:
						{
							p.SetState(376)
							p.MatchFast(FortranParserNL)
							if p.HasError() {
								// Recognition error - abort rule
								goto errorExit
							}
						}

					case FortranParserT__0, FortranParserT__1, FortranParserT__2, FortranParserT__3, FortranParserT__4, FortranParserT__5, FortranParserT__6, FortranParserT__7, FortranParserT__8, FortranParserT__9, FortranParserT__10, FortranParserT__11, FortranParserREL_OP, FortranParserLOGICAL_OP, FortranParserDOT_TRUE, FortranParserDOT_FALSE, FortranParserDOT_AND, FortranParserDOT_OR, FortranParserDOT_NOT, FortranParserDOT_EQV, FortranParserDOT_NEQV, FortranParserDOT_EQ, FortranParserDOT_NE, FortranParserDOT_LT, FortranParserDOT_LE, FortranParserDOT_GT, FortranParserDOT_GE, FortranParserPROGRAM, FortranParserMODULE, FortranParserSUBROUTINE, FortranParserFUNCTION, FortranParserCONTAINS, FortranParserEND, FortranParserENDIF, FortranParserENDDO, FortranParserIF, FortranParserTHEN, FortranParserELSEIF, FortranParserELSE, FortranParserDO, FortranParserWHILE, FortranParserPRINT, FortranParserWRITE, FortranParserREAD, FortranParserCALL, FortranParserRETURN, FortranParserUSE, FortranParserIMPLICIT, FortranParserINTEGER, FortranParserREAL, FortranParserLOGICAL, FortranParserCHARACTER, FortranParserDOUBLE, FortranParserTYPE, FortranParserCLASS, FortranParserPROCEDURE, FortranParserRESULT, FortranParserRECURSIVE, FortranParserPURE, FortranParserELEMENTAL, FortranParserSELECT, FortranParserCASE, FortranParserDEFAULT, FortranParserENDSELECT, FortranParserREAL_LITERAL, FortranParserINT_LITERAL, FortranParserSTRING_LITERAL, FortranParserID, FortranParserCOMMENT, FortranParserWS, FortranParserLINE_CONT, FortranParserLEAD_CONT, FortranParserOTHER, FortranParserSEMI:
						{
							p.SetState(377)
							p.Statement()
						}
						{
							p.SetState(378)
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
			p.SetState(384)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 51, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}
		p.SetState(388)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 52, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
		for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
			if _alt == 1 {
				{
					p.SetState(385)
					p.Elseif_clause()
				}

			}
			p.SetState(390)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 52, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}
		p.SetState(392)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if _la == FortranParserELSE {
			{
				p.SetState(391)
				p.Else_clause()
			}

		}
		{
			p.SetState(394)
			p.End_if_statement()
		}

	case 16:
		localctx = NewIf_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 16)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(396)
			p.MatchFast(FortranParserIF)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(397)
			p.MatchFast(FortranParserT__0)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(398)

			var _x = p.expression(0)

			localctx.(*If_statementContext).condition = _x
		}
		{
			p.SetState(399)
			p.MatchFast(FortranParserT__2)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(400)
			p.Statement()
		}

	case 17:
		localctx = NewDo_loopContext(p, localctx)
		p.EnterOuterAlt(localctx, 17)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(402)
			p.Do_statement()
		}
		{
			p.SetState(403)
			p.MatchFast(FortranParserNL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(410)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 55, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
		for _alt != 1 && _alt != antlr.ATNInvalidAltNumber {
			if _alt == 1+1 {
				p.SetState(408)
				{
					_lookahead := p.SyncLA1For(p)
					if p.HasError() {
						goto errorExit
					}

					switch _lookahead {
					case FortranParserNL:
						{
							p.SetState(404)
							p.MatchFast(FortranParserNL)
							if p.HasError() {
								// Recognition error - abort rule
								goto errorExit
							}
						}

					case FortranParserT__0, FortranParserT__1, FortranParserT__2, FortranParserT__3, FortranParserT__4, FortranParserT__5, FortranParserT__6, FortranParserT__7, FortranParserT__8, FortranParserT__9, FortranParserT__10, FortranParserT__11, FortranParserREL_OP, FortranParserLOGICAL_OP, FortranParserDOT_TRUE, FortranParserDOT_FALSE, FortranParserDOT_AND, FortranParserDOT_OR, FortranParserDOT_NOT, FortranParserDOT_EQV, FortranParserDOT_NEQV, FortranParserDOT_EQ, FortranParserDOT_NE, FortranParserDOT_LT, FortranParserDOT_LE, FortranParserDOT_GT, FortranParserDOT_GE, FortranParserPROGRAM, FortranParserMODULE, FortranParserSUBROUTINE, FortranParserFUNCTION, FortranParserCONTAINS, FortranParserEND, FortranParserENDIF, FortranParserENDDO, FortranParserIF, FortranParserTHEN, FortranParserELSEIF, FortranParserELSE, FortranParserDO, FortranParserWHILE, FortranParserPRINT, FortranParserWRITE, FortranParserREAD, FortranParserCALL, FortranParserRETURN, FortranParserUSE, FortranParserIMPLICIT, FortranParserINTEGER, FortranParserREAL, FortranParserLOGICAL, FortranParserCHARACTER, FortranParserDOUBLE, FortranParserTYPE, FortranParserCLASS, FortranParserPROCEDURE, FortranParserRESULT, FortranParserRECURSIVE, FortranParserPURE, FortranParserELEMENTAL, FortranParserSELECT, FortranParserCASE, FortranParserDEFAULT, FortranParserENDSELECT, FortranParserREAL_LITERAL, FortranParserINT_LITERAL, FortranParserSTRING_LITERAL, FortranParserID, FortranParserCOMMENT, FortranParserWS, FortranParserLINE_CONT, FortranParserLEAD_CONT, FortranParserOTHER, FortranParserSEMI:
						{
							p.SetState(405)
							p.Statement()
						}
						{
							p.SetState(406)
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
			p.SetState(412)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 55, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}
		{
			p.SetState(413)
			p.End_do_loop_statement()
		}

	case 18:
		localctx = NewSelect_case_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 18)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(415)
			p.MatchFast(FortranParserSELECT)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(416)
			p.MatchFast(FortranParserCASE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(417)
			p.MatchFast(FortranParserT__0)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(418)

			var _x = p.expression(0)

			localctx.(*Select_case_statementContext).selector = _x
		}
		{
			p.SetState(419)
			p.MatchFast(FortranParserT__2)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(420)
			p.MatchFast(FortranParserNL)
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

		for _la == FortranParserNL {
			{
				p.SetState(421)
				p.MatchFast(FortranParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

			p.SetState(426)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}
		p.SetState(428)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for ok := true; ok; ok = _la == FortranParserCASE {
			{
				p.SetState(427)
				p.Case_clause()
			}

			p.SetState(430)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}
		p.SetState(435)
		{
			_lookahead := p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			switch _lookahead {
			case FortranParserEND:
				{
					p.SetState(432)
					p.MatchFast(FortranParserEND)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(433)
					p.MatchFast(FortranParserSELECT)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case FortranParserENDSELECT:
				{
					p.SetState(434)
					p.MatchFast(FortranParserENDSELECT)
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

	case 19:
		localctx = NewOther_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 19)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(437)
			p.MatchFast(FortranParserEND)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(438)
			_la = p.GetTokenStream().LA(1)

			if !((int64((_la-58)) & ^0x3f) == 0 && ((int64(1)<<(_la-58))&16513) != 0) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}
		p.SetState(442)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&63487) != 0) {
			{
				p.SetState(439)
				_la = p.GetTokenStream().LA(1)

				if _la <= 0 || _la == FortranParserNL {
					p.GetErrorHandler().RecoverInline(p)
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}

			p.SetState(444)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	case 20:
		localctx = NewOther_statementContext(p, localctx)
		p.EnterOuterAlt(localctx, 20)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		{
			p.SetState(445)
			_la = p.GetTokenStream().LA(1)

			if _la <= 0 || ((int64((_la-33)) & ^0x3f) == 0 && ((int64(1)<<(_la-33))&4398046511135) != 0) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}
		p.SetState(449)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&63487) != 0) {
			{
				p.SetState(446)
				_la = p.GetTokenStream().LA(1)

				if _la <= 0 || _la == FortranParserNL {
					p.GetErrorHandler().RecoverInline(p)
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}

			p.SetState(451)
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

// IComponent_refContext is an interface to support dynamic dispatch.
type IComponent_refContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetBase returns the base rule contexts.
	GetBase() IIdentContext

	// Get_ident returns the _ident rule contexts.
	Get_ident() IIdentContext

	// SetBase sets the base rule contexts.
	SetBase(IIdentContext)

	// Set_ident sets the _ident rule contexts.
	Set_ident(IIdentContext)

	// GetMembers returns the members rule context list.
	GetMembers() []IIdentContext

	// SetMembers sets the members rule context list.
	SetMembers([]IIdentContext)

	// Getter signatures
	AllIdent() []IIdentContext
	Ident(i int) IIdentContext

	// IsComponent_refContext differentiates from other interfaces.
	IsComponent_refContext()
}

type Component_refContext struct {
	antlr.BaseParserRuleContext
	parser  antlr.Parser
	base    IIdentContext
	_ident  IIdentContext
	members []IIdentContext
}

func NewEmptyComponent_refContext() *Component_refContext {
	var p = new(Component_refContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_component_ref
	return p
}

func InitEmptyComponent_refContext(p *Component_refContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_component_ref
}

func (*Component_refContext) IsComponent_refContext() {}

func NewComponent_refContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Component_refContext {
	var p = new(Component_refContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_component_ref

	return p
}

func (s *Component_refContext) GetParser() antlr.Parser { return s.parser }

func (s *Component_refContext) GetBase() IIdentContext { return s.base }

func (s *Component_refContext) Get_ident() IIdentContext { return s._ident }

func (s *Component_refContext) SetBase(v IIdentContext) { s.base = v }

func (s *Component_refContext) Set_ident(v IIdentContext) { s._ident = v }

func (s *Component_refContext) GetMembers() []IIdentContext { return s.members }

func (s *Component_refContext) SetMembers(v []IIdentContext) { s.members = v }

func (s *Component_refContext) AllIdent() []IIdentContext {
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

func (s *Component_refContext) Ident(i int) IIdentContext {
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

func (s *Component_refContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Component_refContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Component_ref() (localctx IComponent_refContext) {
	this := p
	_ = this

	localctx = NewComponent_refContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 36, FortranParserRULE_component_ref)
	var _alt int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(454)

		var _x = p.Ident()

		localctx.(*Component_refContext).base = _x
	}
	p.SetState(457)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = 1
	for ok := true; ok; ok = _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		switch _alt {
		case 1:
			{
				p.SetState(455)
				p.MatchFast(FortranParserT__6)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(456)

				var _x = p.Ident()

				localctx.(*Component_refContext)._ident = _x
			}
			localctx.(*Component_refContext).members = append(localctx.(*Component_refContext).members, localctx.(*Component_refContext)._ident)

		default:
			p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
			goto errorExit
		}

		p.SetState(459)
		p.SyncParser(p)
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

// ICase_clauseContext is an interface to support dynamic dispatch.
type ICase_clauseContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Get_expression returns the _expression rule contexts.
	Get_expression() IExpressionContext

	// Set_expression sets the _expression rule contexts.
	Set_expression(IExpressionContext)

	// GetLabels returns the labels rule context list.
	GetLabels() []IExpressionContext

	// SetLabels sets the labels rule context list.
	SetLabels([]IExpressionContext)

	// Getter signatures
	CASE() antlr.TerminalNode
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode
	DEFAULT() antlr.TerminalNode
	AllExpression() []IExpressionContext
	Expression(i int) IExpressionContext
	AllStatement() []IStatementContext
	Statement(i int) IStatementContext

	// IsCase_clauseContext differentiates from other interfaces.
	IsCase_clauseContext()
}

type Case_clauseContext struct {
	antlr.BaseParserRuleContext
	parser      antlr.Parser
	_expression IExpressionContext
	labels      []IExpressionContext
}

func NewEmptyCase_clauseContext() *Case_clauseContext {
	var p = new(Case_clauseContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_case_clause
	return p
}

func InitEmptyCase_clauseContext(p *Case_clauseContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = FortranParserRULE_case_clause
}

func (*Case_clauseContext) IsCase_clauseContext() {}

func NewCase_clauseContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Case_clauseContext {
	var p = new(Case_clauseContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = FortranParserRULE_case_clause

	return p
}

func (s *Case_clauseContext) GetParser() antlr.Parser { return s.parser }

func (s *Case_clauseContext) Get_expression() IExpressionContext { return s._expression }

func (s *Case_clauseContext) Set_expression(v IExpressionContext) { s._expression = v }

func (s *Case_clauseContext) GetLabels() []IExpressionContext { return s.labels }

func (s *Case_clauseContext) SetLabels(v []IExpressionContext) { s.labels = v }

func (s *Case_clauseContext) CASE() antlr.TerminalNode {
	return s.GetToken(FortranParserCASE, 0)
}

func (s *Case_clauseContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(FortranParserNL)
}

func (s *Case_clauseContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(FortranParserNL, i)
}

func (s *Case_clauseContext) DEFAULT() antlr.TerminalNode {
	return s.GetToken(FortranParserDEFAULT, 0)
}

func (s *Case_clauseContext) AllExpression() []IExpressionContext {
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

func (s *Case_clauseContext) Expression(i int) IExpressionContext {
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

func (s *Case_clauseContext) AllStatement() []IStatementContext {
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

func (s *Case_clauseContext) Statement(i int) IStatementContext {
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

func (s *Case_clauseContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Case_clauseContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *FortranParser) Case_clause() (localctx ICase_clauseContext) {
	this := p
	_ = this

	localctx = NewCase_clauseContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 38, FortranParserRULE_case_clause)
	var _la int

	var _alt int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(461)
		p.MatchFast(FortranParserCASE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(474)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserDEFAULT:
			{
				p.SetState(462)
				p.MatchFast(FortranParserDEFAULT)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case FortranParserT__0:
			{
				p.SetState(463)
				p.MatchFast(FortranParserT__0)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(464)

				var _x = p.expression(0)

				localctx.(*Case_clauseContext)._expression = _x
			}
			localctx.(*Case_clauseContext).labels = append(localctx.(*Case_clauseContext).labels, localctx.(*Case_clauseContext)._expression)
			p.SetState(469)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			for _la == FortranParserT__1 {
				{
					p.SetState(465)
					p.MatchFast(FortranParserT__1)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(466)

					var _x = p.expression(0)

					localctx.(*Case_clauseContext)._expression = _x
				}
				localctx.(*Case_clauseContext).labels = append(localctx.(*Case_clauseContext).labels, localctx.(*Case_clauseContext)._expression)

				p.SetState(471)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

			}
			{
				p.SetState(472)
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

	{
		p.SetState(476)
		p.MatchFast(FortranParserNL)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(483)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 66, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 1 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1+1 {
			p.SetState(481)
			{
				_lookahead := p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				switch _lookahead {
				case FortranParserNL:
					{
						p.SetState(477)
						p.MatchFast(FortranParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				case FortranParserT__0, FortranParserT__1, FortranParserT__2, FortranParserT__3, FortranParserT__4, FortranParserT__5, FortranParserT__6, FortranParserT__7, FortranParserT__8, FortranParserT__9, FortranParserT__10, FortranParserT__11, FortranParserREL_OP, FortranParserLOGICAL_OP, FortranParserDOT_TRUE, FortranParserDOT_FALSE, FortranParserDOT_AND, FortranParserDOT_OR, FortranParserDOT_NOT, FortranParserDOT_EQV, FortranParserDOT_NEQV, FortranParserDOT_EQ, FortranParserDOT_NE, FortranParserDOT_LT, FortranParserDOT_LE, FortranParserDOT_GT, FortranParserDOT_GE, FortranParserPROGRAM, FortranParserMODULE, FortranParserSUBROUTINE, FortranParserFUNCTION, FortranParserCONTAINS, FortranParserEND, FortranParserENDIF, FortranParserENDDO, FortranParserIF, FortranParserTHEN, FortranParserELSEIF, FortranParserELSE, FortranParserDO, FortranParserWHILE, FortranParserPRINT, FortranParserWRITE, FortranParserREAD, FortranParserCALL, FortranParserRETURN, FortranParserUSE, FortranParserIMPLICIT, FortranParserINTEGER, FortranParserREAL, FortranParserLOGICAL, FortranParserCHARACTER, FortranParserDOUBLE, FortranParserTYPE, FortranParserCLASS, FortranParserPROCEDURE, FortranParserRESULT, FortranParserRECURSIVE, FortranParserPURE, FortranParserELEMENTAL, FortranParserSELECT, FortranParserCASE, FortranParserDEFAULT, FortranParserENDSELECT, FortranParserREAL_LITERAL, FortranParserINT_LITERAL, FortranParserSTRING_LITERAL, FortranParserID, FortranParserCOMMENT, FortranParserWS, FortranParserLINE_CONT, FortranParserLEAD_CONT, FortranParserOTHER, FortranParserSEMI:
					{
						p.SetState(478)
						p.Statement()
					}
					{
						p.SetState(479)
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
		p.SetState(485)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 66, p.GetParserRuleContext())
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

	p.EnterRule(localctx, 40, FortranParserRULE_init_decl_item)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(486)

		var _x = p.Ident()

		localctx.(*Init_decl_itemContext).name = _x
	}
	p.SetState(489)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == FortranParserT__3 {
		{
			p.SetState(487)
			p.MatchFast(FortranParserT__3)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(488)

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

	p.EnterRule(localctx, 42, FortranParserRULE_do_statement)
	p.SetState(496)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 68, p.GetParserRuleContext()) {
	case 1:
		p.EnterOuterAlt(localctx, 1)
		{
			p.SetState(491)
			p.MatchFast(FortranParserDO)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(492)
			p.Loop_control_expression()
		}

	case 2:
		p.EnterOuterAlt(localctx, 2)
		{
			p.SetState(493)
			p.MatchFast(FortranParserDO)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(494)
			p.While_statement()
		}

	case 3:
		p.EnterOuterAlt(localctx, 3)
		{
			p.SetState(495)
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
		p.SetState(498)
		p.MatchFast(FortranParserWHILE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(499)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(500)

		var _x = p.expression(0)

		localctx.(*While_statementContext).condition = _x
	}
	{
		p.SetState(501)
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
		p.SetState(503)
		p.Ident()
	}
	{
		p.SetState(504)
		p.MatchFast(FortranParserT__3)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(505)
		p.expression(0)
	}
	p.SetState(510)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == FortranParserT__1 {
		{
			p.SetState(506)
			p.MatchFast(FortranParserT__1)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(507)
			p.expression(0)
		}

		p.SetState(512)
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
	var _la int

	p.SetState(522)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(513)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(514)
				p.MatchFast(FortranParserDO)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(516)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if (int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&143) != 0 {
				{
					p.SetState(515)
					p.Ident()
				}

			}

		case FortranParserENDDO:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(518)
				p.MatchFast(FortranParserENDDO)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(520)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if (int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&143) != 0 {
				{
					p.SetState(519)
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

	p.EnterRule(localctx, 50, FortranParserRULE_elseif_clause)
	var _alt int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(527)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserELSEIF:
			{
				p.SetState(524)
				p.MatchFast(FortranParserELSEIF)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case FortranParserELSE:
			{
				p.SetState(525)
				p.MatchFast(FortranParserELSE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(526)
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
		p.SetState(529)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(530)

		var _x = p.expression(0)

		localctx.(*Elseif_clauseContext).condition = _x
	}
	{
		p.SetState(531)
		p.MatchFast(FortranParserT__2)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(532)
		p.MatchFast(FortranParserTHEN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(533)
		p.MatchFast(FortranParserNL)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(540)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 75, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 1 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1+1 {
			p.SetState(538)
			{
				_lookahead := p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				switch _lookahead {
				case FortranParserNL:
					{
						p.SetState(534)
						p.MatchFast(FortranParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				case FortranParserT__0, FortranParserT__1, FortranParserT__2, FortranParserT__3, FortranParserT__4, FortranParserT__5, FortranParserT__6, FortranParserT__7, FortranParserT__8, FortranParserT__9, FortranParserT__10, FortranParserT__11, FortranParserREL_OP, FortranParserLOGICAL_OP, FortranParserDOT_TRUE, FortranParserDOT_FALSE, FortranParserDOT_AND, FortranParserDOT_OR, FortranParserDOT_NOT, FortranParserDOT_EQV, FortranParserDOT_NEQV, FortranParserDOT_EQ, FortranParserDOT_NE, FortranParserDOT_LT, FortranParserDOT_LE, FortranParserDOT_GT, FortranParserDOT_GE, FortranParserPROGRAM, FortranParserMODULE, FortranParserSUBROUTINE, FortranParserFUNCTION, FortranParserCONTAINS, FortranParserEND, FortranParserENDIF, FortranParserENDDO, FortranParserIF, FortranParserTHEN, FortranParserELSEIF, FortranParserELSE, FortranParserDO, FortranParserWHILE, FortranParserPRINT, FortranParserWRITE, FortranParserREAD, FortranParserCALL, FortranParserRETURN, FortranParserUSE, FortranParserIMPLICIT, FortranParserINTEGER, FortranParserREAL, FortranParserLOGICAL, FortranParserCHARACTER, FortranParserDOUBLE, FortranParserTYPE, FortranParserCLASS, FortranParserPROCEDURE, FortranParserRESULT, FortranParserRECURSIVE, FortranParserPURE, FortranParserELEMENTAL, FortranParserSELECT, FortranParserCASE, FortranParserDEFAULT, FortranParserENDSELECT, FortranParserREAL_LITERAL, FortranParserINT_LITERAL, FortranParserSTRING_LITERAL, FortranParserID, FortranParserCOMMENT, FortranParserWS, FortranParserLINE_CONT, FortranParserLEAD_CONT, FortranParserOTHER, FortranParserSEMI:
					{
						p.SetState(535)
						p.Statement()
					}
					{
						p.SetState(536)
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
		p.SetState(542)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 75, p.GetParserRuleContext())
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
	var _alt int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(543)
		p.MatchFast(FortranParserELSE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(544)
		p.MatchFast(FortranParserNL)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(551)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 77, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 1 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1+1 {
			p.SetState(549)
			{
				_lookahead := p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				switch _lookahead {
				case FortranParserNL:
					{
						p.SetState(545)
						p.MatchFast(FortranParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				case FortranParserT__0, FortranParserT__1, FortranParserT__2, FortranParserT__3, FortranParserT__4, FortranParserT__5, FortranParserT__6, FortranParserT__7, FortranParserT__8, FortranParserT__9, FortranParserT__10, FortranParserT__11, FortranParserREL_OP, FortranParserLOGICAL_OP, FortranParserDOT_TRUE, FortranParserDOT_FALSE, FortranParserDOT_AND, FortranParserDOT_OR, FortranParserDOT_NOT, FortranParserDOT_EQV, FortranParserDOT_NEQV, FortranParserDOT_EQ, FortranParserDOT_NE, FortranParserDOT_LT, FortranParserDOT_LE, FortranParserDOT_GT, FortranParserDOT_GE, FortranParserPROGRAM, FortranParserMODULE, FortranParserSUBROUTINE, FortranParserFUNCTION, FortranParserCONTAINS, FortranParserEND, FortranParserENDIF, FortranParserENDDO, FortranParserIF, FortranParserTHEN, FortranParserELSEIF, FortranParserELSE, FortranParserDO, FortranParserWHILE, FortranParserPRINT, FortranParserWRITE, FortranParserREAD, FortranParserCALL, FortranParserRETURN, FortranParserUSE, FortranParserIMPLICIT, FortranParserINTEGER, FortranParserREAL, FortranParserLOGICAL, FortranParserCHARACTER, FortranParserDOUBLE, FortranParserTYPE, FortranParserCLASS, FortranParserPROCEDURE, FortranParserRESULT, FortranParserRECURSIVE, FortranParserPURE, FortranParserELEMENTAL, FortranParserSELECT, FortranParserCASE, FortranParserDEFAULT, FortranParserENDSELECT, FortranParserREAL_LITERAL, FortranParserINT_LITERAL, FortranParserSTRING_LITERAL, FortranParserID, FortranParserCOMMENT, FortranParserWS, FortranParserLINE_CONT, FortranParserLEAD_CONT, FortranParserOTHER, FortranParserSEMI:
					{
						p.SetState(546)
						p.Statement()
					}
					{
						p.SetState(547)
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
		p.SetState(553)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 77, p.GetParserRuleContext())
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
	p.SetState(557)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserEND:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(554)
				p.MatchFast(FortranParserEND)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(555)
				p.MatchFast(FortranParserIF)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case FortranParserENDIF:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(556)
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
	p.SetState(564)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case FortranParserT__7:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(559)
				p.MatchFast(FortranParserT__7)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case FortranParserT__0:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(560)
				p.MatchFast(FortranParserT__0)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(561)
				p.expression(0)
			}
			{
				p.SetState(562)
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
	p.SetState(569)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-10) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&63487) != 0) {
		{
			p.SetState(566)
			_la = p.GetTokenStream().LA(1)

			if _la <= 0 || _la == FortranParserEOF || _la == FortranParserT__2 || _la == FortranParserNL {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(571)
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
		p.SetState(572)
		p.expression(0)
	}
	p.SetState(577)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == FortranParserT__1 {
		{
			p.SetState(573)
			p.MatchFast(FortranParserT__1)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(574)
			p.expression(0)
		}

		p.SetState(579)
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

func (s *IdentifierContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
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

type Component_expressionContext struct {
	ExpressionContext
}

func NewComponent_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Component_expressionContext {
	p := &Component_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(FortranParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Component_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Component_expressionContext) Component_ref() IComponent_refContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IComponent_refContext); ok {
			return child
		}
	}
	return nil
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
	p.SetState(594)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 82, p.GetParserRuleContext()) {
	case 1:
		localctx = NewUnary_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx

		{
			p.SetState(581)

			var _lt = p.GetTokenStream().LT(1)

			localctx.(*Unary_expressionContext).operator = _lt

			_la = p.GetTokenStream().LA(1)

			if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&527360) != 0) {
				var _ri = p.GetErrorHandler().RecoverInline(p)

				localctx.(*Unary_expressionContext).operator = _ri
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}
		{
			p.SetState(582)

			var _x = p.expression(14)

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
			p.SetState(583)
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
			p.SetState(584)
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
			p.SetState(585)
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
			p.SetState(586)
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
			p.SetState(587)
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
			p.SetState(588)

			var _x = p.Ident()

			localctx.(*Function_callContext).func_name = _x
		}
		{
			p.SetState(589)

			var _x = p.Argument_list()

			localctx.(*Function_callContext).arguments = _x
		}

	case 8:
		localctx = NewComponent_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(591)
			p.Component_ref()
		}

	case 9:
		localctx = NewIdentifierContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(592)
			p.Ident()
		}

	case 10:
		localctx = NewParen_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(593)
			p.Parenthesized_expression()
		}

	case antlr.ATNInvalidAltNumber:
		goto errorExit
	}
	p.GetParserRuleContext().SetStop(p.GetTokenStream().LT(-1))
	p.SetState(613)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 84, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			if len(p.GetParseListeners()) != 0 {
				p.TriggerExitRuleEvent()
			}
			_prevctx = localctx
			p.SetState(611)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 83, p.GetParserRuleContext()) {
			case 1:
				localctx = func() *Math_expressionContext {
					return NewMath_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Math_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(596)

				if !(p.Precpred(p.GetParserRuleContext(), 15)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 15)", ""))
					goto errorExit
				}
				{
					p.SetState(597)

					var _m = p.MatchFast(FortranParserT__8)

					localctx.(*Math_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(598)

					var _x = p.expression(15)

					localctx.(*Math_expressionContext).right = _x
				}

			case 2:
				localctx = func() *Math_expressionContext {
					return NewMath_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Math_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(599)

				if !(p.Precpred(p.GetParserRuleContext(), 13)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 13)", ""))
					goto errorExit
				}
				{
					p.SetState(600)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Math_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !(_la == FortranParserT__7 || _la == FortranParserT__11) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Math_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(601)

					var _x = p.expression(14)

					localctx.(*Math_expressionContext).right = _x
				}

			case 3:
				localctx = func() *Math_expressionContext {
					return NewMath_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Math_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(602)

				if !(p.Precpred(p.GetParserRuleContext(), 12)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 12)", ""))
					goto errorExit
				}
				{
					p.SetState(603)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Math_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !(_la == FortranParserT__9 || _la == FortranParserT__10) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Math_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(604)

					var _x = p.expression(13)

					localctx.(*Math_expressionContext).right = _x
				}

			case 4:
				localctx = func() *Relational_expressionContext {
					return NewRelational_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Relational_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(605)

				if !(p.Precpred(p.GetParserRuleContext(), 11)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 11)", ""))
					goto errorExit
				}
				{
					p.SetState(606)

					var _m = p.MatchFast(FortranParserREL_OP)

					localctx.(*Relational_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(607)

					var _x = p.expression(12)

					localctx.(*Relational_expressionContext).right = _x
				}

			case 5:
				localctx = func() *Logical_expressionContext {
					return NewLogical_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Logical_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, FortranParserRULE_expression)
				p.SetState(608)

				if !(p.Precpred(p.GetParserRuleContext(), 10)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 10)", ""))
					goto errorExit
				}
				{
					p.SetState(609)

					var _m = p.MatchFast(FortranParserLOGICAL_OP)

					localctx.(*Logical_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(610)

					var _x = p.expression(11)

					localctx.(*Logical_expressionContext).right = _x
				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

		}
		p.SetState(615)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 84, p.GetParserRuleContext())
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
		p.SetState(616)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(617)
		p.expression(0)
	}
	{
		p.SetState(618)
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

	p.EnterRule(localctx, 66, FortranParserRULE_argument_list)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(620)
		p.MatchFast(FortranParserT__0)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(639)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&625666) != 0) || ((int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&255) != 0) {
		p.SetState(624)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 85, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(621)
				p.Ident()
			}
			{
				p.SetState(622)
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
			p.SetState(626)
			p.expression(0)
		}
		p.SetState(636)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == FortranParserT__1 {
			{
				p.SetState(627)
				p.MatchFast(FortranParserT__1)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(631)
			p.SyncParser(p)

			if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 86, p.GetParserRuleContext()) == 1 {
				{
					p.SetState(628)
					p.Ident()
				}
				{
					p.SetState(629)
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
				p.SetState(633)
				p.expression(0)
			}

			p.SetState(638)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	}
	{
		p.SetState(641)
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
	SELECT() antlr.TerminalNode
	CASE() antlr.TerminalNode
	DEFAULT() antlr.TerminalNode
	ENDSELECT() antlr.TerminalNode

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

func (s *IdentContext) SELECT() antlr.TerminalNode {
	return s.GetToken(FortranParserSELECT, 0)
}

func (s *IdentContext) CASE() antlr.TerminalNode {
	return s.GetToken(FortranParserCASE, 0)
}

func (s *IdentContext) DEFAULT() antlr.TerminalNode {
	return s.GetToken(FortranParserDEFAULT, 0)
}

func (s *IdentContext) ENDSELECT() antlr.TerminalNode {
	return s.GetToken(FortranParserENDSELECT, 0)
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
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(643)
		_la = p.GetTokenStream().LA(1)

		if !((int64((_la-65)) & ^0x3f) == 0 && ((int64(1)<<(_la-65))&143) != 0) {
			p.GetErrorHandler().RecoverInline(p)
		} else {
			p.GetErrorHandler().ReportMatch(p)
			p.Consume()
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
		return p.Precpred(p.GetParserRuleContext(), 15)

	case 1:
		return p.Precpred(p.GetParserRuleContext(), 13)

	case 2:
		return p.Precpred(p.GetParserRuleContext(), 12)

	case 3:
		return p.Precpred(p.GetParserRuleContext(), 11)

	case 4:
		return p.Precpred(p.GetParserRuleContext(), 10)

	default:
		panic("No predicate with index: " + fmt.Sprint(predIndex))
	}
}
