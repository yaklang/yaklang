// Code generated from ./Perl.g4 by ANTLR 4.13.2. DO NOT EDIT.

package perlparser // Perl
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

type PerlParser struct {
	*antlr.BaseParser
}

var PerlParserStaticData struct {
	once                   sync.Once
	serializedATN          []int32
	LiteralNames           []string
	SymbolicNames          []string
	RuleNames              []string
	PredictionContextCache *antlr.PredictionContextCache
	atn                    *antlr.ATN
	decisionToDFA          []*antlr.DFA
}

func perlParserInit() {
	staticData := &PerlParserStaticData
	staticData.LiteralNames = []string{
		"", "'return'", "'sub'", "'my'", "'our'", "'local'", "'state'", "'if'",
		"'elsif'", "'else'", "'unless'", "'while'", "'until'", "'for'", "'foreach'",
		"'last'", "'next'", "'redo'", "'and'", "'or'", "'not'", "'eq'", "'ne'",
		"'lt'", "'le'", "'gt'", "'ge'", "'x'", "", "", "", "", "", "", "", "",
		"'**'", "'='", "'=='", "'!='", "'<='", "'>='", "'<=>'", "'=~'", "'!~'",
		"'&&'", "'||'", "'<<'", "'>>'", "'->'", "'..'", "'.'", "'<'", "'>'",
		"'+'", "'-'", "'*'", "'/'", "'%'", "'!'", "'~'", "'&'", "'|'", "'^'",
		"'?'", "':'", "';'", "','", "'('", "')'", "'['", "']'", "'{'", "'}'",
	}
	staticData.SymbolicNames = []string{
		"", "RETURN", "SUB", "MY", "OUR", "LOCAL", "STATE", "IF", "ELSIF", "ELSE",
		"UNLESS", "WHILE", "UNTIL", "FOR", "FOREACH", "LAST", "NEXT", "REDO",
		"AND", "OR", "NOT", "EQ_STR", "NE_STR", "LT_STR", "LE_STR", "GT_STR",
		"GE_STR", "OPWORD_X", "SCALAR", "ARRAY_VAR", "HASH_VAR", "DQ_STRING",
		"SQ_STRING", "NUMBER", "BARE", "COMPOUND_ASSIGN", "POW", "ASSIGN", "EQ",
		"NEQ", "LE", "GE", "CMP", "MATCH", "NMATCH", "ANDAND", "OROR", "LSHIFT",
		"RSHIFT", "ARROW", "RANGE", "CONCAT", "LT", "GT", "PLUS", "MINUS", "STAR",
		"SLASH", "PERCENT", "BANG", "TILDE", "AMP", "PIPE", "CARET", "QUESTION",
		"COLON", "SEMI", "COMMA", "LPAREN", "RPAREN", "LBRACK", "RBRACK", "LBRACE",
		"RBRACE", "COMMENT", "WS", "ANY",
	}
	staticData.RuleNames = []string{
		"source_file", "fallback_file", "statement", "expression_statement",
		"subroutine_declaration_statement", "block_stmt", "conditional_statement",
		"elsif_clause", "else_clause", "loop_statement", "cstyle_for_statement",
		"for_statement", "decl_var", "bareword_ref", "list_expression", "expression",
	}
	staticData.PredictionContextCache = antlr.NewPredictionContextCache()
	staticData.serializedATN = []int32{
		4, 1, 76, 312, 2, 0, 7, 0, 2, 1, 7, 1, 2, 2, 7, 2, 2, 3, 7, 3, 2, 4, 7,
		4, 2, 5, 7, 5, 2, 6, 7, 6, 2, 7, 7, 7, 2, 8, 7, 8, 2, 9, 7, 9, 2, 10, 7,
		10, 2, 11, 7, 11, 2, 12, 7, 12, 2, 13, 7, 13, 2, 14, 7, 14, 2, 15, 7, 15,
		1, 0, 5, 0, 34, 8, 0, 10, 0, 12, 0, 37, 9, 0, 1, 0, 1, 0, 1, 1, 5, 1, 42,
		8, 1, 10, 1, 12, 1, 45, 9, 1, 1, 1, 1, 1, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2,
		1, 2, 1, 2, 1, 2, 3, 2, 57, 8, 2, 1, 3, 1, 3, 1, 3, 1, 4, 1, 4, 1, 4, 1,
		4, 1, 5, 1, 5, 5, 5, 68, 8, 5, 10, 5, 12, 5, 71, 9, 5, 1, 5, 1, 5, 1, 6,
		1, 6, 1, 6, 1, 6, 1, 6, 1, 6, 5, 6, 81, 8, 6, 10, 6, 12, 6, 84, 9, 6, 1,
		6, 3, 6, 87, 8, 6, 1, 7, 1, 7, 1, 7, 1, 7, 1, 7, 1, 7, 1, 8, 1, 8, 1, 8,
		1, 9, 1, 9, 1, 9, 1, 9, 1, 9, 1, 9, 1, 9, 1, 9, 1, 9, 1, 9, 1, 9, 1, 9,
		3, 9, 110, 8, 9, 1, 10, 1, 10, 1, 10, 3, 10, 115, 8, 10, 1, 10, 1, 10,
		3, 10, 119, 8, 10, 1, 10, 1, 10, 3, 10, 123, 8, 10, 1, 10, 1, 10, 1, 10,
		1, 11, 1, 11, 3, 11, 130, 8, 11, 1, 11, 1, 11, 1, 11, 1, 11, 1, 11, 1,
		11, 1, 12, 1, 12, 1, 12, 1, 12, 1, 12, 1, 12, 1, 12, 5, 12, 145, 8, 12,
		10, 12, 12, 12, 148, 9, 12, 3, 12, 150, 8, 12, 1, 12, 3, 12, 153, 8, 12,
		1, 13, 1, 13, 1, 14, 1, 14, 1, 14, 5, 14, 160, 8, 14, 10, 14, 12, 14, 163,
		9, 14, 1, 15, 1, 15, 1, 15, 1, 15, 3, 15, 169, 8, 15, 1, 15, 1, 15, 3,
		15, 173, 8, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 3, 15,
		182, 8, 15, 1, 15, 1, 15, 1, 15, 3, 15, 187, 8, 15, 1, 15, 1, 15, 1, 15,
		1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 5, 15, 198, 8, 15, 10, 15, 12,
		15, 201, 9, 15, 1, 15, 1, 15, 1, 15, 1, 15, 5, 15, 207, 8, 15, 10, 15,
		12, 15, 210, 9, 15, 1, 15, 1, 15, 1, 15, 1, 15, 5, 15, 216, 8, 15, 10,
		15, 12, 15, 219, 9, 15, 1, 15, 1, 15, 1, 15, 1, 15, 5, 15, 225, 8, 15,
		10, 15, 12, 15, 228, 9, 15, 1, 15, 1, 15, 3, 15, 232, 8, 15, 1, 15, 1,
		15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 3, 15, 241, 8, 15, 1, 15, 1, 15,
		1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1,
		15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15,
		1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1,
		15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15,
		1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 1,
		15, 1, 15, 1, 15, 1, 15, 1, 15, 1, 15, 3, 15, 303, 8, 15, 1, 15, 1, 15,
		5, 15, 307, 8, 15, 10, 15, 12, 15, 310, 9, 15, 1, 15, 0, 1, 30, 16, 0,
		2, 4, 6, 8, 10, 12, 14, 16, 18, 20, 22, 24, 26, 28, 30, 0, 14, 0, 1, 1,
		0, 13, 14, 2, 0, 54, 55, 59, 60, 1, 0, 15, 17, 1, 0, 31, 32, 1, 0, 56,
		58, 2, 0, 51, 51, 54, 55, 1, 0, 47, 48, 2, 0, 40, 41, 52, 53, 1, 0, 23,
		26, 3, 0, 21, 22, 38, 39, 42, 44, 1, 0, 61, 63, 2, 0, 18, 18, 45, 45, 2,
		0, 19, 19, 46, 46, 362, 0, 35, 1, 0, 0, 0, 2, 43, 1, 0, 0, 0, 4, 56, 1,
		0, 0, 0, 6, 58, 1, 0, 0, 0, 8, 61, 1, 0, 0, 0, 10, 65, 1, 0, 0, 0, 12,
		74, 1, 0, 0, 0, 14, 88, 1, 0, 0, 0, 16, 94, 1, 0, 0, 0, 18, 109, 1, 0,
		0, 0, 20, 111, 1, 0, 0, 0, 22, 127, 1, 0, 0, 0, 24, 152, 1, 0, 0, 0, 26,
		154, 1, 0, 0, 0, 28, 156, 1, 0, 0, 0, 30, 240, 1, 0, 0, 0, 32, 34, 3, 4,
		2, 0, 33, 32, 1, 0, 0, 0, 34, 37, 1, 0, 0, 0, 35, 33, 1, 0, 0, 0, 35, 36,
		1, 0, 0, 0, 36, 38, 1, 0, 0, 0, 37, 35, 1, 0, 0, 0, 38, 39, 5, 0, 0, 1,
		39, 1, 1, 0, 0, 0, 40, 42, 8, 0, 0, 0, 41, 40, 1, 0, 0, 0, 42, 45, 1, 0,
		0, 0, 43, 41, 1, 0, 0, 0, 43, 44, 1, 0, 0, 0, 44, 46, 1, 0, 0, 0, 45, 43,
		1, 0, 0, 0, 46, 47, 5, 0, 0, 1, 47, 3, 1, 0, 0, 0, 48, 57, 3, 6, 3, 0,
		49, 57, 3, 8, 4, 0, 50, 57, 3, 12, 6, 0, 51, 57, 3, 18, 9, 0, 52, 57, 3,
		20, 10, 0, 53, 57, 3, 22, 11, 0, 54, 57, 3, 10, 5, 0, 55, 57, 5, 66, 0,
		0, 56, 48, 1, 0, 0, 0, 56, 49, 1, 0, 0, 0, 56, 50, 1, 0, 0, 0, 56, 51,
		1, 0, 0, 0, 56, 52, 1, 0, 0, 0, 56, 53, 1, 0, 0, 0, 56, 54, 1, 0, 0, 0,
		56, 55, 1, 0, 0, 0, 57, 5, 1, 0, 0, 0, 58, 59, 3, 30, 15, 0, 59, 60, 5,
		66, 0, 0, 60, 7, 1, 0, 0, 0, 61, 62, 5, 2, 0, 0, 62, 63, 3, 26, 13, 0,
		63, 64, 3, 10, 5, 0, 64, 9, 1, 0, 0, 0, 65, 69, 5, 72, 0, 0, 66, 68, 3,
		4, 2, 0, 67, 66, 1, 0, 0, 0, 68, 71, 1, 0, 0, 0, 69, 67, 1, 0, 0, 0, 69,
		70, 1, 0, 0, 0, 70, 72, 1, 0, 0, 0, 71, 69, 1, 0, 0, 0, 72, 73, 5, 73,
		0, 0, 73, 11, 1, 0, 0, 0, 74, 75, 5, 7, 0, 0, 75, 76, 5, 68, 0, 0, 76,
		77, 3, 30, 15, 0, 77, 78, 5, 69, 0, 0, 78, 82, 3, 10, 5, 0, 79, 81, 3,
		14, 7, 0, 80, 79, 1, 0, 0, 0, 81, 84, 1, 0, 0, 0, 82, 80, 1, 0, 0, 0, 82,
		83, 1, 0, 0, 0, 83, 86, 1, 0, 0, 0, 84, 82, 1, 0, 0, 0, 85, 87, 3, 16,
		8, 0, 86, 85, 1, 0, 0, 0, 86, 87, 1, 0, 0, 0, 87, 13, 1, 0, 0, 0, 88, 89,
		5, 8, 0, 0, 89, 90, 5, 68, 0, 0, 90, 91, 3, 30, 15, 0, 91, 92, 5, 69, 0,
		0, 92, 93, 3, 10, 5, 0, 93, 15, 1, 0, 0, 0, 94, 95, 5, 9, 0, 0, 95, 96,
		3, 10, 5, 0, 96, 17, 1, 0, 0, 0, 97, 98, 5, 11, 0, 0, 98, 99, 5, 68, 0,
		0, 99, 100, 3, 30, 15, 0, 100, 101, 5, 69, 0, 0, 101, 102, 3, 10, 5, 0,
		102, 110, 1, 0, 0, 0, 103, 104, 5, 12, 0, 0, 104, 105, 5, 68, 0, 0, 105,
		106, 3, 30, 15, 0, 106, 107, 5, 69, 0, 0, 107, 108, 3, 10, 5, 0, 108, 110,
		1, 0, 0, 0, 109, 97, 1, 0, 0, 0, 109, 103, 1, 0, 0, 0, 110, 19, 1, 0, 0,
		0, 111, 112, 5, 13, 0, 0, 112, 114, 5, 68, 0, 0, 113, 115, 3, 30, 15, 0,
		114, 113, 1, 0, 0, 0, 114, 115, 1, 0, 0, 0, 115, 116, 1, 0, 0, 0, 116,
		118, 5, 66, 0, 0, 117, 119, 3, 30, 15, 0, 118, 117, 1, 0, 0, 0, 118, 119,
		1, 0, 0, 0, 119, 120, 1, 0, 0, 0, 120, 122, 5, 66, 0, 0, 121, 123, 3, 30,
		15, 0, 122, 121, 1, 0, 0, 0, 122, 123, 1, 0, 0, 0, 123, 124, 1, 0, 0, 0,
		124, 125, 5, 69, 0, 0, 125, 126, 3, 10, 5, 0, 126, 21, 1, 0, 0, 0, 127,
		129, 7, 1, 0, 0, 128, 130, 5, 3, 0, 0, 129, 128, 1, 0, 0, 0, 129, 130,
		1, 0, 0, 0, 130, 131, 1, 0, 0, 0, 131, 132, 3, 24, 12, 0, 132, 133, 5,
		68, 0, 0, 133, 134, 3, 30, 15, 0, 134, 135, 5, 69, 0, 0, 135, 136, 3, 10,
		5, 0, 136, 23, 1, 0, 0, 0, 137, 153, 5, 28, 0, 0, 138, 153, 5, 29, 0, 0,
		139, 153, 5, 30, 0, 0, 140, 149, 5, 68, 0, 0, 141, 146, 3, 24, 12, 0, 142,
		143, 5, 67, 0, 0, 143, 145, 3, 24, 12, 0, 144, 142, 1, 0, 0, 0, 145, 148,
		1, 0, 0, 0, 146, 144, 1, 0, 0, 0, 146, 147, 1, 0, 0, 0, 147, 150, 1, 0,
		0, 0, 148, 146, 1, 0, 0, 0, 149, 141, 1, 0, 0, 0, 149, 150, 1, 0, 0, 0,
		150, 151, 1, 0, 0, 0, 151, 153, 5, 69, 0, 0, 152, 137, 1, 0, 0, 0, 152,
		138, 1, 0, 0, 0, 152, 139, 1, 0, 0, 0, 152, 140, 1, 0, 0, 0, 153, 25, 1,
		0, 0, 0, 154, 155, 5, 34, 0, 0, 155, 27, 1, 0, 0, 0, 156, 161, 3, 30, 15,
		0, 157, 158, 5, 67, 0, 0, 158, 160, 3, 30, 15, 0, 159, 157, 1, 0, 0, 0,
		160, 163, 1, 0, 0, 0, 161, 159, 1, 0, 0, 0, 161, 162, 1, 0, 0, 0, 162,
		29, 1, 0, 0, 0, 163, 161, 1, 0, 0, 0, 164, 165, 6, 15, -1, 0, 165, 166,
		3, 26, 13, 0, 166, 168, 5, 68, 0, 0, 167, 169, 3, 28, 14, 0, 168, 167,
		1, 0, 0, 0, 168, 169, 1, 0, 0, 0, 169, 170, 1, 0, 0, 0, 170, 172, 5, 69,
		0, 0, 171, 173, 3, 10, 5, 0, 172, 171, 1, 0, 0, 0, 172, 173, 1, 0, 0, 0,
		173, 241, 1, 0, 0, 0, 174, 175, 3, 26, 13, 0, 175, 176, 3, 30, 15, 34,
		176, 241, 1, 0, 0, 0, 177, 178, 7, 2, 0, 0, 178, 241, 3, 30, 15, 29, 179,
		181, 5, 72, 0, 0, 180, 182, 3, 28, 14, 0, 181, 180, 1, 0, 0, 0, 181, 182,
		1, 0, 0, 0, 182, 183, 1, 0, 0, 0, 183, 241, 5, 73, 0, 0, 184, 186, 5, 70,
		0, 0, 185, 187, 3, 28, 14, 0, 186, 185, 1, 0, 0, 0, 186, 187, 1, 0, 0,
		0, 187, 188, 1, 0, 0, 0, 188, 241, 5, 71, 0, 0, 189, 190, 5, 68, 0, 0,
		190, 191, 3, 30, 15, 0, 191, 192, 5, 69, 0, 0, 192, 241, 1, 0, 0, 0, 193,
		194, 5, 3, 0, 0, 194, 199, 3, 24, 12, 0, 195, 196, 5, 67, 0, 0, 196, 198,
		3, 24, 12, 0, 197, 195, 1, 0, 0, 0, 198, 201, 1, 0, 0, 0, 199, 197, 1,
		0, 0, 0, 199, 200, 1, 0, 0, 0, 200, 241, 1, 0, 0, 0, 201, 199, 1, 0, 0,
		0, 202, 203, 5, 4, 0, 0, 203, 208, 3, 24, 12, 0, 204, 205, 5, 67, 0, 0,
		205, 207, 3, 24, 12, 0, 206, 204, 1, 0, 0, 0, 207, 210, 1, 0, 0, 0, 208,
		206, 1, 0, 0, 0, 208, 209, 1, 0, 0, 0, 209, 241, 1, 0, 0, 0, 210, 208,
		1, 0, 0, 0, 211, 212, 5, 5, 0, 0, 212, 217, 3, 24, 12, 0, 213, 214, 5,
		67, 0, 0, 214, 216, 3, 24, 12, 0, 215, 213, 1, 0, 0, 0, 216, 219, 1, 0,
		0, 0, 217, 215, 1, 0, 0, 0, 217, 218, 1, 0, 0, 0, 218, 241, 1, 0, 0, 0,
		219, 217, 1, 0, 0, 0, 220, 221, 5, 6, 0, 0, 221, 226, 3, 24, 12, 0, 222,
		223, 5, 67, 0, 0, 223, 225, 3, 24, 12, 0, 224, 222, 1, 0, 0, 0, 225, 228,
		1, 0, 0, 0, 226, 224, 1, 0, 0, 0, 226, 227, 1, 0, 0, 0, 227, 241, 1, 0,
		0, 0, 228, 226, 1, 0, 0, 0, 229, 231, 5, 1, 0, 0, 230, 232, 3, 30, 15,
		0, 231, 230, 1, 0, 0, 0, 231, 232, 1, 0, 0, 0, 232, 241, 1, 0, 0, 0, 233,
		241, 7, 3, 0, 0, 234, 241, 5, 28, 0, 0, 235, 241, 5, 29, 0, 0, 236, 241,
		5, 30, 0, 0, 237, 241, 5, 33, 0, 0, 238, 241, 7, 4, 0, 0, 239, 241, 5,
		34, 0, 0, 240, 164, 1, 0, 0, 0, 240, 174, 1, 0, 0, 0, 240, 177, 1, 0, 0,
		0, 240, 179, 1, 0, 0, 0, 240, 184, 1, 0, 0, 0, 240, 189, 1, 0, 0, 0, 240,
		193, 1, 0, 0, 0, 240, 202, 1, 0, 0, 0, 240, 211, 1, 0, 0, 0, 240, 220,
		1, 0, 0, 0, 240, 229, 1, 0, 0, 0, 240, 233, 1, 0, 0, 0, 240, 234, 1, 0,
		0, 0, 240, 235, 1, 0, 0, 0, 240, 236, 1, 0, 0, 0, 240, 237, 1, 0, 0, 0,
		240, 238, 1, 0, 0, 0, 240, 239, 1, 0, 0, 0, 241, 308, 1, 0, 0, 0, 242,
		243, 10, 30, 0, 0, 243, 244, 5, 36, 0, 0, 244, 307, 3, 30, 15, 30, 245,
		246, 10, 28, 0, 0, 246, 247, 7, 5, 0, 0, 247, 307, 3, 30, 15, 29, 248,
		249, 10, 27, 0, 0, 249, 250, 7, 6, 0, 0, 250, 307, 3, 30, 15, 28, 251,
		252, 10, 26, 0, 0, 252, 253, 7, 7, 0, 0, 253, 307, 3, 30, 15, 27, 254,
		255, 10, 25, 0, 0, 255, 256, 7, 8, 0, 0, 256, 307, 3, 30, 15, 26, 257,
		258, 10, 24, 0, 0, 258, 259, 7, 9, 0, 0, 259, 307, 3, 30, 15, 25, 260,
		261, 10, 23, 0, 0, 261, 262, 7, 10, 0, 0, 262, 307, 3, 30, 15, 24, 263,
		264, 10, 22, 0, 0, 264, 265, 7, 11, 0, 0, 265, 307, 3, 30, 15, 23, 266,
		267, 10, 21, 0, 0, 267, 268, 7, 12, 0, 0, 268, 307, 3, 30, 15, 22, 269,
		270, 10, 20, 0, 0, 270, 271, 7, 13, 0, 0, 271, 307, 3, 30, 15, 21, 272,
		273, 10, 19, 0, 0, 273, 274, 5, 50, 0, 0, 274, 307, 3, 30, 15, 20, 275,
		276, 10, 18, 0, 0, 276, 277, 5, 64, 0, 0, 277, 278, 3, 30, 15, 0, 278,
		279, 5, 65, 0, 0, 279, 280, 3, 30, 15, 19, 280, 307, 1, 0, 0, 0, 281, 282,
		10, 17, 0, 0, 282, 283, 5, 37, 0, 0, 283, 307, 3, 30, 15, 17, 284, 285,
		10, 16, 0, 0, 285, 286, 5, 35, 0, 0, 286, 307, 3, 30, 15, 17, 287, 288,
		10, 33, 0, 0, 288, 289, 5, 70, 0, 0, 289, 290, 3, 30, 15, 0, 290, 291,
		5, 71, 0, 0, 291, 307, 1, 0, 0, 0, 292, 293, 10, 32, 0, 0, 293, 294, 5,
		72, 0, 0, 294, 295, 3, 30, 15, 0, 295, 296, 5, 73, 0, 0, 296, 307, 1, 0,
		0, 0, 297, 298, 10, 31, 0, 0, 298, 299, 5, 49, 0, 0, 299, 300, 3, 26, 13,
		0, 300, 302, 5, 68, 0, 0, 301, 303, 3, 28, 14, 0, 302, 301, 1, 0, 0, 0,
		302, 303, 1, 0, 0, 0, 303, 304, 1, 0, 0, 0, 304, 305, 5, 69, 0, 0, 305,
		307, 1, 0, 0, 0, 306, 242, 1, 0, 0, 0, 306, 245, 1, 0, 0, 0, 306, 248,
		1, 0, 0, 0, 306, 251, 1, 0, 0, 0, 306, 254, 1, 0, 0, 0, 306, 257, 1, 0,
		0, 0, 306, 260, 1, 0, 0, 0, 306, 263, 1, 0, 0, 0, 306, 266, 1, 0, 0, 0,
		306, 269, 1, 0, 0, 0, 306, 272, 1, 0, 0, 0, 306, 275, 1, 0, 0, 0, 306,
		281, 1, 0, 0, 0, 306, 284, 1, 0, 0, 0, 306, 287, 1, 0, 0, 0, 306, 292,
		1, 0, 0, 0, 306, 297, 1, 0, 0, 0, 307, 310, 1, 0, 0, 0, 308, 306, 1, 0,
		0, 0, 308, 309, 1, 0, 0, 0, 309, 31, 1, 0, 0, 0, 310, 308, 1, 0, 0, 0,
		28, 35, 43, 56, 69, 82, 86, 109, 114, 118, 122, 129, 146, 149, 152, 161,
		168, 172, 181, 186, 199, 208, 217, 226, 231, 240, 302, 306, 308,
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

// PerlParserInit initializes any static state used to implement PerlParser. By default the
// static state used to implement the parser is lazily initialized during the first call to
// NewPerlParser(). You can call this function if you wish to initialize the static state ahead
// of time.
func PerlParserInit() {
	staticData := &PerlParserStaticData
	staticData.once.Do(perlParserInit)
}

// NewPerlParser produces a new parser instance for the optional input antlr.TokenStream.
func NewPerlParser(input antlr.TokenStream) *PerlParser {
	PerlParserInit()
	this := new(PerlParser)
	this.BaseParser = antlr.NewBaseParser(input)
	staticData := &PerlParserStaticData
	this.Interpreter = antlr.NewParserATNSimulator(this, staticData.atn, staticData.decisionToDFA, staticData.PredictionContextCache)
	this.RuleNames = staticData.RuleNames
	this.LiteralNames = staticData.LiteralNames
	this.SymbolicNames = staticData.SymbolicNames
	this.GrammarFileName = "Perl.g4"

	return this
}

// PerlParser tokens.
const (
	PerlParserEOF             = antlr.TokenEOF
	PerlParserRETURN          = 1
	PerlParserSUB             = 2
	PerlParserMY              = 3
	PerlParserOUR             = 4
	PerlParserLOCAL           = 5
	PerlParserSTATE           = 6
	PerlParserIF              = 7
	PerlParserELSIF           = 8
	PerlParserELSE            = 9
	PerlParserUNLESS          = 10
	PerlParserWHILE           = 11
	PerlParserUNTIL           = 12
	PerlParserFOR             = 13
	PerlParserFOREACH         = 14
	PerlParserLAST            = 15
	PerlParserNEXT            = 16
	PerlParserREDO            = 17
	PerlParserAND             = 18
	PerlParserOR              = 19
	PerlParserNOT             = 20
	PerlParserEQ_STR          = 21
	PerlParserNE_STR          = 22
	PerlParserLT_STR          = 23
	PerlParserLE_STR          = 24
	PerlParserGT_STR          = 25
	PerlParserGE_STR          = 26
	PerlParserOPWORD_X        = 27
	PerlParserSCALAR          = 28
	PerlParserARRAY_VAR       = 29
	PerlParserHASH_VAR        = 30
	PerlParserDQ_STRING       = 31
	PerlParserSQ_STRING       = 32
	PerlParserNUMBER          = 33
	PerlParserBARE            = 34
	PerlParserCOMPOUND_ASSIGN = 35
	PerlParserPOW             = 36
	PerlParserASSIGN          = 37
	PerlParserEQ              = 38
	PerlParserNEQ             = 39
	PerlParserLE              = 40
	PerlParserGE              = 41
	PerlParserCMP             = 42
	PerlParserMATCH           = 43
	PerlParserNMATCH          = 44
	PerlParserANDAND          = 45
	PerlParserOROR            = 46
	PerlParserLSHIFT          = 47
	PerlParserRSHIFT          = 48
	PerlParserARROW           = 49
	PerlParserRANGE           = 50
	PerlParserCONCAT          = 51
	PerlParserLT              = 52
	PerlParserGT              = 53
	PerlParserPLUS            = 54
	PerlParserMINUS           = 55
	PerlParserSTAR            = 56
	PerlParserSLASH           = 57
	PerlParserPERCENT         = 58
	PerlParserBANG            = 59
	PerlParserTILDE           = 60
	PerlParserAMP             = 61
	PerlParserPIPE            = 62
	PerlParserCARET           = 63
	PerlParserQUESTION        = 64
	PerlParserCOLON           = 65
	PerlParserSEMI            = 66
	PerlParserCOMMA           = 67
	PerlParserLPAREN          = 68
	PerlParserRPAREN          = 69
	PerlParserLBRACK          = 70
	PerlParserRBRACK          = 71
	PerlParserLBRACE          = 72
	PerlParserRBRACE          = 73
	PerlParserCOMMENT         = 74
	PerlParserWS              = 75
	PerlParserANY             = 76
)

// PerlParser rules.
const (
	PerlParserRULE_source_file                      = 0
	PerlParserRULE_fallback_file                    = 1
	PerlParserRULE_statement                        = 2
	PerlParserRULE_expression_statement             = 3
	PerlParserRULE_subroutine_declaration_statement = 4
	PerlParserRULE_block_stmt                       = 5
	PerlParserRULE_conditional_statement            = 6
	PerlParserRULE_elsif_clause                     = 7
	PerlParserRULE_else_clause                      = 8
	PerlParserRULE_loop_statement                   = 9
	PerlParserRULE_cstyle_for_statement             = 10
	PerlParserRULE_for_statement                    = 11
	PerlParserRULE_decl_var                         = 12
	PerlParserRULE_bareword_ref                     = 13
	PerlParserRULE_list_expression                  = 14
	PerlParserRULE_expression                       = 15
)

// ISource_fileContext is an interface to support dynamic dispatch.
type ISource_fileContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	EOF() antlr.TerminalNode
	AllStatement() []IStatementContext
	Statement(i int) IStatementContext

	// IsSource_fileContext differentiates from other interfaces.
	IsSource_fileContext()
}

type Source_fileContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptySource_fileContext() *Source_fileContext {
	var p = new(Source_fileContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_source_file
	return p
}

func InitEmptySource_fileContext(p *Source_fileContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_source_file
}

func (*Source_fileContext) IsSource_fileContext() {}

func NewSource_fileContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Source_fileContext {
	var p = new(Source_fileContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_source_file

	return p
}

func (s *Source_fileContext) GetParser() antlr.Parser { return s.parser }

func (s *Source_fileContext) EOF() antlr.TerminalNode {
	return s.GetToken(PerlParserEOF, 0)
}

func (s *Source_fileContext) AllStatement() []IStatementContext {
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

func (s *Source_fileContext) Statement(i int) IStatementContext {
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

func (s *Source_fileContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Source_fileContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *PerlParser) Source_file() (localctx ISource_fileContext) {
	this := p
	_ = this

	localctx = NewSource_fileContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 0, PerlParserRULE_source_file)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(35)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&1783425486530279678) != 0) || ((int64((_la-66)) & ^0x3f) == 0 && ((int64(1)<<(_la-66))&85) != 0) {
		{
			p.SetState(32)
			p.Statement()
		}

		p.SetState(37)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(38)
		p.MatchFast(PerlParserEOF)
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
	p.RuleIndex = PerlParserRULE_fallback_file
	return p
}

func InitEmptyFallback_fileContext(p *Fallback_fileContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_fallback_file
}

func (*Fallback_fileContext) IsFallback_fileContext() {}

func NewFallback_fileContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Fallback_fileContext {
	var p = new(Fallback_fileContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_fallback_file

	return p
}

func (s *Fallback_fileContext) GetParser() antlr.Parser { return s.parser }

func (s *Fallback_fileContext) AllEOF() []antlr.TerminalNode {
	return s.GetTokens(PerlParserEOF)
}

func (s *Fallback_fileContext) EOF(i int) antlr.TerminalNode {
	return s.GetToken(PerlParserEOF, i)
}

func (s *Fallback_fileContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Fallback_fileContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *PerlParser) Fallback_file() (localctx IFallback_fileContext) {
	this := p
	_ = this

	localctx = NewFallback_fileContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 2, PerlParserRULE_fallback_file)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(43)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&8191) != 0) {
		{
			p.SetState(40)
			_la = p.GetTokenStream().LA(1)

			if _la <= 0 || _la == PerlParserEOF {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

		p.SetState(45)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(46)
		p.MatchFast(PerlParserEOF)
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

	// Getter signatures
	Expression_statement() IExpression_statementContext
	Subroutine_declaration_statement() ISubroutine_declaration_statementContext
	Conditional_statement() IConditional_statementContext
	Loop_statement() ILoop_statementContext
	Cstyle_for_statement() ICstyle_for_statementContext
	For_statement() IFor_statementContext
	Block_stmt() IBlock_stmtContext
	SEMI() antlr.TerminalNode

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
	p.RuleIndex = PerlParserRULE_statement
	return p
}

func InitEmptyStatementContext(p *StatementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_statement
}

func (*StatementContext) IsStatementContext() {}

func NewStatementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *StatementContext {
	var p = new(StatementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_statement

	return p
}

func (s *StatementContext) GetParser() antlr.Parser { return s.parser }

func (s *StatementContext) Expression_statement() IExpression_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpression_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *StatementContext) Subroutine_declaration_statement() ISubroutine_declaration_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(ISubroutine_declaration_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *StatementContext) Conditional_statement() IConditional_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IConditional_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *StatementContext) Loop_statement() ILoop_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(ILoop_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *StatementContext) Cstyle_for_statement() ICstyle_for_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(ICstyle_for_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *StatementContext) For_statement() IFor_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IFor_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *StatementContext) Block_stmt() IBlock_stmtContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBlock_stmtContext); ok {
			return child
		}
	}
	return nil
}

func (s *StatementContext) SEMI() antlr.TerminalNode {
	return s.GetToken(PerlParserSEMI, 0)
}

func (s *StatementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *StatementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *PerlParser) Statement() (localctx IStatementContext) {
	this := p
	_ = this

	localctx = NewStatementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 4, PerlParserRULE_statement)
	p.SetState(56)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 2, p.GetParserRuleContext()) {
	case 1:
		p.EnterOuterAlt(localctx, 1)
		{
			p.SetState(48)
			p.Expression_statement()
		}

	case 2:
		p.EnterOuterAlt(localctx, 2)
		{
			p.SetState(49)
			p.Subroutine_declaration_statement()
		}

	case 3:
		p.EnterOuterAlt(localctx, 3)
		{
			p.SetState(50)
			p.Conditional_statement()
		}

	case 4:
		p.EnterOuterAlt(localctx, 4)
		{
			p.SetState(51)
			p.Loop_statement()
		}

	case 5:
		p.EnterOuterAlt(localctx, 5)
		{
			p.SetState(52)
			p.Cstyle_for_statement()
		}

	case 6:
		p.EnterOuterAlt(localctx, 6)
		{
			p.SetState(53)
			p.For_statement()
		}

	case 7:
		p.EnterOuterAlt(localctx, 7)
		{
			p.SetState(54)
			p.Block_stmt()
		}

	case 8:
		p.EnterOuterAlt(localctx, 8)
		{
			p.SetState(55)
			p.MatchFast(PerlParserSEMI)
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

// IExpression_statementContext is an interface to support dynamic dispatch.
type IExpression_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Expression() IExpressionContext
	SEMI() antlr.TerminalNode

	// IsExpression_statementContext differentiates from other interfaces.
	IsExpression_statementContext()
}

type Expression_statementContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyExpression_statementContext() *Expression_statementContext {
	var p = new(Expression_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_expression_statement
	return p
}

func InitEmptyExpression_statementContext(p *Expression_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_expression_statement
}

func (*Expression_statementContext) IsExpression_statementContext() {}

func NewExpression_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Expression_statementContext {
	var p = new(Expression_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_expression_statement

	return p
}

func (s *Expression_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *Expression_statementContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Expression_statementContext) SEMI() antlr.TerminalNode {
	return s.GetToken(PerlParserSEMI, 0)
}

func (s *Expression_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Expression_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *PerlParser) Expression_statement() (localctx IExpression_statementContext) {
	this := p
	_ = this

	localctx = NewExpression_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 6, PerlParserRULE_expression_statement)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(58)
		p.expression(0)
	}
	{
		p.SetState(59)
		p.MatchFast(PerlParserSEMI)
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

// ISubroutine_declaration_statementContext is an interface to support dynamic dispatch.
type ISubroutine_declaration_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetName returns the name rule contexts.
	GetName() IBareword_refContext

	// GetBody returns the body rule contexts.
	GetBody() IBlock_stmtContext

	// SetName sets the name rule contexts.
	SetName(IBareword_refContext)

	// SetBody sets the body rule contexts.
	SetBody(IBlock_stmtContext)

	// Getter signatures
	SUB() antlr.TerminalNode
	Bareword_ref() IBareword_refContext
	Block_stmt() IBlock_stmtContext

	// IsSubroutine_declaration_statementContext differentiates from other interfaces.
	IsSubroutine_declaration_statementContext()
}

type Subroutine_declaration_statementContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
	name   IBareword_refContext
	body   IBlock_stmtContext
}

func NewEmptySubroutine_declaration_statementContext() *Subroutine_declaration_statementContext {
	var p = new(Subroutine_declaration_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_subroutine_declaration_statement
	return p
}

func InitEmptySubroutine_declaration_statementContext(p *Subroutine_declaration_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_subroutine_declaration_statement
}

func (*Subroutine_declaration_statementContext) IsSubroutine_declaration_statementContext() {}

func NewSubroutine_declaration_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Subroutine_declaration_statementContext {
	var p = new(Subroutine_declaration_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_subroutine_declaration_statement

	return p
}

func (s *Subroutine_declaration_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *Subroutine_declaration_statementContext) GetName() IBareword_refContext { return s.name }

func (s *Subroutine_declaration_statementContext) GetBody() IBlock_stmtContext { return s.body }

func (s *Subroutine_declaration_statementContext) SetName(v IBareword_refContext) { s.name = v }

func (s *Subroutine_declaration_statementContext) SetBody(v IBlock_stmtContext) { s.body = v }

func (s *Subroutine_declaration_statementContext) SUB() antlr.TerminalNode {
	return s.GetToken(PerlParserSUB, 0)
}

func (s *Subroutine_declaration_statementContext) Bareword_ref() IBareword_refContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBareword_refContext); ok {
			return child
		}
	}
	return nil
}

func (s *Subroutine_declaration_statementContext) Block_stmt() IBlock_stmtContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBlock_stmtContext); ok {
			return child
		}
	}
	return nil
}

func (s *Subroutine_declaration_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Subroutine_declaration_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *PerlParser) Subroutine_declaration_statement() (localctx ISubroutine_declaration_statementContext) {
	this := p
	_ = this

	localctx = NewSubroutine_declaration_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 8, PerlParserRULE_subroutine_declaration_statement)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(61)
		p.MatchFast(PerlParserSUB)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(62)

		var _x = p.Bareword_ref()

		localctx.(*Subroutine_declaration_statementContext).name = _x
	}
	{
		p.SetState(63)

		var _x = p.Block_stmt()

		localctx.(*Subroutine_declaration_statementContext).body = _x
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

// IBlock_stmtContext is an interface to support dynamic dispatch.
type IBlock_stmtContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	LBRACE() antlr.TerminalNode
	RBRACE() antlr.TerminalNode
	AllStatement() []IStatementContext
	Statement(i int) IStatementContext

	// IsBlock_stmtContext differentiates from other interfaces.
	IsBlock_stmtContext()
}

type Block_stmtContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyBlock_stmtContext() *Block_stmtContext {
	var p = new(Block_stmtContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_block_stmt
	return p
}

func InitEmptyBlock_stmtContext(p *Block_stmtContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_block_stmt
}

func (*Block_stmtContext) IsBlock_stmtContext() {}

func NewBlock_stmtContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Block_stmtContext {
	var p = new(Block_stmtContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_block_stmt

	return p
}

func (s *Block_stmtContext) GetParser() antlr.Parser { return s.parser }

func (s *Block_stmtContext) LBRACE() antlr.TerminalNode {
	return s.GetToken(PerlParserLBRACE, 0)
}

func (s *Block_stmtContext) RBRACE() antlr.TerminalNode {
	return s.GetToken(PerlParserRBRACE, 0)
}

func (s *Block_stmtContext) AllStatement() []IStatementContext {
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

func (s *Block_stmtContext) Statement(i int) IStatementContext {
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

func (s *Block_stmtContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Block_stmtContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *PerlParser) Block_stmt() (localctx IBlock_stmtContext) {
	this := p
	_ = this

	localctx = NewBlock_stmtContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 10, PerlParserRULE_block_stmt)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(65)
		p.MatchFast(PerlParserLBRACE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(69)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&1783425486530279678) != 0) || ((int64((_la-66)) & ^0x3f) == 0 && ((int64(1)<<(_la-66))&85) != 0) {
		{
			p.SetState(66)
			p.Statement()
		}

		p.SetState(71)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(72)
		p.MatchFast(PerlParserRBRACE)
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

// IConditional_statementContext is an interface to support dynamic dispatch.
type IConditional_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetCondition returns the condition rule contexts.
	GetCondition() IExpressionContext

	// GetBlock returns the block rule contexts.
	GetBlock() IBlock_stmtContext

	// SetCondition sets the condition rule contexts.
	SetCondition(IExpressionContext)

	// SetBlock sets the block rule contexts.
	SetBlock(IBlock_stmtContext)

	// Getter signatures
	IF() antlr.TerminalNode
	LPAREN() antlr.TerminalNode
	RPAREN() antlr.TerminalNode
	Expression() IExpressionContext
	Block_stmt() IBlock_stmtContext
	AllElsif_clause() []IElsif_clauseContext
	Elsif_clause(i int) IElsif_clauseContext
	Else_clause() IElse_clauseContext

	// IsConditional_statementContext differentiates from other interfaces.
	IsConditional_statementContext()
}

type Conditional_statementContext struct {
	antlr.BaseParserRuleContext
	parser    antlr.Parser
	condition IExpressionContext
	block     IBlock_stmtContext
}

func NewEmptyConditional_statementContext() *Conditional_statementContext {
	var p = new(Conditional_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_conditional_statement
	return p
}

func InitEmptyConditional_statementContext(p *Conditional_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_conditional_statement
}

func (*Conditional_statementContext) IsConditional_statementContext() {}

func NewConditional_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Conditional_statementContext {
	var p = new(Conditional_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_conditional_statement

	return p
}

func (s *Conditional_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *Conditional_statementContext) GetCondition() IExpressionContext { return s.condition }

func (s *Conditional_statementContext) GetBlock() IBlock_stmtContext { return s.block }

func (s *Conditional_statementContext) SetCondition(v IExpressionContext) { s.condition = v }

func (s *Conditional_statementContext) SetBlock(v IBlock_stmtContext) { s.block = v }

func (s *Conditional_statementContext) IF() antlr.TerminalNode {
	return s.GetToken(PerlParserIF, 0)
}

func (s *Conditional_statementContext) LPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserLPAREN, 0)
}

func (s *Conditional_statementContext) RPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserRPAREN, 0)
}

func (s *Conditional_statementContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Conditional_statementContext) Block_stmt() IBlock_stmtContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBlock_stmtContext); ok {
			return child
		}
	}
	return nil
}

func (s *Conditional_statementContext) AllElsif_clause() []IElsif_clauseContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IElsif_clauseContext); ok {
			len++
		}
	}

	tst := make([]IElsif_clauseContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IElsif_clauseContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Conditional_statementContext) Elsif_clause(i int) IElsif_clauseContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IElsif_clauseContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Conditional_statementContext) Else_clause() IElse_clauseContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IElse_clauseContext); ok {
			return child
		}
	}
	return nil
}

func (s *Conditional_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Conditional_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *PerlParser) Conditional_statement() (localctx IConditional_statementContext) {
	this := p
	_ = this

	localctx = NewConditional_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 12, PerlParserRULE_conditional_statement)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(74)
		p.MatchFast(PerlParserIF)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(75)
		p.MatchFast(PerlParserLPAREN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(76)

		var _x = p.expression(0)

		localctx.(*Conditional_statementContext).condition = _x
	}
	{
		p.SetState(77)
		p.MatchFast(PerlParserRPAREN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(78)

		var _x = p.Block_stmt()

		localctx.(*Conditional_statementContext).block = _x
	}
	p.SetState(82)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == PerlParserELSIF {
		{
			p.SetState(79)
			p.Elsif_clause()
		}

		p.SetState(84)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	p.SetState(86)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == PerlParserELSE {
		{
			p.SetState(85)
			p.Else_clause()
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

// IElsif_clauseContext is an interface to support dynamic dispatch.
type IElsif_clauseContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser
	// IsElsif_clauseContext differentiates from other interfaces.
	IsElsif_clauseContext()
}

type Elsif_clauseContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyElsif_clauseContext() *Elsif_clauseContext {
	var p = new(Elsif_clauseContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_elsif_clause
	return p
}

func InitEmptyElsif_clauseContext(p *Elsif_clauseContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_elsif_clause
}

func (*Elsif_clauseContext) IsElsif_clauseContext() {}

func NewElsif_clauseContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Elsif_clauseContext {
	var p = new(Elsif_clauseContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_elsif_clause

	return p
}

func (s *Elsif_clauseContext) GetParser() antlr.Parser { return s.parser }

func (s *Elsif_clauseContext) CopyAll(ctx *Elsif_clauseContext) {
	s.CopyFrom(&ctx.BaseParserRuleContext)
}

func (s *Elsif_clauseContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Elsif_clauseContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

type ElsifContext struct {
	Elsif_clauseContext
	condition IExpressionContext
	block     IBlock_stmtContext
}

func NewElsifContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *ElsifContext {
	p := &ElsifContext{Elsif_clauseContext: *ctx.(*Elsif_clauseContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_elsif_clause)
	p.parser = parser

	return p
}

func (s *ElsifContext) GetCondition() IExpressionContext { return s.condition }

func (s *ElsifContext) GetBlock() IBlock_stmtContext { return s.block }

func (s *ElsifContext) SetCondition(v IExpressionContext) { s.condition = v }

func (s *ElsifContext) SetBlock(v IBlock_stmtContext) { s.block = v }

func (s *ElsifContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *ElsifContext) ELSIF() antlr.TerminalNode {
	return s.GetToken(PerlParserELSIF, 0)
}

func (s *ElsifContext) LPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserLPAREN, 0)
}

func (s *ElsifContext) RPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserRPAREN, 0)
}

func (s *ElsifContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *ElsifContext) Block_stmt() IBlock_stmtContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBlock_stmtContext); ok {
			return child
		}
	}
	return nil
}

func (p *PerlParser) Elsif_clause() (localctx IElsif_clauseContext) {
	this := p
	_ = this

	if _, reuse := p.TakeRuleEntryContext(PerlParserRULE_elsif_clause); !reuse {
		localctx = NewElsif_clauseContext(p, p.GetParserRuleContext(), p.GetState())
		p.EnterRule(localctx, 14, PerlParserRULE_elsif_clause)
	}
	if localctx == nil {
		localctx = func() *ElsifContext {
			base := NewElsif_clauseContext(p, p.GetParserRuleContext(), p.GetState())
			return NewElsifContext(p, base)
		}()
		p.EnterRule(localctx, 14, PerlParserRULE_elsif_clause)
	} else {
		localctx = NewElsifContext(p, localctx)
	}
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(88)
		p.MatchFast(PerlParserELSIF)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(89)
		p.MatchFast(PerlParserLPAREN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(90)

		var _x = p.expression(0)

		localctx.(*ElsifContext).condition = _x
	}
	{
		p.SetState(91)
		p.MatchFast(PerlParserRPAREN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(92)

		var _x = p.Block_stmt()

		localctx.(*ElsifContext).block = _x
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
	p.RuleIndex = PerlParserRULE_else_clause
	return p
}

func InitEmptyElse_clauseContext(p *Else_clauseContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_else_clause
}

func (*Else_clauseContext) IsElse_clauseContext() {}

func NewElse_clauseContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Else_clauseContext {
	var p = new(Else_clauseContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_else_clause

	return p
}

func (s *Else_clauseContext) GetParser() antlr.Parser { return s.parser }

func (s *Else_clauseContext) CopyAll(ctx *Else_clauseContext) {
	s.CopyFrom(&ctx.BaseParserRuleContext)
}

func (s *Else_clauseContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Else_clauseContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

type ElseContext struct {
	Else_clauseContext
	block IBlock_stmtContext
}

func NewElseContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *ElseContext {
	p := &ElseContext{Else_clauseContext: *ctx.(*Else_clauseContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_else_clause)
	p.parser = parser

	return p
}

func (s *ElseContext) GetBlock() IBlock_stmtContext { return s.block }

func (s *ElseContext) SetBlock(v IBlock_stmtContext) { s.block = v }

func (s *ElseContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *ElseContext) ELSE() antlr.TerminalNode {
	return s.GetToken(PerlParserELSE, 0)
}

func (s *ElseContext) Block_stmt() IBlock_stmtContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBlock_stmtContext); ok {
			return child
		}
	}
	return nil
}

func (p *PerlParser) Else_clause() (localctx IElse_clauseContext) {
	this := p
	_ = this

	if _, reuse := p.TakeRuleEntryContext(PerlParserRULE_else_clause); !reuse {
		localctx = NewElse_clauseContext(p, p.GetParserRuleContext(), p.GetState())
		p.EnterRule(localctx, 16, PerlParserRULE_else_clause)
	}
	if localctx == nil {
		localctx = func() *ElseContext {
			base := NewElse_clauseContext(p, p.GetParserRuleContext(), p.GetState())
			return NewElseContext(p, base)
		}()
		p.EnterRule(localctx, 16, PerlParserRULE_else_clause)
	} else {
		localctx = NewElseContext(p, localctx)
	}
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(94)
		p.MatchFast(PerlParserELSE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(95)

		var _x = p.Block_stmt()

		localctx.(*ElseContext).block = _x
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

// ILoop_statementContext is an interface to support dynamic dispatch.
type ILoop_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetCondition returns the condition rule contexts.
	GetCondition() IExpressionContext

	// GetBlock returns the block rule contexts.
	GetBlock() IBlock_stmtContext

	// SetCondition sets the condition rule contexts.
	SetCondition(IExpressionContext)

	// SetBlock sets the block rule contexts.
	SetBlock(IBlock_stmtContext)

	// Getter signatures
	WHILE() antlr.TerminalNode
	LPAREN() antlr.TerminalNode
	RPAREN() antlr.TerminalNode
	Expression() IExpressionContext
	Block_stmt() IBlock_stmtContext
	UNTIL() antlr.TerminalNode

	// IsLoop_statementContext differentiates from other interfaces.
	IsLoop_statementContext()
}

type Loop_statementContext struct {
	antlr.BaseParserRuleContext
	parser    antlr.Parser
	condition IExpressionContext
	block     IBlock_stmtContext
}

func NewEmptyLoop_statementContext() *Loop_statementContext {
	var p = new(Loop_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_loop_statement
	return p
}

func InitEmptyLoop_statementContext(p *Loop_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_loop_statement
}

func (*Loop_statementContext) IsLoop_statementContext() {}

func NewLoop_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Loop_statementContext {
	var p = new(Loop_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_loop_statement

	return p
}

func (s *Loop_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *Loop_statementContext) GetCondition() IExpressionContext { return s.condition }

func (s *Loop_statementContext) GetBlock() IBlock_stmtContext { return s.block }

func (s *Loop_statementContext) SetCondition(v IExpressionContext) { s.condition = v }

func (s *Loop_statementContext) SetBlock(v IBlock_stmtContext) { s.block = v }

func (s *Loop_statementContext) WHILE() antlr.TerminalNode {
	return s.GetToken(PerlParserWHILE, 0)
}

func (s *Loop_statementContext) LPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserLPAREN, 0)
}

func (s *Loop_statementContext) RPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserRPAREN, 0)
}

func (s *Loop_statementContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Loop_statementContext) Block_stmt() IBlock_stmtContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBlock_stmtContext); ok {
			return child
		}
	}
	return nil
}

func (s *Loop_statementContext) UNTIL() antlr.TerminalNode {
	return s.GetToken(PerlParserUNTIL, 0)
}

func (s *Loop_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Loop_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *PerlParser) Loop_statement() (localctx ILoop_statementContext) {
	this := p
	_ = this

	localctx = NewLoop_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 18, PerlParserRULE_loop_statement)
	p.SetState(109)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case PerlParserWHILE:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(97)
				p.MatchFast(PerlParserWHILE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(98)
				p.MatchFast(PerlParserLPAREN)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(99)

				var _x = p.expression(0)

				localctx.(*Loop_statementContext).condition = _x
			}
			{
				p.SetState(100)
				p.MatchFast(PerlParserRPAREN)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(101)

				var _x = p.Block_stmt()

				localctx.(*Loop_statementContext).block = _x
			}

		case PerlParserUNTIL:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(103)
				p.MatchFast(PerlParserUNTIL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(104)
				p.MatchFast(PerlParserLPAREN)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(105)

				var _x = p.expression(0)

				localctx.(*Loop_statementContext).condition = _x
			}
			{
				p.SetState(106)
				p.MatchFast(PerlParserRPAREN)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(107)

				var _x = p.Block_stmt()

				localctx.(*Loop_statementContext).block = _x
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

// ICstyle_for_statementContext is an interface to support dynamic dispatch.
type ICstyle_for_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetInitialiser returns the initialiser rule contexts.
	GetInitialiser() IExpressionContext

	// GetCondition returns the condition rule contexts.
	GetCondition() IExpressionContext

	// GetIterator returns the iterator rule contexts.
	GetIterator() IExpressionContext

	// GetBlock returns the block rule contexts.
	GetBlock() IBlock_stmtContext

	// SetInitialiser sets the initialiser rule contexts.
	SetInitialiser(IExpressionContext)

	// SetCondition sets the condition rule contexts.
	SetCondition(IExpressionContext)

	// SetIterator sets the iterator rule contexts.
	SetIterator(IExpressionContext)

	// SetBlock sets the block rule contexts.
	SetBlock(IBlock_stmtContext)

	// Getter signatures
	FOR() antlr.TerminalNode
	LPAREN() antlr.TerminalNode
	AllSEMI() []antlr.TerminalNode
	SEMI(i int) antlr.TerminalNode
	RPAREN() antlr.TerminalNode
	Block_stmt() IBlock_stmtContext
	AllExpression() []IExpressionContext
	Expression(i int) IExpressionContext

	// IsCstyle_for_statementContext differentiates from other interfaces.
	IsCstyle_for_statementContext()
}

type Cstyle_for_statementContext struct {
	antlr.BaseParserRuleContext
	parser      antlr.Parser
	initialiser IExpressionContext
	condition   IExpressionContext
	iterator    IExpressionContext
	block       IBlock_stmtContext
}

func NewEmptyCstyle_for_statementContext() *Cstyle_for_statementContext {
	var p = new(Cstyle_for_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_cstyle_for_statement
	return p
}

func InitEmptyCstyle_for_statementContext(p *Cstyle_for_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_cstyle_for_statement
}

func (*Cstyle_for_statementContext) IsCstyle_for_statementContext() {}

func NewCstyle_for_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Cstyle_for_statementContext {
	var p = new(Cstyle_for_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_cstyle_for_statement

	return p
}

func (s *Cstyle_for_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *Cstyle_for_statementContext) GetInitialiser() IExpressionContext { return s.initialiser }

func (s *Cstyle_for_statementContext) GetCondition() IExpressionContext { return s.condition }

func (s *Cstyle_for_statementContext) GetIterator() IExpressionContext { return s.iterator }

func (s *Cstyle_for_statementContext) GetBlock() IBlock_stmtContext { return s.block }

func (s *Cstyle_for_statementContext) SetInitialiser(v IExpressionContext) { s.initialiser = v }

func (s *Cstyle_for_statementContext) SetCondition(v IExpressionContext) { s.condition = v }

func (s *Cstyle_for_statementContext) SetIterator(v IExpressionContext) { s.iterator = v }

func (s *Cstyle_for_statementContext) SetBlock(v IBlock_stmtContext) { s.block = v }

func (s *Cstyle_for_statementContext) FOR() antlr.TerminalNode {
	return s.GetToken(PerlParserFOR, 0)
}

func (s *Cstyle_for_statementContext) LPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserLPAREN, 0)
}

func (s *Cstyle_for_statementContext) AllSEMI() []antlr.TerminalNode {
	return s.GetTokens(PerlParserSEMI)
}

func (s *Cstyle_for_statementContext) SEMI(i int) antlr.TerminalNode {
	return s.GetToken(PerlParserSEMI, i)
}

func (s *Cstyle_for_statementContext) RPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserRPAREN, 0)
}

func (s *Cstyle_for_statementContext) Block_stmt() IBlock_stmtContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBlock_stmtContext); ok {
			return child
		}
	}
	return nil
}

func (s *Cstyle_for_statementContext) AllExpression() []IExpressionContext {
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

func (s *Cstyle_for_statementContext) Expression(i int) IExpressionContext {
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

func (s *Cstyle_for_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Cstyle_for_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *PerlParser) Cstyle_for_statement() (localctx ICstyle_for_statementContext) {
	this := p
	_ = this

	localctx = NewCstyle_for_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 20, PerlParserRULE_cstyle_for_statement)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(111)
		p.MatchFast(PerlParserFOR)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(112)
		p.MatchFast(PerlParserLPAREN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(114)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&1783425486530248826) != 0) || ((int64((_la-68)) & ^0x3f) == 0 && ((int64(1)<<(_la-68))&21) != 0) {
		{
			p.SetState(113)

			var _x = p.expression(0)

			localctx.(*Cstyle_for_statementContext).initialiser = _x
		}

	}
	{
		p.SetState(116)
		p.MatchFast(PerlParserSEMI)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(118)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&1783425486530248826) != 0) || ((int64((_la-68)) & ^0x3f) == 0 && ((int64(1)<<(_la-68))&21) != 0) {
		{
			p.SetState(117)

			var _x = p.expression(0)

			localctx.(*Cstyle_for_statementContext).condition = _x
		}

	}
	{
		p.SetState(120)
		p.MatchFast(PerlParserSEMI)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(122)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&1783425486530248826) != 0) || ((int64((_la-68)) & ^0x3f) == 0 && ((int64(1)<<(_la-68))&21) != 0) {
		{
			p.SetState(121)

			var _x = p.expression(0)

			localctx.(*Cstyle_for_statementContext).iterator = _x
		}

	}
	{
		p.SetState(124)
		p.MatchFast(PerlParserRPAREN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(125)

		var _x = p.Block_stmt()

		localctx.(*Cstyle_for_statementContext).block = _x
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

// IFor_statementContext is an interface to support dynamic dispatch.
type IFor_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetVariable returns the variable rule contexts.
	GetVariable() IDecl_varContext

	// GetList returns the list rule contexts.
	GetList() IExpressionContext

	// GetBlock returns the block rule contexts.
	GetBlock() IBlock_stmtContext

	// SetVariable sets the variable rule contexts.
	SetVariable(IDecl_varContext)

	// SetList sets the list rule contexts.
	SetList(IExpressionContext)

	// SetBlock sets the block rule contexts.
	SetBlock(IBlock_stmtContext)

	// Getter signatures
	LPAREN() antlr.TerminalNode
	RPAREN() antlr.TerminalNode
	FOR() antlr.TerminalNode
	FOREACH() antlr.TerminalNode
	Decl_var() IDecl_varContext
	Expression() IExpressionContext
	Block_stmt() IBlock_stmtContext
	MY() antlr.TerminalNode

	// IsFor_statementContext differentiates from other interfaces.
	IsFor_statementContext()
}

type For_statementContext struct {
	antlr.BaseParserRuleContext
	parser   antlr.Parser
	variable IDecl_varContext
	list     IExpressionContext
	block    IBlock_stmtContext
}

func NewEmptyFor_statementContext() *For_statementContext {
	var p = new(For_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_for_statement
	return p
}

func InitEmptyFor_statementContext(p *For_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_for_statement
}

func (*For_statementContext) IsFor_statementContext() {}

func NewFor_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *For_statementContext {
	var p = new(For_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_for_statement

	return p
}

func (s *For_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *For_statementContext) GetVariable() IDecl_varContext { return s.variable }

func (s *For_statementContext) GetList() IExpressionContext { return s.list }

func (s *For_statementContext) GetBlock() IBlock_stmtContext { return s.block }

func (s *For_statementContext) SetVariable(v IDecl_varContext) { s.variable = v }

func (s *For_statementContext) SetList(v IExpressionContext) { s.list = v }

func (s *For_statementContext) SetBlock(v IBlock_stmtContext) { s.block = v }

func (s *For_statementContext) LPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserLPAREN, 0)
}

func (s *For_statementContext) RPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserRPAREN, 0)
}

func (s *For_statementContext) FOR() antlr.TerminalNode {
	return s.GetToken(PerlParserFOR, 0)
}

func (s *For_statementContext) FOREACH() antlr.TerminalNode {
	return s.GetToken(PerlParserFOREACH, 0)
}

func (s *For_statementContext) Decl_var() IDecl_varContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IDecl_varContext); ok {
			return child
		}
	}
	return nil
}

func (s *For_statementContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *For_statementContext) Block_stmt() IBlock_stmtContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBlock_stmtContext); ok {
			return child
		}
	}
	return nil
}

func (s *For_statementContext) MY() antlr.TerminalNode {
	return s.GetToken(PerlParserMY, 0)
}

func (s *For_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *For_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *PerlParser) For_statement() (localctx IFor_statementContext) {
	this := p
	_ = this

	localctx = NewFor_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 22, PerlParserRULE_for_statement)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(127)
		_la = p.GetTokenStream().LA(1)

		if !(_la == PerlParserFOR || _la == PerlParserFOREACH) {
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

	if _la == PerlParserMY {
		{
			p.SetState(128)
			p.MatchFast(PerlParserMY)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	}
	{
		p.SetState(131)

		var _x = p.Decl_var()

		localctx.(*For_statementContext).variable = _x
	}
	{
		p.SetState(132)
		p.MatchFast(PerlParserLPAREN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(133)

		var _x = p.expression(0)

		localctx.(*For_statementContext).list = _x
	}
	{
		p.SetState(134)
		p.MatchFast(PerlParserRPAREN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(135)

		var _x = p.Block_stmt()

		localctx.(*For_statementContext).block = _x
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

// IDecl_varContext is an interface to support dynamic dispatch.
type IDecl_varContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	SCALAR() antlr.TerminalNode
	ARRAY_VAR() antlr.TerminalNode
	HASH_VAR() antlr.TerminalNode
	LPAREN() antlr.TerminalNode
	RPAREN() antlr.TerminalNode
	AllDecl_var() []IDecl_varContext
	Decl_var(i int) IDecl_varContext
	AllCOMMA() []antlr.TerminalNode
	COMMA(i int) antlr.TerminalNode

	// IsDecl_varContext differentiates from other interfaces.
	IsDecl_varContext()
}

type Decl_varContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyDecl_varContext() *Decl_varContext {
	var p = new(Decl_varContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_decl_var
	return p
}

func InitEmptyDecl_varContext(p *Decl_varContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_decl_var
}

func (*Decl_varContext) IsDecl_varContext() {}

func NewDecl_varContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Decl_varContext {
	var p = new(Decl_varContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_decl_var

	return p
}

func (s *Decl_varContext) GetParser() antlr.Parser { return s.parser }

func (s *Decl_varContext) SCALAR() antlr.TerminalNode {
	return s.GetToken(PerlParserSCALAR, 0)
}

func (s *Decl_varContext) ARRAY_VAR() antlr.TerminalNode {
	return s.GetToken(PerlParserARRAY_VAR, 0)
}

func (s *Decl_varContext) HASH_VAR() antlr.TerminalNode {
	return s.GetToken(PerlParserHASH_VAR, 0)
}

func (s *Decl_varContext) LPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserLPAREN, 0)
}

func (s *Decl_varContext) RPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserRPAREN, 0)
}

func (s *Decl_varContext) AllDecl_var() []IDecl_varContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IDecl_varContext); ok {
			len++
		}
	}

	tst := make([]IDecl_varContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IDecl_varContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Decl_varContext) Decl_var(i int) IDecl_varContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IDecl_varContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Decl_varContext) AllCOMMA() []antlr.TerminalNode {
	return s.GetTokens(PerlParserCOMMA)
}

func (s *Decl_varContext) COMMA(i int) antlr.TerminalNode {
	return s.GetToken(PerlParserCOMMA, i)
}

func (s *Decl_varContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Decl_varContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *PerlParser) Decl_var() (localctx IDecl_varContext) {
	this := p
	_ = this

	localctx = NewDecl_varContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 24, PerlParserRULE_decl_var)
	var _la int

	p.SetState(152)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case PerlParserSCALAR:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(137)
				p.MatchFast(PerlParserSCALAR)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case PerlParserARRAY_VAR:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(138)
				p.MatchFast(PerlParserARRAY_VAR)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case PerlParserHASH_VAR:
			p.EnterOuterAlt(localctx, 3)
			{
				p.SetState(139)
				p.MatchFast(PerlParserHASH_VAR)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case PerlParserLPAREN:
			p.EnterOuterAlt(localctx, 4)
			{
				p.SetState(140)
				p.MatchFast(PerlParserLPAREN)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(149)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if (int64((_la-28)) & ^0x3f) == 0 && ((int64(1)<<(_la-28))&1099511627783) != 0 {
				{
					p.SetState(141)
					p.Decl_var()
				}
				p.SetState(146)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				for _la == PerlParserCOMMA {
					{
						p.SetState(142)
						p.MatchFast(PerlParserCOMMA)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}
					{
						p.SetState(143)
						p.Decl_var()
					}

					p.SetState(148)
					_la = p.SyncLA1For(p)
					if p.HasError() {
						goto errorExit
					}

				}

			}
			{
				p.SetState(151)
				p.MatchFast(PerlParserRPAREN)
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

// IBareword_refContext is an interface to support dynamic dispatch.
type IBareword_refContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	BARE() antlr.TerminalNode

	// IsBareword_refContext differentiates from other interfaces.
	IsBareword_refContext()
}

type Bareword_refContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyBareword_refContext() *Bareword_refContext {
	var p = new(Bareword_refContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_bareword_ref
	return p
}

func InitEmptyBareword_refContext(p *Bareword_refContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_bareword_ref
}

func (*Bareword_refContext) IsBareword_refContext() {}

func NewBareword_refContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Bareword_refContext {
	var p = new(Bareword_refContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_bareword_ref

	return p
}

func (s *Bareword_refContext) GetParser() antlr.Parser { return s.parser }

func (s *Bareword_refContext) BARE() antlr.TerminalNode {
	return s.GetToken(PerlParserBARE, 0)
}

func (s *Bareword_refContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Bareword_refContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *PerlParser) Bareword_ref() (localctx IBareword_refContext) {
	this := p
	_ = this

	localctx = NewBareword_refContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 26, PerlParserRULE_bareword_ref)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(154)
		p.MatchFast(PerlParserBARE)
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

// IList_expressionContext is an interface to support dynamic dispatch.
type IList_expressionContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllExpression() []IExpressionContext
	Expression(i int) IExpressionContext
	AllCOMMA() []antlr.TerminalNode
	COMMA(i int) antlr.TerminalNode

	// IsList_expressionContext differentiates from other interfaces.
	IsList_expressionContext()
}

type List_expressionContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyList_expressionContext() *List_expressionContext {
	var p = new(List_expressionContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_list_expression
	return p
}

func InitEmptyList_expressionContext(p *List_expressionContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_list_expression
}

func (*List_expressionContext) IsList_expressionContext() {}

func NewList_expressionContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *List_expressionContext {
	var p = new(List_expressionContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_list_expression

	return p
}

func (s *List_expressionContext) GetParser() antlr.Parser { return s.parser }

func (s *List_expressionContext) AllExpression() []IExpressionContext {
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

func (s *List_expressionContext) Expression(i int) IExpressionContext {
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

func (s *List_expressionContext) AllCOMMA() []antlr.TerminalNode {
	return s.GetTokens(PerlParserCOMMA)
}

func (s *List_expressionContext) COMMA(i int) antlr.TerminalNode {
	return s.GetToken(PerlParserCOMMA, i)
}

func (s *List_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *List_expressionContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *PerlParser) List_expression() (localctx IList_expressionContext) {
	this := p
	_ = this

	localctx = NewList_expressionContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 28, PerlParserRULE_list_expression)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(156)
		p.expression(0)
	}
	p.SetState(161)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == PerlParserCOMMA {
		{
			p.SetState(157)
			p.MatchFast(PerlParserCOMMA)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(158)
			p.expression(0)
		}

		p.SetState(163)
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
	p.RuleIndex = PerlParserRULE_expression
	return p
}

func InitEmptyExpressionContext(p *ExpressionContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_expression
}

func (*ExpressionContext) IsExpressionContext() {}

func NewExpressionContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *ExpressionContext {
	var p = new(ExpressionContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_expression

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

type Binary_expressionContext struct {
	ExpressionContext
	left     IExpressionContext
	operator antlr.Token
	right    IExpressionContext
}

func NewBinary_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Binary_expressionContext {
	p := &Binary_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Binary_expressionContext) GetOperator() antlr.Token { return s.operator }

func (s *Binary_expressionContext) SetOperator(v antlr.Token) { s.operator = v }

func (s *Binary_expressionContext) GetLeft() IExpressionContext { return s.left }

func (s *Binary_expressionContext) GetRight() IExpressionContext { return s.right }

func (s *Binary_expressionContext) SetLeft(v IExpressionContext) { s.left = v }

func (s *Binary_expressionContext) SetRight(v IExpressionContext) { s.right = v }

func (s *Binary_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Binary_expressionContext) AllExpression() []IExpressionContext {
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

func (s *Binary_expressionContext) Expression(i int) IExpressionContext {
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

func (s *Binary_expressionContext) POW() antlr.TerminalNode {
	return s.GetToken(PerlParserPOW, 0)
}

func (s *Binary_expressionContext) STAR() antlr.TerminalNode {
	return s.GetToken(PerlParserSTAR, 0)
}

func (s *Binary_expressionContext) SLASH() antlr.TerminalNode {
	return s.GetToken(PerlParserSLASH, 0)
}

func (s *Binary_expressionContext) PERCENT() antlr.TerminalNode {
	return s.GetToken(PerlParserPERCENT, 0)
}

func (s *Binary_expressionContext) PLUS() antlr.TerminalNode {
	return s.GetToken(PerlParserPLUS, 0)
}

func (s *Binary_expressionContext) MINUS() antlr.TerminalNode {
	return s.GetToken(PerlParserMINUS, 0)
}

func (s *Binary_expressionContext) CONCAT() antlr.TerminalNode {
	return s.GetToken(PerlParserCONCAT, 0)
}

func (s *Binary_expressionContext) LSHIFT() antlr.TerminalNode {
	return s.GetToken(PerlParserLSHIFT, 0)
}

func (s *Binary_expressionContext) RSHIFT() antlr.TerminalNode {
	return s.GetToken(PerlParserRSHIFT, 0)
}

func (s *Binary_expressionContext) LT() antlr.TerminalNode {
	return s.GetToken(PerlParserLT, 0)
}

func (s *Binary_expressionContext) LE() antlr.TerminalNode {
	return s.GetToken(PerlParserLE, 0)
}

func (s *Binary_expressionContext) GT() antlr.TerminalNode {
	return s.GetToken(PerlParserGT, 0)
}

func (s *Binary_expressionContext) GE() antlr.TerminalNode {
	return s.GetToken(PerlParserGE, 0)
}

func (s *Binary_expressionContext) LT_STR() antlr.TerminalNode {
	return s.GetToken(PerlParserLT_STR, 0)
}

func (s *Binary_expressionContext) LE_STR() antlr.TerminalNode {
	return s.GetToken(PerlParserLE_STR, 0)
}

func (s *Binary_expressionContext) GT_STR() antlr.TerminalNode {
	return s.GetToken(PerlParserGT_STR, 0)
}

func (s *Binary_expressionContext) GE_STR() antlr.TerminalNode {
	return s.GetToken(PerlParserGE_STR, 0)
}

func (s *Binary_expressionContext) EQ() antlr.TerminalNode {
	return s.GetToken(PerlParserEQ, 0)
}

func (s *Binary_expressionContext) NEQ() antlr.TerminalNode {
	return s.GetToken(PerlParserNEQ, 0)
}

func (s *Binary_expressionContext) EQ_STR() antlr.TerminalNode {
	return s.GetToken(PerlParserEQ_STR, 0)
}

func (s *Binary_expressionContext) NE_STR() antlr.TerminalNode {
	return s.GetToken(PerlParserNE_STR, 0)
}

func (s *Binary_expressionContext) CMP() antlr.TerminalNode {
	return s.GetToken(PerlParserCMP, 0)
}

func (s *Binary_expressionContext) MATCH() antlr.TerminalNode {
	return s.GetToken(PerlParserMATCH, 0)
}

func (s *Binary_expressionContext) NMATCH() antlr.TerminalNode {
	return s.GetToken(PerlParserNMATCH, 0)
}

func (s *Binary_expressionContext) AMP() antlr.TerminalNode {
	return s.GetToken(PerlParserAMP, 0)
}

func (s *Binary_expressionContext) CARET() antlr.TerminalNode {
	return s.GetToken(PerlParserCARET, 0)
}

func (s *Binary_expressionContext) PIPE() antlr.TerminalNode {
	return s.GetToken(PerlParserPIPE, 0)
}

func (s *Binary_expressionContext) ANDAND() antlr.TerminalNode {
	return s.GetToken(PerlParserANDAND, 0)
}

func (s *Binary_expressionContext) AND() antlr.TerminalNode {
	return s.GetToken(PerlParserAND, 0)
}

func (s *Binary_expressionContext) OROR() antlr.TerminalNode {
	return s.GetToken(PerlParserOROR, 0)
}

func (s *Binary_expressionContext) OR() antlr.TerminalNode {
	return s.GetToken(PerlParserOR, 0)
}

func (s *Binary_expressionContext) RANGE() antlr.TerminalNode {
	return s.GetToken(PerlParserRANGE, 0)
}

type Variable_declarationContext struct {
	ExpressionContext
	_decl_var IDecl_varContext
	variables []IDecl_varContext
}

func NewVariable_declarationContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Variable_declarationContext {
	p := &Variable_declarationContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Variable_declarationContext) Get_decl_var() IDecl_varContext { return s._decl_var }

func (s *Variable_declarationContext) Set_decl_var(v IDecl_varContext) { s._decl_var = v }

func (s *Variable_declarationContext) GetVariables() []IDecl_varContext { return s.variables }

func (s *Variable_declarationContext) SetVariables(v []IDecl_varContext) { s.variables = v }

func (s *Variable_declarationContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Variable_declarationContext) MY() antlr.TerminalNode {
	return s.GetToken(PerlParserMY, 0)
}

func (s *Variable_declarationContext) AllDecl_var() []IDecl_varContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IDecl_varContext); ok {
			len++
		}
	}

	tst := make([]IDecl_varContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IDecl_varContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Variable_declarationContext) Decl_var(i int) IDecl_varContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IDecl_varContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Variable_declarationContext) AllCOMMA() []antlr.TerminalNode {
	return s.GetTokens(PerlParserCOMMA)
}

func (s *Variable_declarationContext) COMMA(i int) antlr.TerminalNode {
	return s.GetToken(PerlParserCOMMA, i)
}

func (s *Variable_declarationContext) OUR() antlr.TerminalNode {
	return s.GetToken(PerlParserOUR, 0)
}

func (s *Variable_declarationContext) LOCAL() antlr.TerminalNode {
	return s.GetToken(PerlParserLOCAL, 0)
}

func (s *Variable_declarationContext) STATE() antlr.TerminalNode {
	return s.GetToken(PerlParserSTATE, 0)
}

type BarewordContext struct {
	ExpressionContext
}

func NewBarewordContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *BarewordContext {
	p := &BarewordContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *BarewordContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *BarewordContext) BARE() antlr.TerminalNode {
	return s.GetToken(PerlParserBARE, 0)
}

type Return_expressionContext struct {
	ExpressionContext
}

func NewReturn_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Return_expressionContext {
	p := &Return_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Return_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Return_expressionContext) RETURN() antlr.TerminalNode {
	return s.GetToken(PerlParserRETURN, 0)
}

func (s *Return_expressionContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

type Loopex_expressionContext struct {
	ExpressionContext
	loopex antlr.Token
}

func NewLoopex_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Loopex_expressionContext {
	p := &Loopex_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Loopex_expressionContext) GetLoopex() antlr.Token { return s.loopex }

func (s *Loopex_expressionContext) SetLoopex(v antlr.Token) { s.loopex = v }

func (s *Loopex_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Loopex_expressionContext) LAST() antlr.TerminalNode {
	return s.GetToken(PerlParserLAST, 0)
}

func (s *Loopex_expressionContext) NEXT() antlr.TerminalNode {
	return s.GetToken(PerlParserNEXT, 0)
}

func (s *Loopex_expressionContext) REDO() antlr.TerminalNode {
	return s.GetToken(PerlParserREDO, 0)
}

type Function_call_expressionContext struct {
	ExpressionContext
	function  IBareword_refContext
	arguments IList_expressionContext
}

func NewFunction_call_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Function_call_expressionContext {
	p := &Function_call_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Function_call_expressionContext) GetFunction() IBareword_refContext { return s.function }

func (s *Function_call_expressionContext) GetArguments() IList_expressionContext { return s.arguments }

func (s *Function_call_expressionContext) SetFunction(v IBareword_refContext) { s.function = v }

func (s *Function_call_expressionContext) SetArguments(v IList_expressionContext) { s.arguments = v }

func (s *Function_call_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Function_call_expressionContext) LPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserLPAREN, 0)
}

func (s *Function_call_expressionContext) RPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserRPAREN, 0)
}

func (s *Function_call_expressionContext) Bareword_ref() IBareword_refContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBareword_refContext); ok {
			return child
		}
	}
	return nil
}

func (s *Function_call_expressionContext) Block_stmt() IBlock_stmtContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBlock_stmtContext); ok {
			return child
		}
	}
	return nil
}

func (s *Function_call_expressionContext) List_expression() IList_expressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IList_expressionContext); ok {
			return child
		}
	}
	return nil
}

type Ambiguous_function_call_expressionContext struct {
	ExpressionContext
	function  IBareword_refContext
	arguments IExpressionContext
}

func NewAmbiguous_function_call_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Ambiguous_function_call_expressionContext {
	p := &Ambiguous_function_call_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Ambiguous_function_call_expressionContext) GetFunction() IBareword_refContext {
	return s.function
}

func (s *Ambiguous_function_call_expressionContext) GetArguments() IExpressionContext {
	return s.arguments
}

func (s *Ambiguous_function_call_expressionContext) SetFunction(v IBareword_refContext) {
	s.function = v
}

func (s *Ambiguous_function_call_expressionContext) SetArguments(v IExpressionContext) {
	s.arguments = v
}

func (s *Ambiguous_function_call_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Ambiguous_function_call_expressionContext) Bareword_ref() IBareword_refContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBareword_refContext); ok {
			return child
		}
	}
	return nil
}

func (s *Ambiguous_function_call_expressionContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

type Assignment_expressionContext struct {
	ExpressionContext
	left     IExpressionContext
	operator antlr.Token
	right    IExpressionContext
}

func NewAssignment_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Assignment_expressionContext {
	p := &Assignment_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Assignment_expressionContext) GetOperator() antlr.Token { return s.operator }

func (s *Assignment_expressionContext) SetOperator(v antlr.Token) { s.operator = v }

func (s *Assignment_expressionContext) GetLeft() IExpressionContext { return s.left }

func (s *Assignment_expressionContext) GetRight() IExpressionContext { return s.right }

func (s *Assignment_expressionContext) SetLeft(v IExpressionContext) { s.left = v }

func (s *Assignment_expressionContext) SetRight(v IExpressionContext) { s.right = v }

func (s *Assignment_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Assignment_expressionContext) AllExpression() []IExpressionContext {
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

func (s *Assignment_expressionContext) Expression(i int) IExpressionContext {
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

func (s *Assignment_expressionContext) ASSIGN() antlr.TerminalNode {
	return s.GetToken(PerlParserASSIGN, 0)
}

func (s *Assignment_expressionContext) COMPOUND_ASSIGN() antlr.TerminalNode {
	return s.GetToken(PerlParserCOMPOUND_ASSIGN, 0)
}

type Unary_expressionContext struct {
	ExpressionContext
	operator antlr.Token
	operand  IExpressionContext
}

func NewUnary_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Unary_expressionContext {
	p := &Unary_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Unary_expressionContext) GetOperator() antlr.Token { return s.operator }

func (s *Unary_expressionContext) SetOperator(v antlr.Token) { s.operator = v }

func (s *Unary_expressionContext) GetOperand() IExpressionContext { return s.operand }

func (s *Unary_expressionContext) SetOperand(v IExpressionContext) { s.operand = v }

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

func (s *Unary_expressionContext) BANG() antlr.TerminalNode {
	return s.GetToken(PerlParserBANG, 0)
}

func (s *Unary_expressionContext) MINUS() antlr.TerminalNode {
	return s.GetToken(PerlParserMINUS, 0)
}

func (s *Unary_expressionContext) PLUS() antlr.TerminalNode {
	return s.GetToken(PerlParserPLUS, 0)
}

func (s *Unary_expressionContext) TILDE() antlr.TerminalNode {
	return s.GetToken(PerlParserTILDE, 0)
}

type Anonymous_array_expressionContext struct {
	ExpressionContext
}

func NewAnonymous_array_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Anonymous_array_expressionContext {
	p := &Anonymous_array_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Anonymous_array_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Anonymous_array_expressionContext) LBRACK() antlr.TerminalNode {
	return s.GetToken(PerlParserLBRACK, 0)
}

func (s *Anonymous_array_expressionContext) RBRACK() antlr.TerminalNode {
	return s.GetToken(PerlParserRBRACK, 0)
}

func (s *Anonymous_array_expressionContext) List_expression() IList_expressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IList_expressionContext); ok {
			return child
		}
	}
	return nil
}

type NumberContext struct {
	ExpressionContext
}

func NewNumberContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *NumberContext {
	p := &NumberContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *NumberContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *NumberContext) NUMBER() antlr.TerminalNode {
	return s.GetToken(PerlParserNUMBER, 0)
}

type String_literalContext struct {
	ExpressionContext
}

func NewString_literalContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *String_literalContext {
	p := &String_literalContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *String_literalContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *String_literalContext) SQ_STRING() antlr.TerminalNode {
	return s.GetToken(PerlParserSQ_STRING, 0)
}

func (s *String_literalContext) DQ_STRING() antlr.TerminalNode {
	return s.GetToken(PerlParserDQ_STRING, 0)
}

type ScalarContext struct {
	ExpressionContext
}

func NewScalarContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *ScalarContext {
	p := &ScalarContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *ScalarContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *ScalarContext) SCALAR() antlr.TerminalNode {
	return s.GetToken(PerlParserSCALAR, 0)
}

type Method_call_expressionContext struct {
	ExpressionContext
	invocant  IExpressionContext
	method    IBareword_refContext
	arguments IList_expressionContext
}

func NewMethod_call_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Method_call_expressionContext {
	p := &Method_call_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Method_call_expressionContext) GetInvocant() IExpressionContext { return s.invocant }

func (s *Method_call_expressionContext) GetMethod() IBareword_refContext { return s.method }

func (s *Method_call_expressionContext) GetArguments() IList_expressionContext { return s.arguments }

func (s *Method_call_expressionContext) SetInvocant(v IExpressionContext) { s.invocant = v }

func (s *Method_call_expressionContext) SetMethod(v IBareword_refContext) { s.method = v }

func (s *Method_call_expressionContext) SetArguments(v IList_expressionContext) { s.arguments = v }

func (s *Method_call_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Method_call_expressionContext) ARROW() antlr.TerminalNode {
	return s.GetToken(PerlParserARROW, 0)
}

func (s *Method_call_expressionContext) LPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserLPAREN, 0)
}

func (s *Method_call_expressionContext) RPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserRPAREN, 0)
}

func (s *Method_call_expressionContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Method_call_expressionContext) Bareword_ref() IBareword_refContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBareword_refContext); ok {
			return child
		}
	}
	return nil
}

func (s *Method_call_expressionContext) List_expression() IList_expressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IList_expressionContext); ok {
			return child
		}
	}
	return nil
}

type Conditional_expressionContext struct {
	ExpressionContext
	condition   IExpressionContext
	consequent  IExpressionContext
	alternative IExpressionContext
}

func NewConditional_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Conditional_expressionContext {
	p := &Conditional_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Conditional_expressionContext) GetCondition() IExpressionContext { return s.condition }

func (s *Conditional_expressionContext) GetConsequent() IExpressionContext { return s.consequent }

func (s *Conditional_expressionContext) GetAlternative() IExpressionContext { return s.alternative }

func (s *Conditional_expressionContext) SetCondition(v IExpressionContext) { s.condition = v }

func (s *Conditional_expressionContext) SetConsequent(v IExpressionContext) { s.consequent = v }

func (s *Conditional_expressionContext) SetAlternative(v IExpressionContext) { s.alternative = v }

func (s *Conditional_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Conditional_expressionContext) QUESTION() antlr.TerminalNode {
	return s.GetToken(PerlParserQUESTION, 0)
}

func (s *Conditional_expressionContext) COLON() antlr.TerminalNode {
	return s.GetToken(PerlParserCOLON, 0)
}

func (s *Conditional_expressionContext) AllExpression() []IExpressionContext {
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

func (s *Conditional_expressionContext) Expression(i int) IExpressionContext {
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

type Hash_element_expressionContext struct {
	ExpressionContext
	hash IExpressionContext
	key  IExpressionContext
}

func NewHash_element_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Hash_element_expressionContext {
	p := &Hash_element_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Hash_element_expressionContext) GetHash() IExpressionContext { return s.hash }

func (s *Hash_element_expressionContext) GetKey() IExpressionContext { return s.key }

func (s *Hash_element_expressionContext) SetHash(v IExpressionContext) { s.hash = v }

func (s *Hash_element_expressionContext) SetKey(v IExpressionContext) { s.key = v }

func (s *Hash_element_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Hash_element_expressionContext) LBRACE() antlr.TerminalNode {
	return s.GetToken(PerlParserLBRACE, 0)
}

func (s *Hash_element_expressionContext) RBRACE() antlr.TerminalNode {
	return s.GetToken(PerlParserRBRACE, 0)
}

func (s *Hash_element_expressionContext) AllExpression() []IExpressionContext {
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

func (s *Hash_element_expressionContext) Expression(i int) IExpressionContext {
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

type ArrayContext struct {
	ExpressionContext
}

func NewArrayContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *ArrayContext {
	p := &ArrayContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *ArrayContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *ArrayContext) ARRAY_VAR() antlr.TerminalNode {
	return s.GetToken(PerlParserARRAY_VAR, 0)
}

type Parenthesized_expressionContext struct {
	ExpressionContext
}

func NewParenthesized_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Parenthesized_expressionContext {
	p := &Parenthesized_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Parenthesized_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Parenthesized_expressionContext) LPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserLPAREN, 0)
}

func (s *Parenthesized_expressionContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Parenthesized_expressionContext) RPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserRPAREN, 0)
}

type Anonymous_hash_expressionContext struct {
	ExpressionContext
}

func NewAnonymous_hash_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Anonymous_hash_expressionContext {
	p := &Anonymous_hash_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Anonymous_hash_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Anonymous_hash_expressionContext) LBRACE() antlr.TerminalNode {
	return s.GetToken(PerlParserLBRACE, 0)
}

func (s *Anonymous_hash_expressionContext) RBRACE() antlr.TerminalNode {
	return s.GetToken(PerlParserRBRACE, 0)
}

func (s *Anonymous_hash_expressionContext) List_expression() IList_expressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IList_expressionContext); ok {
			return child
		}
	}
	return nil
}

type HashContext struct {
	ExpressionContext
}

func NewHashContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *HashContext {
	p := &HashContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *HashContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *HashContext) HASH_VAR() antlr.TerminalNode {
	return s.GetToken(PerlParserHASH_VAR, 0)
}

type Array_element_expressionContext struct {
	ExpressionContext
	array IExpressionContext
	index IExpressionContext
}

func NewArray_element_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Array_element_expressionContext {
	p := &Array_element_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Array_element_expressionContext) GetArray() IExpressionContext { return s.array }

func (s *Array_element_expressionContext) GetIndex() IExpressionContext { return s.index }

func (s *Array_element_expressionContext) SetArray(v IExpressionContext) { s.array = v }

func (s *Array_element_expressionContext) SetIndex(v IExpressionContext) { s.index = v }

func (s *Array_element_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Array_element_expressionContext) LBRACK() antlr.TerminalNode {
	return s.GetToken(PerlParserLBRACK, 0)
}

func (s *Array_element_expressionContext) RBRACK() antlr.TerminalNode {
	return s.GetToken(PerlParserRBRACK, 0)
}

func (s *Array_element_expressionContext) AllExpression() []IExpressionContext {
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

func (s *Array_element_expressionContext) Expression(i int) IExpressionContext {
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

func (p *PerlParser) Expression() (localctx IExpressionContext) {
	return p.expression(0)
}

func (p *PerlParser) expression(_p int) (localctx IExpressionContext) {
	this := p
	_ = this

	var _parentctx antlr.ParserRuleContext = p.GetParserRuleContext()

	_parentState := p.GetState()
	var _ruleEntry antlr.ParserRuleContext
	_entry, _reuseEntry := p.TakeRuleEntryContext(PerlParserRULE_expression)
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
	_startState := 30
	p.EnterRecursionRule(localctx, 30, PerlParserRULE_expression, _p)
	var _la int

	var _alt int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(240)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 24, p.GetParserRuleContext()) {
	case 1:
		localctx = NewFunction_call_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx

		{
			p.SetState(165)

			var _x = p.Bareword_ref()

			localctx.(*Function_call_expressionContext).function = _x
		}
		{
			p.SetState(166)
			p.MatchFast(PerlParserLPAREN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(168)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&1783425486530248826) != 0) || ((int64((_la-68)) & ^0x3f) == 0 && ((int64(1)<<(_la-68))&21) != 0) {
			{
				p.SetState(167)

				var _x = p.List_expression()

				localctx.(*Function_call_expressionContext).arguments = _x
			}

		}
		{
			p.SetState(170)
			p.MatchFast(PerlParserRPAREN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(172)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 16, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(171)
				p.Block_stmt()
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}

	case 2:
		localctx = NewAmbiguous_function_call_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(174)

			var _x = p.Bareword_ref()

			localctx.(*Ambiguous_function_call_expressionContext).function = _x
		}
		{
			p.SetState(175)

			var _x = p.expression(34)

			localctx.(*Ambiguous_function_call_expressionContext).arguments = _x
		}

	case 3:
		localctx = NewUnary_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(177)

			var _lt = p.GetTokenStream().LT(1)

			localctx.(*Unary_expressionContext).operator = _lt

			_la = p.GetTokenStream().LA(1)

			if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&1783425452438716416) != 0) {
				var _ri = p.GetErrorHandler().RecoverInline(p)

				localctx.(*Unary_expressionContext).operator = _ri
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}
		{
			p.SetState(178)

			var _x = p.expression(29)

			localctx.(*Unary_expressionContext).operand = _x
		}

	case 4:
		localctx = NewAnonymous_hash_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(179)
			p.MatchFast(PerlParserLBRACE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(181)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&1783425486530248826) != 0) || ((int64((_la-68)) & ^0x3f) == 0 && ((int64(1)<<(_la-68))&21) != 0) {
			{
				p.SetState(180)
				p.List_expression()
			}

		}
		{
			p.SetState(183)
			p.MatchFast(PerlParserRBRACE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 5:
		localctx = NewAnonymous_array_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(184)
			p.MatchFast(PerlParserLBRACK)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(186)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&1783425486530248826) != 0) || ((int64((_la-68)) & ^0x3f) == 0 && ((int64(1)<<(_la-68))&21) != 0) {
			{
				p.SetState(185)
				p.List_expression()
			}

		}
		{
			p.SetState(188)
			p.MatchFast(PerlParserRBRACK)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 6:
		localctx = NewParenthesized_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(189)
			p.MatchFast(PerlParserLPAREN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(190)
			p.expression(0)
		}
		{
			p.SetState(191)
			p.MatchFast(PerlParserRPAREN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 7:
		localctx = NewVariable_declarationContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(193)
			p.MatchFast(PerlParserMY)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(194)

			var _x = p.Decl_var()

			localctx.(*Variable_declarationContext)._decl_var = _x
		}
		localctx.(*Variable_declarationContext).variables = append(localctx.(*Variable_declarationContext).variables, localctx.(*Variable_declarationContext)._decl_var)
		p.SetState(199)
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
					p.SetState(195)
					p.MatchFast(PerlParserCOMMA)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(196)

					var _x = p.Decl_var()

					localctx.(*Variable_declarationContext)._decl_var = _x
				}
				localctx.(*Variable_declarationContext).variables = append(localctx.(*Variable_declarationContext).variables, localctx.(*Variable_declarationContext)._decl_var)

			}
			p.SetState(201)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 19, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}

	case 8:
		localctx = NewVariable_declarationContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(202)
			p.MatchFast(PerlParserOUR)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(203)

			var _x = p.Decl_var()

			localctx.(*Variable_declarationContext)._decl_var = _x
		}
		localctx.(*Variable_declarationContext).variables = append(localctx.(*Variable_declarationContext).variables, localctx.(*Variable_declarationContext)._decl_var)
		p.SetState(208)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 20, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
		for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
			if _alt == 1 {
				{
					p.SetState(204)
					p.MatchFast(PerlParserCOMMA)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(205)

					var _x = p.Decl_var()

					localctx.(*Variable_declarationContext)._decl_var = _x
				}
				localctx.(*Variable_declarationContext).variables = append(localctx.(*Variable_declarationContext).variables, localctx.(*Variable_declarationContext)._decl_var)

			}
			p.SetState(210)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 20, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}

	case 9:
		localctx = NewVariable_declarationContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(211)
			p.MatchFast(PerlParserLOCAL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(212)

			var _x = p.Decl_var()

			localctx.(*Variable_declarationContext)._decl_var = _x
		}
		localctx.(*Variable_declarationContext).variables = append(localctx.(*Variable_declarationContext).variables, localctx.(*Variable_declarationContext)._decl_var)
		p.SetState(217)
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
				{
					p.SetState(213)
					p.MatchFast(PerlParserCOMMA)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(214)

					var _x = p.Decl_var()

					localctx.(*Variable_declarationContext)._decl_var = _x
				}
				localctx.(*Variable_declarationContext).variables = append(localctx.(*Variable_declarationContext).variables, localctx.(*Variable_declarationContext)._decl_var)

			}
			p.SetState(219)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 21, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}

	case 10:
		localctx = NewVariable_declarationContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(220)
			p.MatchFast(PerlParserSTATE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(221)

			var _x = p.Decl_var()

			localctx.(*Variable_declarationContext)._decl_var = _x
		}
		localctx.(*Variable_declarationContext).variables = append(localctx.(*Variable_declarationContext).variables, localctx.(*Variable_declarationContext)._decl_var)
		p.SetState(226)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 22, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
		for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
			if _alt == 1 {
				{
					p.SetState(222)
					p.MatchFast(PerlParserCOMMA)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(223)

					var _x = p.Decl_var()

					localctx.(*Variable_declarationContext)._decl_var = _x
				}
				localctx.(*Variable_declarationContext).variables = append(localctx.(*Variable_declarationContext).variables, localctx.(*Variable_declarationContext)._decl_var)

			}
			p.SetState(228)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 22, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}

	case 11:
		localctx = NewReturn_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(229)
			p.MatchFast(PerlParserRETURN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(231)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 23, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(230)
				p.expression(0)
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}

	case 12:
		localctx = NewLoopex_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(233)

			var _lt = p.GetTokenStream().LT(1)

			localctx.(*Loopex_expressionContext).loopex = _lt

			_la = p.GetTokenStream().LA(1)

			if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&229376) != 0) {
				var _ri = p.GetErrorHandler().RecoverInline(p)

				localctx.(*Loopex_expressionContext).loopex = _ri
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

	case 13:
		localctx = NewScalarContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(234)
			p.MatchFast(PerlParserSCALAR)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 14:
		localctx = NewArrayContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(235)
			p.MatchFast(PerlParserARRAY_VAR)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 15:
		localctx = NewHashContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(236)
			p.MatchFast(PerlParserHASH_VAR)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 16:
		localctx = NewNumberContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(237)
			p.MatchFast(PerlParserNUMBER)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 17:
		localctx = NewString_literalContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(238)
			_la = p.GetTokenStream().LA(1)

			if !(_la == PerlParserDQ_STRING || _la == PerlParserSQ_STRING) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

	case 18:
		localctx = NewBarewordContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(239)
			p.MatchFast(PerlParserBARE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case antlr.ATNInvalidAltNumber:
		goto errorExit
	}
	p.GetParserRuleContext().SetStop(p.GetTokenStream().LT(-1))
	p.SetState(308)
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
			p.SetState(306)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 26, p.GetParserRuleContext()) {
			case 1:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(242)

				if !(p.Precpred(p.GetParserRuleContext(), 30)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 30)", ""))
					goto errorExit
				}
				{
					p.SetState(243)

					var _m = p.MatchFast(PerlParserPOW)

					localctx.(*Binary_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(244)

					var _x = p.expression(30)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 2:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(245)

				if !(p.Precpred(p.GetParserRuleContext(), 28)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 28)", ""))
					goto errorExit
				}
				{
					p.SetState(246)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&504403158265495552) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(247)

					var _x = p.expression(29)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 3:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(248)

				if !(p.Precpred(p.GetParserRuleContext(), 27)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 27)", ""))
					goto errorExit
				}
				{
					p.SetState(249)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&56294995342131200) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(250)

					var _x = p.expression(28)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 4:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(251)

				if !(p.Precpred(p.GetParserRuleContext(), 26)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 26)", ""))
					goto errorExit
				}
				{
					p.SetState(252)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !(_la == PerlParserLSHIFT || _la == PerlParserRSHIFT) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(253)

					var _x = p.expression(27)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 5:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(254)

				if !(p.Precpred(p.GetParserRuleContext(), 25)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 25)", ""))
					goto errorExit
				}
				{
					p.SetState(255)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&13514097416994816) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(256)

					var _x = p.expression(26)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 6:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(257)

				if !(p.Precpred(p.GetParserRuleContext(), 24)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 24)", ""))
					goto errorExit
				}
				{
					p.SetState(258)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&125829120) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(259)

					var _x = p.expression(25)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 7:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(260)

				if !(p.Precpred(p.GetParserRuleContext(), 23)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 23)", ""))
					goto errorExit
				}
				{
					p.SetState(261)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&31610965590016) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(262)

					var _x = p.expression(24)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 8:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(263)

				if !(p.Precpred(p.GetParserRuleContext(), 22)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 22)", ""))
					goto errorExit
				}
				{
					p.SetState(264)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2305843009213693952) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(265)

					var _x = p.expression(23)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 9:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(266)

				if !(p.Precpred(p.GetParserRuleContext(), 21)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 21)", ""))
					goto errorExit
				}
				{
					p.SetState(267)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !(_la == PerlParserAND || _la == PerlParserANDAND) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(268)

					var _x = p.expression(22)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 10:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(269)

				if !(p.Precpred(p.GetParserRuleContext(), 20)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 20)", ""))
					goto errorExit
				}
				{
					p.SetState(270)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !(_la == PerlParserOR || _la == PerlParserOROR) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(271)

					var _x = p.expression(21)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 11:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(272)

				if !(p.Precpred(p.GetParserRuleContext(), 19)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 19)", ""))
					goto errorExit
				}
				{
					p.SetState(273)

					var _m = p.MatchFast(PerlParserRANGE)

					localctx.(*Binary_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(274)

					var _x = p.expression(20)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 12:
				localctx = func() *Conditional_expressionContext {
					return NewConditional_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Conditional_expressionContext).condition = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(275)

				if !(p.Precpred(p.GetParserRuleContext(), 18)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 18)", ""))
					goto errorExit
				}
				{
					p.SetState(276)
					p.MatchFast(PerlParserQUESTION)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(277)

					var _x = p.expression(0)

					localctx.(*Conditional_expressionContext).consequent = _x
				}
				{
					p.SetState(278)
					p.MatchFast(PerlParserCOLON)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(279)

					var _x = p.expression(19)

					localctx.(*Conditional_expressionContext).alternative = _x
				}

			case 13:
				localctx = func() *Assignment_expressionContext {
					return NewAssignment_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Assignment_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(281)

				if !(p.Precpred(p.GetParserRuleContext(), 17)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 17)", ""))
					goto errorExit
				}
				{
					p.SetState(282)

					var _m = p.MatchFast(PerlParserASSIGN)

					localctx.(*Assignment_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(283)

					var _x = p.expression(17)

					localctx.(*Assignment_expressionContext).right = _x
				}

			case 14:
				localctx = func() *Assignment_expressionContext {
					return NewAssignment_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Assignment_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(284)

				if !(p.Precpred(p.GetParserRuleContext(), 16)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 16)", ""))
					goto errorExit
				}
				{
					p.SetState(285)

					var _m = p.MatchFast(PerlParserCOMPOUND_ASSIGN)

					localctx.(*Assignment_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(286)

					var _x = p.expression(17)

					localctx.(*Assignment_expressionContext).right = _x
				}

			case 15:
				localctx = func() *Array_element_expressionContext {
					return NewArray_element_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Array_element_expressionContext).array = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(287)

				if !(p.Precpred(p.GetParserRuleContext(), 33)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 33)", ""))
					goto errorExit
				}
				{
					p.SetState(288)
					p.MatchFast(PerlParserLBRACK)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(289)

					var _x = p.expression(0)

					localctx.(*Array_element_expressionContext).index = _x
				}
				{
					p.SetState(290)
					p.MatchFast(PerlParserRBRACK)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 16:
				localctx = func() *Hash_element_expressionContext {
					return NewHash_element_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Hash_element_expressionContext).hash = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(292)

				if !(p.Precpred(p.GetParserRuleContext(), 32)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 32)", ""))
					goto errorExit
				}
				{
					p.SetState(293)
					p.MatchFast(PerlParserLBRACE)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(294)

					var _x = p.expression(0)

					localctx.(*Hash_element_expressionContext).key = _x
				}
				{
					p.SetState(295)
					p.MatchFast(PerlParserRBRACE)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 17:
				localctx = func() *Method_call_expressionContext {
					return NewMethod_call_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Method_call_expressionContext).invocant = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(297)

				if !(p.Precpred(p.GetParserRuleContext(), 31)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 31)", ""))
					goto errorExit
				}
				{
					p.SetState(298)
					p.MatchFast(PerlParserARROW)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(299)

					var _x = p.Bareword_ref()

					localctx.(*Method_call_expressionContext).method = _x
				}
				{
					p.SetState(300)
					p.MatchFast(PerlParserLPAREN)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				p.SetState(302)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&1783425486530248826) != 0) || ((int64((_la-68)) & ^0x3f) == 0 && ((int64(1)<<(_la-68))&21) != 0) {
					{
						p.SetState(301)

						var _x = p.List_expression()

						localctx.(*Method_call_expressionContext).arguments = _x
					}

				}
				{
					p.SetState(304)
					p.MatchFast(PerlParserRPAREN)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

		}
		p.SetState(310)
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

func (p *PerlParser) Sempred(localctx antlr.RuleContext, ruleIndex, predIndex int) bool {
	switch ruleIndex {
	case 15:
		var t *ExpressionContext = nil
		if localctx != nil {
			t = localctx.(*ExpressionContext)
		}
		return p.Expression_Sempred(t, predIndex)

	default:
		panic("No predicate with index: " + fmt.Sprint(ruleIndex))
	}
}

func (p *PerlParser) Expression_Sempred(localctx antlr.RuleContext, predIndex int) bool {
	this := p
	_ = this

	switch predIndex {
	case 0:
		return p.Precpred(p.GetParserRuleContext(), 30)

	case 1:
		return p.Precpred(p.GetParserRuleContext(), 28)

	case 2:
		return p.Precpred(p.GetParserRuleContext(), 27)

	case 3:
		return p.Precpred(p.GetParserRuleContext(), 26)

	case 4:
		return p.Precpred(p.GetParserRuleContext(), 25)

	case 5:
		return p.Precpred(p.GetParserRuleContext(), 24)

	case 6:
		return p.Precpred(p.GetParserRuleContext(), 23)

	case 7:
		return p.Precpred(p.GetParserRuleContext(), 22)

	case 8:
		return p.Precpred(p.GetParserRuleContext(), 21)

	case 9:
		return p.Precpred(p.GetParserRuleContext(), 20)

	case 10:
		return p.Precpred(p.GetParserRuleContext(), 19)

	case 11:
		return p.Precpred(p.GetParserRuleContext(), 18)

	case 12:
		return p.Precpred(p.GetParserRuleContext(), 17)

	case 13:
		return p.Precpred(p.GetParserRuleContext(), 16)

	case 14:
		return p.Precpred(p.GetParserRuleContext(), 33)

	case 15:
		return p.Precpred(p.GetParserRuleContext(), 32)

	case 16:
		return p.Precpred(p.GetParserRuleContext(), 31)

	default:
		panic("No predicate with index: " + fmt.Sprint(predIndex))
	}
}
