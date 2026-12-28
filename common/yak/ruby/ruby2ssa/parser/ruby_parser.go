// Code generated from ./RubyParser.g4 by ANTLR 4.13.2. DO NOT EDIT.

package rubyparser // RubyParser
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

type RubyParser struct {
	*antlr.BaseParser
}

var RubyParserParserStaticData struct {
	once                   sync.Once
	serializedATN          []int32
	LiteralNames           []string
	SymbolicNames          []string
	RuleNames              []string
	PredictionContextCache *antlr.PredictionContextCache
	atn                    *antlr.ATN
	decisionToDFA          []*antlr.DFA
}

func rubyparserParserInit() {
	staticData := &RubyParserParserStaticData
	staticData.LiteralNames = []string{
		"", "", "'puts'", "'print'", "'p'", "'def'", "'end'", "'class'", "'module'",
		"'if'", "'elsif'", "'else'", "'unless'", "'while'", "'until'", "'for'",
		"'in'", "'do'", "'then'", "'return'", "'break'", "'next'", "'redo'",
		"'retry'", "'true'", "'false'", "'nil'", "", "", "", "", "", "", "",
		"", "", "", "", "", "", "", "", "", "", "'='", "", "", "'==='", "",
		"", "", "", "", "'<=>'", "'=~'", "'!~'", "", "", "'&'", "'|'", "'^'",
		"'<<'", "'>>'", "'!'", "'~'", "'=>'", "':'", "','", "'.'", "", "", "'['",
		"']'", "'{'", "", "", "", "", "", "", "", "'#'", "", "'#{'", "", "",
		"", "", "';'",
	}
	staticData.SymbolicNames = []string{
		"", "EXTENSION", "PUTS", "PRINT", "P", "DEF", "END", "CLASS", "MODULE",
		"IF", "ELSIF", "ELSE", "UNLESS", "WHILE", "UNTIL", "FOR", "IN", "DO",
		"THEN", "RETURN", "BREAK", "NEXT", "REDO", "RETRY", "TRUE", "FALSE",
		"NIL", "IDENT", "CONST", "IVAR", "CVAR", "GVAR", "SYMBOL", "FLOAT",
		"INT", "SQ_STRING", "COMMAND_STRING", "STRING_OPEN", "PLUS", "MINUS",
		"STAR", "SLASH", "PERCENT", "POW", "ASSIGN", "OP_ASSIGN", "EQ", "EQQ",
		"NEQ", "LT", "LE", "GT", "GE", "CMP", "MATCH", "NMATCH", "ANDAND", "OROR",
		"AMP", "PIPE", "CARET", "LSHIFT", "RSHIFT", "BANG", "TILDE", "ARROW",
		"COLON", "COMMA", "DOT", "LPAREN", "RPAREN", "LBRACK", "RBRACK", "LBRACE",
		"RBRACE", "NL", "LINE_CONT", "COMMENT", "WS", "STRING_CLOSE", "DQ_TEXT",
		"DQ_HASH", "ESCAPE_SEQ", "INTERP_OPEN", "DQ_ANY", "INTERP_CLOSE", "I_WS",
		"I_ANY", "SEMI",
	}
	staticData.RuleNames = []string{
		"program", "other_line", "body_statement", "body_extension", "statement",
		"expression", "elsif_branch", "else_branch", "for_pattern", "for_value",
		"method_parameters", "call_arguments", "argument_list", "bare_arguments",
		"call_block", "block_parameters", "array", "hash", "pair", "hash_key_symbol",
		"string", "string_content", "escape_sequence", "interpolation", "ident",
		"method_name", "command_name", "constant_name",
	}
	staticData.PredictionContextCache = antlr.NewPredictionContextCache()
	staticData.serializedATN = []int32{
		4, 1, 88, 456, 2, 0, 7, 0, 2, 1, 7, 1, 2, 2, 7, 2, 2, 3, 7, 3, 2, 4, 7,
		4, 2, 5, 7, 5, 2, 6, 7, 6, 2, 7, 7, 7, 2, 8, 7, 8, 2, 9, 7, 9, 2, 10, 7,
		10, 2, 11, 7, 11, 2, 12, 7, 12, 2, 13, 7, 13, 2, 14, 7, 14, 2, 15, 7, 15,
		2, 16, 7, 16, 2, 17, 7, 17, 2, 18, 7, 18, 2, 19, 7, 19, 2, 20, 7, 20, 2,
		21, 7, 21, 2, 22, 7, 22, 2, 23, 7, 23, 2, 24, 7, 24, 2, 25, 7, 25, 2, 26,
		7, 26, 2, 27, 7, 27, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 5, 0, 64,
		8, 0, 10, 0, 12, 0, 67, 9, 0, 1, 0, 1, 0, 1, 1, 4, 1, 72, 8, 1, 11, 1,
		12, 1, 73, 1, 2, 5, 2, 77, 8, 2, 10, 2, 12, 2, 80, 9, 2, 1, 2, 1, 2, 4,
		2, 84, 8, 2, 11, 2, 12, 2, 85, 1, 2, 1, 2, 4, 2, 90, 8, 2, 11, 2, 12, 2,
		91, 5, 2, 94, 8, 2, 10, 2, 12, 2, 97, 9, 2, 1, 2, 3, 2, 100, 8, 2, 1, 3,
		1, 3, 5, 3, 104, 8, 3, 10, 3, 12, 3, 107, 9, 3, 1, 4, 1, 4, 1, 5, 1, 5,
		1, 5, 1, 5, 3, 5, 115, 8, 5, 1, 5, 1, 5, 1, 5, 3, 5, 120, 8, 5, 1, 5, 1,
		5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1,
		5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 3, 5, 145, 8,
		5, 1, 5, 1, 5, 5, 5, 149, 8, 5, 10, 5, 12, 5, 152, 9, 5, 1, 5, 3, 5, 155,
		8, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 3, 5, 162, 8, 5, 1, 5, 1, 5, 3, 5,
		166, 8, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 3, 5, 173, 8, 5, 1, 5, 1, 5, 1,
		5, 1, 5, 1, 5, 1, 5, 3, 5, 181, 8, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1,
		5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 3, 5, 196, 8, 5, 1, 5, 1,
		5, 3, 5, 200, 8, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 3, 5, 209,
		8, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 3, 5,
		221, 8, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 3, 5, 231, 8,
		5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1,
		5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1,
		5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1,
		5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 3, 5, 278, 8,
		5, 1, 5, 3, 5, 281, 8, 5, 5, 5, 283, 8, 5, 10, 5, 12, 5, 286, 9, 5, 1,
		6, 1, 6, 1, 6, 3, 6, 291, 8, 6, 1, 6, 1, 6, 5, 6, 295, 8, 6, 10, 6, 12,
		6, 298, 9, 6, 1, 6, 3, 6, 301, 8, 6, 1, 7, 1, 7, 1, 7, 1, 8, 1, 8, 1, 9,
		1, 9, 1, 10, 1, 10, 1, 10, 1, 10, 5, 10, 314, 8, 10, 10, 10, 12, 10, 317,
		9, 10, 3, 10, 319, 8, 10, 1, 10, 1, 10, 1, 11, 1, 11, 3, 11, 325, 8, 11,
		1, 12, 1, 12, 1, 12, 1, 12, 5, 12, 331, 8, 12, 10, 12, 12, 12, 334, 9,
		12, 3, 12, 336, 8, 12, 1, 12, 1, 12, 1, 13, 1, 13, 1, 13, 5, 13, 343, 8,
		13, 10, 13, 12, 13, 346, 9, 13, 1, 14, 1, 14, 3, 14, 350, 8, 14, 1, 14,
		1, 14, 1, 14, 1, 14, 1, 14, 3, 14, 357, 8, 14, 1, 14, 1, 14, 1, 14, 3,
		14, 362, 8, 14, 1, 15, 1, 15, 1, 15, 1, 15, 5, 15, 368, 8, 15, 10, 15,
		12, 15, 371, 9, 15, 1, 15, 1, 15, 1, 16, 1, 16, 1, 16, 1, 16, 5, 16, 379,
		8, 16, 10, 16, 12, 16, 382, 9, 16, 3, 16, 384, 8, 16, 1, 16, 1, 16, 1,
		17, 1, 17, 1, 17, 1, 17, 5, 17, 392, 8, 17, 10, 17, 12, 17, 395, 9, 17,
		3, 17, 397, 8, 17, 1, 17, 1, 17, 1, 18, 1, 18, 1, 18, 1, 18, 1, 18, 1,
		18, 1, 18, 1, 18, 1, 18, 1, 18, 1, 18, 3, 18, 412, 8, 18, 1, 19, 1, 19,
		1, 20, 1, 20, 1, 20, 1, 20, 5, 20, 420, 8, 20, 10, 20, 12, 20, 423, 9,
		20, 1, 20, 1, 20, 1, 20, 3, 20, 428, 8, 20, 1, 21, 1, 21, 1, 22, 1, 22,
		1, 23, 1, 23, 1, 23, 1, 23, 1, 24, 1, 24, 1, 25, 1, 25, 1, 26, 1, 26, 1,
		27, 1, 27, 1, 27, 1, 27, 5, 27, 448, 8, 27, 10, 27, 12, 27, 451, 9, 27,
		1, 27, 3, 27, 454, 8, 27, 1, 27, 0, 1, 10, 28, 0, 2, 4, 6, 8, 10, 12, 14,
		16, 18, 20, 22, 24, 26, 28, 30, 32, 34, 36, 38, 40, 42, 44, 46, 48, 50,
		52, 54, 0, 12, 1, 1, 75, 75, 1, 0, 75, 75, 3, 0, 6, 6, 10, 11, 74, 75,
		2, 0, 38, 39, 63, 64, 1, 0, 40, 42, 1, 0, 38, 39, 1, 0, 61, 62, 1, 0, 49,
		53, 2, 0, 46, 48, 54, 55, 1, 0, 59, 60, 1, 0, 80, 81, 1, 0, 2, 4, 524,
		0, 65, 1, 0, 0, 0, 2, 71, 1, 0, 0, 0, 4, 78, 1, 0, 0, 0, 6, 101, 1, 0,
		0, 0, 8, 108, 1, 0, 0, 0, 10, 230, 1, 0, 0, 0, 12, 287, 1, 0, 0, 0, 14,
		302, 1, 0, 0, 0, 16, 305, 1, 0, 0, 0, 18, 307, 1, 0, 0, 0, 20, 309, 1,
		0, 0, 0, 22, 324, 1, 0, 0, 0, 24, 326, 1, 0, 0, 0, 26, 339, 1, 0, 0, 0,
		28, 361, 1, 0, 0, 0, 30, 363, 1, 0, 0, 0, 32, 374, 1, 0, 0, 0, 34, 387,
		1, 0, 0, 0, 36, 411, 1, 0, 0, 0, 38, 413, 1, 0, 0, 0, 40, 427, 1, 0, 0,
		0, 42, 429, 1, 0, 0, 0, 44, 431, 1, 0, 0, 0, 46, 433, 1, 0, 0, 0, 48, 437,
		1, 0, 0, 0, 50, 439, 1, 0, 0, 0, 52, 441, 1, 0, 0, 0, 54, 453, 1, 0, 0,
		0, 56, 64, 5, 75, 0, 0, 57, 58, 3, 8, 4, 0, 58, 59, 5, 75, 0, 0, 59, 64,
		1, 0, 0, 0, 60, 61, 3, 2, 1, 0, 61, 62, 7, 0, 0, 0, 62, 64, 1, 0, 0, 0,
		63, 56, 1, 0, 0, 0, 63, 57, 1, 0, 0, 0, 63, 60, 1, 0, 0, 0, 64, 67, 1,
		0, 0, 0, 65, 63, 1, 0, 0, 0, 65, 66, 1, 0, 0, 0, 66, 68, 1, 0, 0, 0, 67,
		65, 1, 0, 0, 0, 68, 69, 5, 0, 0, 1, 69, 1, 1, 0, 0, 0, 70, 72, 8, 1, 0,
		0, 71, 70, 1, 0, 0, 0, 72, 73, 1, 0, 0, 0, 73, 71, 1, 0, 0, 0, 73, 74,
		1, 0, 0, 0, 74, 3, 1, 0, 0, 0, 75, 77, 5, 75, 0, 0, 76, 75, 1, 0, 0, 0,
		77, 80, 1, 0, 0, 0, 78, 76, 1, 0, 0, 0, 78, 79, 1, 0, 0, 0, 79, 95, 1,
		0, 0, 0, 80, 78, 1, 0, 0, 0, 81, 83, 3, 8, 4, 0, 82, 84, 5, 75, 0, 0, 83,
		82, 1, 0, 0, 0, 84, 85, 1, 0, 0, 0, 85, 83, 1, 0, 0, 0, 85, 86, 1, 0, 0,
		0, 86, 94, 1, 0, 0, 0, 87, 89, 3, 6, 3, 0, 88, 90, 5, 75, 0, 0, 89, 88,
		1, 0, 0, 0, 90, 91, 1, 0, 0, 0, 91, 89, 1, 0, 0, 0, 91, 92, 1, 0, 0, 0,
		92, 94, 1, 0, 0, 0, 93, 81, 1, 0, 0, 0, 93, 87, 1, 0, 0, 0, 94, 97, 1,
		0, 0, 0, 95, 93, 1, 0, 0, 0, 95, 96, 1, 0, 0, 0, 96, 99, 1, 0, 0, 0, 97,
		95, 1, 0, 0, 0, 98, 100, 3, 8, 4, 0, 99, 98, 1, 0, 0, 0, 99, 100, 1, 0,
		0, 0, 100, 5, 1, 0, 0, 0, 101, 105, 8, 2, 0, 0, 102, 104, 8, 1, 0, 0, 103,
		102, 1, 0, 0, 0, 104, 107, 1, 0, 0, 0, 105, 103, 1, 0, 0, 0, 105, 106,
		1, 0, 0, 0, 106, 7, 1, 0, 0, 0, 107, 105, 1, 0, 0, 0, 108, 109, 3, 10,
		5, 0, 109, 9, 1, 0, 0, 0, 110, 111, 6, 5, -1, 0, 111, 112, 3, 50, 25, 0,
		112, 114, 3, 24, 12, 0, 113, 115, 3, 28, 14, 0, 114, 113, 1, 0, 0, 0, 114,
		115, 1, 0, 0, 0, 115, 231, 1, 0, 0, 0, 116, 117, 3, 52, 26, 0, 117, 119,
		3, 26, 13, 0, 118, 120, 3, 28, 14, 0, 119, 118, 1, 0, 0, 0, 119, 120, 1,
		0, 0, 0, 120, 231, 1, 0, 0, 0, 121, 122, 7, 3, 0, 0, 122, 231, 3, 10, 5,
		41, 123, 124, 5, 69, 0, 0, 124, 125, 3, 10, 5, 0, 125, 126, 5, 70, 0, 0,
		126, 231, 1, 0, 0, 0, 127, 231, 5, 27, 0, 0, 128, 231, 5, 28, 0, 0, 129,
		231, 5, 29, 0, 0, 130, 231, 5, 31, 0, 0, 131, 231, 5, 30, 0, 0, 132, 231,
		5, 34, 0, 0, 133, 231, 5, 33, 0, 0, 134, 231, 5, 32, 0, 0, 135, 231, 3,
		40, 20, 0, 136, 231, 3, 32, 16, 0, 137, 231, 3, 34, 17, 0, 138, 231, 5,
		24, 0, 0, 139, 231, 5, 25, 0, 0, 140, 231, 5, 26, 0, 0, 141, 142, 5, 9,
		0, 0, 142, 144, 3, 10, 5, 0, 143, 145, 5, 18, 0, 0, 144, 143, 1, 0, 0,
		0, 144, 145, 1, 0, 0, 0, 145, 146, 1, 0, 0, 0, 146, 150, 3, 4, 2, 0, 147,
		149, 3, 12, 6, 0, 148, 147, 1, 0, 0, 0, 149, 152, 1, 0, 0, 0, 150, 148,
		1, 0, 0, 0, 150, 151, 1, 0, 0, 0, 151, 154, 1, 0, 0, 0, 152, 150, 1, 0,
		0, 0, 153, 155, 3, 14, 7, 0, 154, 153, 1, 0, 0, 0, 154, 155, 1, 0, 0, 0,
		155, 156, 1, 0, 0, 0, 156, 157, 5, 6, 0, 0, 157, 231, 1, 0, 0, 0, 158,
		159, 5, 12, 0, 0, 159, 161, 3, 10, 5, 0, 160, 162, 5, 18, 0, 0, 161, 160,
		1, 0, 0, 0, 161, 162, 1, 0, 0, 0, 162, 163, 1, 0, 0, 0, 163, 165, 3, 4,
		2, 0, 164, 166, 3, 14, 7, 0, 165, 164, 1, 0, 0, 0, 165, 166, 1, 0, 0, 0,
		166, 167, 1, 0, 0, 0, 167, 168, 5, 6, 0, 0, 168, 231, 1, 0, 0, 0, 169,
		170, 5, 13, 0, 0, 170, 172, 3, 10, 5, 0, 171, 173, 5, 17, 0, 0, 172, 171,
		1, 0, 0, 0, 172, 173, 1, 0, 0, 0, 173, 174, 1, 0, 0, 0, 174, 175, 3, 4,
		2, 0, 175, 176, 5, 6, 0, 0, 176, 231, 1, 0, 0, 0, 177, 178, 5, 14, 0, 0,
		178, 180, 3, 10, 5, 0, 179, 181, 5, 17, 0, 0, 180, 179, 1, 0, 0, 0, 180,
		181, 1, 0, 0, 0, 181, 182, 1, 0, 0, 0, 182, 183, 3, 4, 2, 0, 183, 184,
		5, 6, 0, 0, 184, 231, 1, 0, 0, 0, 185, 186, 5, 15, 0, 0, 186, 187, 3, 16,
		8, 0, 187, 188, 5, 16, 0, 0, 188, 189, 3, 18, 9, 0, 189, 190, 3, 4, 2,
		0, 190, 191, 5, 6, 0, 0, 191, 231, 1, 0, 0, 0, 192, 195, 5, 5, 0, 0, 193,
		194, 5, 27, 0, 0, 194, 196, 5, 68, 0, 0, 195, 193, 1, 0, 0, 0, 195, 196,
		1, 0, 0, 0, 196, 197, 1, 0, 0, 0, 197, 199, 3, 48, 24, 0, 198, 200, 3,
		20, 10, 0, 199, 198, 1, 0, 0, 0, 199, 200, 1, 0, 0, 0, 200, 201, 1, 0,
		0, 0, 201, 202, 3, 4, 2, 0, 202, 203, 5, 6, 0, 0, 203, 231, 1, 0, 0, 0,
		204, 205, 5, 7, 0, 0, 205, 208, 3, 54, 27, 0, 206, 207, 5, 49, 0, 0, 207,
		209, 3, 54, 27, 0, 208, 206, 1, 0, 0, 0, 208, 209, 1, 0, 0, 0, 209, 210,
		1, 0, 0, 0, 210, 211, 3, 4, 2, 0, 211, 212, 5, 6, 0, 0, 212, 231, 1, 0,
		0, 0, 213, 214, 5, 8, 0, 0, 214, 215, 3, 54, 27, 0, 215, 216, 3, 4, 2,
		0, 216, 217, 5, 6, 0, 0, 217, 231, 1, 0, 0, 0, 218, 220, 5, 19, 0, 0, 219,
		221, 3, 10, 5, 0, 220, 219, 1, 0, 0, 0, 220, 221, 1, 0, 0, 0, 221, 231,
		1, 0, 0, 0, 222, 231, 5, 20, 0, 0, 223, 231, 5, 21, 0, 0, 224, 231, 5,
		22, 0, 0, 225, 231, 5, 23, 0, 0, 226, 227, 5, 73, 0, 0, 227, 228, 3, 4,
		2, 0, 228, 229, 5, 74, 0, 0, 229, 231, 1, 0, 0, 0, 230, 110, 1, 0, 0, 0,
		230, 116, 1, 0, 0, 0, 230, 121, 1, 0, 0, 0, 230, 123, 1, 0, 0, 0, 230,
		127, 1, 0, 0, 0, 230, 128, 1, 0, 0, 0, 230, 129, 1, 0, 0, 0, 230, 130,
		1, 0, 0, 0, 230, 131, 1, 0, 0, 0, 230, 132, 1, 0, 0, 0, 230, 133, 1, 0,
		0, 0, 230, 134, 1, 0, 0, 0, 230, 135, 1, 0, 0, 0, 230, 136, 1, 0, 0, 0,
		230, 137, 1, 0, 0, 0, 230, 138, 1, 0, 0, 0, 230, 139, 1, 0, 0, 0, 230,
		140, 1, 0, 0, 0, 230, 141, 1, 0, 0, 0, 230, 158, 1, 0, 0, 0, 230, 169,
		1, 0, 0, 0, 230, 177, 1, 0, 0, 0, 230, 185, 1, 0, 0, 0, 230, 192, 1, 0,
		0, 0, 230, 204, 1, 0, 0, 0, 230, 213, 1, 0, 0, 0, 230, 218, 1, 0, 0, 0,
		230, 222, 1, 0, 0, 0, 230, 223, 1, 0, 0, 0, 230, 224, 1, 0, 0, 0, 230,
		225, 1, 0, 0, 0, 230, 226, 1, 0, 0, 0, 231, 284, 1, 0, 0, 0, 232, 233,
		10, 42, 0, 0, 233, 234, 5, 43, 0, 0, 234, 283, 3, 10, 5, 42, 235, 236,
		10, 40, 0, 0, 236, 237, 7, 4, 0, 0, 237, 283, 3, 10, 5, 41, 238, 239, 10,
		39, 0, 0, 239, 240, 7, 5, 0, 0, 240, 283, 3, 10, 5, 40, 241, 242, 10, 38,
		0, 0, 242, 243, 7, 6, 0, 0, 243, 283, 3, 10, 5, 39, 244, 245, 10, 37, 0,
		0, 245, 246, 7, 7, 0, 0, 246, 283, 3, 10, 5, 38, 247, 248, 10, 36, 0, 0,
		248, 249, 7, 8, 0, 0, 249, 283, 3, 10, 5, 37, 250, 251, 10, 35, 0, 0, 251,
		252, 5, 58, 0, 0, 252, 283, 3, 10, 5, 36, 253, 254, 10, 34, 0, 0, 254,
		255, 7, 9, 0, 0, 255, 283, 3, 10, 5, 35, 256, 257, 10, 33, 0, 0, 257, 258,
		5, 56, 0, 0, 258, 283, 3, 10, 5, 34, 259, 260, 10, 32, 0, 0, 260, 261,
		5, 57, 0, 0, 261, 283, 3, 10, 5, 33, 262, 263, 10, 31, 0, 0, 263, 264,
		5, 44, 0, 0, 264, 283, 3, 10, 5, 31, 265, 266, 10, 30, 0, 0, 266, 267,
		5, 45, 0, 0, 267, 283, 3, 10, 5, 31, 268, 269, 10, 46, 0, 0, 269, 270,
		5, 71, 0, 0, 270, 271, 3, 10, 5, 0, 271, 272, 5, 72, 0, 0, 272, 283, 1,
		0, 0, 0, 273, 274, 10, 45, 0, 0, 274, 275, 5, 68, 0, 0, 275, 277, 3, 50,
		25, 0, 276, 278, 3, 22, 11, 0, 277, 276, 1, 0, 0, 0, 277, 278, 1, 0, 0,
		0, 278, 280, 1, 0, 0, 0, 279, 281, 3, 28, 14, 0, 280, 279, 1, 0, 0, 0,
		280, 281, 1, 0, 0, 0, 281, 283, 1, 0, 0, 0, 282, 232, 1, 0, 0, 0, 282,
		235, 1, 0, 0, 0, 282, 238, 1, 0, 0, 0, 282, 241, 1, 0, 0, 0, 282, 244,
		1, 0, 0, 0, 282, 247, 1, 0, 0, 0, 282, 250, 1, 0, 0, 0, 282, 253, 1, 0,
		0, 0, 282, 256, 1, 0, 0, 0, 282, 259, 1, 0, 0, 0, 282, 262, 1, 0, 0, 0,
		282, 265, 1, 0, 0, 0, 282, 268, 1, 0, 0, 0, 282, 273, 1, 0, 0, 0, 283,
		286, 1, 0, 0, 0, 284, 282, 1, 0, 0, 0, 284, 285, 1, 0, 0, 0, 285, 11, 1,
		0, 0, 0, 286, 284, 1, 0, 0, 0, 287, 288, 5, 10, 0, 0, 288, 290, 3, 10,
		5, 0, 289, 291, 5, 18, 0, 0, 290, 289, 1, 0, 0, 0, 290, 291, 1, 0, 0, 0,
		291, 292, 1, 0, 0, 0, 292, 296, 3, 4, 2, 0, 293, 295, 3, 12, 6, 0, 294,
		293, 1, 0, 0, 0, 295, 298, 1, 0, 0, 0, 296, 294, 1, 0, 0, 0, 296, 297,
		1, 0, 0, 0, 297, 300, 1, 0, 0, 0, 298, 296, 1, 0, 0, 0, 299, 301, 3, 14,
		7, 0, 300, 299, 1, 0, 0, 0, 300, 301, 1, 0, 0, 0, 301, 13, 1, 0, 0, 0,
		302, 303, 5, 11, 0, 0, 303, 304, 3, 4, 2, 0, 304, 15, 1, 0, 0, 0, 305,
		306, 3, 48, 24, 0, 306, 17, 1, 0, 0, 0, 307, 308, 3, 10, 5, 0, 308, 19,
		1, 0, 0, 0, 309, 318, 5, 69, 0, 0, 310, 315, 3, 48, 24, 0, 311, 312, 5,
		67, 0, 0, 312, 314, 3, 48, 24, 0, 313, 311, 1, 0, 0, 0, 314, 317, 1, 0,
		0, 0, 315, 313, 1, 0, 0, 0, 315, 316, 1, 0, 0, 0, 316, 319, 1, 0, 0, 0,
		317, 315, 1, 0, 0, 0, 318, 310, 1, 0, 0, 0, 318, 319, 1, 0, 0, 0, 319,
		320, 1, 0, 0, 0, 320, 321, 5, 70, 0, 0, 321, 21, 1, 0, 0, 0, 322, 325,
		3, 24, 12, 0, 323, 325, 3, 26, 13, 0, 324, 322, 1, 0, 0, 0, 324, 323, 1,
		0, 0, 0, 325, 23, 1, 0, 0, 0, 326, 335, 5, 69, 0, 0, 327, 332, 3, 10, 5,
		0, 328, 329, 5, 67, 0, 0, 329, 331, 3, 10, 5, 0, 330, 328, 1, 0, 0, 0,
		331, 334, 1, 0, 0, 0, 332, 330, 1, 0, 0, 0, 332, 333, 1, 0, 0, 0, 333,
		336, 1, 0, 0, 0, 334, 332, 1, 0, 0, 0, 335, 327, 1, 0, 0, 0, 335, 336,
		1, 0, 0, 0, 336, 337, 1, 0, 0, 0, 337, 338, 5, 70, 0, 0, 338, 25, 1, 0,
		0, 0, 339, 344, 3, 10, 5, 0, 340, 341, 5, 67, 0, 0, 341, 343, 3, 10, 5,
		0, 342, 340, 1, 0, 0, 0, 343, 346, 1, 0, 0, 0, 344, 342, 1, 0, 0, 0, 344,
		345, 1, 0, 0, 0, 345, 27, 1, 0, 0, 0, 346, 344, 1, 0, 0, 0, 347, 349, 5,
		73, 0, 0, 348, 350, 3, 30, 15, 0, 349, 348, 1, 0, 0, 0, 349, 350, 1, 0,
		0, 0, 350, 351, 1, 0, 0, 0, 351, 352, 3, 4, 2, 0, 352, 353, 5, 74, 0, 0,
		353, 362, 1, 0, 0, 0, 354, 356, 5, 17, 0, 0, 355, 357, 3, 30, 15, 0, 356,
		355, 1, 0, 0, 0, 356, 357, 1, 0, 0, 0, 357, 358, 1, 0, 0, 0, 358, 359,
		3, 4, 2, 0, 359, 360, 5, 6, 0, 0, 360, 362, 1, 0, 0, 0, 361, 347, 1, 0,
		0, 0, 361, 354, 1, 0, 0, 0, 362, 29, 1, 0, 0, 0, 363, 364, 5, 59, 0, 0,
		364, 369, 3, 48, 24, 0, 365, 366, 5, 67, 0, 0, 366, 368, 3, 48, 24, 0,
		367, 365, 1, 0, 0, 0, 368, 371, 1, 0, 0, 0, 369, 367, 1, 0, 0, 0, 369,
		370, 1, 0, 0, 0, 370, 372, 1, 0, 0, 0, 371, 369, 1, 0, 0, 0, 372, 373,
		5, 59, 0, 0, 373, 31, 1, 0, 0, 0, 374, 383, 5, 71, 0, 0, 375, 380, 3, 10,
		5, 0, 376, 377, 5, 67, 0, 0, 377, 379, 3, 10, 5, 0, 378, 376, 1, 0, 0,
		0, 379, 382, 1, 0, 0, 0, 380, 378, 1, 0, 0, 0, 380, 381, 1, 0, 0, 0, 381,
		384, 1, 0, 0, 0, 382, 380, 1, 0, 0, 0, 383, 375, 1, 0, 0, 0, 383, 384,
		1, 0, 0, 0, 384, 385, 1, 0, 0, 0, 385, 386, 5, 72, 0, 0, 386, 33, 1, 0,
		0, 0, 387, 396, 5, 73, 0, 0, 388, 393, 3, 36, 18, 0, 389, 390, 5, 67, 0,
		0, 390, 392, 3, 36, 18, 0, 391, 389, 1, 0, 0, 0, 392, 395, 1, 0, 0, 0,
		393, 391, 1, 0, 0, 0, 393, 394, 1, 0, 0, 0, 394, 397, 1, 0, 0, 0, 395,
		393, 1, 0, 0, 0, 396, 388, 1, 0, 0, 0, 396, 397, 1, 0, 0, 0, 397, 398,
		1, 0, 0, 0, 398, 399, 5, 74, 0, 0, 399, 35, 1, 0, 0, 0, 400, 401, 3, 38,
		19, 0, 401, 402, 5, 66, 0, 0, 402, 403, 3, 10, 5, 0, 403, 412, 1, 0, 0,
		0, 404, 405, 5, 32, 0, 0, 405, 406, 5, 65, 0, 0, 406, 412, 3, 10, 5, 0,
		407, 408, 3, 40, 20, 0, 408, 409, 5, 65, 0, 0, 409, 410, 3, 10, 5, 0, 410,
		412, 1, 0, 0, 0, 411, 400, 1, 0, 0, 0, 411, 404, 1, 0, 0, 0, 411, 407,
		1, 0, 0, 0, 412, 37, 1, 0, 0, 0, 413, 414, 3, 48, 24, 0, 414, 39, 1, 0,
		0, 0, 415, 421, 5, 37, 0, 0, 416, 420, 3, 42, 21, 0, 417, 420, 3, 44, 22,
		0, 418, 420, 3, 46, 23, 0, 419, 416, 1, 0, 0, 0, 419, 417, 1, 0, 0, 0,
		419, 418, 1, 0, 0, 0, 420, 423, 1, 0, 0, 0, 421, 419, 1, 0, 0, 0, 421,
		422, 1, 0, 0, 0, 422, 424, 1, 0, 0, 0, 423, 421, 1, 0, 0, 0, 424, 428,
		5, 79, 0, 0, 425, 428, 5, 35, 0, 0, 426, 428, 5, 36, 0, 0, 427, 415, 1,
		0, 0, 0, 427, 425, 1, 0, 0, 0, 427, 426, 1, 0, 0, 0, 428, 41, 1, 0, 0,
		0, 429, 430, 7, 10, 0, 0, 430, 43, 1, 0, 0, 0, 431, 432, 5, 82, 0, 0, 432,
		45, 1, 0, 0, 0, 433, 434, 5, 83, 0, 0, 434, 435, 3, 10, 5, 0, 435, 436,
		5, 85, 0, 0, 436, 47, 1, 0, 0, 0, 437, 438, 5, 27, 0, 0, 438, 49, 1, 0,
		0, 0, 439, 440, 3, 48, 24, 0, 440, 51, 1, 0, 0, 0, 441, 442, 7, 11, 0,
		0, 442, 53, 1, 0, 0, 0, 443, 449, 5, 28, 0, 0, 444, 445, 5, 66, 0, 0, 445,
		446, 5, 66, 0, 0, 446, 448, 5, 28, 0, 0, 447, 444, 1, 0, 0, 0, 448, 451,
		1, 0, 0, 0, 449, 447, 1, 0, 0, 0, 449, 450, 1, 0, 0, 0, 450, 454, 1, 0,
		0, 0, 451, 449, 1, 0, 0, 0, 452, 454, 3, 48, 24, 0, 453, 443, 1, 0, 0,
		0, 453, 452, 1, 0, 0, 0, 454, 55, 1, 0, 0, 0, 51, 63, 65, 73, 78, 85, 91,
		93, 95, 99, 105, 114, 119, 144, 150, 154, 161, 165, 172, 180, 195, 199,
		208, 220, 230, 277, 280, 282, 284, 290, 296, 300, 315, 318, 324, 332, 335,
		344, 349, 356, 361, 369, 380, 383, 393, 396, 411, 419, 421, 427, 449, 453,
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

// RubyParserInit initializes any static state used to implement RubyParser. By default the
// static state used to implement the parser is lazily initialized during the first call to
// NewRubyParser(). You can call this function if you wish to initialize the static state ahead
// of time.
func RubyParserInit() {
	staticData := &RubyParserParserStaticData
	staticData.once.Do(rubyparserParserInit)
}

// NewRubyParser produces a new parser instance for the optional input antlr.TokenStream.
func NewRubyParser(input antlr.TokenStream) *RubyParser {
	RubyParserInit()
	this := new(RubyParser)
	this.BaseParser = antlr.NewBaseParser(input)
	staticData := &RubyParserParserStaticData
	this.Interpreter = antlr.NewParserATNSimulator(this, staticData.atn, staticData.decisionToDFA, staticData.PredictionContextCache)
	this.RuleNames = staticData.RuleNames
	this.LiteralNames = staticData.LiteralNames
	this.SymbolicNames = staticData.SymbolicNames
	this.GrammarFileName = "RubyParser.g4"

	return this
}

// RubyParser tokens.
const (
	RubyParserEOF            = antlr.TokenEOF
	RubyParserEXTENSION      = 1
	RubyParserPUTS           = 2
	RubyParserPRINT          = 3
	RubyParserP              = 4
	RubyParserDEF            = 5
	RubyParserEND            = 6
	RubyParserCLASS          = 7
	RubyParserMODULE         = 8
	RubyParserIF             = 9
	RubyParserELSIF          = 10
	RubyParserELSE           = 11
	RubyParserUNLESS         = 12
	RubyParserWHILE          = 13
	RubyParserUNTIL          = 14
	RubyParserFOR            = 15
	RubyParserIN             = 16
	RubyParserDO             = 17
	RubyParserTHEN           = 18
	RubyParserRETURN         = 19
	RubyParserBREAK          = 20
	RubyParserNEXT           = 21
	RubyParserREDO           = 22
	RubyParserRETRY          = 23
	RubyParserTRUE           = 24
	RubyParserFALSE          = 25
	RubyParserNIL            = 26
	RubyParserIDENT          = 27
	RubyParserCONST          = 28
	RubyParserIVAR           = 29
	RubyParserCVAR           = 30
	RubyParserGVAR           = 31
	RubyParserSYMBOL         = 32
	RubyParserFLOAT          = 33
	RubyParserINT            = 34
	RubyParserSQ_STRING      = 35
	RubyParserCOMMAND_STRING = 36
	RubyParserSTRING_OPEN    = 37
	RubyParserPLUS           = 38
	RubyParserMINUS          = 39
	RubyParserSTAR           = 40
	RubyParserSLASH          = 41
	RubyParserPERCENT        = 42
	RubyParserPOW            = 43
	RubyParserASSIGN         = 44
	RubyParserOP_ASSIGN      = 45
	RubyParserEQ             = 46
	RubyParserEQQ            = 47
	RubyParserNEQ            = 48
	RubyParserLT             = 49
	RubyParserLE             = 50
	RubyParserGT             = 51
	RubyParserGE             = 52
	RubyParserCMP            = 53
	RubyParserMATCH          = 54
	RubyParserNMATCH         = 55
	RubyParserANDAND         = 56
	RubyParserOROR           = 57
	RubyParserAMP            = 58
	RubyParserPIPE           = 59
	RubyParserCARET          = 60
	RubyParserLSHIFT         = 61
	RubyParserRSHIFT         = 62
	RubyParserBANG           = 63
	RubyParserTILDE          = 64
	RubyParserARROW          = 65
	RubyParserCOLON          = 66
	RubyParserCOMMA          = 67
	RubyParserDOT            = 68
	RubyParserLPAREN         = 69
	RubyParserRPAREN         = 70
	RubyParserLBRACK         = 71
	RubyParserRBRACK         = 72
	RubyParserLBRACE         = 73
	RubyParserRBRACE         = 74
	RubyParserNL             = 75
	RubyParserLINE_CONT      = 76
	RubyParserCOMMENT        = 77
	RubyParserWS             = 78
	RubyParserSTRING_CLOSE   = 79
	RubyParserDQ_TEXT        = 80
	RubyParserDQ_HASH        = 81
	RubyParserESCAPE_SEQ     = 82
	RubyParserINTERP_OPEN    = 83
	RubyParserDQ_ANY         = 84
	RubyParserINTERP_CLOSE   = 85
	RubyParserI_WS           = 86
	RubyParserI_ANY          = 87
	RubyParserSEMI           = 88
)

// RubyParser rules.
const (
	RubyParserRULE_program           = 0
	RubyParserRULE_other_line        = 1
	RubyParserRULE_body_statement    = 2
	RubyParserRULE_body_extension    = 3
	RubyParserRULE_statement         = 4
	RubyParserRULE_expression        = 5
	RubyParserRULE_elsif_branch      = 6
	RubyParserRULE_else_branch       = 7
	RubyParserRULE_for_pattern       = 8
	RubyParserRULE_for_value         = 9
	RubyParserRULE_method_parameters = 10
	RubyParserRULE_call_arguments    = 11
	RubyParserRULE_argument_list     = 12
	RubyParserRULE_bare_arguments    = 13
	RubyParserRULE_call_block        = 14
	RubyParserRULE_block_parameters  = 15
	RubyParserRULE_array             = 16
	RubyParserRULE_hash              = 17
	RubyParserRULE_pair              = 18
	RubyParserRULE_hash_key_symbol   = 19
	RubyParserRULE_string            = 20
	RubyParserRULE_string_content    = 21
	RubyParserRULE_escape_sequence   = 22
	RubyParserRULE_interpolation     = 23
	RubyParserRULE_ident             = 24
	RubyParserRULE_method_name       = 25
	RubyParserRULE_command_name      = 26
	RubyParserRULE_constant_name     = 27
)

// IProgramContext is an interface to support dynamic dispatch.
type IProgramContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllEOF() []antlr.TerminalNode
	EOF(i int) antlr.TerminalNode
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode
	AllStatement() []IStatementContext
	Statement(i int) IStatementContext
	AllOther_line() []IOther_lineContext
	Other_line(i int) IOther_lineContext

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
	p.RuleIndex = RubyParserRULE_program
	return p
}

func InitEmptyProgramContext(p *ProgramContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_program
}

func (*ProgramContext) IsProgramContext() {}

func NewProgramContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *ProgramContext {
	var p = new(ProgramContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_program

	return p
}

func (s *ProgramContext) GetParser() antlr.Parser { return s.parser }

func (s *ProgramContext) AllEOF() []antlr.TerminalNode {
	return s.GetTokens(RubyParserEOF)
}

func (s *ProgramContext) EOF(i int) antlr.TerminalNode {
	return s.GetToken(RubyParserEOF, i)
}

func (s *ProgramContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(RubyParserNL)
}

func (s *ProgramContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(RubyParserNL, i)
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

func (s *ProgramContext) AllOther_line() []IOther_lineContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IOther_lineContext); ok {
			len++
		}
	}

	tst := make([]IOther_lineContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IOther_lineContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *ProgramContext) Other_line(i int) IOther_lineContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IOther_lineContext); ok {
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

func (p *RubyParser) Program() (localctx IProgramContext) {
	this := p
	_ = this

	localctx = NewProgramContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 0, RubyParserRULE_program)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(65)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&33554431) != 0) {
		p.SetState(63)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}

		switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 0, p.GetParserRuleContext()) {
		case 1:
			{
				p.SetState(56)
				p.MatchFast(RubyParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 2:
			{
				p.SetState(57)
				p.Statement()
			}
			{
				p.SetState(58)
				p.MatchFast(RubyParserNL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case 3:
			{
				p.SetState(60)
				p.Other_line()
			}
			{
				p.SetState(61)
				_la = p.GetTokenStream().LA(1)

				if !(_la == RubyParserEOF || _la == RubyParserNL) {
					p.GetErrorHandler().RecoverInline(p)
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}

		case antlr.ATNInvalidAltNumber:
			goto errorExit
		}

		p.SetState(67)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(68)
		p.MatchFast(RubyParserEOF)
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

// IOther_lineContext is an interface to support dynamic dispatch.
type IOther_lineContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode

	// IsOther_lineContext differentiates from other interfaces.
	IsOther_lineContext()
}

type Other_lineContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyOther_lineContext() *Other_lineContext {
	var p = new(Other_lineContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_other_line
	return p
}

func InitEmptyOther_lineContext(p *Other_lineContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_other_line
}

func (*Other_lineContext) IsOther_lineContext() {}

func NewOther_lineContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Other_lineContext {
	var p = new(Other_lineContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_other_line

	return p
}

func (s *Other_lineContext) GetParser() antlr.Parser { return s.parser }

func (s *Other_lineContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(RubyParserNL)
}

func (s *Other_lineContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(RubyParserNL, i)
}

func (s *Other_lineContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Other_lineContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Other_line() (localctx IOther_lineContext) {
	this := p
	_ = this

	localctx = NewOther_lineContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 2, RubyParserRULE_other_line)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(71)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ok := true; ok; ok = ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&33552383) != 0) {
		{
			p.SetState(70)
			_la = p.GetTokenStream().LA(1)

			if _la <= 0 || _la == RubyParserNL {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(73)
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

// IBody_statementContext is an interface to support dynamic dispatch.
type IBody_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode
	AllStatement() []IStatementContext
	Statement(i int) IStatementContext
	AllBody_extension() []IBody_extensionContext
	Body_extension(i int) IBody_extensionContext

	// IsBody_statementContext differentiates from other interfaces.
	IsBody_statementContext()
}

type Body_statementContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyBody_statementContext() *Body_statementContext {
	var p = new(Body_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_body_statement
	return p
}

func InitEmptyBody_statementContext(p *Body_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_body_statement
}

func (*Body_statementContext) IsBody_statementContext() {}

func NewBody_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Body_statementContext {
	var p = new(Body_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_body_statement

	return p
}

func (s *Body_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *Body_statementContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(RubyParserNL)
}

func (s *Body_statementContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(RubyParserNL, i)
}

func (s *Body_statementContext) AllStatement() []IStatementContext {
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

func (s *Body_statementContext) Statement(i int) IStatementContext {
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

func (s *Body_statementContext) AllBody_extension() []IBody_extensionContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IBody_extensionContext); ok {
			len++
		}
	}

	tst := make([]IBody_extensionContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IBody_extensionContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Body_statementContext) Body_extension(i int) IBody_extensionContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBody_extensionContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Body_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Body_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Body_statement() (localctx IBody_statementContext) {
	this := p
	_ = this

	localctx = NewBody_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 4, RubyParserRULE_body_statement)
	var _la int

	var _alt int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(78)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == RubyParserNL {
		{
			p.SetState(75)
			p.MatchFast(RubyParserNL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

		p.SetState(80)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	p.SetState(95)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 7, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			p.SetState(93)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 6, p.GetParserRuleContext()) {
			case 1:
				{
					p.SetState(81)
					p.Statement()
				}
				p.SetState(83)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				for ok := true; ok; ok = _la == RubyParserNL {
					{
						p.SetState(82)
						p.MatchFast(RubyParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

					p.SetState(85)
					_la = p.SyncLA1For(p)
					if p.HasError() {
						goto errorExit
					}

				}

			case 2:
				{
					p.SetState(87)
					p.Body_extension()
				}
				p.SetState(89)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				for ok := true; ok; ok = _la == RubyParserNL {
					{
						p.SetState(88)
						p.MatchFast(RubyParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

					p.SetState(91)
					_la = p.SyncLA1For(p)
					if p.HasError() {
						goto errorExit
					}

				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

		}
		p.SetState(97)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 7, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}
	p.SetState(99)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-9223370937343609924) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&673) != 0) {
		{
			p.SetState(98)
			p.Statement()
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

// IBody_extensionContext is an interface to support dynamic dispatch.
type IBody_extensionContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode
	END() antlr.TerminalNode
	ELSIF() antlr.TerminalNode
	ELSE() antlr.TerminalNode
	RBRACE() antlr.TerminalNode

	// IsBody_extensionContext differentiates from other interfaces.
	IsBody_extensionContext()
}

type Body_extensionContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyBody_extensionContext() *Body_extensionContext {
	var p = new(Body_extensionContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_body_extension
	return p
}

func InitEmptyBody_extensionContext(p *Body_extensionContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_body_extension
}

func (*Body_extensionContext) IsBody_extensionContext() {}

func NewBody_extensionContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Body_extensionContext {
	var p = new(Body_extensionContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_body_extension

	return p
}

func (s *Body_extensionContext) GetParser() antlr.Parser { return s.parser }

func (s *Body_extensionContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(RubyParserNL)
}

func (s *Body_extensionContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(RubyParserNL, i)
}

func (s *Body_extensionContext) END() antlr.TerminalNode {
	return s.GetToken(RubyParserEND, 0)
}

func (s *Body_extensionContext) ELSIF() antlr.TerminalNode {
	return s.GetToken(RubyParserELSIF, 0)
}

func (s *Body_extensionContext) ELSE() antlr.TerminalNode {
	return s.GetToken(RubyParserELSE, 0)
}

func (s *Body_extensionContext) RBRACE() antlr.TerminalNode {
	return s.GetToken(RubyParserRBRACE, 0)
}

func (s *Body_extensionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Body_extensionContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Body_extension() (localctx IBody_extensionContext) {
	this := p
	_ = this

	localctx = NewBody_extensionContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 6, RubyParserRULE_body_extension)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(101)
		_la = p.GetTokenStream().LA(1)

		if _la <= 0 || ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&3136) != 0) || _la == RubyParserRBRACE || _la == RubyParserNL {
			p.GetErrorHandler().RecoverInline(p)
		} else {
			p.GetErrorHandler().ReportMatch(p)
			p.Consume()
		}
	}
	p.SetState(105)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&33552383) != 0) {
		{
			p.SetState(102)
			_la = p.GetTokenStream().LA(1)

			if _la <= 0 || _la == RubyParserNL {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(107)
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

// IStatementContext is an interface to support dynamic dispatch.
type IStatementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Expression() IExpressionContext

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
	p.RuleIndex = RubyParserRULE_statement
	return p
}

func InitEmptyStatementContext(p *StatementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_statement
}

func (*StatementContext) IsStatementContext() {}

func NewStatementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *StatementContext {
	var p = new(StatementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_statement

	return p
}

func (s *StatementContext) GetParser() antlr.Parser { return s.parser }

func (s *StatementContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *StatementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *StatementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Statement() (localctx IStatementContext) {
	this := p
	_ = this

	localctx = NewStatementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 8, RubyParserRULE_statement)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(108)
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
	p.RuleIndex = RubyParserRULE_expression
	return p
}

func InitEmptyExpressionContext(p *ExpressionContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_expression
}

func (*ExpressionContext) IsExpressionContext() {}

func NewExpressionContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *ExpressionContext {
	var p = new(ExpressionContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_expression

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

type NextContext struct {
	ExpressionContext
}

func NewNextContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *NextContext {
	p := &NextContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *NextContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *NextContext) NEXT() antlr.TerminalNode {
	return s.GetToken(RubyParserNEXT, 0)
}

type ConstantContext struct {
	ExpressionContext
}

func NewConstantContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *ConstantContext {
	p := &ConstantContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *ConstantContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *ConstantContext) CONST() antlr.TerminalNode {
	return s.GetToken(RubyParserCONST, 0)
}

type ForContext struct {
	ExpressionContext
	pattern IFor_patternContext
	value   IFor_valueContext
	body    IBody_statementContext
}

func NewForContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *ForContext {
	p := &ForContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *ForContext) GetPattern() IFor_patternContext { return s.pattern }

func (s *ForContext) GetValue() IFor_valueContext { return s.value }

func (s *ForContext) GetBody() IBody_statementContext { return s.body }

func (s *ForContext) SetPattern(v IFor_patternContext) { s.pattern = v }

func (s *ForContext) SetValue(v IFor_valueContext) { s.value = v }

func (s *ForContext) SetBody(v IBody_statementContext) { s.body = v }

func (s *ForContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *ForContext) FOR() antlr.TerminalNode {
	return s.GetToken(RubyParserFOR, 0)
}

func (s *ForContext) IN() antlr.TerminalNode {
	return s.GetToken(RubyParserIN, 0)
}

func (s *ForContext) END() antlr.TerminalNode {
	return s.GetToken(RubyParserEND, 0)
}

func (s *ForContext) For_pattern() IFor_patternContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IFor_patternContext); ok {
			return child
		}
	}
	return nil
}

func (s *ForContext) For_value() IFor_valueContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IFor_valueContext); ok {
			return child
		}
	}
	return nil
}

func (s *ForContext) Body_statement() IBody_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBody_statementContext); ok {
			return child
		}
	}
	return nil
}

type UnaryContext struct {
	ExpressionContext
	operator antlr.Token
	operand  IExpressionContext
}

func NewUnaryContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *UnaryContext {
	p := &UnaryContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *UnaryContext) GetOperator() antlr.Token { return s.operator }

func (s *UnaryContext) SetOperator(v antlr.Token) { s.operator = v }

func (s *UnaryContext) GetOperand() IExpressionContext { return s.operand }

func (s *UnaryContext) SetOperand(v IExpressionContext) { s.operand = v }

func (s *UnaryContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *UnaryContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *UnaryContext) BANG() antlr.TerminalNode {
	return s.GetToken(RubyParserBANG, 0)
}

func (s *UnaryContext) MINUS() antlr.TerminalNode {
	return s.GetToken(RubyParserMINUS, 0)
}

func (s *UnaryContext) PLUS() antlr.TerminalNode {
	return s.GetToken(RubyParserPLUS, 0)
}

func (s *UnaryContext) TILDE() antlr.TerminalNode {
	return s.GetToken(RubyParserTILDE, 0)
}

type IntegerContext struct {
	ExpressionContext
}

func NewIntegerContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *IntegerContext {
	p := &IntegerContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *IntegerContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *IntegerContext) INT() antlr.TerminalNode {
	return s.GetToken(RubyParserINT, 0)
}

type RedoContext struct {
	ExpressionContext
}

func NewRedoContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *RedoContext {
	p := &RedoContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *RedoContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *RedoContext) REDO() antlr.TerminalNode {
	return s.GetToken(RubyParserREDO, 0)
}

type FloatContext struct {
	ExpressionContext
}

func NewFloatContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *FloatContext {
	p := &FloatContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *FloatContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *FloatContext) FLOAT() antlr.TerminalNode {
	return s.GetToken(RubyParserFLOAT, 0)
}

type WhileContext struct {
	ExpressionContext
	condition IExpressionContext
	body      IBody_statementContext
}

func NewWhileContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *WhileContext {
	p := &WhileContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *WhileContext) GetCondition() IExpressionContext { return s.condition }

func (s *WhileContext) GetBody() IBody_statementContext { return s.body }

func (s *WhileContext) SetCondition(v IExpressionContext) { s.condition = v }

func (s *WhileContext) SetBody(v IBody_statementContext) { s.body = v }

func (s *WhileContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *WhileContext) WHILE() antlr.TerminalNode {
	return s.GetToken(RubyParserWHILE, 0)
}

func (s *WhileContext) END() antlr.TerminalNode {
	return s.GetToken(RubyParserEND, 0)
}

func (s *WhileContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *WhileContext) Body_statement() IBody_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBody_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *WhileContext) DO() antlr.TerminalNode {
	return s.GetToken(RubyParserDO, 0)
}

type Operator_assignmentContext struct {
	ExpressionContext
	left     IExpressionContext
	operator antlr.Token
	right    IExpressionContext
}

func NewOperator_assignmentContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Operator_assignmentContext {
	p := &Operator_assignmentContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Operator_assignmentContext) GetOperator() antlr.Token { return s.operator }

func (s *Operator_assignmentContext) SetOperator(v antlr.Token) { s.operator = v }

func (s *Operator_assignmentContext) GetLeft() IExpressionContext { return s.left }

func (s *Operator_assignmentContext) GetRight() IExpressionContext { return s.right }

func (s *Operator_assignmentContext) SetLeft(v IExpressionContext) { s.left = v }

func (s *Operator_assignmentContext) SetRight(v IExpressionContext) { s.right = v }

func (s *Operator_assignmentContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Operator_assignmentContext) AllExpression() []IExpressionContext {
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

func (s *Operator_assignmentContext) Expression(i int) IExpressionContext {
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

func (s *Operator_assignmentContext) OP_ASSIGN() antlr.TerminalNode {
	return s.GetToken(RubyParserOP_ASSIGN, 0)
}

type Block_exprContext struct {
	ExpressionContext
	body IBody_statementContext
}

func NewBlock_exprContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Block_exprContext {
	p := &Block_exprContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Block_exprContext) GetBody() IBody_statementContext { return s.body }

func (s *Block_exprContext) SetBody(v IBody_statementContext) { s.body = v }

func (s *Block_exprContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Block_exprContext) LBRACE() antlr.TerminalNode {
	return s.GetToken(RubyParserLBRACE, 0)
}

func (s *Block_exprContext) RBRACE() antlr.TerminalNode {
	return s.GetToken(RubyParserRBRACE, 0)
}

func (s *Block_exprContext) Body_statement() IBody_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBody_statementContext); ok {
			return child
		}
	}
	return nil
}

type String_exprContext struct {
	ExpressionContext
}

func NewString_exprContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *String_exprContext {
	p := &String_exprContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *String_exprContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *String_exprContext) String_() IStringContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IStringContext); ok {
			return child
		}
	}
	return nil
}

type NilContext struct {
	ExpressionContext
}

func NewNilContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *NilContext {
	p := &NilContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *NilContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *NilContext) NIL() antlr.TerminalNode {
	return s.GetToken(RubyParserNIL, 0)
}

type UnlessContext struct {
	ExpressionContext
	condition   IExpressionContext
	consequence IBody_statementContext
}

func NewUnlessContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *UnlessContext {
	p := &UnlessContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *UnlessContext) GetCondition() IExpressionContext { return s.condition }

func (s *UnlessContext) GetConsequence() IBody_statementContext { return s.consequence }

func (s *UnlessContext) SetCondition(v IExpressionContext) { s.condition = v }

func (s *UnlessContext) SetConsequence(v IBody_statementContext) { s.consequence = v }

func (s *UnlessContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *UnlessContext) UNLESS() antlr.TerminalNode {
	return s.GetToken(RubyParserUNLESS, 0)
}

func (s *UnlessContext) END() antlr.TerminalNode {
	return s.GetToken(RubyParserEND, 0)
}

func (s *UnlessContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *UnlessContext) Body_statement() IBody_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBody_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *UnlessContext) THEN() antlr.TerminalNode {
	return s.GetToken(RubyParserTHEN, 0)
}

func (s *UnlessContext) Else_branch() IElse_branchContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IElse_branchContext); ok {
			return child
		}
	}
	return nil
}

type Element_referenceContext struct {
	ExpressionContext
	object IExpressionContext
	index  IExpressionContext
}

func NewElement_referenceContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Element_referenceContext {
	p := &Element_referenceContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Element_referenceContext) GetObject() IExpressionContext { return s.object }

func (s *Element_referenceContext) GetIndex() IExpressionContext { return s.index }

func (s *Element_referenceContext) SetObject(v IExpressionContext) { s.object = v }

func (s *Element_referenceContext) SetIndex(v IExpressionContext) { s.index = v }

func (s *Element_referenceContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Element_referenceContext) LBRACK() antlr.TerminalNode {
	return s.GetToken(RubyParserLBRACK, 0)
}

func (s *Element_referenceContext) RBRACK() antlr.TerminalNode {
	return s.GetToken(RubyParserRBRACK, 0)
}

func (s *Element_referenceContext) AllExpression() []IExpressionContext {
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

func (s *Element_referenceContext) Expression(i int) IExpressionContext {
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

type Class_variableContext struct {
	ExpressionContext
}

func NewClass_variableContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Class_variableContext {
	p := &Class_variableContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Class_variableContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Class_variableContext) CVAR() antlr.TerminalNode {
	return s.GetToken(RubyParserCVAR, 0)
}

type IfContext struct {
	ExpressionContext
	condition   IExpressionContext
	consequence IBody_statementContext
}

func NewIfContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *IfContext {
	p := &IfContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *IfContext) GetCondition() IExpressionContext { return s.condition }

func (s *IfContext) GetConsequence() IBody_statementContext { return s.consequence }

func (s *IfContext) SetCondition(v IExpressionContext) { s.condition = v }

func (s *IfContext) SetConsequence(v IBody_statementContext) { s.consequence = v }

func (s *IfContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *IfContext) IF() antlr.TerminalNode {
	return s.GetToken(RubyParserIF, 0)
}

func (s *IfContext) END() antlr.TerminalNode {
	return s.GetToken(RubyParserEND, 0)
}

func (s *IfContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *IfContext) Body_statement() IBody_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBody_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *IfContext) THEN() antlr.TerminalNode {
	return s.GetToken(RubyParserTHEN, 0)
}

func (s *IfContext) AllElsif_branch() []IElsif_branchContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IElsif_branchContext); ok {
			len++
		}
	}

	tst := make([]IElsif_branchContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IElsif_branchContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *IfContext) Elsif_branch(i int) IElsif_branchContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IElsif_branchContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *IfContext) Else_branch() IElse_branchContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IElse_branchContext); ok {
			return child
		}
	}
	return nil
}

type ClassContext struct {
	ExpressionContext
	name IConstant_nameContext
	body IBody_statementContext
}

func NewClassContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *ClassContext {
	p := &ClassContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *ClassContext) GetName() IConstant_nameContext { return s.name }

func (s *ClassContext) GetBody() IBody_statementContext { return s.body }

func (s *ClassContext) SetName(v IConstant_nameContext) { s.name = v }

func (s *ClassContext) SetBody(v IBody_statementContext) { s.body = v }

func (s *ClassContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *ClassContext) CLASS() antlr.TerminalNode {
	return s.GetToken(RubyParserCLASS, 0)
}

func (s *ClassContext) END() antlr.TerminalNode {
	return s.GetToken(RubyParserEND, 0)
}

func (s *ClassContext) AllConstant_name() []IConstant_nameContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IConstant_nameContext); ok {
			len++
		}
	}

	tst := make([]IConstant_nameContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IConstant_nameContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *ClassContext) Constant_name(i int) IConstant_nameContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IConstant_nameContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *ClassContext) Body_statement() IBody_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBody_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *ClassContext) LT() antlr.TerminalNode {
	return s.GetToken(RubyParserLT, 0)
}

type Instance_variableContext struct {
	ExpressionContext
}

func NewInstance_variableContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Instance_variableContext {
	p := &Instance_variableContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Instance_variableContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Instance_variableContext) IVAR() antlr.TerminalNode {
	return s.GetToken(RubyParserIVAR, 0)
}

type RetryContext struct {
	ExpressionContext
}

func NewRetryContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *RetryContext {
	p := &RetryContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *RetryContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *RetryContext) RETRY() antlr.TerminalNode {
	return s.GetToken(RubyParserRETRY, 0)
}

type IdentifierContext struct {
	ExpressionContext
}

func NewIdentifierContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *IdentifierContext {
	p := &IdentifierContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *IdentifierContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *IdentifierContext) IDENT() antlr.TerminalNode {
	return s.GetToken(RubyParserIDENT, 0)
}

type MethodContext struct {
	ExpressionContext
	name       IIdentContext
	parameters IMethod_parametersContext
	body       IBody_statementContext
}

func NewMethodContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *MethodContext {
	p := &MethodContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *MethodContext) GetName() IIdentContext { return s.name }

func (s *MethodContext) GetParameters() IMethod_parametersContext { return s.parameters }

func (s *MethodContext) GetBody() IBody_statementContext { return s.body }

func (s *MethodContext) SetName(v IIdentContext) { s.name = v }

func (s *MethodContext) SetParameters(v IMethod_parametersContext) { s.parameters = v }

func (s *MethodContext) SetBody(v IBody_statementContext) { s.body = v }

func (s *MethodContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *MethodContext) DEF() antlr.TerminalNode {
	return s.GetToken(RubyParserDEF, 0)
}

func (s *MethodContext) END() antlr.TerminalNode {
	return s.GetToken(RubyParserEND, 0)
}

func (s *MethodContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *MethodContext) Body_statement() IBody_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBody_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *MethodContext) IDENT() antlr.TerminalNode {
	return s.GetToken(RubyParserIDENT, 0)
}

func (s *MethodContext) DOT() antlr.TerminalNode {
	return s.GetToken(RubyParserDOT, 0)
}

func (s *MethodContext) Method_parameters() IMethod_parametersContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IMethod_parametersContext); ok {
			return child
		}
	}
	return nil
}

type BreakContext struct {
	ExpressionContext
}

func NewBreakContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *BreakContext {
	p := &BreakContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *BreakContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *BreakContext) BREAK() antlr.TerminalNode {
	return s.GetToken(RubyParserBREAK, 0)
}

type AssignmentContext struct {
	ExpressionContext
	left     IExpressionContext
	operator antlr.Token
	right    IExpressionContext
}

func NewAssignmentContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *AssignmentContext {
	p := &AssignmentContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *AssignmentContext) GetOperator() antlr.Token { return s.operator }

func (s *AssignmentContext) SetOperator(v antlr.Token) { s.operator = v }

func (s *AssignmentContext) GetLeft() IExpressionContext { return s.left }

func (s *AssignmentContext) GetRight() IExpressionContext { return s.right }

func (s *AssignmentContext) SetLeft(v IExpressionContext) { s.left = v }

func (s *AssignmentContext) SetRight(v IExpressionContext) { s.right = v }

func (s *AssignmentContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *AssignmentContext) AllExpression() []IExpressionContext {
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

func (s *AssignmentContext) Expression(i int) IExpressionContext {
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

func (s *AssignmentContext) ASSIGN() antlr.TerminalNode {
	return s.GetToken(RubyParserASSIGN, 0)
}

type ModuleContext struct {
	ExpressionContext
	name IConstant_nameContext
	body IBody_statementContext
}

func NewModuleContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *ModuleContext {
	p := &ModuleContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *ModuleContext) GetName() IConstant_nameContext { return s.name }

func (s *ModuleContext) GetBody() IBody_statementContext { return s.body }

func (s *ModuleContext) SetName(v IConstant_nameContext) { s.name = v }

func (s *ModuleContext) SetBody(v IBody_statementContext) { s.body = v }

func (s *ModuleContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *ModuleContext) MODULE() antlr.TerminalNode {
	return s.GetToken(RubyParserMODULE, 0)
}

func (s *ModuleContext) END() antlr.TerminalNode {
	return s.GetToken(RubyParserEND, 0)
}

func (s *ModuleContext) Constant_name() IConstant_nameContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IConstant_nameContext); ok {
			return child
		}
	}
	return nil
}

func (s *ModuleContext) Body_statement() IBody_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBody_statementContext); ok {
			return child
		}
	}
	return nil
}

type Hash_exprContext struct {
	ExpressionContext
}

func NewHash_exprContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Hash_exprContext {
	p := &Hash_exprContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Hash_exprContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Hash_exprContext) Hash() IHashContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IHashContext); ok {
			return child
		}
	}
	return nil
}

type FalseContext struct {
	ExpressionContext
}

func NewFalseContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *FalseContext {
	p := &FalseContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *FalseContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *FalseContext) FALSE() antlr.TerminalNode {
	return s.GetToken(RubyParserFALSE, 0)
}

type Global_variableContext struct {
	ExpressionContext
}

func NewGlobal_variableContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Global_variableContext {
	p := &Global_variableContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Global_variableContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Global_variableContext) GVAR() antlr.TerminalNode {
	return s.GetToken(RubyParserGVAR, 0)
}

type Array_exprContext struct {
	ExpressionContext
}

func NewArray_exprContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Array_exprContext {
	p := &Array_exprContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Array_exprContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Array_exprContext) Array() IArrayContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IArrayContext); ok {
			return child
		}
	}
	return nil
}

type CallContext struct {
	ExpressionContext
	receiver IExpressionContext
	method   IMethod_nameContext
	command  ICommand_nameContext
}

func NewCallContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *CallContext {
	p := &CallContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *CallContext) GetReceiver() IExpressionContext { return s.receiver }

func (s *CallContext) GetMethod() IMethod_nameContext { return s.method }

func (s *CallContext) GetCommand() ICommand_nameContext { return s.command }

func (s *CallContext) SetReceiver(v IExpressionContext) { s.receiver = v }

func (s *CallContext) SetMethod(v IMethod_nameContext) { s.method = v }

func (s *CallContext) SetCommand(v ICommand_nameContext) { s.command = v }

func (s *CallContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *CallContext) Argument_list() IArgument_listContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IArgument_listContext); ok {
			return child
		}
	}
	return nil
}

func (s *CallContext) Method_name() IMethod_nameContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IMethod_nameContext); ok {
			return child
		}
	}
	return nil
}

func (s *CallContext) Call_block() ICall_blockContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(ICall_blockContext); ok {
			return child
		}
	}
	return nil
}

func (s *CallContext) Bare_arguments() IBare_argumentsContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBare_argumentsContext); ok {
			return child
		}
	}
	return nil
}

func (s *CallContext) Command_name() ICommand_nameContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(ICommand_nameContext); ok {
			return child
		}
	}
	return nil
}

func (s *CallContext) DOT() antlr.TerminalNode {
	return s.GetToken(RubyParserDOT, 0)
}

func (s *CallContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *CallContext) Call_arguments() ICall_argumentsContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(ICall_argumentsContext); ok {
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
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Paren_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Paren_expressionContext) LPAREN() antlr.TerminalNode {
	return s.GetToken(RubyParserLPAREN, 0)
}

func (s *Paren_expressionContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Paren_expressionContext) RPAREN() antlr.TerminalNode {
	return s.GetToken(RubyParserRPAREN, 0)
}

type BinaryContext struct {
	ExpressionContext
	left     IExpressionContext
	operator antlr.Token
	right    IExpressionContext
}

func NewBinaryContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *BinaryContext {
	p := &BinaryContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *BinaryContext) GetOperator() antlr.Token { return s.operator }

func (s *BinaryContext) SetOperator(v antlr.Token) { s.operator = v }

func (s *BinaryContext) GetLeft() IExpressionContext { return s.left }

func (s *BinaryContext) GetRight() IExpressionContext { return s.right }

func (s *BinaryContext) SetLeft(v IExpressionContext) { s.left = v }

func (s *BinaryContext) SetRight(v IExpressionContext) { s.right = v }

func (s *BinaryContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *BinaryContext) AllExpression() []IExpressionContext {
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

func (s *BinaryContext) Expression(i int) IExpressionContext {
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

func (s *BinaryContext) POW() antlr.TerminalNode {
	return s.GetToken(RubyParserPOW, 0)
}

func (s *BinaryContext) STAR() antlr.TerminalNode {
	return s.GetToken(RubyParserSTAR, 0)
}

func (s *BinaryContext) SLASH() antlr.TerminalNode {
	return s.GetToken(RubyParserSLASH, 0)
}

func (s *BinaryContext) PERCENT() antlr.TerminalNode {
	return s.GetToken(RubyParserPERCENT, 0)
}

func (s *BinaryContext) PLUS() antlr.TerminalNode {
	return s.GetToken(RubyParserPLUS, 0)
}

func (s *BinaryContext) MINUS() antlr.TerminalNode {
	return s.GetToken(RubyParserMINUS, 0)
}

func (s *BinaryContext) LSHIFT() antlr.TerminalNode {
	return s.GetToken(RubyParserLSHIFT, 0)
}

func (s *BinaryContext) RSHIFT() antlr.TerminalNode {
	return s.GetToken(RubyParserRSHIFT, 0)
}

func (s *BinaryContext) LT() antlr.TerminalNode {
	return s.GetToken(RubyParserLT, 0)
}

func (s *BinaryContext) LE() antlr.TerminalNode {
	return s.GetToken(RubyParserLE, 0)
}

func (s *BinaryContext) GT() antlr.TerminalNode {
	return s.GetToken(RubyParserGT, 0)
}

func (s *BinaryContext) GE() antlr.TerminalNode {
	return s.GetToken(RubyParserGE, 0)
}

func (s *BinaryContext) CMP() antlr.TerminalNode {
	return s.GetToken(RubyParserCMP, 0)
}

func (s *BinaryContext) EQ() antlr.TerminalNode {
	return s.GetToken(RubyParserEQ, 0)
}

func (s *BinaryContext) NEQ() antlr.TerminalNode {
	return s.GetToken(RubyParserNEQ, 0)
}

func (s *BinaryContext) EQQ() antlr.TerminalNode {
	return s.GetToken(RubyParserEQQ, 0)
}

func (s *BinaryContext) MATCH() antlr.TerminalNode {
	return s.GetToken(RubyParserMATCH, 0)
}

func (s *BinaryContext) NMATCH() antlr.TerminalNode {
	return s.GetToken(RubyParserNMATCH, 0)
}

func (s *BinaryContext) AMP() antlr.TerminalNode {
	return s.GetToken(RubyParserAMP, 0)
}

func (s *BinaryContext) CARET() antlr.TerminalNode {
	return s.GetToken(RubyParserCARET, 0)
}

func (s *BinaryContext) PIPE() antlr.TerminalNode {
	return s.GetToken(RubyParserPIPE, 0)
}

func (s *BinaryContext) ANDAND() antlr.TerminalNode {
	return s.GetToken(RubyParserANDAND, 0)
}

func (s *BinaryContext) OROR() antlr.TerminalNode {
	return s.GetToken(RubyParserOROR, 0)
}

type TrueContext struct {
	ExpressionContext
}

func NewTrueContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *TrueContext {
	p := &TrueContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *TrueContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *TrueContext) TRUE() antlr.TerminalNode {
	return s.GetToken(RubyParserTRUE, 0)
}

type UntilContext struct {
	ExpressionContext
	condition IExpressionContext
	body      IBody_statementContext
}

func NewUntilContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *UntilContext {
	p := &UntilContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *UntilContext) GetCondition() IExpressionContext { return s.condition }

func (s *UntilContext) GetBody() IBody_statementContext { return s.body }

func (s *UntilContext) SetCondition(v IExpressionContext) { s.condition = v }

func (s *UntilContext) SetBody(v IBody_statementContext) { s.body = v }

func (s *UntilContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *UntilContext) UNTIL() antlr.TerminalNode {
	return s.GetToken(RubyParserUNTIL, 0)
}

func (s *UntilContext) END() antlr.TerminalNode {
	return s.GetToken(RubyParserEND, 0)
}

func (s *UntilContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *UntilContext) Body_statement() IBody_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBody_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *UntilContext) DO() antlr.TerminalNode {
	return s.GetToken(RubyParserDO, 0)
}

type Simple_symbolContext struct {
	ExpressionContext
}

func NewSimple_symbolContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Simple_symbolContext {
	p := &Simple_symbolContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Simple_symbolContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Simple_symbolContext) SYMBOL() antlr.TerminalNode {
	return s.GetToken(RubyParserSYMBOL, 0)
}

type ReturnContext struct {
	ExpressionContext
}

func NewReturnContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *ReturnContext {
	p := &ReturnContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_expression)
	p.parser = parser

	return p
}

func (s *ReturnContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *ReturnContext) RETURN() antlr.TerminalNode {
	return s.GetToken(RubyParserRETURN, 0)
}

func (s *ReturnContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (p *RubyParser) Expression() (localctx IExpressionContext) {
	return p.expression(0)
}

func (p *RubyParser) expression(_p int) (localctx IExpressionContext) {
	this := p
	_ = this

	var _parentctx antlr.ParserRuleContext = p.GetParserRuleContext()

	_parentState := p.GetState()
	var _ruleEntry antlr.ParserRuleContext
	_entry, _reuseEntry := p.TakeRuleEntryContext(RubyParserRULE_expression)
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
	_startState := 10
	p.EnterRecursionRule(localctx, 10, RubyParserRULE_expression, _p)
	var _la int

	var _alt int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(230)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 23, p.GetParserRuleContext()) {
	case 1:
		localctx = NewCallContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx

		{
			p.SetState(111)

			var _x = p.Method_name()

			localctx.(*CallContext).method = _x
		}
		{
			p.SetState(112)
			p.Argument_list()
		}
		p.SetState(114)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 10, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(113)
				p.Call_block()
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}

	case 2:
		localctx = NewCallContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(116)

			var _x = p.Command_name()

			localctx.(*CallContext).command = _x
		}
		{
			p.SetState(117)
			p.Bare_arguments()
		}
		p.SetState(119)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 11, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(118)
				p.Call_block()
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}

	case 3:
		localctx = NewUnaryContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(121)

			var _lt = p.GetTokenStream().LT(1)

			localctx.(*UnaryContext).operator = _lt

			_la = p.GetTokenStream().LA(1)

			if !((int64((_la-38)) & ^0x3f) == 0 && ((int64(1)<<(_la-38))&100663299) != 0) {
				var _ri = p.GetErrorHandler().RecoverInline(p)

				localctx.(*UnaryContext).operator = _ri
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}
		{
			p.SetState(122)

			var _x = p.expression(41)

			localctx.(*UnaryContext).operand = _x
		}

	case 4:
		localctx = NewParen_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(123)
			p.MatchFast(RubyParserLPAREN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(124)
			p.expression(0)
		}
		{
			p.SetState(125)
			p.MatchFast(RubyParserRPAREN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 5:
		localctx = NewIdentifierContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(127)
			p.MatchFast(RubyParserIDENT)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 6:
		localctx = NewConstantContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(128)
			p.MatchFast(RubyParserCONST)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 7:
		localctx = NewInstance_variableContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(129)
			p.MatchFast(RubyParserIVAR)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 8:
		localctx = NewGlobal_variableContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(130)
			p.MatchFast(RubyParserGVAR)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 9:
		localctx = NewClass_variableContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(131)
			p.MatchFast(RubyParserCVAR)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 10:
		localctx = NewIntegerContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(132)
			p.MatchFast(RubyParserINT)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 11:
		localctx = NewFloatContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(133)
			p.MatchFast(RubyParserFLOAT)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 12:
		localctx = NewSimple_symbolContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(134)
			p.MatchFast(RubyParserSYMBOL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 13:
		localctx = NewString_exprContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(135)
			p.String_()
		}

	case 14:
		localctx = NewArray_exprContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(136)
			p.Array()
		}

	case 15:
		localctx = NewHash_exprContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(137)
			p.Hash()
		}

	case 16:
		localctx = NewTrueContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(138)
			p.MatchFast(RubyParserTRUE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 17:
		localctx = NewFalseContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(139)
			p.MatchFast(RubyParserFALSE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 18:
		localctx = NewNilContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(140)
			p.MatchFast(RubyParserNIL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 19:
		localctx = NewIfContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(141)
			p.MatchFast(RubyParserIF)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(142)

			var _x = p.expression(0)

			localctx.(*IfContext).condition = _x
		}
		p.SetState(144)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 12, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(143)
				p.MatchFast(RubyParserTHEN)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}
		{
			p.SetState(146)

			var _x = p.Body_statement()

			localctx.(*IfContext).consequence = _x
		}
		p.SetState(150)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == RubyParserELSIF {
			{
				p.SetState(147)
				p.Elsif_branch()
			}

			p.SetState(152)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}
		p.SetState(154)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if _la == RubyParserELSE {
			{
				p.SetState(153)
				p.Else_branch()
			}

		}
		{
			p.SetState(156)
			p.MatchFast(RubyParserEND)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 20:
		localctx = NewUnlessContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(158)
			p.MatchFast(RubyParserUNLESS)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(159)

			var _x = p.expression(0)

			localctx.(*UnlessContext).condition = _x
		}
		p.SetState(161)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 15, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(160)
				p.MatchFast(RubyParserTHEN)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}
		{
			p.SetState(163)

			var _x = p.Body_statement()

			localctx.(*UnlessContext).consequence = _x
		}
		p.SetState(165)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if _la == RubyParserELSE {
			{
				p.SetState(164)
				p.Else_branch()
			}

		}
		{
			p.SetState(167)
			p.MatchFast(RubyParserEND)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 21:
		localctx = NewWhileContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(169)
			p.MatchFast(RubyParserWHILE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(170)

			var _x = p.expression(0)

			localctx.(*WhileContext).condition = _x
		}
		p.SetState(172)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 17, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(171)
				p.MatchFast(RubyParserDO)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}
		{
			p.SetState(174)

			var _x = p.Body_statement()

			localctx.(*WhileContext).body = _x
		}
		{
			p.SetState(175)
			p.MatchFast(RubyParserEND)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 22:
		localctx = NewUntilContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(177)
			p.MatchFast(RubyParserUNTIL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(178)

			var _x = p.expression(0)

			localctx.(*UntilContext).condition = _x
		}
		p.SetState(180)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 18, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(179)
				p.MatchFast(RubyParserDO)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}
		{
			p.SetState(182)

			var _x = p.Body_statement()

			localctx.(*UntilContext).body = _x
		}
		{
			p.SetState(183)
			p.MatchFast(RubyParserEND)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 23:
		localctx = NewForContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(185)
			p.MatchFast(RubyParserFOR)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(186)

			var _x = p.For_pattern()

			localctx.(*ForContext).pattern = _x
		}
		{
			p.SetState(187)
			p.MatchFast(RubyParserIN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(188)

			var _x = p.For_value()

			localctx.(*ForContext).value = _x
		}
		{
			p.SetState(189)

			var _x = p.Body_statement()

			localctx.(*ForContext).body = _x
		}
		{
			p.SetState(190)
			p.MatchFast(RubyParserEND)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 24:
		localctx = NewMethodContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(192)
			p.MatchFast(RubyParserDEF)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(195)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 19, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(193)
				p.MatchFast(RubyParserIDENT)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(194)
				p.MatchFast(RubyParserDOT)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}
		{
			p.SetState(197)

			var _x = p.Ident()

			localctx.(*MethodContext).name = _x
		}
		p.SetState(199)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 20, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(198)

				var _x = p.Method_parameters()

				localctx.(*MethodContext).parameters = _x
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}
		{
			p.SetState(201)

			var _x = p.Body_statement()

			localctx.(*MethodContext).body = _x
		}
		{
			p.SetState(202)
			p.MatchFast(RubyParserEND)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 25:
		localctx = NewClassContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(204)
			p.MatchFast(RubyParserCLASS)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(205)

			var _x = p.Constant_name()

			localctx.(*ClassContext).name = _x
		}
		p.SetState(208)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 21, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(206)
				p.MatchFast(RubyParserLT)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(207)
				p.Constant_name()
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}
		{
			p.SetState(210)

			var _x = p.Body_statement()

			localctx.(*ClassContext).body = _x
		}
		{
			p.SetState(211)
			p.MatchFast(RubyParserEND)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 26:
		localctx = NewModuleContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(213)
			p.MatchFast(RubyParserMODULE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(214)

			var _x = p.Constant_name()

			localctx.(*ModuleContext).name = _x
		}
		{
			p.SetState(215)

			var _x = p.Body_statement()

			localctx.(*ModuleContext).body = _x
		}
		{
			p.SetState(216)
			p.MatchFast(RubyParserEND)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 27:
		localctx = NewReturnContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(218)
			p.MatchFast(RubyParserRETURN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(220)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 22, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(219)
				p.expression(0)
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}

	case 28:
		localctx = NewBreakContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(222)
			p.MatchFast(RubyParserBREAK)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 29:
		localctx = NewNextContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(223)
			p.MatchFast(RubyParserNEXT)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 30:
		localctx = NewRedoContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(224)
			p.MatchFast(RubyParserREDO)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 31:
		localctx = NewRetryContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(225)
			p.MatchFast(RubyParserRETRY)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 32:
		localctx = NewBlock_exprContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(226)
			p.MatchFast(RubyParserLBRACE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(227)

			var _x = p.Body_statement()

			localctx.(*Block_exprContext).body = _x
		}
		{
			p.SetState(228)
			p.MatchFast(RubyParserRBRACE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case antlr.ATNInvalidAltNumber:
		goto errorExit
	}
	p.GetParserRuleContext().SetStop(p.GetTokenStream().LT(-1))
	p.SetState(284)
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
			if len(p.GetParseListeners()) != 0 {
				p.TriggerExitRuleEvent()
			}
			_prevctx = localctx
			p.SetState(282)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 26, p.GetParserRuleContext()) {
			case 1:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(232)

				if !(p.Precpred(p.GetParserRuleContext(), 42)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 42)", ""))
					goto errorExit
				}
				{
					p.SetState(233)

					var _m = p.MatchFast(RubyParserPOW)

					localctx.(*BinaryContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(234)

					var _x = p.expression(42)

					localctx.(*BinaryContext).right = _x
				}

			case 2:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(235)

				if !(p.Precpred(p.GetParserRuleContext(), 40)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 40)", ""))
					goto errorExit
				}
				{
					p.SetState(236)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*BinaryContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&7696581394432) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*BinaryContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(237)

					var _x = p.expression(41)

					localctx.(*BinaryContext).right = _x
				}

			case 3:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(238)

				if !(p.Precpred(p.GetParserRuleContext(), 39)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 39)", ""))
					goto errorExit
				}
				{
					p.SetState(239)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*BinaryContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !(_la == RubyParserPLUS || _la == RubyParserMINUS) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*BinaryContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(240)

					var _x = p.expression(40)

					localctx.(*BinaryContext).right = _x
				}

			case 4:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(241)

				if !(p.Precpred(p.GetParserRuleContext(), 38)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 38)", ""))
					goto errorExit
				}
				{
					p.SetState(242)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*BinaryContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !(_la == RubyParserLSHIFT || _la == RubyParserRSHIFT) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*BinaryContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(243)

					var _x = p.expression(39)

					localctx.(*BinaryContext).right = _x
				}

			case 5:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(244)

				if !(p.Precpred(p.GetParserRuleContext(), 37)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 37)", ""))
					goto errorExit
				}
				{
					p.SetState(245)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*BinaryContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&17451448556060672) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*BinaryContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(246)

					var _x = p.expression(38)

					localctx.(*BinaryContext).right = _x
				}

			case 6:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(247)

				if !(p.Precpred(p.GetParserRuleContext(), 36)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 36)", ""))
					goto errorExit
				}
				{
					p.SetState(248)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*BinaryContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&54535776737689600) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*BinaryContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(249)

					var _x = p.expression(37)

					localctx.(*BinaryContext).right = _x
				}

			case 7:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(250)

				if !(p.Precpred(p.GetParserRuleContext(), 35)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 35)", ""))
					goto errorExit
				}
				{
					p.SetState(251)

					var _m = p.MatchFast(RubyParserAMP)

					localctx.(*BinaryContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(252)

					var _x = p.expression(36)

					localctx.(*BinaryContext).right = _x
				}

			case 8:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(253)

				if !(p.Precpred(p.GetParserRuleContext(), 34)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 34)", ""))
					goto errorExit
				}
				{
					p.SetState(254)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*BinaryContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !(_la == RubyParserPIPE || _la == RubyParserCARET) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*BinaryContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(255)

					var _x = p.expression(35)

					localctx.(*BinaryContext).right = _x
				}

			case 9:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(256)

				if !(p.Precpred(p.GetParserRuleContext(), 33)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 33)", ""))
					goto errorExit
				}
				{
					p.SetState(257)

					var _m = p.MatchFast(RubyParserANDAND)

					localctx.(*BinaryContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(258)

					var _x = p.expression(34)

					localctx.(*BinaryContext).right = _x
				}

			case 10:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(259)

				if !(p.Precpred(p.GetParserRuleContext(), 32)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 32)", ""))
					goto errorExit
				}
				{
					p.SetState(260)

					var _m = p.MatchFast(RubyParserOROR)

					localctx.(*BinaryContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(261)

					var _x = p.expression(33)

					localctx.(*BinaryContext).right = _x
				}

			case 11:
				localctx = func() *AssignmentContext {
					return NewAssignmentContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*AssignmentContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(262)

				if !(p.Precpred(p.GetParserRuleContext(), 31)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 31)", ""))
					goto errorExit
				}
				{
					p.SetState(263)

					var _m = p.MatchFast(RubyParserASSIGN)

					localctx.(*AssignmentContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(264)

					var _x = p.expression(31)

					localctx.(*AssignmentContext).right = _x
				}

			case 12:
				localctx = func() *Operator_assignmentContext {
					return NewOperator_assignmentContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Operator_assignmentContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(265)

				if !(p.Precpred(p.GetParserRuleContext(), 30)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 30)", ""))
					goto errorExit
				}
				{
					p.SetState(266)

					var _m = p.MatchFast(RubyParserOP_ASSIGN)

					localctx.(*Operator_assignmentContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(267)

					var _x = p.expression(31)

					localctx.(*Operator_assignmentContext).right = _x
				}

			case 13:
				localctx = func() *Element_referenceContext {
					return NewElement_referenceContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Element_referenceContext).object = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(268)

				if !(p.Precpred(p.GetParserRuleContext(), 46)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 46)", ""))
					goto errorExit
				}
				{
					p.SetState(269)
					p.MatchFast(RubyParserLBRACK)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(270)

					var _x = p.expression(0)

					localctx.(*Element_referenceContext).index = _x
				}
				{
					p.SetState(271)
					p.MatchFast(RubyParserRBRACK)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 14:
				localctx = func() *CallContext {
					return NewCallContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*CallContext).receiver = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(273)

				if !(p.Precpred(p.GetParserRuleContext(), 45)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 45)", ""))
					goto errorExit
				}
				{
					p.SetState(274)
					p.MatchFast(RubyParserDOT)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(275)

					var _x = p.Method_name()

					localctx.(*CallContext).method = _x
				}
				p.SetState(277)
				p.SyncParser(p)

				if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 24, p.GetParserRuleContext()) == 1 {
					{
						p.SetState(276)
						p.Call_arguments()
					}

				} else if p.HasError() { // JIM
					goto errorExit
				}
				p.SetState(280)
				p.SyncParser(p)

				if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 25, p.GetParserRuleContext()) == 1 {
					{
						p.SetState(279)
						p.Call_block()
					}

				} else if p.HasError() { // JIM
					goto errorExit
				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

		}
		p.SetState(286)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 27, p.GetParserRuleContext())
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

// IElsif_branchContext is an interface to support dynamic dispatch.
type IElsif_branchContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetCondition returns the condition rule contexts.
	GetCondition() IExpressionContext

	// GetConsequence returns the consequence rule contexts.
	GetConsequence() IBody_statementContext

	// SetCondition sets the condition rule contexts.
	SetCondition(IExpressionContext)

	// SetConsequence sets the consequence rule contexts.
	SetConsequence(IBody_statementContext)

	// Getter signatures
	ELSIF() antlr.TerminalNode
	Expression() IExpressionContext
	Body_statement() IBody_statementContext
	THEN() antlr.TerminalNode
	AllElsif_branch() []IElsif_branchContext
	Elsif_branch(i int) IElsif_branchContext
	Else_branch() IElse_branchContext

	// IsElsif_branchContext differentiates from other interfaces.
	IsElsif_branchContext()
}

type Elsif_branchContext struct {
	antlr.BaseParserRuleContext
	parser      antlr.Parser
	condition   IExpressionContext
	consequence IBody_statementContext
}

func NewEmptyElsif_branchContext() *Elsif_branchContext {
	var p = new(Elsif_branchContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_elsif_branch
	return p
}

func InitEmptyElsif_branchContext(p *Elsif_branchContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_elsif_branch
}

func (*Elsif_branchContext) IsElsif_branchContext() {}

func NewElsif_branchContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Elsif_branchContext {
	var p = new(Elsif_branchContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_elsif_branch

	return p
}

func (s *Elsif_branchContext) GetParser() antlr.Parser { return s.parser }

func (s *Elsif_branchContext) GetCondition() IExpressionContext { return s.condition }

func (s *Elsif_branchContext) GetConsequence() IBody_statementContext { return s.consequence }

func (s *Elsif_branchContext) SetCondition(v IExpressionContext) { s.condition = v }

func (s *Elsif_branchContext) SetConsequence(v IBody_statementContext) { s.consequence = v }

func (s *Elsif_branchContext) ELSIF() antlr.TerminalNode {
	return s.GetToken(RubyParserELSIF, 0)
}

func (s *Elsif_branchContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Elsif_branchContext) Body_statement() IBody_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBody_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *Elsif_branchContext) THEN() antlr.TerminalNode {
	return s.GetToken(RubyParserTHEN, 0)
}

func (s *Elsif_branchContext) AllElsif_branch() []IElsif_branchContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IElsif_branchContext); ok {
			len++
		}
	}

	tst := make([]IElsif_branchContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IElsif_branchContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Elsif_branchContext) Elsif_branch(i int) IElsif_branchContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IElsif_branchContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Elsif_branchContext) Else_branch() IElse_branchContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IElse_branchContext); ok {
			return child
		}
	}
	return nil
}

func (s *Elsif_branchContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Elsif_branchContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Elsif_branch() (localctx IElsif_branchContext) {
	this := p
	_ = this

	localctx = NewElsif_branchContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 12, RubyParserRULE_elsif_branch)
	var _alt int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(287)
		p.MatchFast(RubyParserELSIF)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(288)

		var _x = p.expression(0)

		localctx.(*Elsif_branchContext).condition = _x
	}
	p.SetState(290)
	p.SyncParser(p)

	if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 28, p.GetParserRuleContext()) == 1 {
		{
			p.SetState(289)
			p.MatchFast(RubyParserTHEN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	} else if p.HasError() { // JIM
		goto errorExit
	}
	{
		p.SetState(292)

		var _x = p.Body_statement()

		localctx.(*Elsif_branchContext).consequence = _x
	}
	p.SetState(296)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 29, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			{
				p.SetState(293)
				p.Elsif_branch()
			}

		}
		p.SetState(298)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 29, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}
	p.SetState(300)
	p.SyncParser(p)

	if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 30, p.GetParserRuleContext()) == 1 {
		{
			p.SetState(299)
			p.Else_branch()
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

// IElse_branchContext is an interface to support dynamic dispatch.
type IElse_branchContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetBody returns the body rule contexts.
	GetBody() IBody_statementContext

	// SetBody sets the body rule contexts.
	SetBody(IBody_statementContext)

	// Getter signatures
	ELSE() antlr.TerminalNode
	Body_statement() IBody_statementContext

	// IsElse_branchContext differentiates from other interfaces.
	IsElse_branchContext()
}

type Else_branchContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
	body   IBody_statementContext
}

func NewEmptyElse_branchContext() *Else_branchContext {
	var p = new(Else_branchContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_else_branch
	return p
}

func InitEmptyElse_branchContext(p *Else_branchContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_else_branch
}

func (*Else_branchContext) IsElse_branchContext() {}

func NewElse_branchContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Else_branchContext {
	var p = new(Else_branchContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_else_branch

	return p
}

func (s *Else_branchContext) GetParser() antlr.Parser { return s.parser }

func (s *Else_branchContext) GetBody() IBody_statementContext { return s.body }

func (s *Else_branchContext) SetBody(v IBody_statementContext) { s.body = v }

func (s *Else_branchContext) ELSE() antlr.TerminalNode {
	return s.GetToken(RubyParserELSE, 0)
}

func (s *Else_branchContext) Body_statement() IBody_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBody_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *Else_branchContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Else_branchContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Else_branch() (localctx IElse_branchContext) {
	this := p
	_ = this

	localctx = NewElse_branchContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 14, RubyParserRULE_else_branch)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(302)
		p.MatchFast(RubyParserELSE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(303)

		var _x = p.Body_statement()

		localctx.(*Else_branchContext).body = _x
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

// IFor_patternContext is an interface to support dynamic dispatch.
type IFor_patternContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Ident() IIdentContext

	// IsFor_patternContext differentiates from other interfaces.
	IsFor_patternContext()
}

type For_patternContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyFor_patternContext() *For_patternContext {
	var p = new(For_patternContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_for_pattern
	return p
}

func InitEmptyFor_patternContext(p *For_patternContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_for_pattern
}

func (*For_patternContext) IsFor_patternContext() {}

func NewFor_patternContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *For_patternContext {
	var p = new(For_patternContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_for_pattern

	return p
}

func (s *For_patternContext) GetParser() antlr.Parser { return s.parser }

func (s *For_patternContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *For_patternContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *For_patternContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) For_pattern() (localctx IFor_patternContext) {
	this := p
	_ = this

	localctx = NewFor_patternContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 16, RubyParserRULE_for_pattern)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(305)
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

// IFor_valueContext is an interface to support dynamic dispatch.
type IFor_valueContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Expression() IExpressionContext

	// IsFor_valueContext differentiates from other interfaces.
	IsFor_valueContext()
}

type For_valueContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyFor_valueContext() *For_valueContext {
	var p = new(For_valueContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_for_value
	return p
}

func InitEmptyFor_valueContext(p *For_valueContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_for_value
}

func (*For_valueContext) IsFor_valueContext() {}

func NewFor_valueContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *For_valueContext {
	var p = new(For_valueContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_for_value

	return p
}

func (s *For_valueContext) GetParser() antlr.Parser { return s.parser }

func (s *For_valueContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *For_valueContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *For_valueContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) For_value() (localctx IFor_valueContext) {
	this := p
	_ = this

	localctx = NewFor_valueContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 18, RubyParserRULE_for_value)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(307)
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

// IMethod_parametersContext is an interface to support dynamic dispatch.
type IMethod_parametersContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	LPAREN() antlr.TerminalNode
	RPAREN() antlr.TerminalNode
	AllIdent() []IIdentContext
	Ident(i int) IIdentContext
	AllCOMMA() []antlr.TerminalNode
	COMMA(i int) antlr.TerminalNode

	// IsMethod_parametersContext differentiates from other interfaces.
	IsMethod_parametersContext()
}

type Method_parametersContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyMethod_parametersContext() *Method_parametersContext {
	var p = new(Method_parametersContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_method_parameters
	return p
}

func InitEmptyMethod_parametersContext(p *Method_parametersContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_method_parameters
}

func (*Method_parametersContext) IsMethod_parametersContext() {}

func NewMethod_parametersContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Method_parametersContext {
	var p = new(Method_parametersContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_method_parameters

	return p
}

func (s *Method_parametersContext) GetParser() antlr.Parser { return s.parser }

func (s *Method_parametersContext) LPAREN() antlr.TerminalNode {
	return s.GetToken(RubyParserLPAREN, 0)
}

func (s *Method_parametersContext) RPAREN() antlr.TerminalNode {
	return s.GetToken(RubyParserRPAREN, 0)
}

func (s *Method_parametersContext) AllIdent() []IIdentContext {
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

func (s *Method_parametersContext) Ident(i int) IIdentContext {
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

func (s *Method_parametersContext) AllCOMMA() []antlr.TerminalNode {
	return s.GetTokens(RubyParserCOMMA)
}

func (s *Method_parametersContext) COMMA(i int) antlr.TerminalNode {
	return s.GetToken(RubyParserCOMMA, i)
}

func (s *Method_parametersContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Method_parametersContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Method_parameters() (localctx IMethod_parametersContext) {
	this := p
	_ = this

	localctx = NewMethod_parametersContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 20, RubyParserRULE_method_parameters)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(309)
		p.MatchFast(RubyParserLPAREN)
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

	if _la == RubyParserIDENT {
		{
			p.SetState(310)
			p.Ident()
		}
		p.SetState(315)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == RubyParserCOMMA {
			{
				p.SetState(311)
				p.MatchFast(RubyParserCOMMA)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(312)
				p.Ident()
			}

			p.SetState(317)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	}
	{
		p.SetState(320)
		p.MatchFast(RubyParserRPAREN)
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

// ICall_argumentsContext is an interface to support dynamic dispatch.
type ICall_argumentsContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Argument_list() IArgument_listContext
	Bare_arguments() IBare_argumentsContext

	// IsCall_argumentsContext differentiates from other interfaces.
	IsCall_argumentsContext()
}

type Call_argumentsContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyCall_argumentsContext() *Call_argumentsContext {
	var p = new(Call_argumentsContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_call_arguments
	return p
}

func InitEmptyCall_argumentsContext(p *Call_argumentsContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_call_arguments
}

func (*Call_argumentsContext) IsCall_argumentsContext() {}

func NewCall_argumentsContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Call_argumentsContext {
	var p = new(Call_argumentsContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_call_arguments

	return p
}

func (s *Call_argumentsContext) GetParser() antlr.Parser { return s.parser }

func (s *Call_argumentsContext) Argument_list() IArgument_listContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IArgument_listContext); ok {
			return child
		}
	}
	return nil
}

func (s *Call_argumentsContext) Bare_arguments() IBare_argumentsContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBare_argumentsContext); ok {
			return child
		}
	}
	return nil
}

func (s *Call_argumentsContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Call_argumentsContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Call_arguments() (localctx ICall_argumentsContext) {
	this := p
	_ = this

	localctx = NewCall_argumentsContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 22, RubyParserRULE_call_arguments)
	p.SetState(324)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 33, p.GetParserRuleContext()) {
	case 1:
		p.EnterOuterAlt(localctx, 1)
		{
			p.SetState(322)
			p.Argument_list()
		}

	case 2:
		p.EnterOuterAlt(localctx, 2)
		{
			p.SetState(323)
			p.Bare_arguments()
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

// IArgument_listContext is an interface to support dynamic dispatch.
type IArgument_listContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	LPAREN() antlr.TerminalNode
	RPAREN() antlr.TerminalNode
	AllExpression() []IExpressionContext
	Expression(i int) IExpressionContext
	AllCOMMA() []antlr.TerminalNode
	COMMA(i int) antlr.TerminalNode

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
	p.RuleIndex = RubyParserRULE_argument_list
	return p
}

func InitEmptyArgument_listContext(p *Argument_listContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_argument_list
}

func (*Argument_listContext) IsArgument_listContext() {}

func NewArgument_listContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Argument_listContext {
	var p = new(Argument_listContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_argument_list

	return p
}

func (s *Argument_listContext) GetParser() antlr.Parser { return s.parser }

func (s *Argument_listContext) LPAREN() antlr.TerminalNode {
	return s.GetToken(RubyParserLPAREN, 0)
}

func (s *Argument_listContext) RPAREN() antlr.TerminalNode {
	return s.GetToken(RubyParserRPAREN, 0)
}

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

func (s *Argument_listContext) AllCOMMA() []antlr.TerminalNode {
	return s.GetTokens(RubyParserCOMMA)
}

func (s *Argument_listContext) COMMA(i int) antlr.TerminalNode {
	return s.GetToken(RubyParserCOMMA, i)
}

func (s *Argument_listContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Argument_listContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Argument_list() (localctx IArgument_listContext) {
	this := p
	_ = this

	localctx = NewArgument_listContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 24, RubyParserRULE_argument_list)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(326)
		p.MatchFast(RubyParserLPAREN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(335)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-9223370937343609924) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&673) != 0) {
		{
			p.SetState(327)
			p.expression(0)
		}
		p.SetState(332)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == RubyParserCOMMA {
			{
				p.SetState(328)
				p.MatchFast(RubyParserCOMMA)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(329)
				p.expression(0)
			}

			p.SetState(334)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	}
	{
		p.SetState(337)
		p.MatchFast(RubyParserRPAREN)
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

// IBare_argumentsContext is an interface to support dynamic dispatch.
type IBare_argumentsContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllExpression() []IExpressionContext
	Expression(i int) IExpressionContext
	AllCOMMA() []antlr.TerminalNode
	COMMA(i int) antlr.TerminalNode

	// IsBare_argumentsContext differentiates from other interfaces.
	IsBare_argumentsContext()
}

type Bare_argumentsContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyBare_argumentsContext() *Bare_argumentsContext {
	var p = new(Bare_argumentsContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_bare_arguments
	return p
}

func InitEmptyBare_argumentsContext(p *Bare_argumentsContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_bare_arguments
}

func (*Bare_argumentsContext) IsBare_argumentsContext() {}

func NewBare_argumentsContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Bare_argumentsContext {
	var p = new(Bare_argumentsContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_bare_arguments

	return p
}

func (s *Bare_argumentsContext) GetParser() antlr.Parser { return s.parser }

func (s *Bare_argumentsContext) AllExpression() []IExpressionContext {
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

func (s *Bare_argumentsContext) Expression(i int) IExpressionContext {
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

func (s *Bare_argumentsContext) AllCOMMA() []antlr.TerminalNode {
	return s.GetTokens(RubyParserCOMMA)
}

func (s *Bare_argumentsContext) COMMA(i int) antlr.TerminalNode {
	return s.GetToken(RubyParserCOMMA, i)
}

func (s *Bare_argumentsContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Bare_argumentsContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Bare_arguments() (localctx IBare_argumentsContext) {
	this := p
	_ = this

	localctx = NewBare_argumentsContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 26, RubyParserRULE_bare_arguments)
	var _alt int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(339)
		p.expression(0)
	}
	p.SetState(344)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 36, p.GetParserRuleContext())
	if p.HasError() {
		goto errorExit
	}
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			{
				p.SetState(340)
				p.MatchFast(RubyParserCOMMA)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(341)
				p.expression(0)
			}

		}
		p.SetState(346)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 36, p.GetParserRuleContext())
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

// ICall_blockContext is an interface to support dynamic dispatch.
type ICall_blockContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser
	// IsCall_blockContext differentiates from other interfaces.
	IsCall_blockContext()
}

type Call_blockContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyCall_blockContext() *Call_blockContext {
	var p = new(Call_blockContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_call_block
	return p
}

func InitEmptyCall_blockContext(p *Call_blockContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_call_block
}

func (*Call_blockContext) IsCall_blockContext() {}

func NewCall_blockContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Call_blockContext {
	var p = new(Call_blockContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_call_block

	return p
}

func (s *Call_blockContext) GetParser() antlr.Parser { return s.parser }

func (s *Call_blockContext) CopyAll(ctx *Call_blockContext) {
	s.CopyFrom(&ctx.BaseParserRuleContext)
}

func (s *Call_blockContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Call_blockContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

type Do_blockContext struct {
	Call_blockContext
	body IBody_statementContext
}

func NewDo_blockContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Do_blockContext {
	p := &Do_blockContext{Call_blockContext: *ctx.(*Call_blockContext)}
	p.BaseParserRuleContext.ResetForAlternative(RubyParserRULE_call_block)
	p.parser = parser

	return p
}

func (s *Do_blockContext) GetBody() IBody_statementContext { return s.body }

func (s *Do_blockContext) SetBody(v IBody_statementContext) { s.body = v }

func (s *Do_blockContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Do_blockContext) LBRACE() antlr.TerminalNode {
	return s.GetToken(RubyParserLBRACE, 0)
}

func (s *Do_blockContext) RBRACE() antlr.TerminalNode {
	return s.GetToken(RubyParserRBRACE, 0)
}

func (s *Do_blockContext) Body_statement() IBody_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBody_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *Do_blockContext) Block_parameters() IBlock_parametersContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBlock_parametersContext); ok {
			return child
		}
	}
	return nil
}

func (s *Do_blockContext) DO() antlr.TerminalNode {
	return s.GetToken(RubyParserDO, 0)
}

func (s *Do_blockContext) END() antlr.TerminalNode {
	return s.GetToken(RubyParserEND, 0)
}

func (p *RubyParser) Call_block() (localctx ICall_blockContext) {
	this := p
	_ = this

	var _ruleEntry antlr.ParserRuleContext
	_entry, _reuseEntry := p.TakeRuleEntryContext(RubyParserRULE_call_block)
	if _entry != nil {
		base := _entry.(*Call_blockContext)
		*base = *NewCall_blockContext(p, p.GetParserRuleContext(), p.GetState())
		localctx = base
	} else {
		localctx = NewCall_blockContext(p, p.GetParserRuleContext(), p.GetState())
	}
	if _reuseEntry {
		_ruleEntry = localctx
	}

	p.EnterRule(localctx, 28, RubyParserRULE_call_block)
	p.SetState(361)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case RubyParserLBRACE:
			localctx = NewDo_blockContext(p, localctx)
			p.EnterOuterAlt(localctx, 1)
			if _ruleEntry != nil {
				p.RecycleRuleEntryContext(_ruleEntry)
				_ruleEntry = nil
			}
			{
				p.SetState(347)
				p.MatchFast(RubyParserLBRACE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(349)
			p.SyncParser(p)

			if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 37, p.GetParserRuleContext()) == 1 {
				{
					p.SetState(348)
					p.Block_parameters()
				}

			} else if p.HasError() { // JIM
				goto errorExit
			}
			{
				p.SetState(351)

				var _x = p.Body_statement()

				localctx.(*Do_blockContext).body = _x
			}
			{
				p.SetState(352)
				p.MatchFast(RubyParserRBRACE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case RubyParserDO:
			localctx = NewDo_blockContext(p, localctx)
			p.EnterOuterAlt(localctx, 2)
			if _ruleEntry != nil {
				p.RecycleRuleEntryContext(_ruleEntry)
				_ruleEntry = nil
			}
			{
				p.SetState(354)
				p.MatchFast(RubyParserDO)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(356)
			p.SyncParser(p)

			if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 38, p.GetParserRuleContext()) == 1 {
				{
					p.SetState(355)
					p.Block_parameters()
				}

			} else if p.HasError() { // JIM
				goto errorExit
			}
			{
				p.SetState(358)

				var _x = p.Body_statement()

				localctx.(*Do_blockContext).body = _x
			}
			{
				p.SetState(359)
				p.MatchFast(RubyParserEND)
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

// IBlock_parametersContext is an interface to support dynamic dispatch.
type IBlock_parametersContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllPIPE() []antlr.TerminalNode
	PIPE(i int) antlr.TerminalNode
	AllIdent() []IIdentContext
	Ident(i int) IIdentContext
	AllCOMMA() []antlr.TerminalNode
	COMMA(i int) antlr.TerminalNode

	// IsBlock_parametersContext differentiates from other interfaces.
	IsBlock_parametersContext()
}

type Block_parametersContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyBlock_parametersContext() *Block_parametersContext {
	var p = new(Block_parametersContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_block_parameters
	return p
}

func InitEmptyBlock_parametersContext(p *Block_parametersContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_block_parameters
}

func (*Block_parametersContext) IsBlock_parametersContext() {}

func NewBlock_parametersContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Block_parametersContext {
	var p = new(Block_parametersContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_block_parameters

	return p
}

func (s *Block_parametersContext) GetParser() antlr.Parser { return s.parser }

func (s *Block_parametersContext) AllPIPE() []antlr.TerminalNode {
	return s.GetTokens(RubyParserPIPE)
}

func (s *Block_parametersContext) PIPE(i int) antlr.TerminalNode {
	return s.GetToken(RubyParserPIPE, i)
}

func (s *Block_parametersContext) AllIdent() []IIdentContext {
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

func (s *Block_parametersContext) Ident(i int) IIdentContext {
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

func (s *Block_parametersContext) AllCOMMA() []antlr.TerminalNode {
	return s.GetTokens(RubyParserCOMMA)
}

func (s *Block_parametersContext) COMMA(i int) antlr.TerminalNode {
	return s.GetToken(RubyParserCOMMA, i)
}

func (s *Block_parametersContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Block_parametersContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Block_parameters() (localctx IBlock_parametersContext) {
	this := p
	_ = this

	localctx = NewBlock_parametersContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 30, RubyParserRULE_block_parameters)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(363)
		p.MatchFast(RubyParserPIPE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(364)
		p.Ident()
	}
	p.SetState(369)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == RubyParserCOMMA {
		{
			p.SetState(365)
			p.MatchFast(RubyParserCOMMA)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(366)
			p.Ident()
		}

		p.SetState(371)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(372)
		p.MatchFast(RubyParserPIPE)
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

// IArrayContext is an interface to support dynamic dispatch.
type IArrayContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	LBRACK() antlr.TerminalNode
	RBRACK() antlr.TerminalNode
	AllExpression() []IExpressionContext
	Expression(i int) IExpressionContext
	AllCOMMA() []antlr.TerminalNode
	COMMA(i int) antlr.TerminalNode

	// IsArrayContext differentiates from other interfaces.
	IsArrayContext()
}

type ArrayContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyArrayContext() *ArrayContext {
	var p = new(ArrayContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_array
	return p
}

func InitEmptyArrayContext(p *ArrayContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_array
}

func (*ArrayContext) IsArrayContext() {}

func NewArrayContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *ArrayContext {
	var p = new(ArrayContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_array

	return p
}

func (s *ArrayContext) GetParser() antlr.Parser { return s.parser }

func (s *ArrayContext) LBRACK() antlr.TerminalNode {
	return s.GetToken(RubyParserLBRACK, 0)
}

func (s *ArrayContext) RBRACK() antlr.TerminalNode {
	return s.GetToken(RubyParserRBRACK, 0)
}

func (s *ArrayContext) AllExpression() []IExpressionContext {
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

func (s *ArrayContext) Expression(i int) IExpressionContext {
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

func (s *ArrayContext) AllCOMMA() []antlr.TerminalNode {
	return s.GetTokens(RubyParserCOMMA)
}

func (s *ArrayContext) COMMA(i int) antlr.TerminalNode {
	return s.GetToken(RubyParserCOMMA, i)
}

func (s *ArrayContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *ArrayContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Array() (localctx IArrayContext) {
	this := p
	_ = this

	localctx = NewArrayContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 32, RubyParserRULE_array)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(374)
		p.MatchFast(RubyParserLBRACK)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(383)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-9223370937343609924) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&673) != 0) {
		{
			p.SetState(375)
			p.expression(0)
		}
		p.SetState(380)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == RubyParserCOMMA {
			{
				p.SetState(376)
				p.MatchFast(RubyParserCOMMA)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(377)
				p.expression(0)
			}

			p.SetState(382)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	}
	{
		p.SetState(385)
		p.MatchFast(RubyParserRBRACK)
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

// IHashContext is an interface to support dynamic dispatch.
type IHashContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	LBRACE() antlr.TerminalNode
	RBRACE() antlr.TerminalNode
	AllPair() []IPairContext
	Pair(i int) IPairContext
	AllCOMMA() []antlr.TerminalNode
	COMMA(i int) antlr.TerminalNode

	// IsHashContext differentiates from other interfaces.
	IsHashContext()
}

type HashContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyHashContext() *HashContext {
	var p = new(HashContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_hash
	return p
}

func InitEmptyHashContext(p *HashContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_hash
}

func (*HashContext) IsHashContext() {}

func NewHashContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *HashContext {
	var p = new(HashContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_hash

	return p
}

func (s *HashContext) GetParser() antlr.Parser { return s.parser }

func (s *HashContext) LBRACE() antlr.TerminalNode {
	return s.GetToken(RubyParserLBRACE, 0)
}

func (s *HashContext) RBRACE() antlr.TerminalNode {
	return s.GetToken(RubyParserRBRACE, 0)
}

func (s *HashContext) AllPair() []IPairContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IPairContext); ok {
			len++
		}
	}

	tst := make([]IPairContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IPairContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *HashContext) Pair(i int) IPairContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IPairContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *HashContext) AllCOMMA() []antlr.TerminalNode {
	return s.GetTokens(RubyParserCOMMA)
}

func (s *HashContext) COMMA(i int) antlr.TerminalNode {
	return s.GetToken(RubyParserCOMMA, i)
}

func (s *HashContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *HashContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Hash() (localctx IHashContext) {
	this := p
	_ = this

	localctx = NewHashContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 34, RubyParserRULE_hash)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(387)
		p.MatchFast(RubyParserLBRACE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(396)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if (int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&244947353600) != 0 {
		{
			p.SetState(388)
			p.Pair()
		}
		p.SetState(393)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == RubyParserCOMMA {
			{
				p.SetState(389)
				p.MatchFast(RubyParserCOMMA)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(390)
				p.Pair()
			}

			p.SetState(395)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	}
	{
		p.SetState(398)
		p.MatchFast(RubyParserRBRACE)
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

// IPairContext is an interface to support dynamic dispatch.
type IPairContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Hash_key_symbol() IHash_key_symbolContext
	COLON() antlr.TerminalNode
	Expression() IExpressionContext
	SYMBOL() antlr.TerminalNode
	ARROW() antlr.TerminalNode
	String_() IStringContext

	// IsPairContext differentiates from other interfaces.
	IsPairContext()
}

type PairContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyPairContext() *PairContext {
	var p = new(PairContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_pair
	return p
}

func InitEmptyPairContext(p *PairContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_pair
}

func (*PairContext) IsPairContext() {}

func NewPairContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *PairContext {
	var p = new(PairContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_pair

	return p
}

func (s *PairContext) GetParser() antlr.Parser { return s.parser }

func (s *PairContext) Hash_key_symbol() IHash_key_symbolContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IHash_key_symbolContext); ok {
			return child
		}
	}
	return nil
}

func (s *PairContext) COLON() antlr.TerminalNode {
	return s.GetToken(RubyParserCOLON, 0)
}

func (s *PairContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *PairContext) SYMBOL() antlr.TerminalNode {
	return s.GetToken(RubyParserSYMBOL, 0)
}

func (s *PairContext) ARROW() antlr.TerminalNode {
	return s.GetToken(RubyParserARROW, 0)
}

func (s *PairContext) String_() IStringContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IStringContext); ok {
			return child
		}
	}
	return nil
}

func (s *PairContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *PairContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Pair() (localctx IPairContext) {
	this := p
	_ = this

	localctx = NewPairContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 36, RubyParserRULE_pair)
	p.SetState(411)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case RubyParserIDENT:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(400)
				p.Hash_key_symbol()
			}
			{
				p.SetState(401)
				p.MatchFast(RubyParserCOLON)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(402)
				p.expression(0)
			}

		case RubyParserSYMBOL:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(404)
				p.MatchFast(RubyParserSYMBOL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(405)
				p.MatchFast(RubyParserARROW)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(406)
				p.expression(0)
			}

		case RubyParserSQ_STRING, RubyParserCOMMAND_STRING, RubyParserSTRING_OPEN:
			p.EnterOuterAlt(localctx, 3)
			{
				p.SetState(407)
				p.String_()
			}
			{
				p.SetState(408)
				p.MatchFast(RubyParserARROW)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(409)
				p.expression(0)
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

// IHash_key_symbolContext is an interface to support dynamic dispatch.
type IHash_key_symbolContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Ident() IIdentContext

	// IsHash_key_symbolContext differentiates from other interfaces.
	IsHash_key_symbolContext()
}

type Hash_key_symbolContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyHash_key_symbolContext() *Hash_key_symbolContext {
	var p = new(Hash_key_symbolContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_hash_key_symbol
	return p
}

func InitEmptyHash_key_symbolContext(p *Hash_key_symbolContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_hash_key_symbol
}

func (*Hash_key_symbolContext) IsHash_key_symbolContext() {}

func NewHash_key_symbolContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Hash_key_symbolContext {
	var p = new(Hash_key_symbolContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_hash_key_symbol

	return p
}

func (s *Hash_key_symbolContext) GetParser() antlr.Parser { return s.parser }

func (s *Hash_key_symbolContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *Hash_key_symbolContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Hash_key_symbolContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Hash_key_symbol() (localctx IHash_key_symbolContext) {
	this := p
	_ = this

	localctx = NewHash_key_symbolContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 38, RubyParserRULE_hash_key_symbol)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(413)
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

// IStringContext is an interface to support dynamic dispatch.
type IStringContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	STRING_OPEN() antlr.TerminalNode
	STRING_CLOSE() antlr.TerminalNode
	AllString_content() []IString_contentContext
	String_content(i int) IString_contentContext
	AllEscape_sequence() []IEscape_sequenceContext
	Escape_sequence(i int) IEscape_sequenceContext
	AllInterpolation() []IInterpolationContext
	Interpolation(i int) IInterpolationContext
	SQ_STRING() antlr.TerminalNode
	COMMAND_STRING() antlr.TerminalNode

	// IsStringContext differentiates from other interfaces.
	IsStringContext()
}

type StringContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyStringContext() *StringContext {
	var p = new(StringContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_string
	return p
}

func InitEmptyStringContext(p *StringContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_string
}

func (*StringContext) IsStringContext() {}

func NewStringContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *StringContext {
	var p = new(StringContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_string

	return p
}

func (s *StringContext) GetParser() antlr.Parser { return s.parser }

func (s *StringContext) STRING_OPEN() antlr.TerminalNode {
	return s.GetToken(RubyParserSTRING_OPEN, 0)
}

func (s *StringContext) STRING_CLOSE() antlr.TerminalNode {
	return s.GetToken(RubyParserSTRING_CLOSE, 0)
}

func (s *StringContext) AllString_content() []IString_contentContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IString_contentContext); ok {
			len++
		}
	}

	tst := make([]IString_contentContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IString_contentContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *StringContext) String_content(i int) IString_contentContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IString_contentContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *StringContext) AllEscape_sequence() []IEscape_sequenceContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IEscape_sequenceContext); ok {
			len++
		}
	}

	tst := make([]IEscape_sequenceContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IEscape_sequenceContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *StringContext) Escape_sequence(i int) IEscape_sequenceContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IEscape_sequenceContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *StringContext) AllInterpolation() []IInterpolationContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IInterpolationContext); ok {
			len++
		}
	}

	tst := make([]IInterpolationContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IInterpolationContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *StringContext) Interpolation(i int) IInterpolationContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IInterpolationContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *StringContext) SQ_STRING() antlr.TerminalNode {
	return s.GetToken(RubyParserSQ_STRING, 0)
}

func (s *StringContext) COMMAND_STRING() antlr.TerminalNode {
	return s.GetToken(RubyParserCOMMAND_STRING, 0)
}

func (s *StringContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *StringContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) String_() (localctx IStringContext) {
	this := p
	_ = this

	localctx = NewStringContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 40, RubyParserRULE_string)
	var _la int

	p.SetState(427)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case RubyParserSTRING_OPEN:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(415)
				p.MatchFast(RubyParserSTRING_OPEN)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(421)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			for (int64((_la-80)) & ^0x3f) == 0 && ((int64(1)<<(_la-80))&15) != 0 {
				p.SetState(419)
				{
					_lookahead := p.SyncLA1For(p)
					if p.HasError() {
						goto errorExit
					}

					switch _lookahead {
					case RubyParserDQ_TEXT, RubyParserDQ_HASH:
						{
							p.SetState(416)
							p.String_content()
						}

					case RubyParserESCAPE_SEQ:
						{
							p.SetState(417)
							p.Escape_sequence()
						}

					case RubyParserINTERP_OPEN:
						{
							p.SetState(418)
							p.Interpolation()
						}

					default:
						p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
						goto errorExit
					}
				}

				p.SetState(423)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

			}
			{
				p.SetState(424)
				p.MatchFast(RubyParserSTRING_CLOSE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case RubyParserSQ_STRING:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(425)
				p.MatchFast(RubyParserSQ_STRING)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case RubyParserCOMMAND_STRING:
			p.EnterOuterAlt(localctx, 3)
			{
				p.SetState(426)
				p.MatchFast(RubyParserCOMMAND_STRING)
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

// IString_contentContext is an interface to support dynamic dispatch.
type IString_contentContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	DQ_TEXT() antlr.TerminalNode
	DQ_HASH() antlr.TerminalNode

	// IsString_contentContext differentiates from other interfaces.
	IsString_contentContext()
}

type String_contentContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyString_contentContext() *String_contentContext {
	var p = new(String_contentContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_string_content
	return p
}

func InitEmptyString_contentContext(p *String_contentContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_string_content
}

func (*String_contentContext) IsString_contentContext() {}

func NewString_contentContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *String_contentContext {
	var p = new(String_contentContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_string_content

	return p
}

func (s *String_contentContext) GetParser() antlr.Parser { return s.parser }

func (s *String_contentContext) DQ_TEXT() antlr.TerminalNode {
	return s.GetToken(RubyParserDQ_TEXT, 0)
}

func (s *String_contentContext) DQ_HASH() antlr.TerminalNode {
	return s.GetToken(RubyParserDQ_HASH, 0)
}

func (s *String_contentContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *String_contentContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) String_content() (localctx IString_contentContext) {
	this := p
	_ = this

	localctx = NewString_contentContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 42, RubyParserRULE_string_content)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(429)
		_la = p.GetTokenStream().LA(1)

		if !(_la == RubyParserDQ_TEXT || _la == RubyParserDQ_HASH) {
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

// IEscape_sequenceContext is an interface to support dynamic dispatch.
type IEscape_sequenceContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	ESCAPE_SEQ() antlr.TerminalNode

	// IsEscape_sequenceContext differentiates from other interfaces.
	IsEscape_sequenceContext()
}

type Escape_sequenceContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyEscape_sequenceContext() *Escape_sequenceContext {
	var p = new(Escape_sequenceContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_escape_sequence
	return p
}

func InitEmptyEscape_sequenceContext(p *Escape_sequenceContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_escape_sequence
}

func (*Escape_sequenceContext) IsEscape_sequenceContext() {}

func NewEscape_sequenceContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Escape_sequenceContext {
	var p = new(Escape_sequenceContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_escape_sequence

	return p
}

func (s *Escape_sequenceContext) GetParser() antlr.Parser { return s.parser }

func (s *Escape_sequenceContext) ESCAPE_SEQ() antlr.TerminalNode {
	return s.GetToken(RubyParserESCAPE_SEQ, 0)
}

func (s *Escape_sequenceContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Escape_sequenceContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Escape_sequence() (localctx IEscape_sequenceContext) {
	this := p
	_ = this

	localctx = NewEscape_sequenceContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 44, RubyParserRULE_escape_sequence)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(431)
		p.MatchFast(RubyParserESCAPE_SEQ)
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

// IInterpolationContext is an interface to support dynamic dispatch.
type IInterpolationContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	INTERP_OPEN() antlr.TerminalNode
	Expression() IExpressionContext
	INTERP_CLOSE() antlr.TerminalNode

	// IsInterpolationContext differentiates from other interfaces.
	IsInterpolationContext()
}

type InterpolationContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyInterpolationContext() *InterpolationContext {
	var p = new(InterpolationContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_interpolation
	return p
}

func InitEmptyInterpolationContext(p *InterpolationContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_interpolation
}

func (*InterpolationContext) IsInterpolationContext() {}

func NewInterpolationContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *InterpolationContext {
	var p = new(InterpolationContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_interpolation

	return p
}

func (s *InterpolationContext) GetParser() antlr.Parser { return s.parser }

func (s *InterpolationContext) INTERP_OPEN() antlr.TerminalNode {
	return s.GetToken(RubyParserINTERP_OPEN, 0)
}

func (s *InterpolationContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *InterpolationContext) INTERP_CLOSE() antlr.TerminalNode {
	return s.GetToken(RubyParserINTERP_CLOSE, 0)
}

func (s *InterpolationContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *InterpolationContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Interpolation() (localctx IInterpolationContext) {
	this := p
	_ = this

	localctx = NewInterpolationContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 46, RubyParserRULE_interpolation)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(433)
		p.MatchFast(RubyParserINTERP_OPEN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(434)
		p.expression(0)
	}
	{
		p.SetState(435)
		p.MatchFast(RubyParserINTERP_CLOSE)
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
	IDENT() antlr.TerminalNode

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
	p.RuleIndex = RubyParserRULE_ident
	return p
}

func InitEmptyIdentContext(p *IdentContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_ident
}

func (*IdentContext) IsIdentContext() {}

func NewIdentContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *IdentContext {
	var p = new(IdentContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_ident

	return p
}

func (s *IdentContext) GetParser() antlr.Parser { return s.parser }

func (s *IdentContext) IDENT() antlr.TerminalNode {
	return s.GetToken(RubyParserIDENT, 0)
}

func (s *IdentContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *IdentContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Ident() (localctx IIdentContext) {
	this := p
	_ = this

	localctx = NewIdentContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 48, RubyParserRULE_ident)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(437)
		p.MatchFast(RubyParserIDENT)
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

// IMethod_nameContext is an interface to support dynamic dispatch.
type IMethod_nameContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Ident() IIdentContext

	// IsMethod_nameContext differentiates from other interfaces.
	IsMethod_nameContext()
}

type Method_nameContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyMethod_nameContext() *Method_nameContext {
	var p = new(Method_nameContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_method_name
	return p
}

func InitEmptyMethod_nameContext(p *Method_nameContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_method_name
}

func (*Method_nameContext) IsMethod_nameContext() {}

func NewMethod_nameContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Method_nameContext {
	var p = new(Method_nameContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_method_name

	return p
}

func (s *Method_nameContext) GetParser() antlr.Parser { return s.parser }

func (s *Method_nameContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *Method_nameContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Method_nameContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Method_name() (localctx IMethod_nameContext) {
	this := p
	_ = this

	localctx = NewMethod_nameContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 50, RubyParserRULE_method_name)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(439)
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

// ICommand_nameContext is an interface to support dynamic dispatch.
type ICommand_nameContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	PUTS() antlr.TerminalNode
	PRINT() antlr.TerminalNode
	P() antlr.TerminalNode

	// IsCommand_nameContext differentiates from other interfaces.
	IsCommand_nameContext()
}

type Command_nameContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyCommand_nameContext() *Command_nameContext {
	var p = new(Command_nameContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_command_name
	return p
}

func InitEmptyCommand_nameContext(p *Command_nameContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_command_name
}

func (*Command_nameContext) IsCommand_nameContext() {}

func NewCommand_nameContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Command_nameContext {
	var p = new(Command_nameContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_command_name

	return p
}

func (s *Command_nameContext) GetParser() antlr.Parser { return s.parser }

func (s *Command_nameContext) PUTS() antlr.TerminalNode {
	return s.GetToken(RubyParserPUTS, 0)
}

func (s *Command_nameContext) PRINT() antlr.TerminalNode {
	return s.GetToken(RubyParserPRINT, 0)
}

func (s *Command_nameContext) P() antlr.TerminalNode {
	return s.GetToken(RubyParserP, 0)
}

func (s *Command_nameContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Command_nameContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Command_name() (localctx ICommand_nameContext) {
	this := p
	_ = this

	localctx = NewCommand_nameContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 52, RubyParserRULE_command_name)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(441)
		_la = p.GetTokenStream().LA(1)

		if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&28) != 0) {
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

// IConstant_nameContext is an interface to support dynamic dispatch.
type IConstant_nameContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllCONST() []antlr.TerminalNode
	CONST(i int) antlr.TerminalNode
	AllCOLON() []antlr.TerminalNode
	COLON(i int) antlr.TerminalNode
	Ident() IIdentContext

	// IsConstant_nameContext differentiates from other interfaces.
	IsConstant_nameContext()
}

type Constant_nameContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyConstant_nameContext() *Constant_nameContext {
	var p = new(Constant_nameContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_constant_name
	return p
}

func InitEmptyConstant_nameContext(p *Constant_nameContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_constant_name
}

func (*Constant_nameContext) IsConstant_nameContext() {}

func NewConstant_nameContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Constant_nameContext {
	var p = new(Constant_nameContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_constant_name

	return p
}

func (s *Constant_nameContext) GetParser() antlr.Parser { return s.parser }

func (s *Constant_nameContext) AllCONST() []antlr.TerminalNode {
	return s.GetTokens(RubyParserCONST)
}

func (s *Constant_nameContext) CONST(i int) antlr.TerminalNode {
	return s.GetToken(RubyParserCONST, i)
}

func (s *Constant_nameContext) AllCOLON() []antlr.TerminalNode {
	return s.GetTokens(RubyParserCOLON)
}

func (s *Constant_nameContext) COLON(i int) antlr.TerminalNode {
	return s.GetToken(RubyParserCOLON, i)
}

func (s *Constant_nameContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *Constant_nameContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Constant_nameContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Constant_name() (localctx IConstant_nameContext) {
	this := p
	_ = this

	localctx = NewConstant_nameContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 54, RubyParserRULE_constant_name)
	var _alt int

	p.SetState(453)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case RubyParserCONST:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(443)
				p.MatchFast(RubyParserCONST)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(449)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 49, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
			for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
				if _alt == 1 {
					{
						p.SetState(444)
						p.MatchFast(RubyParserCOLON)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}
					{
						p.SetState(445)
						p.MatchFast(RubyParserCOLON)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}
					{
						p.SetState(446)
						p.MatchFast(RubyParserCONST)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				}
				p.SetState(451)
				p.SyncParser(p)
				if p.HasError() {
					goto errorExit
				}
				_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 49, p.GetParserRuleContext())
				if p.HasError() {
					goto errorExit
				}
			}

		case RubyParserIDENT:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(452)
				p.Ident()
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

func (p *RubyParser) Sempred(localctx antlr.RuleContext, ruleIndex, predIndex int) bool {
	switch ruleIndex {
	case 5:
		var t *ExpressionContext = nil
		if localctx != nil {
			t = localctx.(*ExpressionContext)
		}
		return p.Expression_Sempred(t, predIndex)

	default:
		panic("No predicate with index: " + fmt.Sprint(ruleIndex))
	}
}

func (p *RubyParser) Expression_Sempred(localctx antlr.RuleContext, predIndex int) bool {
	this := p
	_ = this

	switch predIndex {
	case 0:
		return p.Precpred(p.GetParserRuleContext(), 42)

	case 1:
		return p.Precpred(p.GetParserRuleContext(), 40)

	case 2:
		return p.Precpred(p.GetParserRuleContext(), 39)

	case 3:
		return p.Precpred(p.GetParserRuleContext(), 38)

	case 4:
		return p.Precpred(p.GetParserRuleContext(), 37)

	case 5:
		return p.Precpred(p.GetParserRuleContext(), 36)

	case 6:
		return p.Precpred(p.GetParserRuleContext(), 35)

	case 7:
		return p.Precpred(p.GetParserRuleContext(), 34)

	case 8:
		return p.Precpred(p.GetParserRuleContext(), 33)

	case 9:
		return p.Precpred(p.GetParserRuleContext(), 32)

	case 10:
		return p.Precpred(p.GetParserRuleContext(), 31)

	case 11:
		return p.Precpred(p.GetParserRuleContext(), 30)

	case 12:
		return p.Precpred(p.GetParserRuleContext(), 46)

	case 13:
		return p.Precpred(p.GetParserRuleContext(), 45)

	default:
		panic("No predicate with index: " + fmt.Sprint(predIndex))
	}
}
