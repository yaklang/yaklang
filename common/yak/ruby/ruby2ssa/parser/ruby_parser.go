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
		"", "'puts'", "'print'", "'p'", "'def'", "'end'", "'class'", "'module'",
		"'if'", "'elsif'", "'else'", "'unless'", "'while'", "'until'", "'for'",
		"'in'", "'do'", "'then'", "'return'", "'break'", "'next'", "'redo'",
		"'retry'", "'true'", "'false'", "'nil'", "", "", "", "", "", "", "",
		"", "", "", "", "", "", "", "", "", "'='", "", "", "'==='", "", "",
		"", "", "", "'<=>'", "'=~'", "'!~'", "", "", "'&'", "'|'", "'^'", "'<<'",
		"'>>'", "'!'", "'~'", "'=>'", "':'", "','", "'.'", "", "", "'['", "']'",
		"'{'", "", "", "", "", "", "", "", "", "'#'", "", "'#{'", "", "", "",
		"", "';'",
	}
	staticData.SymbolicNames = []string{
		"", "PUTS", "PRINT", "P", "DEF", "END", "CLASS", "MODULE", "IF", "ELSIF",
		"ELSE", "UNLESS", "WHILE", "UNTIL", "FOR", "IN", "DO", "THEN", "RETURN",
		"BREAK", "NEXT", "REDO", "RETRY", "TRUE", "FALSE", "NIL", "IDENT", "CONST",
		"IVAR", "CVAR", "GVAR", "SYMBOL", "FLOAT", "INT", "SQ_STRING", "STRING_OPEN",
		"PLUS", "MINUS", "STAR", "SLASH", "PERCENT", "POW", "ASSIGN", "OP_ASSIGN",
		"EQ", "EQQ", "NEQ", "LT", "LE", "GT", "GE", "CMP", "MATCH", "NMATCH",
		"ANDAND", "OROR", "AMP", "PIPE", "CARET", "LSHIFT", "RSHIFT", "BANG",
		"TILDE", "ARROW", "COLON", "COMMA", "DOT", "LPAREN", "RPAREN", "LBRACK",
		"RBRACK", "LBRACE", "RBRACE", "NL", "LINE_CONT", "COMMENT", "WS", "ANY",
		"STRING_CLOSE", "DQ_TEXT", "DQ_HASH", "ESCAPE_SEQ", "INTERP_OPEN", "DQ_ANY",
		"INTERP_CLOSE", "I_WS", "I_ANY", "SEMI",
	}
	staticData.RuleNames = []string{
		"program", "fallback_file", "body_statement", "statement", "expression",
		"elsif_branch", "else_branch", "for_pattern", "for_value", "method_parameters",
		"call_arguments", "argument_list", "bare_arguments", "call_block", "array",
		"hash", "pair", "hash_key_symbol", "string", "string_content", "escape_sequence",
		"interpolation", "ident", "method_name", "command_name", "constant_name",
	}
	staticData.PredictionContextCache = antlr.NewPredictionContextCache()
	staticData.serializedATN = []int32{
		4, 1, 87, 430, 2, 0, 7, 0, 2, 1, 7, 1, 2, 2, 7, 2, 2, 3, 7, 3, 2, 4, 7,
		4, 2, 5, 7, 5, 2, 6, 7, 6, 2, 7, 7, 7, 2, 8, 7, 8, 2, 9, 7, 9, 2, 10, 7,
		10, 2, 11, 7, 11, 2, 12, 7, 12, 2, 13, 7, 13, 2, 14, 7, 14, 2, 15, 7, 15,
		2, 16, 7, 16, 2, 17, 7, 17, 2, 18, 7, 18, 2, 19, 7, 19, 2, 20, 7, 20, 2,
		21, 7, 21, 2, 22, 7, 22, 2, 23, 7, 23, 2, 24, 7, 24, 2, 25, 7, 25, 1, 0,
		5, 0, 54, 8, 0, 10, 0, 12, 0, 57, 9, 0, 1, 0, 1, 0, 4, 0, 61, 8, 0, 11,
		0, 12, 0, 62, 1, 0, 3, 0, 66, 8, 0, 5, 0, 68, 8, 0, 10, 0, 12, 0, 71, 9,
		0, 1, 0, 1, 0, 1, 1, 5, 1, 76, 8, 1, 10, 1, 12, 1, 79, 9, 1, 1, 1, 1, 1,
		1, 2, 5, 2, 84, 8, 2, 10, 2, 12, 2, 87, 9, 2, 1, 2, 1, 2, 4, 2, 91, 8,
		2, 11, 2, 12, 2, 92, 1, 2, 5, 2, 96, 8, 2, 10, 2, 12, 2, 99, 9, 2, 1, 2,
		5, 2, 102, 8, 2, 10, 2, 12, 2, 105, 9, 2, 1, 3, 1, 3, 1, 4, 1, 4, 1, 4,
		1, 4, 3, 4, 113, 8, 4, 1, 4, 1, 4, 1, 4, 3, 4, 118, 8, 4, 1, 4, 1, 4, 1,
		4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1,
		4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 3, 4, 143, 8, 4, 1,
		4, 1, 4, 5, 4, 147, 8, 4, 10, 4, 12, 4, 150, 9, 4, 1, 4, 3, 4, 153, 8,
		4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 3, 4, 160, 8, 4, 1, 4, 1, 4, 3, 4, 164,
		8, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 3, 4, 171, 8, 4, 1, 4, 1, 4, 1, 4,
		1, 4, 1, 4, 1, 4, 3, 4, 179, 8, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4,
		1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 3, 4, 194, 8, 4, 1, 4, 1, 4,
		1, 4, 1, 4, 1, 4, 1, 4, 3, 4, 202, 8, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4,
		3, 4, 209, 8, 4, 1, 4, 1, 4, 1, 4, 1, 4, 3, 4, 215, 8, 4, 1, 4, 1, 4, 1,
		4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 3, 4, 225, 8, 4, 1, 4, 1, 4, 1, 4, 1,
		4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1,
		4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1,
		4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1,
		4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 3, 4, 272, 8, 4, 1, 4, 3, 4, 275, 8, 4,
		5, 4, 277, 8, 4, 10, 4, 12, 4, 280, 9, 4, 1, 5, 1, 5, 1, 5, 3, 5, 285,
		8, 5, 1, 5, 1, 5, 5, 5, 289, 8, 5, 10, 5, 12, 5, 292, 9, 5, 1, 5, 3, 5,
		295, 8, 5, 1, 6, 1, 6, 3, 6, 299, 8, 6, 1, 7, 1, 7, 1, 8, 1, 8, 1, 9, 1,
		9, 1, 9, 1, 9, 5, 9, 309, 8, 9, 10, 9, 12, 9, 312, 9, 9, 3, 9, 314, 8,
		9, 1, 9, 1, 9, 1, 10, 1, 10, 3, 10, 320, 8, 10, 1, 11, 1, 11, 1, 11, 1,
		11, 5, 11, 326, 8, 11, 10, 11, 12, 11, 329, 9, 11, 3, 11, 331, 8, 11, 1,
		11, 1, 11, 1, 12, 1, 12, 1, 12, 5, 12, 338, 8, 12, 10, 12, 12, 12, 341,
		9, 12, 1, 13, 1, 13, 3, 13, 345, 8, 13, 1, 13, 1, 13, 1, 13, 3, 13, 350,
		8, 13, 1, 13, 3, 13, 353, 8, 13, 1, 13, 3, 13, 356, 8, 13, 1, 14, 1, 14,
		1, 14, 1, 14, 5, 14, 362, 8, 14, 10, 14, 12, 14, 365, 9, 14, 3, 14, 367,
		8, 14, 1, 14, 1, 14, 1, 15, 1, 15, 1, 15, 1, 15, 5, 15, 375, 8, 15, 10,
		15, 12, 15, 378, 9, 15, 3, 15, 380, 8, 15, 1, 15, 1, 15, 1, 16, 1, 16,
		1, 16, 1, 16, 1, 16, 1, 16, 1, 16, 1, 16, 1, 16, 1, 16, 1, 16, 3, 16, 395,
		8, 16, 1, 17, 1, 17, 1, 18, 1, 18, 1, 18, 1, 18, 5, 18, 403, 8, 18, 10,
		18, 12, 18, 406, 9, 18, 1, 18, 1, 18, 3, 18, 410, 8, 18, 1, 19, 1, 19,
		1, 20, 1, 20, 1, 21, 1, 21, 1, 21, 1, 21, 1, 22, 1, 22, 1, 23, 1, 23, 1,
		24, 1, 24, 1, 25, 1, 25, 3, 25, 428, 8, 25, 1, 25, 0, 1, 8, 26, 0, 2, 4,
		6, 8, 10, 12, 14, 16, 18, 20, 22, 24, 26, 28, 30, 32, 34, 36, 38, 40, 42,
		44, 46, 48, 50, 0, 10, 0, 1, 2, 0, 36, 37, 61, 62, 1, 0, 38, 40, 1, 0,
		36, 37, 1, 0, 59, 60, 1, 0, 47, 51, 2, 0, 44, 46, 52, 53, 1, 0, 57, 58,
		1, 0, 79, 80, 1, 0, 1, 3, 497, 0, 55, 1, 0, 0, 0, 2, 77, 1, 0, 0, 0, 4,
		85, 1, 0, 0, 0, 6, 106, 1, 0, 0, 0, 8, 224, 1, 0, 0, 0, 10, 281, 1, 0,
		0, 0, 12, 296, 1, 0, 0, 0, 14, 300, 1, 0, 0, 0, 16, 302, 1, 0, 0, 0, 18,
		304, 1, 0, 0, 0, 20, 319, 1, 0, 0, 0, 22, 321, 1, 0, 0, 0, 24, 334, 1,
		0, 0, 0, 26, 355, 1, 0, 0, 0, 28, 357, 1, 0, 0, 0, 30, 370, 1, 0, 0, 0,
		32, 394, 1, 0, 0, 0, 34, 396, 1, 0, 0, 0, 36, 409, 1, 0, 0, 0, 38, 411,
		1, 0, 0, 0, 40, 413, 1, 0, 0, 0, 42, 415, 1, 0, 0, 0, 44, 419, 1, 0, 0,
		0, 46, 421, 1, 0, 0, 0, 48, 423, 1, 0, 0, 0, 50, 427, 1, 0, 0, 0, 52, 54,
		5, 73, 0, 0, 53, 52, 1, 0, 0, 0, 54, 57, 1, 0, 0, 0, 55, 53, 1, 0, 0, 0,
		55, 56, 1, 0, 0, 0, 56, 69, 1, 0, 0, 0, 57, 55, 1, 0, 0, 0, 58, 65, 3,
		6, 3, 0, 59, 61, 5, 73, 0, 0, 60, 59, 1, 0, 0, 0, 61, 62, 1, 0, 0, 0, 62,
		60, 1, 0, 0, 0, 62, 63, 1, 0, 0, 0, 63, 66, 1, 0, 0, 0, 64, 66, 5, 0, 0,
		1, 65, 60, 1, 0, 0, 0, 65, 64, 1, 0, 0, 0, 66, 68, 1, 0, 0, 0, 67, 58,
		1, 0, 0, 0, 68, 71, 1, 0, 0, 0, 69, 67, 1, 0, 0, 0, 69, 70, 1, 0, 0, 0,
		70, 72, 1, 0, 0, 0, 71, 69, 1, 0, 0, 0, 72, 73, 5, 0, 0, 1, 73, 1, 1, 0,
		0, 0, 74, 76, 8, 0, 0, 0, 75, 74, 1, 0, 0, 0, 76, 79, 1, 0, 0, 0, 77, 75,
		1, 0, 0, 0, 77, 78, 1, 0, 0, 0, 78, 80, 1, 0, 0, 0, 79, 77, 1, 0, 0, 0,
		80, 81, 5, 0, 0, 1, 81, 3, 1, 0, 0, 0, 82, 84, 5, 73, 0, 0, 83, 82, 1,
		0, 0, 0, 84, 87, 1, 0, 0, 0, 85, 83, 1, 0, 0, 0, 85, 86, 1, 0, 0, 0, 86,
		88, 1, 0, 0, 0, 87, 85, 1, 0, 0, 0, 88, 97, 3, 6, 3, 0, 89, 91, 5, 73,
		0, 0, 90, 89, 1, 0, 0, 0, 91, 92, 1, 0, 0, 0, 92, 90, 1, 0, 0, 0, 92, 93,
		1, 0, 0, 0, 93, 94, 1, 0, 0, 0, 94, 96, 3, 6, 3, 0, 95, 90, 1, 0, 0, 0,
		96, 99, 1, 0, 0, 0, 97, 95, 1, 0, 0, 0, 97, 98, 1, 0, 0, 0, 98, 103, 1,
		0, 0, 0, 99, 97, 1, 0, 0, 0, 100, 102, 5, 73, 0, 0, 101, 100, 1, 0, 0,
		0, 102, 105, 1, 0, 0, 0, 103, 101, 1, 0, 0, 0, 103, 104, 1, 0, 0, 0, 104,
		5, 1, 0, 0, 0, 105, 103, 1, 0, 0, 0, 106, 107, 3, 8, 4, 0, 107, 7, 1, 0,
		0, 0, 108, 109, 6, 4, -1, 0, 109, 110, 3, 46, 23, 0, 110, 112, 3, 22, 11,
		0, 111, 113, 3, 26, 13, 0, 112, 111, 1, 0, 0, 0, 112, 113, 1, 0, 0, 0,
		113, 225, 1, 0, 0, 0, 114, 115, 3, 48, 24, 0, 115, 117, 3, 24, 12, 0, 116,
		118, 3, 26, 13, 0, 117, 116, 1, 0, 0, 0, 117, 118, 1, 0, 0, 0, 118, 225,
		1, 0, 0, 0, 119, 120, 7, 1, 0, 0, 120, 225, 3, 8, 4, 41, 121, 122, 5, 67,
		0, 0, 122, 123, 3, 8, 4, 0, 123, 124, 5, 68, 0, 0, 124, 225, 1, 0, 0, 0,
		125, 225, 5, 26, 0, 0, 126, 225, 5, 27, 0, 0, 127, 225, 5, 28, 0, 0, 128,
		225, 5, 30, 0, 0, 129, 225, 5, 29, 0, 0, 130, 225, 5, 33, 0, 0, 131, 225,
		5, 32, 0, 0, 132, 225, 5, 31, 0, 0, 133, 225, 3, 36, 18, 0, 134, 225, 3,
		28, 14, 0, 135, 225, 3, 30, 15, 0, 136, 225, 5, 23, 0, 0, 137, 225, 5,
		24, 0, 0, 138, 225, 5, 25, 0, 0, 139, 140, 5, 8, 0, 0, 140, 142, 3, 8,
		4, 0, 141, 143, 5, 17, 0, 0, 142, 141, 1, 0, 0, 0, 142, 143, 1, 0, 0, 0,
		143, 144, 1, 0, 0, 0, 144, 148, 3, 4, 2, 0, 145, 147, 3, 10, 5, 0, 146,
		145, 1, 0, 0, 0, 147, 150, 1, 0, 0, 0, 148, 146, 1, 0, 0, 0, 148, 149,
		1, 0, 0, 0, 149, 152, 1, 0, 0, 0, 150, 148, 1, 0, 0, 0, 151, 153, 3, 12,
		6, 0, 152, 151, 1, 0, 0, 0, 152, 153, 1, 0, 0, 0, 153, 154, 1, 0, 0, 0,
		154, 155, 5, 5, 0, 0, 155, 225, 1, 0, 0, 0, 156, 157, 5, 11, 0, 0, 157,
		159, 3, 8, 4, 0, 158, 160, 5, 17, 0, 0, 159, 158, 1, 0, 0, 0, 159, 160,
		1, 0, 0, 0, 160, 161, 1, 0, 0, 0, 161, 163, 3, 4, 2, 0, 162, 164, 3, 12,
		6, 0, 163, 162, 1, 0, 0, 0, 163, 164, 1, 0, 0, 0, 164, 165, 1, 0, 0, 0,
		165, 166, 5, 5, 0, 0, 166, 225, 1, 0, 0, 0, 167, 168, 5, 12, 0, 0, 168,
		170, 3, 8, 4, 0, 169, 171, 5, 16, 0, 0, 170, 169, 1, 0, 0, 0, 170, 171,
		1, 0, 0, 0, 171, 172, 1, 0, 0, 0, 172, 173, 3, 4, 2, 0, 173, 174, 5, 5,
		0, 0, 174, 225, 1, 0, 0, 0, 175, 176, 5, 13, 0, 0, 176, 178, 3, 8, 4, 0,
		177, 179, 5, 16, 0, 0, 178, 177, 1, 0, 0, 0, 178, 179, 1, 0, 0, 0, 179,
		180, 1, 0, 0, 0, 180, 181, 3, 4, 2, 0, 181, 182, 5, 5, 0, 0, 182, 225,
		1, 0, 0, 0, 183, 184, 5, 14, 0, 0, 184, 185, 3, 14, 7, 0, 185, 186, 5,
		15, 0, 0, 186, 187, 3, 16, 8, 0, 187, 188, 3, 4, 2, 0, 188, 189, 5, 5,
		0, 0, 189, 225, 1, 0, 0, 0, 190, 191, 5, 4, 0, 0, 191, 193, 3, 44, 22,
		0, 192, 194, 3, 18, 9, 0, 193, 192, 1, 0, 0, 0, 193, 194, 1, 0, 0, 0, 194,
		195, 1, 0, 0, 0, 195, 196, 3, 4, 2, 0, 196, 197, 5, 5, 0, 0, 197, 225,
		1, 0, 0, 0, 198, 199, 5, 6, 0, 0, 199, 201, 3, 50, 25, 0, 200, 202, 3,
		4, 2, 0, 201, 200, 1, 0, 0, 0, 201, 202, 1, 0, 0, 0, 202, 203, 1, 0, 0,
		0, 203, 204, 5, 5, 0, 0, 204, 225, 1, 0, 0, 0, 205, 206, 5, 7, 0, 0, 206,
		208, 3, 50, 25, 0, 207, 209, 3, 4, 2, 0, 208, 207, 1, 0, 0, 0, 208, 209,
		1, 0, 0, 0, 209, 210, 1, 0, 0, 0, 210, 211, 5, 5, 0, 0, 211, 225, 1, 0,
		0, 0, 212, 214, 5, 18, 0, 0, 213, 215, 3, 8, 4, 0, 214, 213, 1, 0, 0, 0,
		214, 215, 1, 0, 0, 0, 215, 225, 1, 0, 0, 0, 216, 225, 5, 19, 0, 0, 217,
		225, 5, 20, 0, 0, 218, 225, 5, 21, 0, 0, 219, 225, 5, 22, 0, 0, 220, 221,
		5, 71, 0, 0, 221, 222, 3, 4, 2, 0, 222, 223, 5, 72, 0, 0, 223, 225, 1,
		0, 0, 0, 224, 108, 1, 0, 0, 0, 224, 114, 1, 0, 0, 0, 224, 119, 1, 0, 0,
		0, 224, 121, 1, 0, 0, 0, 224, 125, 1, 0, 0, 0, 224, 126, 1, 0, 0, 0, 224,
		127, 1, 0, 0, 0, 224, 128, 1, 0, 0, 0, 224, 129, 1, 0, 0, 0, 224, 130,
		1, 0, 0, 0, 224, 131, 1, 0, 0, 0, 224, 132, 1, 0, 0, 0, 224, 133, 1, 0,
		0, 0, 224, 134, 1, 0, 0, 0, 224, 135, 1, 0, 0, 0, 224, 136, 1, 0, 0, 0,
		224, 137, 1, 0, 0, 0, 224, 138, 1, 0, 0, 0, 224, 139, 1, 0, 0, 0, 224,
		156, 1, 0, 0, 0, 224, 167, 1, 0, 0, 0, 224, 175, 1, 0, 0, 0, 224, 183,
		1, 0, 0, 0, 224, 190, 1, 0, 0, 0, 224, 198, 1, 0, 0, 0, 224, 205, 1, 0,
		0, 0, 224, 212, 1, 0, 0, 0, 224, 216, 1, 0, 0, 0, 224, 217, 1, 0, 0, 0,
		224, 218, 1, 0, 0, 0, 224, 219, 1, 0, 0, 0, 224, 220, 1, 0, 0, 0, 225,
		278, 1, 0, 0, 0, 226, 227, 10, 42, 0, 0, 227, 228, 5, 41, 0, 0, 228, 277,
		3, 8, 4, 42, 229, 230, 10, 40, 0, 0, 230, 231, 7, 2, 0, 0, 231, 277, 3,
		8, 4, 41, 232, 233, 10, 39, 0, 0, 233, 234, 7, 3, 0, 0, 234, 277, 3, 8,
		4, 40, 235, 236, 10, 38, 0, 0, 236, 237, 7, 4, 0, 0, 237, 277, 3, 8, 4,
		39, 238, 239, 10, 37, 0, 0, 239, 240, 7, 5, 0, 0, 240, 277, 3, 8, 4, 38,
		241, 242, 10, 36, 0, 0, 242, 243, 7, 6, 0, 0, 243, 277, 3, 8, 4, 37, 244,
		245, 10, 35, 0, 0, 245, 246, 5, 56, 0, 0, 246, 277, 3, 8, 4, 36, 247, 248,
		10, 34, 0, 0, 248, 249, 7, 7, 0, 0, 249, 277, 3, 8, 4, 35, 250, 251, 10,
		33, 0, 0, 251, 252, 5, 54, 0, 0, 252, 277, 3, 8, 4, 34, 253, 254, 10, 32,
		0, 0, 254, 255, 5, 55, 0, 0, 255, 277, 3, 8, 4, 33, 256, 257, 10, 31, 0,
		0, 257, 258, 5, 42, 0, 0, 258, 277, 3, 8, 4, 31, 259, 260, 10, 30, 0, 0,
		260, 261, 5, 43, 0, 0, 261, 277, 3, 8, 4, 31, 262, 263, 10, 46, 0, 0, 263,
		264, 5, 69, 0, 0, 264, 265, 3, 8, 4, 0, 265, 266, 5, 70, 0, 0, 266, 277,
		1, 0, 0, 0, 267, 268, 10, 45, 0, 0, 268, 269, 5, 66, 0, 0, 269, 271, 3,
		46, 23, 0, 270, 272, 3, 20, 10, 0, 271, 270, 1, 0, 0, 0, 271, 272, 1, 0,
		0, 0, 272, 274, 1, 0, 0, 0, 273, 275, 3, 26, 13, 0, 274, 273, 1, 0, 0,
		0, 274, 275, 1, 0, 0, 0, 275, 277, 1, 0, 0, 0, 276, 226, 1, 0, 0, 0, 276,
		229, 1, 0, 0, 0, 276, 232, 1, 0, 0, 0, 276, 235, 1, 0, 0, 0, 276, 238,
		1, 0, 0, 0, 276, 241, 1, 0, 0, 0, 276, 244, 1, 0, 0, 0, 276, 247, 1, 0,
		0, 0, 276, 250, 1, 0, 0, 0, 276, 253, 1, 0, 0, 0, 276, 256, 1, 0, 0, 0,
		276, 259, 1, 0, 0, 0, 276, 262, 1, 0, 0, 0, 276, 267, 1, 0, 0, 0, 277,
		280, 1, 0, 0, 0, 278, 276, 1, 0, 0, 0, 278, 279, 1, 0, 0, 0, 279, 9, 1,
		0, 0, 0, 280, 278, 1, 0, 0, 0, 281, 282, 5, 9, 0, 0, 282, 284, 3, 8, 4,
		0, 283, 285, 5, 17, 0, 0, 284, 283, 1, 0, 0, 0, 284, 285, 1, 0, 0, 0, 285,
		286, 1, 0, 0, 0, 286, 290, 3, 4, 2, 0, 287, 289, 3, 10, 5, 0, 288, 287,
		1, 0, 0, 0, 289, 292, 1, 0, 0, 0, 290, 288, 1, 0, 0, 0, 290, 291, 1, 0,
		0, 0, 291, 294, 1, 0, 0, 0, 292, 290, 1, 0, 0, 0, 293, 295, 3, 12, 6, 0,
		294, 293, 1, 0, 0, 0, 294, 295, 1, 0, 0, 0, 295, 11, 1, 0, 0, 0, 296, 298,
		5, 10, 0, 0, 297, 299, 3, 4, 2, 0, 298, 297, 1, 0, 0, 0, 298, 299, 1, 0,
		0, 0, 299, 13, 1, 0, 0, 0, 300, 301, 3, 44, 22, 0, 301, 15, 1, 0, 0, 0,
		302, 303, 3, 8, 4, 0, 303, 17, 1, 0, 0, 0, 304, 313, 5, 67, 0, 0, 305,
		310, 3, 44, 22, 0, 306, 307, 5, 65, 0, 0, 307, 309, 3, 44, 22, 0, 308,
		306, 1, 0, 0, 0, 309, 312, 1, 0, 0, 0, 310, 308, 1, 0, 0, 0, 310, 311,
		1, 0, 0, 0, 311, 314, 1, 0, 0, 0, 312, 310, 1, 0, 0, 0, 313, 305, 1, 0,
		0, 0, 313, 314, 1, 0, 0, 0, 314, 315, 1, 0, 0, 0, 315, 316, 5, 68, 0, 0,
		316, 19, 1, 0, 0, 0, 317, 320, 3, 22, 11, 0, 318, 320, 3, 24, 12, 0, 319,
		317, 1, 0, 0, 0, 319, 318, 1, 0, 0, 0, 320, 21, 1, 0, 0, 0, 321, 330, 5,
		67, 0, 0, 322, 327, 3, 8, 4, 0, 323, 324, 5, 65, 0, 0, 324, 326, 3, 8,
		4, 0, 325, 323, 1, 0, 0, 0, 326, 329, 1, 0, 0, 0, 327, 325, 1, 0, 0, 0,
		327, 328, 1, 0, 0, 0, 328, 331, 1, 0, 0, 0, 329, 327, 1, 0, 0, 0, 330,
		322, 1, 0, 0, 0, 330, 331, 1, 0, 0, 0, 331, 332, 1, 0, 0, 0, 332, 333,
		5, 68, 0, 0, 333, 23, 1, 0, 0, 0, 334, 339, 3, 8, 4, 0, 335, 336, 5, 65,
		0, 0, 336, 338, 3, 8, 4, 0, 337, 335, 1, 0, 0, 0, 338, 341, 1, 0, 0, 0,
		339, 337, 1, 0, 0, 0, 339, 340, 1, 0, 0, 0, 340, 25, 1, 0, 0, 0, 341, 339,
		1, 0, 0, 0, 342, 344, 5, 71, 0, 0, 343, 345, 3, 4, 2, 0, 344, 343, 1, 0,
		0, 0, 344, 345, 1, 0, 0, 0, 345, 346, 1, 0, 0, 0, 346, 356, 5, 72, 0, 0,
		347, 349, 5, 16, 0, 0, 348, 350, 5, 16, 0, 0, 349, 348, 1, 0, 0, 0, 349,
		350, 1, 0, 0, 0, 350, 352, 1, 0, 0, 0, 351, 353, 3, 4, 2, 0, 352, 351,
		1, 0, 0, 0, 352, 353, 1, 0, 0, 0, 353, 354, 1, 0, 0, 0, 354, 356, 5, 5,
		0, 0, 355, 342, 1, 0, 0, 0, 355, 347, 1, 0, 0, 0, 356, 27, 1, 0, 0, 0,
		357, 366, 5, 69, 0, 0, 358, 363, 3, 8, 4, 0, 359, 360, 5, 65, 0, 0, 360,
		362, 3, 8, 4, 0, 361, 359, 1, 0, 0, 0, 362, 365, 1, 0, 0, 0, 363, 361,
		1, 0, 0, 0, 363, 364, 1, 0, 0, 0, 364, 367, 1, 0, 0, 0, 365, 363, 1, 0,
		0, 0, 366, 358, 1, 0, 0, 0, 366, 367, 1, 0, 0, 0, 367, 368, 1, 0, 0, 0,
		368, 369, 5, 70, 0, 0, 369, 29, 1, 0, 0, 0, 370, 379, 5, 71, 0, 0, 371,
		376, 3, 32, 16, 0, 372, 373, 5, 65, 0, 0, 373, 375, 3, 32, 16, 0, 374,
		372, 1, 0, 0, 0, 375, 378, 1, 0, 0, 0, 376, 374, 1, 0, 0, 0, 376, 377,
		1, 0, 0, 0, 377, 380, 1, 0, 0, 0, 378, 376, 1, 0, 0, 0, 379, 371, 1, 0,
		0, 0, 379, 380, 1, 0, 0, 0, 380, 381, 1, 0, 0, 0, 381, 382, 5, 72, 0, 0,
		382, 31, 1, 0, 0, 0, 383, 384, 3, 34, 17, 0, 384, 385, 5, 64, 0, 0, 385,
		386, 3, 8, 4, 0, 386, 395, 1, 0, 0, 0, 387, 388, 5, 31, 0, 0, 388, 389,
		5, 63, 0, 0, 389, 395, 3, 8, 4, 0, 390, 391, 3, 36, 18, 0, 391, 392, 5,
		63, 0, 0, 392, 393, 3, 8, 4, 0, 393, 395, 1, 0, 0, 0, 394, 383, 1, 0, 0,
		0, 394, 387, 1, 0, 0, 0, 394, 390, 1, 0, 0, 0, 395, 33, 1, 0, 0, 0, 396,
		397, 3, 44, 22, 0, 397, 35, 1, 0, 0, 0, 398, 404, 5, 35, 0, 0, 399, 403,
		3, 38, 19, 0, 400, 403, 3, 40, 20, 0, 401, 403, 3, 42, 21, 0, 402, 399,
		1, 0, 0, 0, 402, 400, 1, 0, 0, 0, 402, 401, 1, 0, 0, 0, 403, 406, 1, 0,
		0, 0, 404, 402, 1, 0, 0, 0, 404, 405, 1, 0, 0, 0, 405, 407, 1, 0, 0, 0,
		406, 404, 1, 0, 0, 0, 407, 410, 5, 78, 0, 0, 408, 410, 5, 34, 0, 0, 409,
		398, 1, 0, 0, 0, 409, 408, 1, 0, 0, 0, 410, 37, 1, 0, 0, 0, 411, 412, 7,
		8, 0, 0, 412, 39, 1, 0, 0, 0, 413, 414, 5, 81, 0, 0, 414, 41, 1, 0, 0,
		0, 415, 416, 5, 82, 0, 0, 416, 417, 3, 8, 4, 0, 417, 418, 5, 84, 0, 0,
		418, 43, 1, 0, 0, 0, 419, 420, 5, 26, 0, 0, 420, 45, 1, 0, 0, 0, 421, 422,
		3, 44, 22, 0, 422, 47, 1, 0, 0, 0, 423, 424, 7, 9, 0, 0, 424, 49, 1, 0,
		0, 0, 425, 428, 5, 27, 0, 0, 426, 428, 3, 44, 22, 0, 427, 425, 1, 0, 0,
		0, 427, 426, 1, 0, 0, 0, 428, 51, 1, 0, 0, 0, 50, 55, 62, 65, 69, 77, 85,
		92, 97, 103, 112, 117, 142, 148, 152, 159, 163, 170, 178, 193, 201, 208,
		214, 224, 271, 274, 276, 278, 284, 290, 294, 298, 310, 313, 319, 327, 330,
		339, 344, 349, 352, 355, 363, 366, 376, 379, 394, 402, 404, 409, 427,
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
	RubyParserEOF          = antlr.TokenEOF
	RubyParserPUTS         = 1
	RubyParserPRINT        = 2
	RubyParserP            = 3
	RubyParserDEF          = 4
	RubyParserEND          = 5
	RubyParserCLASS        = 6
	RubyParserMODULE       = 7
	RubyParserIF           = 8
	RubyParserELSIF        = 9
	RubyParserELSE         = 10
	RubyParserUNLESS       = 11
	RubyParserWHILE        = 12
	RubyParserUNTIL        = 13
	RubyParserFOR          = 14
	RubyParserIN           = 15
	RubyParserDO           = 16
	RubyParserTHEN         = 17
	RubyParserRETURN       = 18
	RubyParserBREAK        = 19
	RubyParserNEXT         = 20
	RubyParserREDO         = 21
	RubyParserRETRY        = 22
	RubyParserTRUE         = 23
	RubyParserFALSE        = 24
	RubyParserNIL          = 25
	RubyParserIDENT        = 26
	RubyParserCONST        = 27
	RubyParserIVAR         = 28
	RubyParserCVAR         = 29
	RubyParserGVAR         = 30
	RubyParserSYMBOL       = 31
	RubyParserFLOAT        = 32
	RubyParserINT          = 33
	RubyParserSQ_STRING    = 34
	RubyParserSTRING_OPEN  = 35
	RubyParserPLUS         = 36
	RubyParserMINUS        = 37
	RubyParserSTAR         = 38
	RubyParserSLASH        = 39
	RubyParserPERCENT      = 40
	RubyParserPOW          = 41
	RubyParserASSIGN       = 42
	RubyParserOP_ASSIGN    = 43
	RubyParserEQ           = 44
	RubyParserEQQ          = 45
	RubyParserNEQ          = 46
	RubyParserLT           = 47
	RubyParserLE           = 48
	RubyParserGT           = 49
	RubyParserGE           = 50
	RubyParserCMP          = 51
	RubyParserMATCH        = 52
	RubyParserNMATCH       = 53
	RubyParserANDAND       = 54
	RubyParserOROR         = 55
	RubyParserAMP          = 56
	RubyParserPIPE         = 57
	RubyParserCARET        = 58
	RubyParserLSHIFT       = 59
	RubyParserRSHIFT       = 60
	RubyParserBANG         = 61
	RubyParserTILDE        = 62
	RubyParserARROW        = 63
	RubyParserCOLON        = 64
	RubyParserCOMMA        = 65
	RubyParserDOT          = 66
	RubyParserLPAREN       = 67
	RubyParserRPAREN       = 68
	RubyParserLBRACK       = 69
	RubyParserRBRACK       = 70
	RubyParserLBRACE       = 71
	RubyParserRBRACE       = 72
	RubyParserNL           = 73
	RubyParserLINE_CONT    = 74
	RubyParserCOMMENT      = 75
	RubyParserWS           = 76
	RubyParserANY          = 77
	RubyParserSTRING_CLOSE = 78
	RubyParserDQ_TEXT      = 79
	RubyParserDQ_HASH      = 80
	RubyParserESCAPE_SEQ   = 81
	RubyParserINTERP_OPEN  = 82
	RubyParserDQ_ANY       = 83
	RubyParserINTERP_CLOSE = 84
	RubyParserI_WS         = 85
	RubyParserI_ANY        = 86
	RubyParserSEMI         = 87
)

// RubyParser rules.
const (
	RubyParserRULE_program           = 0
	RubyParserRULE_fallback_file     = 1
	RubyParserRULE_body_statement    = 2
	RubyParserRULE_statement         = 3
	RubyParserRULE_expression        = 4
	RubyParserRULE_elsif_branch      = 5
	RubyParserRULE_else_branch       = 6
	RubyParserRULE_for_pattern       = 7
	RubyParserRULE_for_value         = 8
	RubyParserRULE_method_parameters = 9
	RubyParserRULE_call_arguments    = 10
	RubyParserRULE_argument_list     = 11
	RubyParserRULE_bare_arguments    = 12
	RubyParserRULE_call_block        = 13
	RubyParserRULE_array             = 14
	RubyParserRULE_hash              = 15
	RubyParserRULE_pair              = 16
	RubyParserRULE_hash_key_symbol   = 17
	RubyParserRULE_string            = 18
	RubyParserRULE_string_content    = 19
	RubyParserRULE_escape_sequence   = 20
	RubyParserRULE_interpolation     = 21
	RubyParserRULE_ident             = 22
	RubyParserRULE_method_name       = 23
	RubyParserRULE_command_name      = 24
	RubyParserRULE_constant_name     = 25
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
	p.SetState(55)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == RubyParserNL {
		{
			p.SetState(52)
			p.MatchFast(RubyParserNL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

		p.SetState(57)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	p.SetState(69)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&6917529302518757854) != 0) || ((int64((_la-67)) & ^0x3f) == 0 && ((int64(1)<<(_la-67))&21) != 0) {
		{
			p.SetState(58)
			p.Statement()
		}
		p.SetState(65)
		{
			_lookahead := p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			switch _lookahead {
			case RubyParserNL:
				p.SetState(60)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				for ok := true; ok; ok = _la == RubyParserNL {
					{
						p.SetState(59)
						p.MatchFast(RubyParserNL)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

					p.SetState(62)
					_la = p.SyncLA1For(p)
					if p.HasError() {
						goto errorExit
					}

				}

			case RubyParserEOF:
				{
					p.SetState(64)
					p.MatchFast(RubyParserEOF)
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

		p.SetState(71)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(72)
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

// IFallback_fileContext is an interface to support dynamic dispatch.
type IFallback_fileContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllEOF() []antlr.TerminalNode
	EOF(i int) antlr.TerminalNode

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
	p.RuleIndex = RubyParserRULE_fallback_file
	return p
}

func InitEmptyFallback_fileContext(p *Fallback_fileContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RubyParserRULE_fallback_file
}

func (*Fallback_fileContext) IsFallback_fileContext() {}

func NewFallback_fileContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Fallback_fileContext {
	var p = new(Fallback_fileContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RubyParserRULE_fallback_file

	return p
}

func (s *Fallback_fileContext) GetParser() antlr.Parser { return s.parser }

func (s *Fallback_fileContext) AllEOF() []antlr.TerminalNode {
	return s.GetTokens(RubyParserEOF)
}

func (s *Fallback_fileContext) EOF(i int) antlr.TerminalNode {
	return s.GetToken(RubyParserEOF, i)
}

func (s *Fallback_fileContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Fallback_fileContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RubyParser) Fallback_file() (localctx IFallback_fileContext) {
	this := p
	_ = this

	localctx = NewFallback_fileContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 2, RubyParserRULE_fallback_file)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(77)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&16777215) != 0) {
		{
			p.SetState(74)
			_la = p.GetTokenStream().LA(1)

			if _la <= 0 || _la == RubyParserEOF {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(79)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(80)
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

// IBody_statementContext is an interface to support dynamic dispatch.
type IBody_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllStatement() []IStatementContext
	Statement(i int) IStatementContext
	AllNL() []antlr.TerminalNode
	NL(i int) antlr.TerminalNode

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

func (s *Body_statementContext) AllNL() []antlr.TerminalNode {
	return s.GetTokens(RubyParserNL)
}

func (s *Body_statementContext) NL(i int) antlr.TerminalNode {
	return s.GetToken(RubyParserNL, i)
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
	p.SetState(85)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == RubyParserNL {
		{
			p.SetState(82)
			p.MatchFast(RubyParserNL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

		p.SetState(87)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(88)
		p.Statement()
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
	for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		if _alt == 1 {
			p.SetState(90)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			for ok := true; ok; ok = _la == RubyParserNL {
				{
					p.SetState(89)
					p.MatchFast(RubyParserNL)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

				p.SetState(92)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

			}
			{
				p.SetState(94)
				p.Statement()
			}

		}
		p.SetState(99)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 7, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}
	p.SetState(103)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == RubyParserNL {
		{
			p.SetState(100)
			p.MatchFast(RubyParserNL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

		p.SetState(105)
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

	p.EnterRule(localctx, 6, RubyParserRULE_statement)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(106)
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

func (s *ClassContext) Constant_name() IConstant_nameContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IConstant_nameContext); ok {
			return child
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
	_startState := 8
	p.EnterRecursionRule(localctx, 8, RubyParserRULE_expression, _p)
	var _la int

	var _alt int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(224)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 22, p.GetParserRuleContext()) {
	case 1:
		localctx = NewCallContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx

		{
			p.SetState(109)

			var _x = p.Method_name()

			localctx.(*CallContext).method = _x
		}
		{
			p.SetState(110)
			p.Argument_list()
		}
		p.SetState(112)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 9, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(111)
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
			p.SetState(114)

			var _x = p.Command_name()

			localctx.(*CallContext).command = _x
		}
		{
			p.SetState(115)
			p.Bare_arguments()
		}
		p.SetState(117)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 10, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(116)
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
			p.SetState(119)

			var _lt = p.GetTokenStream().LT(1)

			localctx.(*UnaryContext).operator = _lt

			_la = p.GetTokenStream().LA(1)

			if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&6917529233799512064) != 0) {
				var _ri = p.GetErrorHandler().RecoverInline(p)

				localctx.(*UnaryContext).operator = _ri
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}
		{
			p.SetState(120)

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
			p.SetState(121)
			p.MatchFast(RubyParserLPAREN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(122)
			p.expression(0)
		}
		{
			p.SetState(123)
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
			p.SetState(125)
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
			p.SetState(126)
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
			p.SetState(127)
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
			p.SetState(128)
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
			p.SetState(129)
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
			p.SetState(130)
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
			p.SetState(131)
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
			p.SetState(132)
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
			p.SetState(133)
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
			p.SetState(134)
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
			p.SetState(135)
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
			p.SetState(136)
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
			p.SetState(137)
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
			p.SetState(138)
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
			p.SetState(139)
			p.MatchFast(RubyParserIF)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(140)

			var _x = p.expression(0)

			localctx.(*IfContext).condition = _x
		}
		p.SetState(142)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if _la == RubyParserTHEN {
			{
				p.SetState(141)
				p.MatchFast(RubyParserTHEN)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		}
		{
			p.SetState(144)

			var _x = p.Body_statement()

			localctx.(*IfContext).consequence = _x
		}
		p.SetState(148)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == RubyParserELSIF {
			{
				p.SetState(145)
				p.Elsif_branch()
			}

			p.SetState(150)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}
		p.SetState(152)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if _la == RubyParserELSE {
			{
				p.SetState(151)
				p.Else_branch()
			}

		}
		{
			p.SetState(154)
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
			p.SetState(156)
			p.MatchFast(RubyParserUNLESS)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(157)

			var _x = p.expression(0)

			localctx.(*UnlessContext).condition = _x
		}
		p.SetState(159)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if _la == RubyParserTHEN {
			{
				p.SetState(158)
				p.MatchFast(RubyParserTHEN)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		}
		{
			p.SetState(161)

			var _x = p.Body_statement()

			localctx.(*UnlessContext).consequence = _x
		}
		p.SetState(163)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if _la == RubyParserELSE {
			{
				p.SetState(162)
				p.Else_branch()
			}

		}
		{
			p.SetState(165)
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
			p.SetState(167)
			p.MatchFast(RubyParserWHILE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(168)

			var _x = p.expression(0)

			localctx.(*WhileContext).condition = _x
		}
		p.SetState(170)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if _la == RubyParserDO {
			{
				p.SetState(169)
				p.MatchFast(RubyParserDO)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		}
		{
			p.SetState(172)

			var _x = p.Body_statement()

			localctx.(*WhileContext).body = _x
		}
		{
			p.SetState(173)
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
			p.SetState(175)
			p.MatchFast(RubyParserUNTIL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(176)

			var _x = p.expression(0)

			localctx.(*UntilContext).condition = _x
		}
		p.SetState(178)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if _la == RubyParserDO {
			{
				p.SetState(177)
				p.MatchFast(RubyParserDO)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		}
		{
			p.SetState(180)

			var _x = p.Body_statement()

			localctx.(*UntilContext).body = _x
		}
		{
			p.SetState(181)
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
			p.SetState(183)
			p.MatchFast(RubyParserFOR)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(184)

			var _x = p.For_pattern()

			localctx.(*ForContext).pattern = _x
		}
		{
			p.SetState(185)
			p.MatchFast(RubyParserIN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(186)

			var _x = p.For_value()

			localctx.(*ForContext).value = _x
		}
		{
			p.SetState(187)

			var _x = p.Body_statement()

			localctx.(*ForContext).body = _x
		}
		{
			p.SetState(188)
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
			p.SetState(190)
			p.MatchFast(RubyParserDEF)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(191)

			var _x = p.Ident()

			localctx.(*MethodContext).name = _x
		}
		p.SetState(193)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 18, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(192)

				var _x = p.Method_parameters()

				localctx.(*MethodContext).parameters = _x
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}
		{
			p.SetState(195)

			var _x = p.Body_statement()

			localctx.(*MethodContext).body = _x
		}
		{
			p.SetState(196)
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
			p.SetState(198)
			p.MatchFast(RubyParserCLASS)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(199)

			var _x = p.Constant_name()

			localctx.(*ClassContext).name = _x
		}
		p.SetState(201)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&6917529302518757854) != 0) || ((int64((_la-67)) & ^0x3f) == 0 && ((int64(1)<<(_la-67))&85) != 0) {
			{
				p.SetState(200)

				var _x = p.Body_statement()

				localctx.(*ClassContext).body = _x
			}

		}
		{
			p.SetState(203)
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
			p.SetState(205)
			p.MatchFast(RubyParserMODULE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(206)

			var _x = p.Constant_name()

			localctx.(*ModuleContext).name = _x
		}
		p.SetState(208)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&6917529302518757854) != 0) || ((int64((_la-67)) & ^0x3f) == 0 && ((int64(1)<<(_la-67))&85) != 0) {
			{
				p.SetState(207)

				var _x = p.Body_statement()

				localctx.(*ModuleContext).body = _x
			}

		}
		{
			p.SetState(210)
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
			p.SetState(212)
			p.MatchFast(RubyParserRETURN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(214)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 21, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(213)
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
			p.SetState(216)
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
			p.SetState(217)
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
			p.SetState(218)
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
			p.SetState(219)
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
			p.SetState(220)
			p.MatchFast(RubyParserLBRACE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(221)

			var _x = p.Body_statement()

			localctx.(*Block_exprContext).body = _x
		}
		{
			p.SetState(222)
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
	p.SetState(278)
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
			if len(p.GetParseListeners()) != 0 {
				p.TriggerExitRuleEvent()
			}
			_prevctx = localctx
			p.SetState(276)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 25, p.GetParserRuleContext()) {
			case 1:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(226)

				if !(p.Precpred(p.GetParserRuleContext(), 42)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 42)", ""))
					goto errorExit
				}
				{
					p.SetState(227)

					var _m = p.MatchFast(RubyParserPOW)

					localctx.(*BinaryContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(228)

					var _x = p.expression(42)

					localctx.(*BinaryContext).right = _x
				}

			case 2:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(229)

				if !(p.Precpred(p.GetParserRuleContext(), 40)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 40)", ""))
					goto errorExit
				}
				{
					p.SetState(230)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*BinaryContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&1924145348608) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*BinaryContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(231)

					var _x = p.expression(41)

					localctx.(*BinaryContext).right = _x
				}

			case 3:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(232)

				if !(p.Precpred(p.GetParserRuleContext(), 39)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 39)", ""))
					goto errorExit
				}
				{
					p.SetState(233)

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
					p.SetState(234)

					var _x = p.expression(40)

					localctx.(*BinaryContext).right = _x
				}

			case 4:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(235)

				if !(p.Precpred(p.GetParserRuleContext(), 38)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 38)", ""))
					goto errorExit
				}
				{
					p.SetState(236)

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
					p.SetState(237)

					var _x = p.expression(39)

					localctx.(*BinaryContext).right = _x
				}

			case 5:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(238)

				if !(p.Precpred(p.GetParserRuleContext(), 37)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 37)", ""))
					goto errorExit
				}
				{
					p.SetState(239)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*BinaryContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&4362862139015168) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*BinaryContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(240)

					var _x = p.expression(38)

					localctx.(*BinaryContext).right = _x
				}

			case 6:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(241)

				if !(p.Precpred(p.GetParserRuleContext(), 36)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 36)", ""))
					goto errorExit
				}
				{
					p.SetState(242)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*BinaryContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&13633944184422400) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*BinaryContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(243)

					var _x = p.expression(37)

					localctx.(*BinaryContext).right = _x
				}

			case 7:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(244)

				if !(p.Precpred(p.GetParserRuleContext(), 35)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 35)", ""))
					goto errorExit
				}
				{
					p.SetState(245)

					var _m = p.MatchFast(RubyParserAMP)

					localctx.(*BinaryContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(246)

					var _x = p.expression(36)

					localctx.(*BinaryContext).right = _x
				}

			case 8:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(247)

				if !(p.Precpred(p.GetParserRuleContext(), 34)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 34)", ""))
					goto errorExit
				}
				{
					p.SetState(248)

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
					p.SetState(249)

					var _x = p.expression(35)

					localctx.(*BinaryContext).right = _x
				}

			case 9:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(250)

				if !(p.Precpred(p.GetParserRuleContext(), 33)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 33)", ""))
					goto errorExit
				}
				{
					p.SetState(251)

					var _m = p.MatchFast(RubyParserANDAND)

					localctx.(*BinaryContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(252)

					var _x = p.expression(34)

					localctx.(*BinaryContext).right = _x
				}

			case 10:
				localctx = func() *BinaryContext {
					return NewBinaryContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*BinaryContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(253)

				if !(p.Precpred(p.GetParserRuleContext(), 32)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 32)", ""))
					goto errorExit
				}
				{
					p.SetState(254)

					var _m = p.MatchFast(RubyParserOROR)

					localctx.(*BinaryContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(255)

					var _x = p.expression(33)

					localctx.(*BinaryContext).right = _x
				}

			case 11:
				localctx = func() *AssignmentContext {
					return NewAssignmentContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*AssignmentContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(256)

				if !(p.Precpred(p.GetParserRuleContext(), 31)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 31)", ""))
					goto errorExit
				}
				{
					p.SetState(257)

					var _m = p.MatchFast(RubyParserASSIGN)

					localctx.(*AssignmentContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(258)

					var _x = p.expression(31)

					localctx.(*AssignmentContext).right = _x
				}

			case 12:
				localctx = func() *Operator_assignmentContext {
					return NewOperator_assignmentContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Operator_assignmentContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(259)

				if !(p.Precpred(p.GetParserRuleContext(), 30)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 30)", ""))
					goto errorExit
				}
				{
					p.SetState(260)

					var _m = p.MatchFast(RubyParserOP_ASSIGN)

					localctx.(*Operator_assignmentContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(261)

					var _x = p.expression(31)

					localctx.(*Operator_assignmentContext).right = _x
				}

			case 13:
				localctx = func() *Element_referenceContext {
					return NewElement_referenceContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Element_referenceContext).object = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RubyParserRULE_expression)
				p.SetState(262)

				if !(p.Precpred(p.GetParserRuleContext(), 46)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 46)", ""))
					goto errorExit
				}
				{
					p.SetState(263)
					p.MatchFast(RubyParserLBRACK)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(264)

					var _x = p.expression(0)

					localctx.(*Element_referenceContext).index = _x
				}
				{
					p.SetState(265)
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
				p.SetState(267)

				if !(p.Precpred(p.GetParserRuleContext(), 45)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 45)", ""))
					goto errorExit
				}
				{
					p.SetState(268)
					p.MatchFast(RubyParserDOT)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(269)

					var _x = p.Method_name()

					localctx.(*CallContext).method = _x
				}
				p.SetState(271)
				p.SyncParser(p)

				if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 23, p.GetParserRuleContext()) == 1 {
					{
						p.SetState(270)
						p.Call_arguments()
					}

				} else if p.HasError() { // JIM
					goto errorExit
				}
				p.SetState(274)
				p.SyncParser(p)

				if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 24, p.GetParserRuleContext()) == 1 {
					{
						p.SetState(273)
						p.Call_block()
					}

				} else if p.HasError() { // JIM
					goto errorExit
				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

		}
		p.SetState(280)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 26, p.GetParserRuleContext())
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

	p.EnterRule(localctx, 10, RubyParserRULE_elsif_branch)
	var _la int

	var _alt int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(281)
		p.MatchFast(RubyParserELSIF)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(282)

		var _x = p.expression(0)

		localctx.(*Elsif_branchContext).condition = _x
	}
	p.SetState(284)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == RubyParserTHEN {
		{
			p.SetState(283)
			p.MatchFast(RubyParserTHEN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	}
	{
		p.SetState(286)

		var _x = p.Body_statement()

		localctx.(*Elsif_branchContext).consequence = _x
	}
	p.SetState(290)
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
				p.SetState(287)
				p.Elsif_branch()
			}

		}
		p.SetState(292)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 28, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}
	p.SetState(294)
	p.SyncParser(p)

	if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 29, p.GetParserRuleContext()) == 1 {
		{
			p.SetState(293)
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

	p.EnterRule(localctx, 12, RubyParserRULE_else_branch)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(296)
		p.MatchFast(RubyParserELSE)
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

	if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&6917529302518757854) != 0) || ((int64((_la-67)) & ^0x3f) == 0 && ((int64(1)<<(_la-67))&85) != 0) {
		{
			p.SetState(297)

			var _x = p.Body_statement()

			localctx.(*Else_branchContext).body = _x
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

	p.EnterRule(localctx, 14, RubyParserRULE_for_pattern)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(300)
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

	p.EnterRule(localctx, 16, RubyParserRULE_for_value)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(302)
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

	p.EnterRule(localctx, 18, RubyParserRULE_method_parameters)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(304)
		p.MatchFast(RubyParserLPAREN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(313)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == RubyParserIDENT {
		{
			p.SetState(305)
			p.Ident()
		}
		p.SetState(310)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == RubyParserCOMMA {
			{
				p.SetState(306)
				p.MatchFast(RubyParserCOMMA)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(307)
				p.Ident()
			}

			p.SetState(312)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	}
	{
		p.SetState(315)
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

	p.EnterRule(localctx, 20, RubyParserRULE_call_arguments)
	p.SetState(319)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 33, p.GetParserRuleContext()) {
	case 1:
		p.EnterOuterAlt(localctx, 1)
		{
			p.SetState(317)
			p.Argument_list()
		}

	case 2:
		p.EnterOuterAlt(localctx, 2)
		{
			p.SetState(318)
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

	p.EnterRule(localctx, 22, RubyParserRULE_argument_list)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(321)
		p.MatchFast(RubyParserLPAREN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(330)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&6917529302518757854) != 0) || ((int64((_la-67)) & ^0x3f) == 0 && ((int64(1)<<(_la-67))&21) != 0) {
		{
			p.SetState(322)
			p.expression(0)
		}
		p.SetState(327)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == RubyParserCOMMA {
			{
				p.SetState(323)
				p.MatchFast(RubyParserCOMMA)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(324)
				p.expression(0)
			}

			p.SetState(329)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	}
	{
		p.SetState(332)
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

	p.EnterRule(localctx, 24, RubyParserRULE_bare_arguments)
	var _alt int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(334)
		p.expression(0)
	}
	p.SetState(339)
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
				p.SetState(335)
				p.MatchFast(RubyParserCOMMA)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(336)
				p.expression(0)
			}

		}
		p.SetState(341)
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

func (s *Do_blockContext) AllDO() []antlr.TerminalNode {
	return s.GetTokens(RubyParserDO)
}

func (s *Do_blockContext) DO(i int) antlr.TerminalNode {
	return s.GetToken(RubyParserDO, i)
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

	p.EnterRule(localctx, 26, RubyParserRULE_call_block)
	var _la int

	p.SetState(355)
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
				p.SetState(342)
				p.MatchFast(RubyParserLBRACE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(344)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&6917529302518757854) != 0) || ((int64((_la-67)) & ^0x3f) == 0 && ((int64(1)<<(_la-67))&85) != 0) {
				{
					p.SetState(343)

					var _x = p.Body_statement()

					localctx.(*Do_blockContext).body = _x
				}

			}
			{
				p.SetState(346)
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
				p.SetState(347)
				p.MatchFast(RubyParserDO)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(349)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == RubyParserDO {
				{
					p.SetState(348)
					p.MatchFast(RubyParserDO)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			}
			p.SetState(352)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&6917529302518757854) != 0) || ((int64((_la-67)) & ^0x3f) == 0 && ((int64(1)<<(_la-67))&85) != 0) {
				{
					p.SetState(351)

					var _x = p.Body_statement()

					localctx.(*Do_blockContext).body = _x
				}

			}
			{
				p.SetState(354)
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

	p.EnterRule(localctx, 28, RubyParserRULE_array)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(357)
		p.MatchFast(RubyParserLBRACK)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(366)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&6917529302518757854) != 0) || ((int64((_la-67)) & ^0x3f) == 0 && ((int64(1)<<(_la-67))&21) != 0) {
		{
			p.SetState(358)
			p.expression(0)
		}
		p.SetState(363)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == RubyParserCOMMA {
			{
				p.SetState(359)
				p.MatchFast(RubyParserCOMMA)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(360)
				p.expression(0)
			}

			p.SetState(365)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	}
	{
		p.SetState(368)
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

	p.EnterRule(localctx, 30, RubyParserRULE_hash)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(370)
		p.MatchFast(RubyParserLBRACE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(379)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if (int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&53754200064) != 0 {
		{
			p.SetState(371)
			p.Pair()
		}
		p.SetState(376)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == RubyParserCOMMA {
			{
				p.SetState(372)
				p.MatchFast(RubyParserCOMMA)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(373)
				p.Pair()
			}

			p.SetState(378)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	}
	{
		p.SetState(381)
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

	p.EnterRule(localctx, 32, RubyParserRULE_pair)
	p.SetState(394)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case RubyParserIDENT:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(383)
				p.Hash_key_symbol()
			}
			{
				p.SetState(384)
				p.MatchFast(RubyParserCOLON)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(385)
				p.expression(0)
			}

		case RubyParserSYMBOL:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(387)
				p.MatchFast(RubyParserSYMBOL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(388)
				p.MatchFast(RubyParserARROW)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(389)
				p.expression(0)
			}

		case RubyParserSQ_STRING, RubyParserSTRING_OPEN:
			p.EnterOuterAlt(localctx, 3)
			{
				p.SetState(390)
				p.String_()
			}
			{
				p.SetState(391)
				p.MatchFast(RubyParserARROW)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(392)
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

	p.EnterRule(localctx, 34, RubyParserRULE_hash_key_symbol)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(396)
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

	p.EnterRule(localctx, 36, RubyParserRULE_string)
	var _la int

	p.SetState(409)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case RubyParserSTRING_OPEN:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(398)
				p.MatchFast(RubyParserSTRING_OPEN)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(404)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			for (int64((_la-79)) & ^0x3f) == 0 && ((int64(1)<<(_la-79))&15) != 0 {
				p.SetState(402)
				{
					_lookahead := p.SyncLA1For(p)
					if p.HasError() {
						goto errorExit
					}

					switch _lookahead {
					case RubyParserDQ_TEXT, RubyParserDQ_HASH:
						{
							p.SetState(399)
							p.String_content()
						}

					case RubyParserESCAPE_SEQ:
						{
							p.SetState(400)
							p.Escape_sequence()
						}

					case RubyParserINTERP_OPEN:
						{
							p.SetState(401)
							p.Interpolation()
						}

					default:
						p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
						goto errorExit
					}
				}

				p.SetState(406)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

			}
			{
				p.SetState(407)
				p.MatchFast(RubyParserSTRING_CLOSE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case RubyParserSQ_STRING:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(408)
				p.MatchFast(RubyParserSQ_STRING)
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

	p.EnterRule(localctx, 38, RubyParserRULE_string_content)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(411)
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

	p.EnterRule(localctx, 40, RubyParserRULE_escape_sequence)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(413)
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

	p.EnterRule(localctx, 42, RubyParserRULE_interpolation)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(415)
		p.MatchFast(RubyParserINTERP_OPEN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(416)
		p.expression(0)
	}
	{
		p.SetState(417)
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

	p.EnterRule(localctx, 44, RubyParserRULE_ident)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(419)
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

	p.EnterRule(localctx, 46, RubyParserRULE_method_name)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(421)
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

	p.EnterRule(localctx, 48, RubyParserRULE_command_name)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(423)
		_la = p.GetTokenStream().LA(1)

		if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&14) != 0) {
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
	CONST() antlr.TerminalNode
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

func (s *Constant_nameContext) CONST() antlr.TerminalNode {
	return s.GetToken(RubyParserCONST, 0)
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

	p.EnterRule(localctx, 50, RubyParserRULE_constant_name)
	p.SetState(427)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case RubyParserCONST:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(425)
				p.MatchFast(RubyParserCONST)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case RubyParserIDENT:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(426)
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
	case 4:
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
