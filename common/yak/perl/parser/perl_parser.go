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
		"", "", "'use'", "'package'", "'require'", "'no'", "'++'", "'--'", "'=>'",
		"'return'", "'sub'", "'my'", "'our'", "'local'", "'state'", "'if'",
		"'elsif'", "'else'", "'unless'", "'while'", "'until'", "'for'", "'foreach'",
		"'last'", "'next'", "'redo'", "'and'", "'or'", "'not'", "'eq'", "'ne'",
		"'lt'", "'le'", "'gt'", "'ge'", "'x'", "", "", "", "", "", "", "'shift'",
		"'pop'", "'push'", "'unshift'", "'keys'", "'values'", "'each'", "'defined'",
		"'exists'", "'delete'", "'scalar'", "'ref'", "'length'", "'chomp'",
		"'chop'", "'die'", "'warn'", "'join'", "'split'", "'sprintf'", "'int'",
		"'splice'", "'bless'", "'abs'", "'sqrt'", "'uc'", "'lc'", "", "", "'**'",
		"'='", "'=='", "'!='", "'<='", "'>='", "'<=>'", "'=~'", "'!~'", "'&&'",
		"'||'", "'<<'", "'>>'", "'->'", "'..'", "'.'", "'<'", "'>'", "'+'",
		"'-'", "'*'", "'/'", "'%'", "'!'", "'~'", "'&'", "'|'", "'^'", "'?'",
		"':'", "';'", "','", "'('", "')'", "'['", "']'", "'{'", "'}'",
	}
	staticData.SymbolicNames = []string{
		"", "OUTPUT", "USE", "PACKAGE", "REQUIRE", "NO", "INC", "DEC", "FAT_ARROW",
		"RETURN", "SUB", "MY", "OUR", "LOCAL", "STATE", "IF", "ELSIF", "ELSE",
		"UNLESS", "WHILE", "UNTIL", "FOR", "FOREACH", "LAST", "NEXT", "REDO",
		"AND", "OR", "NOT", "EQ_STR", "NE_STR", "LT_STR", "LE_STR", "GT_STR",
		"GE_STR", "OPWORD_X", "SCALAR", "ARRAY_VAR", "HASH_VAR", "DQ_STRING",
		"SQ_STRING", "NUMBER", "SHIFT_KW", "POP_KW", "PUSH_KW", "UNSHIFT_KW",
		"KEYS_KW", "VALUES_KW", "EACH_KW", "DEFINED_KW", "EXISTS_KW", "DELETE_KW",
		"SCALAR_KW", "REF_KW", "LENGTH_KW", "CHMP_KW", "CHOP_KW", "DIE_KW",
		"WARN_KW", "JOIN_KW", "SPLIT_KW", "SPRINTF_KW", "INT_KW", "SPLICE_KW",
		"BLESS_KW", "ABS_KW", "SQRT_KW", "UC_KW", "LC_KW", "BARE", "COMPOUND_ASSIGN",
		"POW", "ASSIGN", "EQ", "NEQ", "LE", "GE", "CMP", "MATCH", "NMATCH",
		"ANDAND", "OROR", "LSHIFT", "RSHIFT", "ARROW", "RANGE", "CONCAT", "LT",
		"GT", "PLUS", "MINUS", "STAR", "SLASH", "PERCENT", "BANG", "TILDE",
		"AMP", "PIPE", "CARET", "QUESTION", "COLON", "SEMI", "COMMA", "LPAREN",
		"RPAREN", "LBRACK", "RBRACK", "LBRACE", "RBRACE", "COMMENT", "WS", "ANY",
	}
	staticData.RuleNames = []string{
		"source_file", "statement", "other_statement", "import_statement", "postfix_conditional_statement",
		"expression_statement", "subroutine_declaration_statement", "block_stmt",
		"conditional_statement", "elsif_clause", "else_clause", "loop_statement",
		"cstyle_for_statement", "for_statement", "decl_var", "builtin_name",
		"bareword_ref", "output_command", "list_expression", "expression",
	}
	staticData.PredictionContextCache = antlr.NewPredictionContextCache()
	staticData.serializedATN = []int32{
		4, 1, 111, 417, 2, 0, 7, 0, 2, 1, 7, 1, 2, 2, 7, 2, 2, 3, 7, 3, 2, 4, 7,
		4, 2, 5, 7, 5, 2, 6, 7, 6, 2, 7, 7, 7, 2, 8, 7, 8, 2, 9, 7, 9, 2, 10, 7,
		10, 2, 11, 7, 11, 2, 12, 7, 12, 2, 13, 7, 13, 2, 14, 7, 14, 2, 15, 7, 15,
		2, 16, 7, 16, 2, 17, 7, 17, 2, 18, 7, 18, 2, 19, 7, 19, 1, 0, 1, 0, 5,
		0, 43, 8, 0, 10, 0, 12, 0, 46, 9, 0, 1, 0, 1, 0, 1, 1, 1, 1, 1, 1, 1, 1,
		1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 3, 1, 61, 8, 1, 1, 2, 4, 2, 64,
		8, 2, 11, 2, 12, 2, 65, 1, 3, 1, 3, 5, 3, 70, 8, 3, 10, 3, 12, 3, 73, 9,
		3, 1, 3, 1, 3, 1, 4, 1, 4, 1, 4, 1, 4, 1, 4, 1, 5, 1, 5, 1, 5, 1, 6, 1,
		6, 1, 6, 1, 6, 5, 6, 89, 8, 6, 10, 6, 12, 6, 92, 9, 6, 1, 6, 3, 6, 95,
		8, 6, 1, 6, 1, 6, 1, 7, 1, 7, 5, 7, 101, 8, 7, 10, 7, 12, 7, 104, 9, 7,
		1, 7, 1, 7, 1, 8, 1, 8, 1, 8, 1, 8, 1, 8, 1, 8, 5, 8, 114, 8, 8, 10, 8,
		12, 8, 117, 9, 8, 1, 8, 3, 8, 120, 8, 8, 1, 9, 1, 9, 1, 9, 1, 9, 1, 9,
		1, 9, 1, 10, 1, 10, 1, 10, 1, 11, 1, 11, 1, 11, 1, 11, 1, 11, 1, 11, 1,
		11, 1, 11, 1, 11, 1, 11, 1, 11, 1, 11, 3, 11, 143, 8, 11, 1, 12, 1, 12,
		1, 12, 3, 12, 148, 8, 12, 1, 12, 1, 12, 3, 12, 152, 8, 12, 1, 12, 1, 12,
		3, 12, 156, 8, 12, 1, 12, 1, 12, 1, 12, 1, 13, 1, 13, 3, 13, 163, 8, 13,
		1, 13, 3, 13, 166, 8, 13, 1, 13, 1, 13, 1, 13, 1, 13, 1, 13, 1, 14, 1,
		14, 1, 14, 1, 14, 1, 14, 1, 14, 1, 14, 5, 14, 180, 8, 14, 10, 14, 12, 14,
		183, 9, 14, 3, 14, 185, 8, 14, 1, 14, 3, 14, 188, 8, 14, 1, 15, 1, 15,
		1, 16, 1, 16, 1, 16, 1, 16, 5, 16, 196, 8, 16, 10, 16, 12, 16, 199, 9,
		16, 1, 16, 1, 16, 1, 16, 1, 16, 5, 16, 205, 8, 16, 10, 16, 12, 16, 208,
		9, 16, 1, 16, 3, 16, 211, 8, 16, 1, 17, 1, 17, 1, 18, 1, 18, 1, 18, 5,
		18, 218, 8, 18, 10, 18, 12, 18, 221, 9, 18, 1, 18, 3, 18, 224, 8, 18, 1,
		19, 1, 19, 1, 19, 1, 19, 3, 19, 230, 8, 19, 1, 19, 1, 19, 1, 19, 1, 19,
		1, 19, 3, 19, 237, 8, 19, 1, 19, 1, 19, 3, 19, 241, 8, 19, 1, 19, 1, 19,
		1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 3, 19, 254,
		8, 19, 1, 19, 1, 19, 1, 19, 3, 19, 259, 8, 19, 1, 19, 1, 19, 1, 19, 3,
		19, 264, 8, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 5, 19, 271, 8, 19, 10,
		19, 12, 19, 274, 9, 19, 1, 19, 1, 19, 1, 19, 1, 19, 5, 19, 280, 8, 19,
		10, 19, 12, 19, 283, 9, 19, 1, 19, 1, 19, 1, 19, 1, 19, 5, 19, 289, 8,
		19, 10, 19, 12, 19, 292, 9, 19, 1, 19, 1, 19, 1, 19, 1, 19, 5, 19, 298,
		8, 19, 10, 19, 12, 19, 301, 9, 19, 1, 19, 1, 19, 3, 19, 305, 8, 19, 1,
		19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19,
		1, 19, 1, 19, 1, 19, 1, 19, 5, 19, 322, 8, 19, 10, 19, 12, 19, 325, 9,
		19, 1, 19, 1, 19, 3, 19, 329, 8, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19,
		1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1,
		19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19,
		1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1,
		19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19,
		1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1,
		19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 3, 19, 395, 8, 19, 1, 19,
		3, 19, 398, 8, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1, 19, 1,
		19, 1, 19, 1, 19, 1, 19, 1, 19, 5, 19, 412, 8, 19, 10, 19, 12, 19, 415,
		9, 19, 1, 19, 0, 1, 38, 20, 0, 2, 4, 6, 8, 10, 12, 14, 16, 18, 20, 22,
		24, 26, 28, 30, 32, 34, 36, 38, 0, 21, 2, 0, 101, 101, 107, 108, 1, 0,
		2, 5, 1, 0, 101, 101, 2, 0, 15, 15, 18, 18, 1, 0, 104, 104, 1, 1, 108,
		108, 1, 0, 21, 22, 1, 0, 42, 68, 2, 0, 8, 8, 102, 102, 2, 0, 89, 90, 94,
		95, 1, 0, 23, 25, 1, 0, 39, 40, 2, 0, 35, 35, 91, 93, 2, 0, 86, 86, 89,
		90, 1, 0, 82, 83, 2, 0, 75, 76, 87, 88, 1, 0, 31, 34, 3, 0, 29, 30, 73,
		74, 77, 79, 1, 0, 96, 98, 2, 0, 26, 26, 80, 80, 2, 0, 27, 27, 81, 81, 491,
		0, 44, 1, 0, 0, 0, 2, 60, 1, 0, 0, 0, 4, 63, 1, 0, 0, 0, 6, 67, 1, 0, 0,
		0, 8, 76, 1, 0, 0, 0, 10, 81, 1, 0, 0, 0, 12, 84, 1, 0, 0, 0, 14, 98, 1,
		0, 0, 0, 16, 107, 1, 0, 0, 0, 18, 121, 1, 0, 0, 0, 20, 127, 1, 0, 0, 0,
		22, 142, 1, 0, 0, 0, 24, 144, 1, 0, 0, 0, 26, 160, 1, 0, 0, 0, 28, 187,
		1, 0, 0, 0, 30, 189, 1, 0, 0, 0, 32, 210, 1, 0, 0, 0, 34, 212, 1, 0, 0,
		0, 36, 214, 1, 0, 0, 0, 38, 328, 1, 0, 0, 0, 40, 43, 3, 2, 1, 0, 41, 43,
		5, 108, 0, 0, 42, 40, 1, 0, 0, 0, 42, 41, 1, 0, 0, 0, 43, 46, 1, 0, 0,
		0, 44, 42, 1, 0, 0, 0, 44, 45, 1, 0, 0, 0, 45, 47, 1, 0, 0, 0, 46, 44,
		1, 0, 0, 0, 47, 48, 5, 0, 0, 1, 48, 1, 1, 0, 0, 0, 49, 61, 3, 10, 5, 0,
		50, 61, 3, 12, 6, 0, 51, 61, 3, 16, 8, 0, 52, 61, 3, 22, 11, 0, 53, 61,
		3, 24, 12, 0, 54, 61, 3, 26, 13, 0, 55, 61, 3, 14, 7, 0, 56, 61, 3, 6,
		3, 0, 57, 61, 3, 8, 4, 0, 58, 61, 5, 101, 0, 0, 59, 61, 3, 4, 2, 0, 60,
		49, 1, 0, 0, 0, 60, 50, 1, 0, 0, 0, 60, 51, 1, 0, 0, 0, 60, 52, 1, 0, 0,
		0, 60, 53, 1, 0, 0, 0, 60, 54, 1, 0, 0, 0, 60, 55, 1, 0, 0, 0, 60, 56,
		1, 0, 0, 0, 60, 57, 1, 0, 0, 0, 60, 58, 1, 0, 0, 0, 60, 59, 1, 0, 0, 0,
		61, 3, 1, 0, 0, 0, 62, 64, 8, 0, 0, 0, 63, 62, 1, 0, 0, 0, 64, 65, 1, 0,
		0, 0, 65, 63, 1, 0, 0, 0, 65, 66, 1, 0, 0, 0, 66, 5, 1, 0, 0, 0, 67, 71,
		7, 1, 0, 0, 68, 70, 8, 2, 0, 0, 69, 68, 1, 0, 0, 0, 70, 73, 1, 0, 0, 0,
		71, 69, 1, 0, 0, 0, 71, 72, 1, 0, 0, 0, 72, 74, 1, 0, 0, 0, 73, 71, 1,
		0, 0, 0, 74, 75, 5, 101, 0, 0, 75, 7, 1, 0, 0, 0, 76, 77, 3, 38, 19, 0,
		77, 78, 7, 3, 0, 0, 78, 79, 3, 38, 19, 0, 79, 80, 5, 101, 0, 0, 80, 9,
		1, 0, 0, 0, 81, 82, 3, 38, 19, 0, 82, 83, 5, 101, 0, 0, 83, 11, 1, 0, 0,
		0, 84, 85, 5, 10, 0, 0, 85, 94, 3, 32, 16, 0, 86, 90, 5, 103, 0, 0, 87,
		89, 8, 4, 0, 0, 88, 87, 1, 0, 0, 0, 89, 92, 1, 0, 0, 0, 90, 88, 1, 0, 0,
		0, 90, 91, 1, 0, 0, 0, 91, 93, 1, 0, 0, 0, 92, 90, 1, 0, 0, 0, 93, 95,
		5, 104, 0, 0, 94, 86, 1, 0, 0, 0, 94, 95, 1, 0, 0, 0, 95, 96, 1, 0, 0,
		0, 96, 97, 3, 14, 7, 0, 97, 13, 1, 0, 0, 0, 98, 102, 5, 107, 0, 0, 99,
		101, 3, 2, 1, 0, 100, 99, 1, 0, 0, 0, 101, 104, 1, 0, 0, 0, 102, 100, 1,
		0, 0, 0, 102, 103, 1, 0, 0, 0, 103, 105, 1, 0, 0, 0, 104, 102, 1, 0, 0,
		0, 105, 106, 7, 5, 0, 0, 106, 15, 1, 0, 0, 0, 107, 108, 7, 3, 0, 0, 108,
		109, 5, 103, 0, 0, 109, 110, 3, 38, 19, 0, 110, 111, 5, 104, 0, 0, 111,
		115, 3, 14, 7, 0, 112, 114, 3, 18, 9, 0, 113, 112, 1, 0, 0, 0, 114, 117,
		1, 0, 0, 0, 115, 113, 1, 0, 0, 0, 115, 116, 1, 0, 0, 0, 116, 119, 1, 0,
		0, 0, 117, 115, 1, 0, 0, 0, 118, 120, 3, 20, 10, 0, 119, 118, 1, 0, 0,
		0, 119, 120, 1, 0, 0, 0, 120, 17, 1, 0, 0, 0, 121, 122, 5, 16, 0, 0, 122,
		123, 5, 103, 0, 0, 123, 124, 3, 38, 19, 0, 124, 125, 5, 104, 0, 0, 125,
		126, 3, 14, 7, 0, 126, 19, 1, 0, 0, 0, 127, 128, 5, 17, 0, 0, 128, 129,
		3, 14, 7, 0, 129, 21, 1, 0, 0, 0, 130, 131, 5, 19, 0, 0, 131, 132, 5, 103,
		0, 0, 132, 133, 3, 38, 19, 0, 133, 134, 5, 104, 0, 0, 134, 135, 3, 14,
		7, 0, 135, 143, 1, 0, 0, 0, 136, 137, 5, 20, 0, 0, 137, 138, 5, 103, 0,
		0, 138, 139, 3, 38, 19, 0, 139, 140, 5, 104, 0, 0, 140, 141, 3, 14, 7,
		0, 141, 143, 1, 0, 0, 0, 142, 130, 1, 0, 0, 0, 142, 136, 1, 0, 0, 0, 143,
		23, 1, 0, 0, 0, 144, 145, 5, 21, 0, 0, 145, 147, 5, 103, 0, 0, 146, 148,
		3, 38, 19, 0, 147, 146, 1, 0, 0, 0, 147, 148, 1, 0, 0, 0, 148, 149, 1,
		0, 0, 0, 149, 151, 5, 101, 0, 0, 150, 152, 3, 38, 19, 0, 151, 150, 1, 0,
		0, 0, 151, 152, 1, 0, 0, 0, 152, 153, 1, 0, 0, 0, 153, 155, 5, 101, 0,
		0, 154, 156, 3, 38, 19, 0, 155, 154, 1, 0, 0, 0, 155, 156, 1, 0, 0, 0,
		156, 157, 1, 0, 0, 0, 157, 158, 5, 104, 0, 0, 158, 159, 3, 14, 7, 0, 159,
		25, 1, 0, 0, 0, 160, 162, 7, 6, 0, 0, 161, 163, 5, 11, 0, 0, 162, 161,
		1, 0, 0, 0, 162, 163, 1, 0, 0, 0, 163, 165, 1, 0, 0, 0, 164, 166, 3, 28,
		14, 0, 165, 164, 1, 0, 0, 0, 165, 166, 1, 0, 0, 0, 166, 167, 1, 0, 0, 0,
		167, 168, 5, 103, 0, 0, 168, 169, 3, 36, 18, 0, 169, 170, 5, 104, 0, 0,
		170, 171, 3, 14, 7, 0, 171, 27, 1, 0, 0, 0, 172, 188, 5, 36, 0, 0, 173,
		188, 5, 37, 0, 0, 174, 188, 5, 38, 0, 0, 175, 184, 5, 103, 0, 0, 176, 181,
		3, 28, 14, 0, 177, 178, 5, 102, 0, 0, 178, 180, 3, 28, 14, 0, 179, 177,
		1, 0, 0, 0, 180, 183, 1, 0, 0, 0, 181, 179, 1, 0, 0, 0, 181, 182, 1, 0,
		0, 0, 182, 185, 1, 0, 0, 0, 183, 181, 1, 0, 0, 0, 184, 176, 1, 0, 0, 0,
		184, 185, 1, 0, 0, 0, 185, 186, 1, 0, 0, 0, 186, 188, 5, 104, 0, 0, 187,
		172, 1, 0, 0, 0, 187, 173, 1, 0, 0, 0, 187, 174, 1, 0, 0, 0, 187, 175,
		1, 0, 0, 0, 188, 29, 1, 0, 0, 0, 189, 190, 7, 7, 0, 0, 190, 31, 1, 0, 0,
		0, 191, 197, 5, 69, 0, 0, 192, 193, 5, 100, 0, 0, 193, 194, 5, 100, 0,
		0, 194, 196, 5, 69, 0, 0, 195, 192, 1, 0, 0, 0, 196, 199, 1, 0, 0, 0, 197,
		195, 1, 0, 0, 0, 197, 198, 1, 0, 0, 0, 198, 211, 1, 0, 0, 0, 199, 197,
		1, 0, 0, 0, 200, 206, 3, 30, 15, 0, 201, 202, 5, 100, 0, 0, 202, 203, 5,
		100, 0, 0, 203, 205, 5, 69, 0, 0, 204, 201, 1, 0, 0, 0, 205, 208, 1, 0,
		0, 0, 206, 204, 1, 0, 0, 0, 206, 207, 1, 0, 0, 0, 207, 211, 1, 0, 0, 0,
		208, 206, 1, 0, 0, 0, 209, 211, 3, 34, 17, 0, 210, 191, 1, 0, 0, 0, 210,
		200, 1, 0, 0, 0, 210, 209, 1, 0, 0, 0, 211, 33, 1, 0, 0, 0, 212, 213, 5,
		1, 0, 0, 213, 35, 1, 0, 0, 0, 214, 219, 3, 38, 19, 0, 215, 216, 7, 8, 0,
		0, 216, 218, 3, 38, 19, 0, 217, 215, 1, 0, 0, 0, 218, 221, 1, 0, 0, 0,
		219, 217, 1, 0, 0, 0, 219, 220, 1, 0, 0, 0, 220, 223, 1, 0, 0, 0, 221,
		219, 1, 0, 0, 0, 222, 224, 5, 102, 0, 0, 223, 222, 1, 0, 0, 0, 223, 224,
		1, 0, 0, 0, 224, 37, 1, 0, 0, 0, 225, 226, 6, 19, -1, 0, 226, 227, 3, 32,
		16, 0, 227, 229, 5, 103, 0, 0, 228, 230, 3, 36, 18, 0, 229, 228, 1, 0,
		0, 0, 229, 230, 1, 0, 0, 0, 230, 231, 1, 0, 0, 0, 231, 232, 5, 104, 0,
		0, 232, 329, 1, 0, 0, 0, 233, 240, 3, 30, 15, 0, 234, 236, 5, 103, 0, 0,
		235, 237, 3, 36, 18, 0, 236, 235, 1, 0, 0, 0, 236, 237, 1, 0, 0, 0, 237,
		238, 1, 0, 0, 0, 238, 241, 5, 104, 0, 0, 239, 241, 3, 36, 18, 0, 240, 234,
		1, 0, 0, 0, 240, 239, 1, 0, 0, 0, 240, 241, 1, 0, 0, 0, 241, 329, 1, 0,
		0, 0, 242, 243, 3, 34, 17, 0, 243, 244, 3, 36, 18, 0, 244, 329, 1, 0, 0,
		0, 245, 246, 5, 6, 0, 0, 246, 329, 3, 38, 19, 40, 247, 248, 5, 7, 0, 0,
		248, 329, 3, 38, 19, 39, 249, 250, 7, 9, 0, 0, 250, 329, 3, 38, 19, 32,
		251, 253, 5, 107, 0, 0, 252, 254, 3, 36, 18, 0, 253, 252, 1, 0, 0, 0, 253,
		254, 1, 0, 0, 0, 254, 255, 1, 0, 0, 0, 255, 329, 5, 108, 0, 0, 256, 258,
		5, 105, 0, 0, 257, 259, 3, 36, 18, 0, 258, 257, 1, 0, 0, 0, 258, 259, 1,
		0, 0, 0, 259, 260, 1, 0, 0, 0, 260, 329, 5, 106, 0, 0, 261, 263, 5, 103,
		0, 0, 262, 264, 3, 36, 18, 0, 263, 262, 1, 0, 0, 0, 263, 264, 1, 0, 0,
		0, 264, 265, 1, 0, 0, 0, 265, 329, 5, 104, 0, 0, 266, 267, 5, 11, 0, 0,
		267, 272, 3, 28, 14, 0, 268, 269, 5, 102, 0, 0, 269, 271, 3, 28, 14, 0,
		270, 268, 1, 0, 0, 0, 271, 274, 1, 0, 0, 0, 272, 270, 1, 0, 0, 0, 272,
		273, 1, 0, 0, 0, 273, 329, 1, 0, 0, 0, 274, 272, 1, 0, 0, 0, 275, 276,
		5, 12, 0, 0, 276, 281, 3, 28, 14, 0, 277, 278, 5, 102, 0, 0, 278, 280,
		3, 28, 14, 0, 279, 277, 1, 0, 0, 0, 280, 283, 1, 0, 0, 0, 281, 279, 1,
		0, 0, 0, 281, 282, 1, 0, 0, 0, 282, 329, 1, 0, 0, 0, 283, 281, 1, 0, 0,
		0, 284, 285, 5, 13, 0, 0, 285, 290, 3, 28, 14, 0, 286, 287, 5, 102, 0,
		0, 287, 289, 3, 28, 14, 0, 288, 286, 1, 0, 0, 0, 289, 292, 1, 0, 0, 0,
		290, 288, 1, 0, 0, 0, 290, 291, 1, 0, 0, 0, 291, 329, 1, 0, 0, 0, 292,
		290, 1, 0, 0, 0, 293, 294, 5, 14, 0, 0, 294, 299, 3, 28, 14, 0, 295, 296,
		5, 102, 0, 0, 296, 298, 3, 28, 14, 0, 297, 295, 1, 0, 0, 0, 298, 301, 1,
		0, 0, 0, 299, 297, 1, 0, 0, 0, 299, 300, 1, 0, 0, 0, 300, 329, 1, 0, 0,
		0, 301, 299, 1, 0, 0, 0, 302, 304, 5, 9, 0, 0, 303, 305, 3, 38, 19, 0,
		304, 303, 1, 0, 0, 0, 304, 305, 1, 0, 0, 0, 305, 329, 1, 0, 0, 0, 306,
		307, 5, 10, 0, 0, 307, 329, 3, 14, 7, 0, 308, 329, 7, 10, 0, 0, 309, 329,
		5, 36, 0, 0, 310, 329, 5, 37, 0, 0, 311, 329, 5, 38, 0, 0, 312, 329, 5,
		41, 0, 0, 313, 329, 7, 11, 0, 0, 314, 315, 5, 69, 0, 0, 315, 316, 5, 100,
		0, 0, 316, 317, 5, 100, 0, 0, 317, 323, 5, 69, 0, 0, 318, 319, 5, 100,
		0, 0, 319, 320, 5, 100, 0, 0, 320, 322, 5, 69, 0, 0, 321, 318, 1, 0, 0,
		0, 322, 325, 1, 0, 0, 0, 323, 321, 1, 0, 0, 0, 323, 324, 1, 0, 0, 0, 324,
		329, 1, 0, 0, 0, 325, 323, 1, 0, 0, 0, 326, 329, 5, 69, 0, 0, 327, 329,
		5, 35, 0, 0, 328, 225, 1, 0, 0, 0, 328, 233, 1, 0, 0, 0, 328, 242, 1, 0,
		0, 0, 328, 245, 1, 0, 0, 0, 328, 247, 1, 0, 0, 0, 328, 249, 1, 0, 0, 0,
		328, 251, 1, 0, 0, 0, 328, 256, 1, 0, 0, 0, 328, 261, 1, 0, 0, 0, 328,
		266, 1, 0, 0, 0, 328, 275, 1, 0, 0, 0, 328, 284, 1, 0, 0, 0, 328, 293,
		1, 0, 0, 0, 328, 302, 1, 0, 0, 0, 328, 306, 1, 0, 0, 0, 328, 308, 1, 0,
		0, 0, 328, 309, 1, 0, 0, 0, 328, 310, 1, 0, 0, 0, 328, 311, 1, 0, 0, 0,
		328, 312, 1, 0, 0, 0, 328, 313, 1, 0, 0, 0, 328, 314, 1, 0, 0, 0, 328,
		326, 1, 0, 0, 0, 328, 327, 1, 0, 0, 0, 329, 413, 1, 0, 0, 0, 330, 331,
		10, 33, 0, 0, 331, 332, 5, 71, 0, 0, 332, 412, 3, 38, 19, 33, 333, 334,
		10, 31, 0, 0, 334, 335, 7, 12, 0, 0, 335, 412, 3, 38, 19, 32, 336, 337,
		10, 30, 0, 0, 337, 338, 7, 13, 0, 0, 338, 412, 3, 38, 19, 31, 339, 340,
		10, 29, 0, 0, 340, 341, 7, 14, 0, 0, 341, 412, 3, 38, 19, 30, 342, 343,
		10, 28, 0, 0, 343, 344, 7, 15, 0, 0, 344, 412, 3, 38, 19, 29, 345, 346,
		10, 27, 0, 0, 346, 347, 7, 16, 0, 0, 347, 412, 3, 38, 19, 28, 348, 349,
		10, 26, 0, 0, 349, 350, 7, 17, 0, 0, 350, 412, 3, 38, 19, 27, 351, 352,
		10, 25, 0, 0, 352, 353, 7, 18, 0, 0, 353, 412, 3, 38, 19, 26, 354, 355,
		10, 24, 0, 0, 355, 356, 7, 19, 0, 0, 356, 412, 3, 38, 19, 25, 357, 358,
		10, 23, 0, 0, 358, 359, 7, 20, 0, 0, 359, 412, 3, 38, 19, 24, 360, 361,
		10, 22, 0, 0, 361, 362, 5, 85, 0, 0, 362, 412, 3, 38, 19, 23, 363, 364,
		10, 21, 0, 0, 364, 365, 5, 99, 0, 0, 365, 366, 3, 38, 19, 0, 366, 367,
		5, 100, 0, 0, 367, 368, 3, 38, 19, 22, 368, 412, 1, 0, 0, 0, 369, 370,
		10, 20, 0, 0, 370, 371, 5, 72, 0, 0, 371, 412, 3, 38, 19, 20, 372, 373,
		10, 19, 0, 0, 373, 374, 5, 70, 0, 0, 374, 412, 3, 38, 19, 20, 375, 376,
		10, 42, 0, 0, 376, 412, 5, 6, 0, 0, 377, 378, 10, 41, 0, 0, 378, 412, 5,
		7, 0, 0, 379, 380, 10, 38, 0, 0, 380, 381, 5, 105, 0, 0, 381, 382, 3, 38,
		19, 0, 382, 383, 5, 106, 0, 0, 383, 412, 1, 0, 0, 0, 384, 385, 10, 37,
		0, 0, 385, 386, 5, 107, 0, 0, 386, 387, 3, 38, 19, 0, 387, 388, 5, 108,
		0, 0, 388, 412, 1, 0, 0, 0, 389, 390, 10, 36, 0, 0, 390, 391, 5, 84, 0,
		0, 391, 397, 3, 32, 16, 0, 392, 394, 5, 103, 0, 0, 393, 395, 3, 36, 18,
		0, 394, 393, 1, 0, 0, 0, 394, 395, 1, 0, 0, 0, 395, 396, 1, 0, 0, 0, 396,
		398, 5, 104, 0, 0, 397, 392, 1, 0, 0, 0, 397, 398, 1, 0, 0, 0, 398, 412,
		1, 0, 0, 0, 399, 400, 10, 35, 0, 0, 400, 401, 5, 84, 0, 0, 401, 402, 5,
		107, 0, 0, 402, 403, 3, 38, 19, 0, 403, 404, 5, 108, 0, 0, 404, 412, 1,
		0, 0, 0, 405, 406, 10, 34, 0, 0, 406, 407, 5, 84, 0, 0, 407, 408, 5, 105,
		0, 0, 408, 409, 3, 38, 19, 0, 409, 410, 5, 106, 0, 0, 410, 412, 1, 0, 0,
		0, 411, 330, 1, 0, 0, 0, 411, 333, 1, 0, 0, 0, 411, 336, 1, 0, 0, 0, 411,
		339, 1, 0, 0, 0, 411, 342, 1, 0, 0, 0, 411, 345, 1, 0, 0, 0, 411, 348,
		1, 0, 0, 0, 411, 351, 1, 0, 0, 0, 411, 354, 1, 0, 0, 0, 411, 357, 1, 0,
		0, 0, 411, 360, 1, 0, 0, 0, 411, 363, 1, 0, 0, 0, 411, 369, 1, 0, 0, 0,
		411, 372, 1, 0, 0, 0, 411, 375, 1, 0, 0, 0, 411, 377, 1, 0, 0, 0, 411,
		379, 1, 0, 0, 0, 411, 384, 1, 0, 0, 0, 411, 389, 1, 0, 0, 0, 411, 399,
		1, 0, 0, 0, 411, 405, 1, 0, 0, 0, 412, 415, 1, 0, 0, 0, 413, 411, 1, 0,
		0, 0, 413, 414, 1, 0, 0, 0, 414, 39, 1, 0, 0, 0, 415, 413, 1, 0, 0, 0,
		41, 42, 44, 60, 65, 71, 90, 94, 102, 115, 119, 142, 147, 151, 155, 162,
		165, 181, 184, 187, 197, 206, 210, 219, 223, 229, 236, 240, 253, 258, 263,
		272, 281, 290, 299, 304, 323, 328, 394, 397, 411, 413,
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
	PerlParserOUTPUT          = 1
	PerlParserUSE             = 2
	PerlParserPACKAGE         = 3
	PerlParserREQUIRE         = 4
	PerlParserNO              = 5
	PerlParserINC             = 6
	PerlParserDEC             = 7
	PerlParserFAT_ARROW       = 8
	PerlParserRETURN          = 9
	PerlParserSUB             = 10
	PerlParserMY              = 11
	PerlParserOUR             = 12
	PerlParserLOCAL           = 13
	PerlParserSTATE           = 14
	PerlParserIF              = 15
	PerlParserELSIF           = 16
	PerlParserELSE            = 17
	PerlParserUNLESS          = 18
	PerlParserWHILE           = 19
	PerlParserUNTIL           = 20
	PerlParserFOR             = 21
	PerlParserFOREACH         = 22
	PerlParserLAST            = 23
	PerlParserNEXT            = 24
	PerlParserREDO            = 25
	PerlParserAND             = 26
	PerlParserOR              = 27
	PerlParserNOT             = 28
	PerlParserEQ_STR          = 29
	PerlParserNE_STR          = 30
	PerlParserLT_STR          = 31
	PerlParserLE_STR          = 32
	PerlParserGT_STR          = 33
	PerlParserGE_STR          = 34
	PerlParserOPWORD_X        = 35
	PerlParserSCALAR          = 36
	PerlParserARRAY_VAR       = 37
	PerlParserHASH_VAR        = 38
	PerlParserDQ_STRING       = 39
	PerlParserSQ_STRING       = 40
	PerlParserNUMBER          = 41
	PerlParserSHIFT_KW        = 42
	PerlParserPOP_KW          = 43
	PerlParserPUSH_KW         = 44
	PerlParserUNSHIFT_KW      = 45
	PerlParserKEYS_KW         = 46
	PerlParserVALUES_KW       = 47
	PerlParserEACH_KW         = 48
	PerlParserDEFINED_KW      = 49
	PerlParserEXISTS_KW       = 50
	PerlParserDELETE_KW       = 51
	PerlParserSCALAR_KW       = 52
	PerlParserREF_KW          = 53
	PerlParserLENGTH_KW       = 54
	PerlParserCHMP_KW         = 55
	PerlParserCHOP_KW         = 56
	PerlParserDIE_KW          = 57
	PerlParserWARN_KW         = 58
	PerlParserJOIN_KW         = 59
	PerlParserSPLIT_KW        = 60
	PerlParserSPRINTF_KW      = 61
	PerlParserINT_KW          = 62
	PerlParserSPLICE_KW       = 63
	PerlParserBLESS_KW        = 64
	PerlParserABS_KW          = 65
	PerlParserSQRT_KW         = 66
	PerlParserUC_KW           = 67
	PerlParserLC_KW           = 68
	PerlParserBARE            = 69
	PerlParserCOMPOUND_ASSIGN = 70
	PerlParserPOW             = 71
	PerlParserASSIGN          = 72
	PerlParserEQ              = 73
	PerlParserNEQ             = 74
	PerlParserLE              = 75
	PerlParserGE              = 76
	PerlParserCMP             = 77
	PerlParserMATCH           = 78
	PerlParserNMATCH          = 79
	PerlParserANDAND          = 80
	PerlParserOROR            = 81
	PerlParserLSHIFT          = 82
	PerlParserRSHIFT          = 83
	PerlParserARROW           = 84
	PerlParserRANGE           = 85
	PerlParserCONCAT          = 86
	PerlParserLT              = 87
	PerlParserGT              = 88
	PerlParserPLUS            = 89
	PerlParserMINUS           = 90
	PerlParserSTAR            = 91
	PerlParserSLASH           = 92
	PerlParserPERCENT         = 93
	PerlParserBANG            = 94
	PerlParserTILDE           = 95
	PerlParserAMP             = 96
	PerlParserPIPE            = 97
	PerlParserCARET           = 98
	PerlParserQUESTION        = 99
	PerlParserCOLON           = 100
	PerlParserSEMI            = 101
	PerlParserCOMMA           = 102
	PerlParserLPAREN          = 103
	PerlParserRPAREN          = 104
	PerlParserLBRACK          = 105
	PerlParserRBRACK          = 106
	PerlParserLBRACE          = 107
	PerlParserRBRACE          = 108
	PerlParserCOMMENT         = 109
	PerlParserWS              = 110
	PerlParserANY             = 111
)

// PerlParser rules.
const (
	PerlParserRULE_source_file                      = 0
	PerlParserRULE_statement                        = 1
	PerlParserRULE_other_statement                  = 2
	PerlParserRULE_import_statement                 = 3
	PerlParserRULE_postfix_conditional_statement    = 4
	PerlParserRULE_expression_statement             = 5
	PerlParserRULE_subroutine_declaration_statement = 6
	PerlParserRULE_block_stmt                       = 7
	PerlParserRULE_conditional_statement            = 8
	PerlParserRULE_elsif_clause                     = 9
	PerlParserRULE_else_clause                      = 10
	PerlParserRULE_loop_statement                   = 11
	PerlParserRULE_cstyle_for_statement             = 12
	PerlParserRULE_for_statement                    = 13
	PerlParserRULE_decl_var                         = 14
	PerlParserRULE_builtin_name                     = 15
	PerlParserRULE_bareword_ref                     = 16
	PerlParserRULE_output_command                   = 17
	PerlParserRULE_list_expression                  = 18
	PerlParserRULE_expression                       = 19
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
	AllRBRACE() []antlr.TerminalNode
	RBRACE(i int) antlr.TerminalNode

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

func (s *Source_fileContext) AllRBRACE() []antlr.TerminalNode {
	return s.GetTokens(PerlParserRBRACE)
}

func (s *Source_fileContext) RBRACE(i int) antlr.TerminalNode {
	return s.GetToken(PerlParserRBRACE, i)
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
	p.SetState(44)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&281474976710655) != 0) {
		p.SetState(42)
		{
			_lookahead := p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			switch _lookahead {
			case PerlParserOUTPUT, PerlParserUSE, PerlParserPACKAGE, PerlParserREQUIRE, PerlParserNO, PerlParserINC, PerlParserDEC, PerlParserFAT_ARROW, PerlParserRETURN, PerlParserSUB, PerlParserMY, PerlParserOUR, PerlParserLOCAL, PerlParserSTATE, PerlParserIF, PerlParserELSIF, PerlParserELSE, PerlParserUNLESS, PerlParserWHILE, PerlParserUNTIL, PerlParserFOR, PerlParserFOREACH, PerlParserLAST, PerlParserNEXT, PerlParserREDO, PerlParserAND, PerlParserOR, PerlParserNOT, PerlParserEQ_STR, PerlParserNE_STR, PerlParserLT_STR, PerlParserLE_STR, PerlParserGT_STR, PerlParserGE_STR, PerlParserOPWORD_X, PerlParserSCALAR, PerlParserARRAY_VAR, PerlParserHASH_VAR, PerlParserDQ_STRING, PerlParserSQ_STRING, PerlParserNUMBER, PerlParserSHIFT_KW, PerlParserPOP_KW, PerlParserPUSH_KW, PerlParserUNSHIFT_KW, PerlParserKEYS_KW, PerlParserVALUES_KW, PerlParserEACH_KW, PerlParserDEFINED_KW, PerlParserEXISTS_KW, PerlParserDELETE_KW, PerlParserSCALAR_KW, PerlParserREF_KW, PerlParserLENGTH_KW, PerlParserCHMP_KW, PerlParserCHOP_KW, PerlParserDIE_KW, PerlParserWARN_KW, PerlParserJOIN_KW, PerlParserSPLIT_KW, PerlParserSPRINTF_KW, PerlParserINT_KW, PerlParserSPLICE_KW, PerlParserBLESS_KW, PerlParserABS_KW, PerlParserSQRT_KW, PerlParserUC_KW, PerlParserLC_KW, PerlParserBARE, PerlParserCOMPOUND_ASSIGN, PerlParserPOW, PerlParserASSIGN, PerlParserEQ, PerlParserNEQ, PerlParserLE, PerlParserGE, PerlParserCMP, PerlParserMATCH, PerlParserNMATCH, PerlParserANDAND, PerlParserOROR, PerlParserLSHIFT, PerlParserRSHIFT, PerlParserARROW, PerlParserRANGE, PerlParserCONCAT, PerlParserLT, PerlParserGT, PerlParserPLUS, PerlParserMINUS, PerlParserSTAR, PerlParserSLASH, PerlParserPERCENT, PerlParserBANG, PerlParserTILDE, PerlParserAMP, PerlParserPIPE, PerlParserCARET, PerlParserQUESTION, PerlParserCOLON, PerlParserSEMI, PerlParserCOMMA, PerlParserLPAREN, PerlParserRPAREN, PerlParserLBRACK, PerlParserRBRACK, PerlParserLBRACE, PerlParserCOMMENT, PerlParserWS, PerlParserANY:
				{
					p.SetState(40)
					p.Statement()
				}

			case PerlParserRBRACE:
				{
					p.SetState(41)
					p.MatchFast(PerlParserRBRACE)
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

		p.SetState(46)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(47)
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
	Import_statement() IImport_statementContext
	Postfix_conditional_statement() IPostfix_conditional_statementContext
	SEMI() antlr.TerminalNode
	Other_statement() IOther_statementContext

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

func (s *StatementContext) Import_statement() IImport_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IImport_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *StatementContext) Postfix_conditional_statement() IPostfix_conditional_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IPostfix_conditional_statementContext); ok {
			return child
		}
	}
	return nil
}

func (s *StatementContext) SEMI() antlr.TerminalNode {
	return s.GetToken(PerlParserSEMI, 0)
}

func (s *StatementContext) Other_statement() IOther_statementContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IOther_statementContext); ok {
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

func (p *PerlParser) Statement() (localctx IStatementContext) {
	this := p
	_ = this

	localctx = NewStatementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 2, PerlParserRULE_statement)
	p.SetState(60)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 2, p.GetParserRuleContext()) {
	case 1:
		p.EnterOuterAlt(localctx, 1)
		{
			p.SetState(49)
			p.Expression_statement()
		}

	case 2:
		p.EnterOuterAlt(localctx, 2)
		{
			p.SetState(50)
			p.Subroutine_declaration_statement()
		}

	case 3:
		p.EnterOuterAlt(localctx, 3)
		{
			p.SetState(51)
			p.Conditional_statement()
		}

	case 4:
		p.EnterOuterAlt(localctx, 4)
		{
			p.SetState(52)
			p.Loop_statement()
		}

	case 5:
		p.EnterOuterAlt(localctx, 5)
		{
			p.SetState(53)
			p.Cstyle_for_statement()
		}

	case 6:
		p.EnterOuterAlt(localctx, 6)
		{
			p.SetState(54)
			p.For_statement()
		}

	case 7:
		p.EnterOuterAlt(localctx, 7)
		{
			p.SetState(55)
			p.Block_stmt()
		}

	case 8:
		p.EnterOuterAlt(localctx, 8)
		{
			p.SetState(56)
			p.Import_statement()
		}

	case 9:
		p.EnterOuterAlt(localctx, 9)
		{
			p.SetState(57)
			p.Postfix_conditional_statement()
		}

	case 10:
		p.EnterOuterAlt(localctx, 10)
		{
			p.SetState(58)
			p.MatchFast(PerlParserSEMI)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 11:
		p.EnterOuterAlt(localctx, 11)
		{
			p.SetState(59)
			p.Other_statement()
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

// IOther_statementContext is an interface to support dynamic dispatch.
type IOther_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllSEMI() []antlr.TerminalNode
	SEMI(i int) antlr.TerminalNode
	AllLBRACE() []antlr.TerminalNode
	LBRACE(i int) antlr.TerminalNode
	AllRBRACE() []antlr.TerminalNode
	RBRACE(i int) antlr.TerminalNode

	// IsOther_statementContext differentiates from other interfaces.
	IsOther_statementContext()
}

type Other_statementContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyOther_statementContext() *Other_statementContext {
	var p = new(Other_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_other_statement
	return p
}

func InitEmptyOther_statementContext(p *Other_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_other_statement
}

func (*Other_statementContext) IsOther_statementContext() {}

func NewOther_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Other_statementContext {
	var p = new(Other_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_other_statement

	return p
}

func (s *Other_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *Other_statementContext) AllSEMI() []antlr.TerminalNode {
	return s.GetTokens(PerlParserSEMI)
}

func (s *Other_statementContext) SEMI(i int) antlr.TerminalNode {
	return s.GetToken(PerlParserSEMI, i)
}

func (s *Other_statementContext) AllLBRACE() []antlr.TerminalNode {
	return s.GetTokens(PerlParserLBRACE)
}

func (s *Other_statementContext) LBRACE(i int) antlr.TerminalNode {
	return s.GetToken(PerlParserLBRACE, i)
}

func (s *Other_statementContext) AllRBRACE() []antlr.TerminalNode {
	return s.GetTokens(PerlParserRBRACE)
}

func (s *Other_statementContext) RBRACE(i int) antlr.TerminalNode {
	return s.GetToken(PerlParserRBRACE, i)
}

func (s *Other_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Other_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *PerlParser) Other_statement() (localctx IOther_statementContext) {
	this := p
	_ = this

	localctx = NewOther_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 4, PerlParserRULE_other_statement)
	var _la int

	var _alt int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(63)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}
	_alt = 1
	for ok := true; ok; ok = _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
		switch _alt {
		case 1:
			{
				p.SetState(62)
				_la = p.GetTokenStream().LA(1)

				if _la <= 0 || ((int64((_la-101)) & ^0x3f) == 0 && ((int64(1)<<(_la-101))&193) != 0) {
					p.GetErrorHandler().RecoverInline(p)
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}

		default:
			p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
			goto errorExit
		}

		p.SetState(65)
		p.SyncParser(p)
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 3, p.GetParserRuleContext())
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

// IImport_statementContext is an interface to support dynamic dispatch.
type IImport_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllSEMI() []antlr.TerminalNode
	SEMI(i int) antlr.TerminalNode
	USE() antlr.TerminalNode
	PACKAGE() antlr.TerminalNode
	REQUIRE() antlr.TerminalNode
	NO() antlr.TerminalNode

	// IsImport_statementContext differentiates from other interfaces.
	IsImport_statementContext()
}

type Import_statementContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyImport_statementContext() *Import_statementContext {
	var p = new(Import_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_import_statement
	return p
}

func InitEmptyImport_statementContext(p *Import_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_import_statement
}

func (*Import_statementContext) IsImport_statementContext() {}

func NewImport_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Import_statementContext {
	var p = new(Import_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_import_statement

	return p
}

func (s *Import_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *Import_statementContext) AllSEMI() []antlr.TerminalNode {
	return s.GetTokens(PerlParserSEMI)
}

func (s *Import_statementContext) SEMI(i int) antlr.TerminalNode {
	return s.GetToken(PerlParserSEMI, i)
}

func (s *Import_statementContext) USE() antlr.TerminalNode {
	return s.GetToken(PerlParserUSE, 0)
}

func (s *Import_statementContext) PACKAGE() antlr.TerminalNode {
	return s.GetToken(PerlParserPACKAGE, 0)
}

func (s *Import_statementContext) REQUIRE() antlr.TerminalNode {
	return s.GetToken(PerlParserREQUIRE, 0)
}

func (s *Import_statementContext) NO() antlr.TerminalNode {
	return s.GetToken(PerlParserNO, 0)
}

func (s *Import_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Import_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *PerlParser) Import_statement() (localctx IImport_statementContext) {
	this := p
	_ = this

	localctx = NewImport_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 6, PerlParserRULE_import_statement)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(67)
		_la = p.GetTokenStream().LA(1)

		if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&60) != 0) {
			p.GetErrorHandler().RecoverInline(p)
		} else {
			p.GetErrorHandler().ReportMatch(p)
			p.Consume()
		}
	}
	p.SetState(71)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&281337537757183) != 0) {
		{
			p.SetState(68)
			_la = p.GetTokenStream().LA(1)

			if _la <= 0 || _la == PerlParserSEMI {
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
	{
		p.SetState(74)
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

// IPostfix_conditional_statementContext is an interface to support dynamic dispatch.
type IPostfix_conditional_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetOperator returns the operator token.
	GetOperator() antlr.Token

	// SetOperator sets the operator token.
	SetOperator(antlr.Token)

	// GetCondition returns the condition rule contexts.
	GetCondition() IExpressionContext

	// SetCondition sets the condition rule contexts.
	SetCondition(IExpressionContext)

	// Getter signatures
	AllExpression() []IExpressionContext
	Expression(i int) IExpressionContext
	SEMI() antlr.TerminalNode
	IF() antlr.TerminalNode
	UNLESS() antlr.TerminalNode

	// IsPostfix_conditional_statementContext differentiates from other interfaces.
	IsPostfix_conditional_statementContext()
}

type Postfix_conditional_statementContext struct {
	antlr.BaseParserRuleContext
	parser    antlr.Parser
	operator  antlr.Token
	condition IExpressionContext
}

func NewEmptyPostfix_conditional_statementContext() *Postfix_conditional_statementContext {
	var p = new(Postfix_conditional_statementContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_postfix_conditional_statement
	return p
}

func InitEmptyPostfix_conditional_statementContext(p *Postfix_conditional_statementContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_postfix_conditional_statement
}

func (*Postfix_conditional_statementContext) IsPostfix_conditional_statementContext() {}

func NewPostfix_conditional_statementContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Postfix_conditional_statementContext {
	var p = new(Postfix_conditional_statementContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_postfix_conditional_statement

	return p
}

func (s *Postfix_conditional_statementContext) GetParser() antlr.Parser { return s.parser }

func (s *Postfix_conditional_statementContext) GetOperator() antlr.Token { return s.operator }

func (s *Postfix_conditional_statementContext) SetOperator(v antlr.Token) { s.operator = v }

func (s *Postfix_conditional_statementContext) GetCondition() IExpressionContext { return s.condition }

func (s *Postfix_conditional_statementContext) SetCondition(v IExpressionContext) { s.condition = v }

func (s *Postfix_conditional_statementContext) AllExpression() []IExpressionContext {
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

func (s *Postfix_conditional_statementContext) Expression(i int) IExpressionContext {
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

func (s *Postfix_conditional_statementContext) SEMI() antlr.TerminalNode {
	return s.GetToken(PerlParserSEMI, 0)
}

func (s *Postfix_conditional_statementContext) IF() antlr.TerminalNode {
	return s.GetToken(PerlParserIF, 0)
}

func (s *Postfix_conditional_statementContext) UNLESS() antlr.TerminalNode {
	return s.GetToken(PerlParserUNLESS, 0)
}

func (s *Postfix_conditional_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Postfix_conditional_statementContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *PerlParser) Postfix_conditional_statement() (localctx IPostfix_conditional_statementContext) {
	this := p
	_ = this

	localctx = NewPostfix_conditional_statementContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 8, PerlParserRULE_postfix_conditional_statement)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(76)
		p.expression(0)
	}
	{
		p.SetState(77)

		var _lt = p.GetTokenStream().LT(1)

		localctx.(*Postfix_conditional_statementContext).operator = _lt

		_la = p.GetTokenStream().LA(1)

		if !(_la == PerlParserIF || _la == PerlParserUNLESS) {
			var _ri = p.GetErrorHandler().RecoverInline(p)

			localctx.(*Postfix_conditional_statementContext).operator = _ri
		} else {
			p.GetErrorHandler().ReportMatch(p)
			p.Consume()
		}
	}
	{
		p.SetState(78)

		var _x = p.expression(0)

		localctx.(*Postfix_conditional_statementContext).condition = _x
	}
	{
		p.SetState(79)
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

	p.EnterRule(localctx, 10, PerlParserRULE_expression_statement)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(81)
		p.expression(0)
	}
	{
		p.SetState(82)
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
	LPAREN() antlr.TerminalNode
	AllRPAREN() []antlr.TerminalNode
	RPAREN(i int) antlr.TerminalNode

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

func (s *Subroutine_declaration_statementContext) LPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserLPAREN, 0)
}

func (s *Subroutine_declaration_statementContext) AllRPAREN() []antlr.TerminalNode {
	return s.GetTokens(PerlParserRPAREN)
}

func (s *Subroutine_declaration_statementContext) RPAREN(i int) antlr.TerminalNode {
	return s.GetToken(PerlParserRPAREN, i)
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

	p.EnterRule(localctx, 12, PerlParserRULE_subroutine_declaration_statement)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(84)
		p.MatchFast(PerlParserSUB)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(85)

		var _x = p.Bareword_ref()

		localctx.(*Subroutine_declaration_statementContext).name = _x
	}
	p.SetState(94)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == PerlParserLPAREN {
		{
			p.SetState(86)
			p.MatchFast(PerlParserLPAREN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(90)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&280375465082879) != 0) {
			{
				p.SetState(87)
				_la = p.GetTokenStream().LA(1)

				if _la <= 0 || _la == PerlParserRPAREN {
					p.GetErrorHandler().RecoverInline(p)
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}

			p.SetState(92)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}
		{
			p.SetState(93)
			p.MatchFast(PerlParserRPAREN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	}
	{
		p.SetState(96)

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
	EOF() antlr.TerminalNode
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

func (s *Block_stmtContext) EOF() antlr.TerminalNode {
	return s.GetToken(PerlParserEOF, 0)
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

	p.EnterRule(localctx, 14, PerlParserRULE_block_stmt)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(98)
		p.MatchFast(PerlParserLBRACE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(102)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&263882790666239) != 0) {
		{
			p.SetState(99)
			p.Statement()
		}

		p.SetState(104)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(105)
		_la = p.GetTokenStream().LA(1)

		if !(_la == PerlParserEOF || _la == PerlParserRBRACE) {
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

// IConditional_statementContext is an interface to support dynamic dispatch.
type IConditional_statementContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetOperator returns the operator token.
	GetOperator() antlr.Token

	// SetOperator sets the operator token.
	SetOperator(antlr.Token)

	// GetCondition returns the condition rule contexts.
	GetCondition() IExpressionContext

	// GetBlock returns the block rule contexts.
	GetBlock() IBlock_stmtContext

	// SetCondition sets the condition rule contexts.
	SetCondition(IExpressionContext)

	// SetBlock sets the block rule contexts.
	SetBlock(IBlock_stmtContext)

	// Getter signatures
	LPAREN() antlr.TerminalNode
	RPAREN() antlr.TerminalNode
	Expression() IExpressionContext
	Block_stmt() IBlock_stmtContext
	IF() antlr.TerminalNode
	UNLESS() antlr.TerminalNode
	AllElsif_clause() []IElsif_clauseContext
	Elsif_clause(i int) IElsif_clauseContext
	Else_clause() IElse_clauseContext

	// IsConditional_statementContext differentiates from other interfaces.
	IsConditional_statementContext()
}

type Conditional_statementContext struct {
	antlr.BaseParserRuleContext
	parser    antlr.Parser
	operator  antlr.Token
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

func (s *Conditional_statementContext) GetOperator() antlr.Token { return s.operator }

func (s *Conditional_statementContext) SetOperator(v antlr.Token) { s.operator = v }

func (s *Conditional_statementContext) GetCondition() IExpressionContext { return s.condition }

func (s *Conditional_statementContext) GetBlock() IBlock_stmtContext { return s.block }

func (s *Conditional_statementContext) SetCondition(v IExpressionContext) { s.condition = v }

func (s *Conditional_statementContext) SetBlock(v IBlock_stmtContext) { s.block = v }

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

func (s *Conditional_statementContext) IF() antlr.TerminalNode {
	return s.GetToken(PerlParserIF, 0)
}

func (s *Conditional_statementContext) UNLESS() antlr.TerminalNode {
	return s.GetToken(PerlParserUNLESS, 0)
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

	p.EnterRule(localctx, 16, PerlParserRULE_conditional_statement)
	var _la int

	var _alt int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(107)

		var _lt = p.GetTokenStream().LT(1)

		localctx.(*Conditional_statementContext).operator = _lt

		_la = p.GetTokenStream().LA(1)

		if !(_la == PerlParserIF || _la == PerlParserUNLESS) {
			var _ri = p.GetErrorHandler().RecoverInline(p)

			localctx.(*Conditional_statementContext).operator = _ri
		} else {
			p.GetErrorHandler().ReportMatch(p)
			p.Consume()
		}
	}
	{
		p.SetState(108)
		p.MatchFast(PerlParserLPAREN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(109)

		var _x = p.expression(0)

		localctx.(*Conditional_statementContext).condition = _x
	}
	{
		p.SetState(110)
		p.MatchFast(PerlParserRPAREN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(111)

		var _x = p.Block_stmt()

		localctx.(*Conditional_statementContext).block = _x
	}
	p.SetState(115)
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
				p.SetState(112)
				p.Elsif_clause()
			}

		}
		p.SetState(117)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 8, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}
	p.SetState(119)
	p.SyncParser(p)

	if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 9, p.GetParserRuleContext()) == 1 {
		{
			p.SetState(118)
			p.Else_clause()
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
		p.EnterRule(localctx, 18, PerlParserRULE_elsif_clause)
	}
	if localctx == nil {
		localctx = func() *ElsifContext {
			base := NewElsif_clauseContext(p, p.GetParserRuleContext(), p.GetState())
			return NewElsifContext(p, base)
		}()
		p.EnterRule(localctx, 18, PerlParserRULE_elsif_clause)
	} else {
		localctx = NewElsifContext(p, localctx)
	}
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(121)
		p.MatchFast(PerlParserELSIF)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(122)
		p.MatchFast(PerlParserLPAREN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(123)

		var _x = p.expression(0)

		localctx.(*ElsifContext).condition = _x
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
		p.EnterRule(localctx, 20, PerlParserRULE_else_clause)
	}
	if localctx == nil {
		localctx = func() *ElseContext {
			base := NewElse_clauseContext(p, p.GetParserRuleContext(), p.GetState())
			return NewElseContext(p, base)
		}()
		p.EnterRule(localctx, 20, PerlParserRULE_else_clause)
	} else {
		localctx = NewElseContext(p, localctx)
	}
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(127)
		p.MatchFast(PerlParserELSE)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(128)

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

	p.EnterRule(localctx, 22, PerlParserRULE_loop_statement)
	p.SetState(142)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case PerlParserWHILE:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(130)
				p.MatchFast(PerlParserWHILE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(131)
				p.MatchFast(PerlParserLPAREN)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(132)

				var _x = p.expression(0)

				localctx.(*Loop_statementContext).condition = _x
			}
			{
				p.SetState(133)
				p.MatchFast(PerlParserRPAREN)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(134)

				var _x = p.Block_stmt()

				localctx.(*Loop_statementContext).block = _x
			}

		case PerlParserUNTIL:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(136)
				p.MatchFast(PerlParserUNTIL)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(137)
				p.MatchFast(PerlParserLPAREN)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(138)

				var _x = p.expression(0)

				localctx.(*Loop_statementContext).condition = _x
			}
			{
				p.SetState(139)
				p.MatchFast(PerlParserRPAREN)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(140)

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

	p.EnterRule(localctx, 24, PerlParserRULE_cstyle_for_statement)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(144)
		p.MatchFast(PerlParserFOR)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(145)
		p.MatchFast(PerlParserLPAREN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(147)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-34300985662) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&11548193980479) != 0) {
		{
			p.SetState(146)

			var _x = p.expression(0)

			localctx.(*Cstyle_for_statementContext).initialiser = _x
		}

	}
	{
		p.SetState(149)
		p.MatchFast(PerlParserSEMI)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(151)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-34300985662) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&11548193980479) != 0) {
		{
			p.SetState(150)

			var _x = p.expression(0)

			localctx.(*Cstyle_for_statementContext).condition = _x
		}

	}
	{
		p.SetState(153)
		p.MatchFast(PerlParserSEMI)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(155)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-34300985662) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&11548193980479) != 0) {
		{
			p.SetState(154)

			var _x = p.expression(0)

			localctx.(*Cstyle_for_statementContext).iterator = _x
		}

	}
	{
		p.SetState(157)
		p.MatchFast(PerlParserRPAREN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(158)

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
	GetList() IList_expressionContext

	// GetBlock returns the block rule contexts.
	GetBlock() IBlock_stmtContext

	// SetVariable sets the variable rule contexts.
	SetVariable(IDecl_varContext)

	// SetList sets the list rule contexts.
	SetList(IList_expressionContext)

	// SetBlock sets the block rule contexts.
	SetBlock(IBlock_stmtContext)

	// Getter signatures
	LPAREN() antlr.TerminalNode
	RPAREN() antlr.TerminalNode
	FOR() antlr.TerminalNode
	FOREACH() antlr.TerminalNode
	List_expression() IList_expressionContext
	Block_stmt() IBlock_stmtContext
	MY() antlr.TerminalNode
	Decl_var() IDecl_varContext

	// IsFor_statementContext differentiates from other interfaces.
	IsFor_statementContext()
}

type For_statementContext struct {
	antlr.BaseParserRuleContext
	parser   antlr.Parser
	variable IDecl_varContext
	list     IList_expressionContext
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

func (s *For_statementContext) GetList() IList_expressionContext { return s.list }

func (s *For_statementContext) GetBlock() IBlock_stmtContext { return s.block }

func (s *For_statementContext) SetVariable(v IDecl_varContext) { s.variable = v }

func (s *For_statementContext) SetList(v IList_expressionContext) { s.list = v }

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

func (s *For_statementContext) List_expression() IList_expressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IList_expressionContext); ok {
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

func (s *For_statementContext) Decl_var() IDecl_varContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IDecl_varContext); ok {
			return child
		}
	}
	return nil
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

	p.EnterRule(localctx, 26, PerlParserRULE_for_statement)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(160)
		_la = p.GetTokenStream().LA(1)

		if !(_la == PerlParserFOR || _la == PerlParserFOREACH) {
			p.GetErrorHandler().RecoverInline(p)
		} else {
			p.GetErrorHandler().ReportMatch(p)
			p.Consume()
		}
	}
	p.SetState(162)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == PerlParserMY {
		{
			p.SetState(161)
			p.MatchFast(PerlParserMY)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	}
	p.SetState(165)
	p.SyncParser(p)

	if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 15, p.GetParserRuleContext()) == 1 {
		{
			p.SetState(164)

			var _x = p.Decl_var()

			localctx.(*For_statementContext).variable = _x
		}

	} else if p.HasError() { // JIM
		goto errorExit
	}
	{
		p.SetState(167)
		p.MatchFast(PerlParserLPAREN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(168)

		var _x = p.List_expression()

		localctx.(*For_statementContext).list = _x
	}
	{
		p.SetState(169)
		p.MatchFast(PerlParserRPAREN)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(170)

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

	p.EnterRule(localctx, 28, PerlParserRULE_decl_var)
	var _la int

	p.SetState(187)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case PerlParserSCALAR:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(172)
				p.MatchFast(PerlParserSCALAR)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case PerlParserARRAY_VAR:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(173)
				p.MatchFast(PerlParserARRAY_VAR)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case PerlParserHASH_VAR:
			p.EnterOuterAlt(localctx, 3)
			{
				p.SetState(174)
				p.MatchFast(PerlParserHASH_VAR)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case PerlParserLPAREN:
			p.EnterOuterAlt(localctx, 4)
			{
				p.SetState(175)
				p.MatchFast(PerlParserLPAREN)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(184)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&481036337152) != 0) || _la == PerlParserLPAREN {
				{
					p.SetState(176)
					p.Decl_var()
				}
				p.SetState(181)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				for _la == PerlParserCOMMA {
					{
						p.SetState(177)
						p.MatchFast(PerlParserCOMMA)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}
					{
						p.SetState(178)
						p.Decl_var()
					}

					p.SetState(183)
					_la = p.SyncLA1For(p)
					if p.HasError() {
						goto errorExit
					}

				}

			}
			{
				p.SetState(186)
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

// IBuiltin_nameContext is an interface to support dynamic dispatch.
type IBuiltin_nameContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	SHIFT_KW() antlr.TerminalNode
	POP_KW() antlr.TerminalNode
	PUSH_KW() antlr.TerminalNode
	UNSHIFT_KW() antlr.TerminalNode
	KEYS_KW() antlr.TerminalNode
	VALUES_KW() antlr.TerminalNode
	EACH_KW() antlr.TerminalNode
	DEFINED_KW() antlr.TerminalNode
	EXISTS_KW() antlr.TerminalNode
	DELETE_KW() antlr.TerminalNode
	SCALAR_KW() antlr.TerminalNode
	REF_KW() antlr.TerminalNode
	LENGTH_KW() antlr.TerminalNode
	CHMP_KW() antlr.TerminalNode
	CHOP_KW() antlr.TerminalNode
	DIE_KW() antlr.TerminalNode
	WARN_KW() antlr.TerminalNode
	JOIN_KW() antlr.TerminalNode
	SPLIT_KW() antlr.TerminalNode
	SPRINTF_KW() antlr.TerminalNode
	INT_KW() antlr.TerminalNode
	ABS_KW() antlr.TerminalNode
	SQRT_KW() antlr.TerminalNode
	UC_KW() antlr.TerminalNode
	LC_KW() antlr.TerminalNode
	SPLICE_KW() antlr.TerminalNode
	BLESS_KW() antlr.TerminalNode

	// IsBuiltin_nameContext differentiates from other interfaces.
	IsBuiltin_nameContext()
}

type Builtin_nameContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyBuiltin_nameContext() *Builtin_nameContext {
	var p = new(Builtin_nameContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_builtin_name
	return p
}

func InitEmptyBuiltin_nameContext(p *Builtin_nameContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_builtin_name
}

func (*Builtin_nameContext) IsBuiltin_nameContext() {}

func NewBuiltin_nameContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Builtin_nameContext {
	var p = new(Builtin_nameContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_builtin_name

	return p
}

func (s *Builtin_nameContext) GetParser() antlr.Parser { return s.parser }

func (s *Builtin_nameContext) SHIFT_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserSHIFT_KW, 0)
}

func (s *Builtin_nameContext) POP_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserPOP_KW, 0)
}

func (s *Builtin_nameContext) PUSH_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserPUSH_KW, 0)
}

func (s *Builtin_nameContext) UNSHIFT_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserUNSHIFT_KW, 0)
}

func (s *Builtin_nameContext) KEYS_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserKEYS_KW, 0)
}

func (s *Builtin_nameContext) VALUES_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserVALUES_KW, 0)
}

func (s *Builtin_nameContext) EACH_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserEACH_KW, 0)
}

func (s *Builtin_nameContext) DEFINED_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserDEFINED_KW, 0)
}

func (s *Builtin_nameContext) EXISTS_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserEXISTS_KW, 0)
}

func (s *Builtin_nameContext) DELETE_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserDELETE_KW, 0)
}

func (s *Builtin_nameContext) SCALAR_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserSCALAR_KW, 0)
}

func (s *Builtin_nameContext) REF_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserREF_KW, 0)
}

func (s *Builtin_nameContext) LENGTH_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserLENGTH_KW, 0)
}

func (s *Builtin_nameContext) CHMP_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserCHMP_KW, 0)
}

func (s *Builtin_nameContext) CHOP_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserCHOP_KW, 0)
}

func (s *Builtin_nameContext) DIE_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserDIE_KW, 0)
}

func (s *Builtin_nameContext) WARN_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserWARN_KW, 0)
}

func (s *Builtin_nameContext) JOIN_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserJOIN_KW, 0)
}

func (s *Builtin_nameContext) SPLIT_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserSPLIT_KW, 0)
}

func (s *Builtin_nameContext) SPRINTF_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserSPRINTF_KW, 0)
}

func (s *Builtin_nameContext) INT_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserINT_KW, 0)
}

func (s *Builtin_nameContext) ABS_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserABS_KW, 0)
}

func (s *Builtin_nameContext) SQRT_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserSQRT_KW, 0)
}

func (s *Builtin_nameContext) UC_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserUC_KW, 0)
}

func (s *Builtin_nameContext) LC_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserLC_KW, 0)
}

func (s *Builtin_nameContext) SPLICE_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserSPLICE_KW, 0)
}

func (s *Builtin_nameContext) BLESS_KW() antlr.TerminalNode {
	return s.GetToken(PerlParserBLESS_KW, 0)
}

func (s *Builtin_nameContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Builtin_nameContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *PerlParser) Builtin_name() (localctx IBuiltin_nameContext) {
	this := p
	_ = this

	localctx = NewBuiltin_nameContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 30, PerlParserRULE_builtin_name)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(189)
		_la = p.GetTokenStream().LA(1)

		if !((int64((_la-42)) & ^0x3f) == 0 && ((int64(1)<<(_la-42))&134217727) != 0) {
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

// IBareword_refContext is an interface to support dynamic dispatch.
type IBareword_refContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllBARE() []antlr.TerminalNode
	BARE(i int) antlr.TerminalNode
	AllCOLON() []antlr.TerminalNode
	COLON(i int) antlr.TerminalNode
	Builtin_name() IBuiltin_nameContext
	Output_command() IOutput_commandContext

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

func (s *Bareword_refContext) AllBARE() []antlr.TerminalNode {
	return s.GetTokens(PerlParserBARE)
}

func (s *Bareword_refContext) BARE(i int) antlr.TerminalNode {
	return s.GetToken(PerlParserBARE, i)
}

func (s *Bareword_refContext) AllCOLON() []antlr.TerminalNode {
	return s.GetTokens(PerlParserCOLON)
}

func (s *Bareword_refContext) COLON(i int) antlr.TerminalNode {
	return s.GetToken(PerlParserCOLON, i)
}

func (s *Bareword_refContext) Builtin_name() IBuiltin_nameContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBuiltin_nameContext); ok {
			return child
		}
	}
	return nil
}

func (s *Bareword_refContext) Output_command() IOutput_commandContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IOutput_commandContext); ok {
			return child
		}
	}
	return nil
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

	p.EnterRule(localctx, 32, PerlParserRULE_bareword_ref)
	var _alt int

	p.SetState(210)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case PerlParserBARE:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(191)
				p.MatchFast(PerlParserBARE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(197)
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
						p.SetState(192)
						p.MatchFast(PerlParserCOLON)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}
					{
						p.SetState(193)
						p.MatchFast(PerlParserCOLON)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}
					{
						p.SetState(194)
						p.MatchFast(PerlParserBARE)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				}
				p.SetState(199)
				p.SyncParser(p)
				if p.HasError() {
					goto errorExit
				}
				_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 19, p.GetParserRuleContext())
				if p.HasError() {
					goto errorExit
				}
			}

		case PerlParserSHIFT_KW, PerlParserPOP_KW, PerlParserPUSH_KW, PerlParserUNSHIFT_KW, PerlParserKEYS_KW, PerlParserVALUES_KW, PerlParserEACH_KW, PerlParserDEFINED_KW, PerlParserEXISTS_KW, PerlParserDELETE_KW, PerlParserSCALAR_KW, PerlParserREF_KW, PerlParserLENGTH_KW, PerlParserCHMP_KW, PerlParserCHOP_KW, PerlParserDIE_KW, PerlParserWARN_KW, PerlParserJOIN_KW, PerlParserSPLIT_KW, PerlParserSPRINTF_KW, PerlParserINT_KW, PerlParserSPLICE_KW, PerlParserBLESS_KW, PerlParserABS_KW, PerlParserSQRT_KW, PerlParserUC_KW, PerlParserLC_KW:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(200)
				p.Builtin_name()
			}
			p.SetState(206)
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
						p.SetState(201)
						p.MatchFast(PerlParserCOLON)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}
					{
						p.SetState(202)
						p.MatchFast(PerlParserCOLON)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}
					{
						p.SetState(203)
						p.MatchFast(PerlParserBARE)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				}
				p.SetState(208)
				p.SyncParser(p)
				if p.HasError() {
					goto errorExit
				}
				_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 20, p.GetParserRuleContext())
				if p.HasError() {
					goto errorExit
				}
			}

		case PerlParserOUTPUT:
			p.EnterOuterAlt(localctx, 3)
			{
				p.SetState(209)
				p.Output_command()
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

// IOutput_commandContext is an interface to support dynamic dispatch.
type IOutput_commandContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	OUTPUT() antlr.TerminalNode

	// IsOutput_commandContext differentiates from other interfaces.
	IsOutput_commandContext()
}

type Output_commandContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyOutput_commandContext() *Output_commandContext {
	var p = new(Output_commandContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_output_command
	return p
}

func InitEmptyOutput_commandContext(p *Output_commandContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = PerlParserRULE_output_command
}

func (*Output_commandContext) IsOutput_commandContext() {}

func NewOutput_commandContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Output_commandContext {
	var p = new(Output_commandContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = PerlParserRULE_output_command

	return p
}

func (s *Output_commandContext) GetParser() antlr.Parser { return s.parser }

func (s *Output_commandContext) OUTPUT() antlr.TerminalNode {
	return s.GetToken(PerlParserOUTPUT, 0)
}

func (s *Output_commandContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Output_commandContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *PerlParser) Output_command() (localctx IOutput_commandContext) {
	this := p
	_ = this

	localctx = NewOutput_commandContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 34, PerlParserRULE_output_command)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(212)
		p.MatchFast(PerlParserOUTPUT)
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
	AllFAT_ARROW() []antlr.TerminalNode
	FAT_ARROW(i int) antlr.TerminalNode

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

func (s *List_expressionContext) AllFAT_ARROW() []antlr.TerminalNode {
	return s.GetTokens(PerlParserFAT_ARROW)
}

func (s *List_expressionContext) FAT_ARROW(i int) antlr.TerminalNode {
	return s.GetToken(PerlParserFAT_ARROW, i)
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

	p.EnterRule(localctx, 36, PerlParserRULE_list_expression)
	var _la int

	var _alt int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(214)
		p.expression(0)
	}
	p.SetState(219)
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
				p.SetState(215)
				_la = p.GetTokenStream().LA(1)

				if !(_la == PerlParserFAT_ARROW || _la == PerlParserCOMMA) {
					p.GetErrorHandler().RecoverInline(p)
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}
			{
				p.SetState(216)
				p.expression(0)
			}

		}
		p.SetState(221)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 22, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
	}
	p.SetState(223)
	p.SyncParser(p)

	if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 23, p.GetParserRuleContext()) == 1 {
		{
			p.SetState(222)
			p.MatchFast(PerlParserCOMMA)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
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

func (s *Binary_expressionContext) OPWORD_X() antlr.TerminalNode {
	return s.GetToken(PerlParserOPWORD_X, 0)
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

type Builtin_call_expressionContext struct {
	ExpressionContext
	function  IBuiltin_nameContext
	arguments IList_expressionContext
}

func NewBuiltin_call_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Builtin_call_expressionContext {
	p := &Builtin_call_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Builtin_call_expressionContext) GetFunction() IBuiltin_nameContext { return s.function }

func (s *Builtin_call_expressionContext) GetArguments() IList_expressionContext { return s.arguments }

func (s *Builtin_call_expressionContext) SetFunction(v IBuiltin_nameContext) { s.function = v }

func (s *Builtin_call_expressionContext) SetArguments(v IList_expressionContext) { s.arguments = v }

func (s *Builtin_call_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Builtin_call_expressionContext) Builtin_name() IBuiltin_nameContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBuiltin_nameContext); ok {
			return child
		}
	}
	return nil
}

func (s *Builtin_call_expressionContext) LPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserLPAREN, 0)
}

func (s *Builtin_call_expressionContext) RPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserRPAREN, 0)
}

func (s *Builtin_call_expressionContext) List_expression() IList_expressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IList_expressionContext); ok {
			return child
		}
	}
	return nil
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

func (s *BarewordContext) OPWORD_X() antlr.TerminalNode {
	return s.GetToken(PerlParserOPWORD_X, 0)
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
	function  IOutput_commandContext
	arguments IList_expressionContext
}

func NewAmbiguous_function_call_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Ambiguous_function_call_expressionContext {
	p := &Ambiguous_function_call_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Ambiguous_function_call_expressionContext) GetFunction() IOutput_commandContext {
	return s.function
}

func (s *Ambiguous_function_call_expressionContext) GetArguments() IList_expressionContext {
	return s.arguments
}

func (s *Ambiguous_function_call_expressionContext) SetFunction(v IOutput_commandContext) {
	s.function = v
}

func (s *Ambiguous_function_call_expressionContext) SetArguments(v IList_expressionContext) {
	s.arguments = v
}

func (s *Ambiguous_function_call_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Ambiguous_function_call_expressionContext) Output_command() IOutput_commandContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IOutput_commandContext); ok {
			return child
		}
	}
	return nil
}

func (s *Ambiguous_function_call_expressionContext) List_expression() IList_expressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IList_expressionContext); ok {
			return child
		}
	}
	return nil
}

type Postinc_expressionContext struct {
	ExpressionContext
	operand IExpressionContext
}

func NewPostinc_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Postinc_expressionContext {
	p := &Postinc_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Postinc_expressionContext) GetOperand() IExpressionContext { return s.operand }

func (s *Postinc_expressionContext) SetOperand(v IExpressionContext) { s.operand = v }

func (s *Postinc_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Postinc_expressionContext) INC() antlr.TerminalNode {
	return s.GetToken(PerlParserINC, 0)
}

func (s *Postinc_expressionContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

type Qualified_barewordContext struct {
	ExpressionContext
}

func NewQualified_barewordContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Qualified_barewordContext {
	p := &Qualified_barewordContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Qualified_barewordContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Qualified_barewordContext) AllBARE() []antlr.TerminalNode {
	return s.GetTokens(PerlParserBARE)
}

func (s *Qualified_barewordContext) BARE(i int) antlr.TerminalNode {
	return s.GetToken(PerlParserBARE, i)
}

func (s *Qualified_barewordContext) AllCOLON() []antlr.TerminalNode {
	return s.GetTokens(PerlParserCOLON)
}

func (s *Qualified_barewordContext) COLON(i int) antlr.TerminalNode {
	return s.GetToken(PerlParserCOLON, i)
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

type Anonymous_sub_expressionContext struct {
	ExpressionContext
	body IBlock_stmtContext
}

func NewAnonymous_sub_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Anonymous_sub_expressionContext {
	p := &Anonymous_sub_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Anonymous_sub_expressionContext) GetBody() IBlock_stmtContext { return s.body }

func (s *Anonymous_sub_expressionContext) SetBody(v IBlock_stmtContext) { s.body = v }

func (s *Anonymous_sub_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Anonymous_sub_expressionContext) SUB() antlr.TerminalNode {
	return s.GetToken(PerlParserSUB, 0)
}

func (s *Anonymous_sub_expressionContext) Block_stmt() IBlock_stmtContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBlock_stmtContext); ok {
			return child
		}
	}
	return nil
}

type Preinc_expressionContext struct {
	ExpressionContext
	operand IExpressionContext
}

func NewPreinc_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Preinc_expressionContext {
	p := &Preinc_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Preinc_expressionContext) GetOperand() IExpressionContext { return s.operand }

func (s *Preinc_expressionContext) SetOperand(v IExpressionContext) { s.operand = v }

func (s *Preinc_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Preinc_expressionContext) INC() antlr.TerminalNode {
	return s.GetToken(PerlParserINC, 0)
}

func (s *Preinc_expressionContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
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

type Postdec_expressionContext struct {
	ExpressionContext
	operand IExpressionContext
}

func NewPostdec_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Postdec_expressionContext {
	p := &Postdec_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Postdec_expressionContext) GetOperand() IExpressionContext { return s.operand }

func (s *Postdec_expressionContext) SetOperand(v IExpressionContext) { s.operand = v }

func (s *Postdec_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Postdec_expressionContext) DEC() antlr.TerminalNode {
	return s.GetToken(PerlParserDEC, 0)
}

func (s *Postdec_expressionContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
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

type Predec_expressionContext struct {
	ExpressionContext
	operand IExpressionContext
}

func NewPredec_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Predec_expressionContext {
	p := &Predec_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Predec_expressionContext) GetOperand() IExpressionContext { return s.operand }

func (s *Predec_expressionContext) SetOperand(v IExpressionContext) { s.operand = v }

func (s *Predec_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Predec_expressionContext) DEC() antlr.TerminalNode {
	return s.GetToken(PerlParserDEC, 0)
}

func (s *Predec_expressionContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

type Array_deref_expressionContext struct {
	ExpressionContext
	invocant IExpressionContext
	index    IExpressionContext
}

func NewArray_deref_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Array_deref_expressionContext {
	p := &Array_deref_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Array_deref_expressionContext) GetInvocant() IExpressionContext { return s.invocant }

func (s *Array_deref_expressionContext) GetIndex() IExpressionContext { return s.index }

func (s *Array_deref_expressionContext) SetInvocant(v IExpressionContext) { s.invocant = v }

func (s *Array_deref_expressionContext) SetIndex(v IExpressionContext) { s.index = v }

func (s *Array_deref_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Array_deref_expressionContext) ARROW() antlr.TerminalNode {
	return s.GetToken(PerlParserARROW, 0)
}

func (s *Array_deref_expressionContext) LBRACK() antlr.TerminalNode {
	return s.GetToken(PerlParserLBRACK, 0)
}

func (s *Array_deref_expressionContext) RBRACK() antlr.TerminalNode {
	return s.GetToken(PerlParserRBRACK, 0)
}

func (s *Array_deref_expressionContext) AllExpression() []IExpressionContext {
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

func (s *Array_deref_expressionContext) Expression(i int) IExpressionContext {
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

func (s *Method_call_expressionContext) LPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserLPAREN, 0)
}

func (s *Method_call_expressionContext) RPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserRPAREN, 0)
}

func (s *Method_call_expressionContext) List_expression() IList_expressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IList_expressionContext); ok {
			return child
		}
	}
	return nil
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

func (s *Parenthesized_expressionContext) RPAREN() antlr.TerminalNode {
	return s.GetToken(PerlParserRPAREN, 0)
}

func (s *Parenthesized_expressionContext) List_expression() IList_expressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IList_expressionContext); ok {
			return child
		}
	}
	return nil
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

type Hash_deref_expressionContext struct {
	ExpressionContext
	invocant IExpressionContext
	key      IExpressionContext
}

func NewHash_deref_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Hash_deref_expressionContext {
	p := &Hash_deref_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(PerlParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Hash_deref_expressionContext) GetInvocant() IExpressionContext { return s.invocant }

func (s *Hash_deref_expressionContext) GetKey() IExpressionContext { return s.key }

func (s *Hash_deref_expressionContext) SetInvocant(v IExpressionContext) { s.invocant = v }

func (s *Hash_deref_expressionContext) SetKey(v IExpressionContext) { s.key = v }

func (s *Hash_deref_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Hash_deref_expressionContext) ARROW() antlr.TerminalNode {
	return s.GetToken(PerlParserARROW, 0)
}

func (s *Hash_deref_expressionContext) LBRACE() antlr.TerminalNode {
	return s.GetToken(PerlParserLBRACE, 0)
}

func (s *Hash_deref_expressionContext) RBRACE() antlr.TerminalNode {
	return s.GetToken(PerlParserRBRACE, 0)
}

func (s *Hash_deref_expressionContext) AllExpression() []IExpressionContext {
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

func (s *Hash_deref_expressionContext) Expression(i int) IExpressionContext {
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
	_startState := 38
	p.EnterRecursionRule(localctx, 38, PerlParserRULE_expression, _p)
	var _la int

	var _alt int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(328)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 36, p.GetParserRuleContext()) {
	case 1:
		localctx = NewFunction_call_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx

		{
			p.SetState(226)

			var _x = p.Bareword_ref()

			localctx.(*Function_call_expressionContext).function = _x
		}
		{
			p.SetState(227)
			p.MatchFast(PerlParserLPAREN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(229)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-34300985662) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&11548193980479) != 0) {
			{
				p.SetState(228)

				var _x = p.List_expression()

				localctx.(*Function_call_expressionContext).arguments = _x
			}

		}
		{
			p.SetState(231)
			p.MatchFast(PerlParserRPAREN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 2:
		localctx = NewBuiltin_call_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(233)

			var _x = p.Builtin_name()

			localctx.(*Builtin_call_expressionContext).function = _x
		}
		p.SetState(240)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 26, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(234)
				p.MatchFast(PerlParserLPAREN)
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

			if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-34300985662) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&11548193980479) != 0) {
				{
					p.SetState(235)

					var _x = p.List_expression()

					localctx.(*Builtin_call_expressionContext).arguments = _x
				}

			}
			{
				p.SetState(238)
				p.MatchFast(PerlParserRPAREN)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		} else if p.HasError() { // JIM
			goto errorExit
		} else if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 26, p.GetParserRuleContext()) == 2 {
			{
				p.SetState(239)

				var _x = p.List_expression()

				localctx.(*Builtin_call_expressionContext).arguments = _x
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}

	case 3:
		localctx = NewAmbiguous_function_call_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(242)

			var _x = p.Output_command()

			localctx.(*Ambiguous_function_call_expressionContext).function = _x
		}
		{
			p.SetState(243)

			var _x = p.List_expression()

			localctx.(*Ambiguous_function_call_expressionContext).arguments = _x
		}

	case 4:
		localctx = NewPreinc_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(245)
			p.MatchFast(PerlParserINC)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(246)

			var _x = p.expression(40)

			localctx.(*Preinc_expressionContext).operand = _x
		}

	case 5:
		localctx = NewPredec_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(247)
			p.MatchFast(PerlParserDEC)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(248)

			var _x = p.expression(39)

			localctx.(*Predec_expressionContext).operand = _x
		}

	case 6:
		localctx = NewUnary_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(249)

			var _lt = p.GetTokenStream().LT(1)

			localctx.(*Unary_expressionContext).operator = _lt

			_la = p.GetTokenStream().LA(1)

			if !((int64((_la-89)) & ^0x3f) == 0 && ((int64(1)<<(_la-89))&99) != 0) {
				var _ri = p.GetErrorHandler().RecoverInline(p)

				localctx.(*Unary_expressionContext).operator = _ri
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}
		{
			p.SetState(250)

			var _x = p.expression(32)

			localctx.(*Unary_expressionContext).operand = _x
		}

	case 7:
		localctx = NewAnonymous_hash_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(251)
			p.MatchFast(PerlParserLBRACE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(253)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-34300985662) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&11548193980479) != 0) {
			{
				p.SetState(252)
				p.List_expression()
			}

		}
		{
			p.SetState(255)
			p.MatchFast(PerlParserRBRACE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 8:
		localctx = NewAnonymous_array_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(256)
			p.MatchFast(PerlParserLBRACK)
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

		if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-34300985662) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&11548193980479) != 0) {
			{
				p.SetState(257)
				p.List_expression()
			}

		}
		{
			p.SetState(260)
			p.MatchFast(PerlParserRBRACK)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 9:
		localctx = NewParenthesized_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(261)
			p.MatchFast(PerlParserLPAREN)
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

		if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-34300985662) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&11548193980479) != 0) {
			{
				p.SetState(262)
				p.List_expression()
			}

		}
		{
			p.SetState(265)
			p.MatchFast(PerlParserRPAREN)
			if p.HasError() {
				// Recognition error - abort rule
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
			p.SetState(266)
			p.MatchFast(PerlParserMY)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(267)

			var _x = p.Decl_var()

			localctx.(*Variable_declarationContext)._decl_var = _x
		}
		localctx.(*Variable_declarationContext).variables = append(localctx.(*Variable_declarationContext).variables, localctx.(*Variable_declarationContext)._decl_var)
		p.SetState(272)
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
				{
					p.SetState(268)
					p.MatchFast(PerlParserCOMMA)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(269)

					var _x = p.Decl_var()

					localctx.(*Variable_declarationContext)._decl_var = _x
				}
				localctx.(*Variable_declarationContext).variables = append(localctx.(*Variable_declarationContext).variables, localctx.(*Variable_declarationContext)._decl_var)

			}
			p.SetState(274)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 30, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}

	case 11:
		localctx = NewVariable_declarationContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(275)
			p.MatchFast(PerlParserOUR)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(276)

			var _x = p.Decl_var()

			localctx.(*Variable_declarationContext)._decl_var = _x
		}
		localctx.(*Variable_declarationContext).variables = append(localctx.(*Variable_declarationContext).variables, localctx.(*Variable_declarationContext)._decl_var)
		p.SetState(281)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 31, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
		for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
			if _alt == 1 {
				{
					p.SetState(277)
					p.MatchFast(PerlParserCOMMA)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(278)

					var _x = p.Decl_var()

					localctx.(*Variable_declarationContext)._decl_var = _x
				}
				localctx.(*Variable_declarationContext).variables = append(localctx.(*Variable_declarationContext).variables, localctx.(*Variable_declarationContext)._decl_var)

			}
			p.SetState(283)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 31, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}

	case 12:
		localctx = NewVariable_declarationContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(284)
			p.MatchFast(PerlParserLOCAL)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(285)

			var _x = p.Decl_var()

			localctx.(*Variable_declarationContext)._decl_var = _x
		}
		localctx.(*Variable_declarationContext).variables = append(localctx.(*Variable_declarationContext).variables, localctx.(*Variable_declarationContext)._decl_var)
		p.SetState(290)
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
					p.SetState(286)
					p.MatchFast(PerlParserCOMMA)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(287)

					var _x = p.Decl_var()

					localctx.(*Variable_declarationContext)._decl_var = _x
				}
				localctx.(*Variable_declarationContext).variables = append(localctx.(*Variable_declarationContext).variables, localctx.(*Variable_declarationContext)._decl_var)

			}
			p.SetState(292)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 32, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}

	case 13:
		localctx = NewVariable_declarationContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(293)
			p.MatchFast(PerlParserSTATE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(294)

			var _x = p.Decl_var()

			localctx.(*Variable_declarationContext)._decl_var = _x
		}
		localctx.(*Variable_declarationContext).variables = append(localctx.(*Variable_declarationContext).variables, localctx.(*Variable_declarationContext)._decl_var)
		p.SetState(299)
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
					p.SetState(295)
					p.MatchFast(PerlParserCOMMA)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(296)

					var _x = p.Decl_var()

					localctx.(*Variable_declarationContext)._decl_var = _x
				}
				localctx.(*Variable_declarationContext).variables = append(localctx.(*Variable_declarationContext).variables, localctx.(*Variable_declarationContext)._decl_var)

			}
			p.SetState(301)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 33, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}

	case 14:
		localctx = NewReturn_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(302)
			p.MatchFast(PerlParserRETURN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(304)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 34, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(303)
				p.expression(0)
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}

	case 15:
		localctx = NewAnonymous_sub_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(306)
			p.MatchFast(PerlParserSUB)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(307)

			var _x = p.Block_stmt()

			localctx.(*Anonymous_sub_expressionContext).body = _x
		}

	case 16:
		localctx = NewLoopex_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(308)

			var _lt = p.GetTokenStream().LT(1)

			localctx.(*Loopex_expressionContext).loopex = _lt

			_la = p.GetTokenStream().LA(1)

			if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&58720256) != 0) {
				var _ri = p.GetErrorHandler().RecoverInline(p)

				localctx.(*Loopex_expressionContext).loopex = _ri
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

	case 17:
		localctx = NewScalarContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(309)
			p.MatchFast(PerlParserSCALAR)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 18:
		localctx = NewArrayContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(310)
			p.MatchFast(PerlParserARRAY_VAR)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 19:
		localctx = NewHashContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(311)
			p.MatchFast(PerlParserHASH_VAR)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 20:
		localctx = NewNumberContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(312)
			p.MatchFast(PerlParserNUMBER)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 21:
		localctx = NewString_literalContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(313)
			_la = p.GetTokenStream().LA(1)

			if !(_la == PerlParserDQ_STRING || _la == PerlParserSQ_STRING) {
				p.GetErrorHandler().RecoverInline(p)
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}

	case 22:
		localctx = NewQualified_barewordContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(314)
			p.MatchFast(PerlParserBARE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(315)
			p.MatchFast(PerlParserCOLON)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(316)
			p.MatchFast(PerlParserCOLON)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(317)
			p.MatchFast(PerlParserBARE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(323)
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
					p.SetState(318)
					p.MatchFast(PerlParserCOLON)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(319)
					p.MatchFast(PerlParserCOLON)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(320)
					p.MatchFast(PerlParserBARE)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			}
			p.SetState(325)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 35, p.GetParserRuleContext())
			if p.HasError() {
				goto errorExit
			}
		}

	case 23:
		localctx = NewBarewordContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(326)
			p.MatchFast(PerlParserBARE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 24:
		localctx = NewBarewordContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(327)
			p.MatchFast(PerlParserOPWORD_X)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case antlr.ATNInvalidAltNumber:
		goto errorExit
	}
	p.GetParserRuleContext().SetStop(p.GetTokenStream().LT(-1))
	p.SetState(413)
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
			if len(p.GetParseListeners()) != 0 {
				p.TriggerExitRuleEvent()
			}
			_prevctx = localctx
			p.SetState(411)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 39, p.GetParserRuleContext()) {
			case 1:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(330)

				if !(p.Precpred(p.GetParserRuleContext(), 33)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 33)", ""))
					goto errorExit
				}
				{
					p.SetState(331)

					var _m = p.MatchFast(PerlParserPOW)

					localctx.(*Binary_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(332)

					var _x = p.expression(33)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 2:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(333)

				if !(p.Precpred(p.GetParserRuleContext(), 31)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 31)", ""))
					goto errorExit
				}
				{
					p.SetState(334)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64((_la-35)) & ^0x3f) == 0 && ((int64(1)<<(_la-35))&504403158265495553) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(335)

					var _x = p.expression(32)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 3:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(336)

				if !(p.Precpred(p.GetParserRuleContext(), 30)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 30)", ""))
					goto errorExit
				}
				{
					p.SetState(337)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64((_la-86)) & ^0x3f) == 0 && ((int64(1)<<(_la-86))&25) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(338)

					var _x = p.expression(31)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 4:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(339)

				if !(p.Precpred(p.GetParserRuleContext(), 29)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 29)", ""))
					goto errorExit
				}
				{
					p.SetState(340)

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
					p.SetState(341)

					var _x = p.expression(30)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 5:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(342)

				if !(p.Precpred(p.GetParserRuleContext(), 28)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 28)", ""))
					goto errorExit
				}
				{
					p.SetState(343)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64((_la-75)) & ^0x3f) == 0 && ((int64(1)<<(_la-75))&12291) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(344)

					var _x = p.expression(29)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 6:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(345)

				if !(p.Precpred(p.GetParserRuleContext(), 27)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 27)", ""))
					goto errorExit
				}
				{
					p.SetState(346)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&32212254720) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(347)

					var _x = p.expression(28)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 7:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(348)

				if !(p.Precpred(p.GetParserRuleContext(), 26)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 26)", ""))
					goto errorExit
				}
				{
					p.SetState(349)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64((_la-29)) & ^0x3f) == 0 && ((int64(1)<<(_la-29))&2023101395107843) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(350)

					var _x = p.expression(27)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 8:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(351)

				if !(p.Precpred(p.GetParserRuleContext(), 25)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 25)", ""))
					goto errorExit
				}
				{
					p.SetState(352)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_expressionContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64((_la-96)) & ^0x3f) == 0 && ((int64(1)<<(_la-96))&7) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_expressionContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(353)

					var _x = p.expression(26)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 9:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(354)

				if !(p.Precpred(p.GetParserRuleContext(), 24)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 24)", ""))
					goto errorExit
				}
				{
					p.SetState(355)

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
					p.SetState(356)

					var _x = p.expression(25)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 10:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(357)

				if !(p.Precpred(p.GetParserRuleContext(), 23)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 23)", ""))
					goto errorExit
				}
				{
					p.SetState(358)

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
					p.SetState(359)

					var _x = p.expression(24)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 11:
				localctx = func() *Binary_expressionContext {
					return NewBinary_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(360)

				if !(p.Precpred(p.GetParserRuleContext(), 22)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 22)", ""))
					goto errorExit
				}
				{
					p.SetState(361)

					var _m = p.MatchFast(PerlParserRANGE)

					localctx.(*Binary_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(362)

					var _x = p.expression(23)

					localctx.(*Binary_expressionContext).right = _x
				}

			case 12:
				localctx = func() *Conditional_expressionContext {
					return NewConditional_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Conditional_expressionContext).condition = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(363)

				if !(p.Precpred(p.GetParserRuleContext(), 21)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 21)", ""))
					goto errorExit
				}
				{
					p.SetState(364)
					p.MatchFast(PerlParserQUESTION)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(365)

					var _x = p.expression(0)

					localctx.(*Conditional_expressionContext).consequent = _x
				}
				{
					p.SetState(366)
					p.MatchFast(PerlParserCOLON)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(367)

					var _x = p.expression(22)

					localctx.(*Conditional_expressionContext).alternative = _x
				}

			case 13:
				localctx = func() *Assignment_expressionContext {
					return NewAssignment_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Assignment_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(369)

				if !(p.Precpred(p.GetParserRuleContext(), 20)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 20)", ""))
					goto errorExit
				}
				{
					p.SetState(370)

					var _m = p.MatchFast(PerlParserASSIGN)

					localctx.(*Assignment_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(371)

					var _x = p.expression(20)

					localctx.(*Assignment_expressionContext).right = _x
				}

			case 14:
				localctx = func() *Assignment_expressionContext {
					return NewAssignment_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Assignment_expressionContext).left = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(372)

				if !(p.Precpred(p.GetParserRuleContext(), 19)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 19)", ""))
					goto errorExit
				}
				{
					p.SetState(373)

					var _m = p.MatchFast(PerlParserCOMPOUND_ASSIGN)

					localctx.(*Assignment_expressionContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(374)

					var _x = p.expression(20)

					localctx.(*Assignment_expressionContext).right = _x
				}

			case 15:
				localctx = func() *Postinc_expressionContext {
					return NewPostinc_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Postinc_expressionContext).operand = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(375)

				if !(p.Precpred(p.GetParserRuleContext(), 42)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 42)", ""))
					goto errorExit
				}
				{
					p.SetState(376)
					p.MatchFast(PerlParserINC)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 16:
				localctx = func() *Postdec_expressionContext {
					return NewPostdec_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Postdec_expressionContext).operand = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(377)

				if !(p.Precpred(p.GetParserRuleContext(), 41)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 41)", ""))
					goto errorExit
				}
				{
					p.SetState(378)
					p.MatchFast(PerlParserDEC)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 17:
				localctx = func() *Array_element_expressionContext {
					return NewArray_element_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Array_element_expressionContext).array = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(379)

				if !(p.Precpred(p.GetParserRuleContext(), 38)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 38)", ""))
					goto errorExit
				}
				{
					p.SetState(380)
					p.MatchFast(PerlParserLBRACK)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(381)

					var _x = p.expression(0)

					localctx.(*Array_element_expressionContext).index = _x
				}
				{
					p.SetState(382)
					p.MatchFast(PerlParserRBRACK)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 18:
				localctx = func() *Hash_element_expressionContext {
					return NewHash_element_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Hash_element_expressionContext).hash = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(384)

				if !(p.Precpred(p.GetParserRuleContext(), 37)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 37)", ""))
					goto errorExit
				}
				{
					p.SetState(385)
					p.MatchFast(PerlParserLBRACE)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(386)

					var _x = p.expression(0)

					localctx.(*Hash_element_expressionContext).key = _x
				}
				{
					p.SetState(387)
					p.MatchFast(PerlParserRBRACE)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 19:
				localctx = func() *Method_call_expressionContext {
					return NewMethod_call_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Method_call_expressionContext).invocant = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(389)

				if !(p.Precpred(p.GetParserRuleContext(), 36)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 36)", ""))
					goto errorExit
				}
				{
					p.SetState(390)
					p.MatchFast(PerlParserARROW)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(391)

					var _x = p.Bareword_ref()

					localctx.(*Method_call_expressionContext).method = _x
				}
				p.SetState(397)
				p.SyncParser(p)

				if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 38, p.GetParserRuleContext()) == 1 {
					{
						p.SetState(392)
						p.MatchFast(PerlParserLPAREN)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}
					p.SetState(394)
					_la = p.SyncLA1For(p)
					if p.HasError() {
						goto errorExit
					}

					if ((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-34300985662) != 0) || ((int64((_la-64)) & ^0x3f) == 0 && ((int64(1)<<(_la-64))&11548193980479) != 0) {
						{
							p.SetState(393)

							var _x = p.List_expression()

							localctx.(*Method_call_expressionContext).arguments = _x
						}

					}
					{
						p.SetState(396)
						p.MatchFast(PerlParserRPAREN)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				} else if p.HasError() { // JIM
					goto errorExit
				}

			case 20:
				localctx = func() *Hash_deref_expressionContext {
					return NewHash_deref_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Hash_deref_expressionContext).invocant = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(399)

				if !(p.Precpred(p.GetParserRuleContext(), 35)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 35)", ""))
					goto errorExit
				}
				{
					p.SetState(400)
					p.MatchFast(PerlParserARROW)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(401)
					p.MatchFast(PerlParserLBRACE)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(402)

					var _x = p.expression(0)

					localctx.(*Hash_deref_expressionContext).key = _x
				}
				{
					p.SetState(403)
					p.MatchFast(PerlParserRBRACE)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 21:
				localctx = func() *Array_deref_expressionContext {
					return NewArray_deref_expressionContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Array_deref_expressionContext).invocant = _prevctx

				p.PushNewRecursionContext(localctx, _startState, PerlParserRULE_expression)
				p.SetState(405)

				if !(p.Precpred(p.GetParserRuleContext(), 34)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 34)", ""))
					goto errorExit
				}
				{
					p.SetState(406)
					p.MatchFast(PerlParserARROW)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(407)
					p.MatchFast(PerlParserLBRACK)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(408)

					var _x = p.expression(0)

					localctx.(*Array_deref_expressionContext).index = _x
				}
				{
					p.SetState(409)
					p.MatchFast(PerlParserRBRACK)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

		}
		p.SetState(415)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 40, p.GetParserRuleContext())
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
	case 19:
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
		return p.Precpred(p.GetParserRuleContext(), 33)

	case 1:
		return p.Precpred(p.GetParserRuleContext(), 31)

	case 2:
		return p.Precpred(p.GetParserRuleContext(), 30)

	case 3:
		return p.Precpred(p.GetParserRuleContext(), 29)

	case 4:
		return p.Precpred(p.GetParserRuleContext(), 28)

	case 5:
		return p.Precpred(p.GetParserRuleContext(), 27)

	case 6:
		return p.Precpred(p.GetParserRuleContext(), 26)

	case 7:
		return p.Precpred(p.GetParserRuleContext(), 25)

	case 8:
		return p.Precpred(p.GetParserRuleContext(), 24)

	case 9:
		return p.Precpred(p.GetParserRuleContext(), 23)

	case 10:
		return p.Precpred(p.GetParserRuleContext(), 22)

	case 11:
		return p.Precpred(p.GetParserRuleContext(), 21)

	case 12:
		return p.Precpred(p.GetParserRuleContext(), 20)

	case 13:
		return p.Precpred(p.GetParserRuleContext(), 19)

	case 14:
		return p.Precpred(p.GetParserRuleContext(), 42)

	case 15:
		return p.Precpred(p.GetParserRuleContext(), 41)

	case 16:
		return p.Precpred(p.GetParserRuleContext(), 38)

	case 17:
		return p.Precpred(p.GetParserRuleContext(), 37)

	case 18:
		return p.Precpred(p.GetParserRuleContext(), 36)

	case 19:
		return p.Precpred(p.GetParserRuleContext(), 35)

	case 20:
		return p.Precpred(p.GetParserRuleContext(), 34)

	default:
		panic("No predicate with index: " + fmt.Sprint(predIndex))
	}
}
