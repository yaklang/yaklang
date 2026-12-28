// Code generated from ./R.g4 by ANTLR 4.13.2. DO NOT EDIT.

package rparser // R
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

type RParser struct {
	*antlr.BaseParser
}

var RParserStaticData struct {
	once                   sync.Once
	serializedATN          []int32
	LiteralNames           []string
	SymbolicNames          []string
	RuleNames              []string
	PredictionContextCache *antlr.PredictionContextCache
	atn                    *antlr.ATN
	decisionToDFA          []*antlr.DFA
}

func rParserInit() {
	staticData := &RParserStaticData
	staticData.LiteralNames = []string{
		"", "':::'", "'::'", "'$'", "'@'", "'^'", "'**'", "'!'", "'~'", "'+'",
		"'-'", "'*'", "'/'", "'%%'", "'>='", "'<='", "'=='", "'!='", "'>'",
		"'<'", "'&&'", "'&'", "'||'", "'|'", "':'", "'|>'", "'<-'", "'<<-'",
		"'->'", "'->>'", "'='", "'('", "')'", "'{'", "'}'", "'break'", "'next'",
		"'TRUE'", "'FALSE'", "'NULL'", "'function'", "'\\'", "','", "", "'['",
		"']'", "'...'", "'if'", "'else'", "'for'", "'while'", "'repeat'", "'in'",
		"", "", "", "", "", "", "", "';'",
	}
	staticData.SymbolicNames = []string{
		"", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "",
		"", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "",
		"", "", "", "", "", "", "", "", "", "USER_OP", "LBRACK", "RBRACK", "ELLIPSIS",
		"IF", "ELSE", "FOR", "WHILE", "REPEAT", "IN", "HEX", "FLOAT", "INT",
		"STRING", "ID", "COMMENT", "NL", "SEMICOLON", "WS", "UNKNOWN", "ASSIGN",
	}
	staticData.RuleNames = []string{
		"program", "anyToken", "expression", "blockToken", "function_keyword",
		"argument_list", "subscript_list", "argument", "argument_name", "parameters",
		"parameter", "ident",
	}
	staticData.PredictionContextCache = antlr.NewPredictionContextCache()
	staticData.serializedATN = []int32{
		4, 1, 63, 205, 2, 0, 7, 0, 2, 1, 7, 1, 2, 2, 7, 2, 2, 3, 7, 3, 2, 4, 7,
		4, 2, 5, 7, 5, 2, 6, 7, 6, 2, 7, 7, 7, 2, 8, 7, 8, 2, 9, 7, 9, 2, 10, 7,
		10, 2, 11, 7, 11, 1, 0, 1, 0, 5, 0, 27, 8, 0, 10, 0, 12, 0, 30, 9, 0, 1,
		0, 1, 0, 1, 1, 1, 1, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 3, 2, 42, 8, 2,
		1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 5, 2, 54, 8,
		2, 10, 2, 12, 2, 57, 9, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1,
		2, 3, 2, 67, 8, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2,
		1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2,
		1, 2, 1, 2, 1, 2, 1, 2, 3, 2, 94, 8, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1,
		2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1,
		2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1,
		2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 3, 2, 135, 8,
		2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 3, 2, 142, 8, 2, 1, 2, 1, 2, 1, 2, 1,
		2, 5, 2, 148, 8, 2, 10, 2, 12, 2, 151, 9, 2, 1, 3, 1, 3, 1, 4, 1, 4, 1,
		5, 1, 5, 1, 5, 1, 5, 5, 5, 161, 8, 5, 10, 5, 12, 5, 164, 9, 5, 3, 5, 166,
		8, 5, 1, 5, 1, 5, 1, 6, 1, 6, 1, 6, 5, 6, 173, 8, 6, 10, 6, 12, 6, 176,
		9, 6, 1, 7, 1, 7, 1, 7, 3, 7, 181, 8, 7, 1, 7, 1, 7, 1, 8, 1, 8, 1, 9,
		1, 9, 1, 9, 5, 9, 190, 8, 9, 10, 9, 12, 9, 193, 9, 9, 1, 10, 1, 10, 1,
		10, 3, 10, 198, 8, 10, 1, 10, 3, 10, 201, 8, 10, 1, 11, 1, 11, 1, 11, 0,
		1, 4, 12, 0, 2, 4, 6, 8, 10, 12, 14, 16, 18, 20, 22, 0, 11, 0, 1, 1, 0,
		7, 10, 1, 0, 11, 13, 1, 0, 9, 10, 1, 0, 14, 19, 1, 0, 20, 23, 1, 0, 26,
		30, 1, 0, 1, 4, 1, 0, 56, 57, 1, 1, 34, 34, 1, 0, 40, 41, 238, 0, 28, 1,
		0, 0, 0, 2, 33, 1, 0, 0, 0, 4, 93, 1, 0, 0, 0, 6, 152, 1, 0, 0, 0, 8, 154,
		1, 0, 0, 0, 10, 156, 1, 0, 0, 0, 12, 169, 1, 0, 0, 0, 14, 180, 1, 0, 0,
		0, 16, 184, 1, 0, 0, 0, 18, 186, 1, 0, 0, 0, 20, 200, 1, 0, 0, 0, 22, 202,
		1, 0, 0, 0, 24, 27, 3, 4, 2, 0, 25, 27, 3, 2, 1, 0, 26, 24, 1, 0, 0, 0,
		26, 25, 1, 0, 0, 0, 27, 30, 1, 0, 0, 0, 28, 26, 1, 0, 0, 0, 28, 29, 1,
		0, 0, 0, 29, 31, 1, 0, 0, 0, 30, 28, 1, 0, 0, 0, 31, 32, 5, 0, 0, 1, 32,
		1, 1, 0, 0, 0, 33, 34, 8, 0, 0, 0, 34, 3, 1, 0, 0, 0, 35, 36, 6, 2, -1,
		0, 36, 37, 7, 1, 0, 0, 37, 94, 3, 4, 2, 26, 38, 39, 3, 8, 4, 0, 39, 41,
		5, 31, 0, 0, 40, 42, 3, 18, 9, 0, 41, 40, 1, 0, 0, 0, 41, 42, 1, 0, 0,
		0, 42, 43, 1, 0, 0, 0, 43, 44, 5, 32, 0, 0, 44, 45, 3, 4, 2, 16, 45, 94,
		1, 0, 0, 0, 46, 47, 5, 31, 0, 0, 47, 48, 3, 4, 2, 0, 48, 49, 5, 32, 0,
		0, 49, 94, 1, 0, 0, 0, 50, 55, 5, 33, 0, 0, 51, 54, 3, 4, 2, 0, 52, 54,
		3, 6, 3, 0, 53, 51, 1, 0, 0, 0, 53, 52, 1, 0, 0, 0, 54, 57, 1, 0, 0, 0,
		55, 53, 1, 0, 0, 0, 55, 56, 1, 0, 0, 0, 56, 58, 1, 0, 0, 0, 57, 55, 1,
		0, 0, 0, 58, 94, 5, 34, 0, 0, 59, 60, 5, 47, 0, 0, 60, 61, 5, 31, 0, 0,
		61, 62, 3, 4, 2, 0, 62, 63, 5, 32, 0, 0, 63, 66, 3, 4, 2, 0, 64, 65, 5,
		48, 0, 0, 65, 67, 3, 4, 2, 0, 66, 64, 1, 0, 0, 0, 66, 67, 1, 0, 0, 0, 67,
		94, 1, 0, 0, 0, 68, 69, 5, 49, 0, 0, 69, 70, 5, 31, 0, 0, 70, 71, 3, 22,
		11, 0, 71, 72, 5, 52, 0, 0, 72, 73, 3, 4, 2, 0, 73, 74, 5, 32, 0, 0, 74,
		75, 3, 4, 2, 12, 75, 94, 1, 0, 0, 0, 76, 77, 5, 50, 0, 0, 77, 78, 5, 31,
		0, 0, 78, 79, 3, 4, 2, 0, 79, 80, 5, 32, 0, 0, 80, 81, 3, 4, 2, 11, 81,
		94, 1, 0, 0, 0, 82, 83, 5, 51, 0, 0, 83, 94, 3, 4, 2, 10, 84, 94, 5, 35,
		0, 0, 85, 94, 5, 36, 0, 0, 86, 94, 3, 22, 11, 0, 87, 94, 5, 55, 0, 0, 88,
		94, 5, 54, 0, 0, 89, 94, 5, 56, 0, 0, 90, 94, 5, 37, 0, 0, 91, 94, 5, 38,
		0, 0, 92, 94, 5, 39, 0, 0, 93, 35, 1, 0, 0, 0, 93, 38, 1, 0, 0, 0, 93,
		46, 1, 0, 0, 0, 93, 50, 1, 0, 0, 0, 93, 59, 1, 0, 0, 0, 93, 68, 1, 0, 0,
		0, 93, 76, 1, 0, 0, 0, 93, 82, 1, 0, 0, 0, 93, 84, 1, 0, 0, 0, 93, 85,
		1, 0, 0, 0, 93, 86, 1, 0, 0, 0, 93, 87, 1, 0, 0, 0, 93, 88, 1, 0, 0, 0,
		93, 89, 1, 0, 0, 0, 93, 90, 1, 0, 0, 0, 93, 91, 1, 0, 0, 0, 93, 92, 1,
		0, 0, 0, 94, 149, 1, 0, 0, 0, 95, 96, 10, 28, 0, 0, 96, 97, 5, 5, 0, 0,
		97, 148, 3, 4, 2, 28, 98, 99, 10, 27, 0, 0, 99, 100, 5, 6, 0, 0, 100, 148,
		3, 4, 2, 27, 101, 102, 10, 25, 0, 0, 102, 103, 7, 2, 0, 0, 103, 148, 3,
		4, 2, 26, 104, 105, 10, 24, 0, 0, 105, 106, 7, 3, 0, 0, 106, 148, 3, 4,
		2, 25, 107, 108, 10, 23, 0, 0, 108, 109, 7, 4, 0, 0, 109, 148, 3, 4, 2,
		24, 110, 111, 10, 22, 0, 0, 111, 112, 7, 5, 0, 0, 112, 148, 3, 4, 2, 23,
		113, 114, 10, 21, 0, 0, 114, 115, 5, 24, 0, 0, 115, 148, 3, 4, 2, 22, 116,
		117, 10, 20, 0, 0, 117, 118, 5, 8, 0, 0, 118, 148, 3, 4, 2, 21, 119, 120,
		10, 19, 0, 0, 120, 121, 5, 25, 0, 0, 121, 148, 3, 4, 2, 20, 122, 123, 10,
		18, 0, 0, 123, 124, 5, 43, 0, 0, 124, 148, 3, 4, 2, 19, 125, 126, 10, 17,
		0, 0, 126, 127, 7, 6, 0, 0, 127, 148, 3, 4, 2, 17, 128, 129, 10, 32, 0,
		0, 129, 130, 7, 7, 0, 0, 130, 148, 7, 8, 0, 0, 131, 132, 10, 31, 0, 0,
		132, 134, 5, 44, 0, 0, 133, 135, 3, 12, 6, 0, 134, 133, 1, 0, 0, 0, 134,
		135, 1, 0, 0, 0, 135, 136, 1, 0, 0, 0, 136, 148, 5, 45, 0, 0, 137, 138,
		10, 30, 0, 0, 138, 139, 5, 44, 0, 0, 139, 141, 5, 44, 0, 0, 140, 142, 3,
		12, 6, 0, 141, 140, 1, 0, 0, 0, 141, 142, 1, 0, 0, 0, 142, 143, 1, 0, 0,
		0, 143, 144, 5, 45, 0, 0, 144, 148, 5, 45, 0, 0, 145, 146, 10, 29, 0, 0,
		146, 148, 3, 10, 5, 0, 147, 95, 1, 0, 0, 0, 147, 98, 1, 0, 0, 0, 147, 101,
		1, 0, 0, 0, 147, 104, 1, 0, 0, 0, 147, 107, 1, 0, 0, 0, 147, 110, 1, 0,
		0, 0, 147, 113, 1, 0, 0, 0, 147, 116, 1, 0, 0, 0, 147, 119, 1, 0, 0, 0,
		147, 122, 1, 0, 0, 0, 147, 125, 1, 0, 0, 0, 147, 128, 1, 0, 0, 0, 147,
		131, 1, 0, 0, 0, 147, 137, 1, 0, 0, 0, 147, 145, 1, 0, 0, 0, 148, 151,
		1, 0, 0, 0, 149, 147, 1, 0, 0, 0, 149, 150, 1, 0, 0, 0, 150, 5, 1, 0, 0,
		0, 151, 149, 1, 0, 0, 0, 152, 153, 8, 9, 0, 0, 153, 7, 1, 0, 0, 0, 154,
		155, 7, 10, 0, 0, 155, 9, 1, 0, 0, 0, 156, 165, 5, 31, 0, 0, 157, 162,
		3, 14, 7, 0, 158, 159, 5, 42, 0, 0, 159, 161, 3, 14, 7, 0, 160, 158, 1,
		0, 0, 0, 161, 164, 1, 0, 0, 0, 162, 160, 1, 0, 0, 0, 162, 163, 1, 0, 0,
		0, 163, 166, 1, 0, 0, 0, 164, 162, 1, 0, 0, 0, 165, 157, 1, 0, 0, 0, 165,
		166, 1, 0, 0, 0, 166, 167, 1, 0, 0, 0, 167, 168, 5, 32, 0, 0, 168, 11,
		1, 0, 0, 0, 169, 174, 3, 14, 7, 0, 170, 171, 5, 42, 0, 0, 171, 173, 3,
		14, 7, 0, 172, 170, 1, 0, 0, 0, 173, 176, 1, 0, 0, 0, 174, 172, 1, 0, 0,
		0, 174, 175, 1, 0, 0, 0, 175, 13, 1, 0, 0, 0, 176, 174, 1, 0, 0, 0, 177,
		178, 3, 16, 8, 0, 178, 179, 5, 63, 0, 0, 179, 181, 1, 0, 0, 0, 180, 177,
		1, 0, 0, 0, 180, 181, 1, 0, 0, 0, 181, 182, 1, 0, 0, 0, 182, 183, 3, 4,
		2, 0, 183, 15, 1, 0, 0, 0, 184, 185, 7, 8, 0, 0, 185, 17, 1, 0, 0, 0, 186,
		191, 3, 20, 10, 0, 187, 188, 5, 42, 0, 0, 188, 190, 3, 20, 10, 0, 189,
		187, 1, 0, 0, 0, 190, 193, 1, 0, 0, 0, 191, 189, 1, 0, 0, 0, 191, 192,
		1, 0, 0, 0, 192, 19, 1, 0, 0, 0, 193, 191, 1, 0, 0, 0, 194, 197, 3, 22,
		11, 0, 195, 196, 5, 63, 0, 0, 196, 198, 3, 4, 2, 0, 197, 195, 1, 0, 0,
		0, 197, 198, 1, 0, 0, 0, 198, 201, 1, 0, 0, 0, 199, 201, 5, 46, 0, 0, 200,
		194, 1, 0, 0, 0, 200, 199, 1, 0, 0, 0, 201, 21, 1, 0, 0, 0, 202, 203, 5,
		57, 0, 0, 203, 23, 1, 0, 0, 0, 18, 26, 28, 41, 53, 55, 66, 93, 134, 141,
		147, 149, 162, 165, 174, 180, 191, 197, 200,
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

// RParserInit initializes any static state used to implement RParser. By default the
// static state used to implement the parser is lazily initialized during the first call to
// NewRParser(). You can call this function if you wish to initialize the static state ahead
// of time.
func RParserInit() {
	staticData := &RParserStaticData
	staticData.once.Do(rParserInit)
}

// NewRParser produces a new parser instance for the optional input antlr.TokenStream.
func NewRParser(input antlr.TokenStream) *RParser {
	RParserInit()
	this := new(RParser)
	this.BaseParser = antlr.NewBaseParser(input)
	staticData := &RParserStaticData
	this.Interpreter = antlr.NewParserATNSimulator(this, staticData.atn, staticData.decisionToDFA, staticData.PredictionContextCache)
	this.RuleNames = staticData.RuleNames
	this.LiteralNames = staticData.LiteralNames
	this.SymbolicNames = staticData.SymbolicNames
	this.GrammarFileName = "R.g4"

	return this
}

// RParser tokens.
const (
	RParserEOF       = antlr.TokenEOF
	RParserT__0      = 1
	RParserT__1      = 2
	RParserT__2      = 3
	RParserT__3      = 4
	RParserT__4      = 5
	RParserT__5      = 6
	RParserT__6      = 7
	RParserT__7      = 8
	RParserT__8      = 9
	RParserT__9      = 10
	RParserT__10     = 11
	RParserT__11     = 12
	RParserT__12     = 13
	RParserT__13     = 14
	RParserT__14     = 15
	RParserT__15     = 16
	RParserT__16     = 17
	RParserT__17     = 18
	RParserT__18     = 19
	RParserT__19     = 20
	RParserT__20     = 21
	RParserT__21     = 22
	RParserT__22     = 23
	RParserT__23     = 24
	RParserT__24     = 25
	RParserT__25     = 26
	RParserT__26     = 27
	RParserT__27     = 28
	RParserT__28     = 29
	RParserT__29     = 30
	RParserT__30     = 31
	RParserT__31     = 32
	RParserT__32     = 33
	RParserT__33     = 34
	RParserT__34     = 35
	RParserT__35     = 36
	RParserT__36     = 37
	RParserT__37     = 38
	RParserT__38     = 39
	RParserT__39     = 40
	RParserT__40     = 41
	RParserT__41     = 42
	RParserUSER_OP   = 43
	RParserLBRACK    = 44
	RParserRBRACK    = 45
	RParserELLIPSIS  = 46
	RParserIF        = 47
	RParserELSE      = 48
	RParserFOR       = 49
	RParserWHILE     = 50
	RParserREPEAT    = 51
	RParserIN        = 52
	RParserHEX       = 53
	RParserFLOAT     = 54
	RParserINT       = 55
	RParserSTRING    = 56
	RParserID        = 57
	RParserCOMMENT   = 58
	RParserNL        = 59
	RParserSEMICOLON = 60
	RParserWS        = 61
	RParserUNKNOWN   = 62
	RParserASSIGN    = 63
)

// RParser rules.
const (
	RParserRULE_program          = 0
	RParserRULE_anyToken         = 1
	RParserRULE_expression       = 2
	RParserRULE_blockToken       = 3
	RParserRULE_function_keyword = 4
	RParserRULE_argument_list    = 5
	RParserRULE_subscript_list   = 6
	RParserRULE_argument         = 7
	RParserRULE_argument_name    = 8
	RParserRULE_parameters       = 9
	RParserRULE_parameter        = 10
	RParserRULE_ident            = 11
)

// IProgramContext is an interface to support dynamic dispatch.
type IProgramContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	EOF() antlr.TerminalNode
	AllExpression() []IExpressionContext
	Expression(i int) IExpressionContext
	AllAnyToken() []IAnyTokenContext
	AnyToken(i int) IAnyTokenContext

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
	p.RuleIndex = RParserRULE_program
	return p
}

func InitEmptyProgramContext(p *ProgramContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_program
}

func (*ProgramContext) IsProgramContext() {}

func NewProgramContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *ProgramContext {
	var p = new(ProgramContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RParserRULE_program

	return p
}

func (s *ProgramContext) GetParser() antlr.Parser { return s.parser }

func (s *ProgramContext) EOF() antlr.TerminalNode {
	return s.GetToken(RParserEOF, 0)
}

func (s *ProgramContext) AllExpression() []IExpressionContext {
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

func (s *ProgramContext) Expression(i int) IExpressionContext {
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

func (s *ProgramContext) AllAnyToken() []IAnyTokenContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IAnyTokenContext); ok {
			len++
		}
	}

	tst := make([]IAnyTokenContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IAnyTokenContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *ProgramContext) AnyToken(i int) IAnyTokenContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IAnyTokenContext); ok {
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

func (p *RParser) Program() (localctx IProgramContext) {
	this := p
	_ = this

	localctx = NewProgramContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 0, RParserRULE_program)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(28)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for (int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-2) != 0 {
		p.SetState(26)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}

		switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 0, p.GetParserRuleContext()) {
		case 1:
			{
				p.SetState(24)
				p.expression(0)
			}

		case 2:
			{
				p.SetState(25)
				p.AnyToken()
			}

		case antlr.ATNInvalidAltNumber:
			goto errorExit
		}

		p.SetState(30)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(31)
		p.MatchFast(RParserEOF)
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

// IAnyTokenContext is an interface to support dynamic dispatch.
type IAnyTokenContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	EOF() antlr.TerminalNode

	// IsAnyTokenContext differentiates from other interfaces.
	IsAnyTokenContext()
}

type AnyTokenContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyAnyTokenContext() *AnyTokenContext {
	var p = new(AnyTokenContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_anyToken
	return p
}

func InitEmptyAnyTokenContext(p *AnyTokenContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_anyToken
}

func (*AnyTokenContext) IsAnyTokenContext() {}

func NewAnyTokenContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *AnyTokenContext {
	var p = new(AnyTokenContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RParserRULE_anyToken

	return p
}

func (s *AnyTokenContext) GetParser() antlr.Parser { return s.parser }

func (s *AnyTokenContext) EOF() antlr.TerminalNode {
	return s.GetToken(RParserEOF, 0)
}

func (s *AnyTokenContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *AnyTokenContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RParser) AnyToken() (localctx IAnyTokenContext) {
	this := p
	_ = this

	localctx = NewAnyTokenContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 2, RParserRULE_anyToken)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(33)
		_la = p.GetTokenStream().LA(1)

		if _la <= 0 || _la == RParserEOF {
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
	p.RuleIndex = RParserRULE_expression
	return p
}

func InitEmptyExpressionContext(p *ExpressionContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_expression
}

func (*ExpressionContext) IsExpressionContext() {}

func NewExpressionContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *ExpressionContext {
	var p = new(ExpressionContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RParserRULE_expression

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
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *NextContext) GetRuleContext() antlr.RuleContext {
	return s
}

type IdentifierContext struct {
	ExpressionContext
}

func NewIdentifierContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *IdentifierContext {
	p := &IdentifierContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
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

type Unary_operatorContext struct {
	ExpressionContext
	operator antlr.Token
	rhs      IExpressionContext
}

func NewUnary_operatorContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Unary_operatorContext {
	p := &Unary_operatorContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Unary_operatorContext) GetOperator() antlr.Token { return s.operator }

func (s *Unary_operatorContext) SetOperator(v antlr.Token) { s.operator = v }

func (s *Unary_operatorContext) GetRhs() IExpressionContext { return s.rhs }

func (s *Unary_operatorContext) SetRhs(v IExpressionContext) { s.rhs = v }

func (s *Unary_operatorContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Unary_operatorContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

type Repeat_statementContext struct {
	ExpressionContext
	body IExpressionContext
}

func NewRepeat_statementContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Repeat_statementContext {
	p := &Repeat_statementContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Repeat_statementContext) GetBody() IExpressionContext { return s.body }

func (s *Repeat_statementContext) SetBody(v IExpressionContext) { s.body = v }

func (s *Repeat_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Repeat_statementContext) REPEAT() antlr.TerminalNode {
	return s.GetToken(RParserREPEAT, 0)
}

func (s *Repeat_statementContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

type StringContext struct {
	ExpressionContext
}

func NewStringContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *StringContext {
	p := &StringContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *StringContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *StringContext) STRING() antlr.TerminalNode {
	return s.GetToken(RParserSTRING, 0)
}

type BreakContext struct {
	ExpressionContext
}

func NewBreakContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *BreakContext {
	p := &BreakContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *BreakContext) GetRuleContext() antlr.RuleContext {
	return s
}

type FalseContext struct {
	ExpressionContext
}

func NewFalseContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *FalseContext {
	p := &FalseContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *FalseContext) GetRuleContext() antlr.RuleContext {
	return s
}

type IntegerContext struct {
	ExpressionContext
}

func NewIntegerContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *IntegerContext {
	p := &IntegerContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *IntegerContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *IntegerContext) INT() antlr.TerminalNode {
	return s.GetToken(RParserINT, 0)
}

type FloatContext struct {
	ExpressionContext
}

func NewFloatContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *FloatContext {
	p := &FloatContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *FloatContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *FloatContext) FLOAT() antlr.TerminalNode {
	return s.GetToken(RParserFLOAT, 0)
}

type Index_operatorContext struct {
	ExpressionContext
	object IExpressionContext
	index  ISubscript_listContext
}

func NewIndex_operatorContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Index_operatorContext {
	p := &Index_operatorContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Index_operatorContext) GetObject() IExpressionContext { return s.object }

func (s *Index_operatorContext) GetIndex() ISubscript_listContext { return s.index }

func (s *Index_operatorContext) SetObject(v IExpressionContext) { s.object = v }

func (s *Index_operatorContext) SetIndex(v ISubscript_listContext) { s.index = v }

func (s *Index_operatorContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Index_operatorContext) LBRACK() antlr.TerminalNode {
	return s.GetToken(RParserLBRACK, 0)
}

func (s *Index_operatorContext) RBRACK() antlr.TerminalNode {
	return s.GetToken(RParserRBRACK, 0)
}

func (s *Index_operatorContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Index_operatorContext) Subscript_list() ISubscript_listContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(ISubscript_listContext); ok {
			return child
		}
	}
	return nil
}

type CallContext struct {
	ExpressionContext
	function  IExpressionContext
	arguments IArgument_listContext
}

func NewCallContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *CallContext {
	p := &CallContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *CallContext) GetFunction() IExpressionContext { return s.function }

func (s *CallContext) GetArguments() IArgument_listContext { return s.arguments }

func (s *CallContext) SetFunction(v IExpressionContext) { s.function = v }

func (s *CallContext) SetArguments(v IArgument_listContext) { s.arguments = v }

func (s *CallContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *CallContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *CallContext) Argument_list() IArgument_listContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IArgument_listContext); ok {
			return child
		}
	}
	return nil
}

type Braced_expressionContext struct {
	ExpressionContext
	_expression IExpressionContext
	body        []IExpressionContext
}

func NewBraced_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Braced_expressionContext {
	p := &Braced_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Braced_expressionContext) Get_expression() IExpressionContext { return s._expression }

func (s *Braced_expressionContext) Set_expression(v IExpressionContext) { s._expression = v }

func (s *Braced_expressionContext) GetBody() []IExpressionContext { return s.body }

func (s *Braced_expressionContext) SetBody(v []IExpressionContext) { s.body = v }

func (s *Braced_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Braced_expressionContext) AllBlockToken() []IBlockTokenContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IBlockTokenContext); ok {
			len++
		}
	}

	tst := make([]IBlockTokenContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IBlockTokenContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Braced_expressionContext) BlockToken(i int) IBlockTokenContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IBlockTokenContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Braced_expressionContext) AllExpression() []IExpressionContext {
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

func (s *Braced_expressionContext) Expression(i int) IExpressionContext {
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

type For_statementContext struct {
	ExpressionContext
	variable IIdentContext
	sequence IExpressionContext
	body     IExpressionContext
}

func NewFor_statementContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *For_statementContext {
	p := &For_statementContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *For_statementContext) GetVariable() IIdentContext { return s.variable }

func (s *For_statementContext) GetSequence() IExpressionContext { return s.sequence }

func (s *For_statementContext) GetBody() IExpressionContext { return s.body }

func (s *For_statementContext) SetVariable(v IIdentContext) { s.variable = v }

func (s *For_statementContext) SetSequence(v IExpressionContext) { s.sequence = v }

func (s *For_statementContext) SetBody(v IExpressionContext) { s.body = v }

func (s *For_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *For_statementContext) FOR() antlr.TerminalNode {
	return s.GetToken(RParserFOR, 0)
}

func (s *For_statementContext) IN() antlr.TerminalNode {
	return s.GetToken(RParserIN, 0)
}

func (s *For_statementContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *For_statementContext) AllExpression() []IExpressionContext {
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

func (s *For_statementContext) Expression(i int) IExpressionContext {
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

type Binary_operatorContext struct {
	ExpressionContext
	lhs      IExpressionContext
	operator antlr.Token
	rhs      IExpressionContext
}

func NewBinary_operatorContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Binary_operatorContext {
	p := &Binary_operatorContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Binary_operatorContext) GetOperator() antlr.Token { return s.operator }

func (s *Binary_operatorContext) SetOperator(v antlr.Token) { s.operator = v }

func (s *Binary_operatorContext) GetLhs() IExpressionContext { return s.lhs }

func (s *Binary_operatorContext) GetRhs() IExpressionContext { return s.rhs }

func (s *Binary_operatorContext) SetLhs(v IExpressionContext) { s.lhs = v }

func (s *Binary_operatorContext) SetRhs(v IExpressionContext) { s.rhs = v }

func (s *Binary_operatorContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Binary_operatorContext) AllExpression() []IExpressionContext {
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

func (s *Binary_operatorContext) Expression(i int) IExpressionContext {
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

func (s *Binary_operatorContext) USER_OP() antlr.TerminalNode {
	return s.GetToken(RParserUSER_OP, 0)
}

type NullContext struct {
	ExpressionContext
}

func NewNullContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *NullContext {
	p := &NullContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *NullContext) GetRuleContext() antlr.RuleContext {
	return s
}

type Parenthesized_expressionContext struct {
	ExpressionContext
}

func NewParenthesized_expressionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Parenthesized_expressionContext {
	p := &Parenthesized_expressionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Parenthesized_expressionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Parenthesized_expressionContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

type Extract_operatorContext struct {
	ExpressionContext
	lhs      IExpressionContext
	operator antlr.Token
	member   antlr.Token
}

func NewExtract_operatorContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Extract_operatorContext {
	p := &Extract_operatorContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Extract_operatorContext) GetOperator() antlr.Token { return s.operator }

func (s *Extract_operatorContext) GetMember() antlr.Token { return s.member }

func (s *Extract_operatorContext) SetOperator(v antlr.Token) { s.operator = v }

func (s *Extract_operatorContext) SetMember(v antlr.Token) { s.member = v }

func (s *Extract_operatorContext) GetLhs() IExpressionContext { return s.lhs }

func (s *Extract_operatorContext) SetLhs(v IExpressionContext) { s.lhs = v }

func (s *Extract_operatorContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Extract_operatorContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Extract_operatorContext) ID() antlr.TerminalNode {
	return s.GetToken(RParserID, 0)
}

func (s *Extract_operatorContext) STRING() antlr.TerminalNode {
	return s.GetToken(RParserSTRING, 0)
}

type TrueContext struct {
	ExpressionContext
}

func NewTrueContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *TrueContext {
	p := &TrueContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *TrueContext) GetRuleContext() antlr.RuleContext {
	return s
}

type If_statementContext struct {
	ExpressionContext
	condition   IExpressionContext
	consequence IExpressionContext
	alternative IExpressionContext
}

func NewIf_statementContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *If_statementContext {
	p := &If_statementContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *If_statementContext) GetCondition() IExpressionContext { return s.condition }

func (s *If_statementContext) GetConsequence() IExpressionContext { return s.consequence }

func (s *If_statementContext) GetAlternative() IExpressionContext { return s.alternative }

func (s *If_statementContext) SetCondition(v IExpressionContext) { s.condition = v }

func (s *If_statementContext) SetConsequence(v IExpressionContext) { s.consequence = v }

func (s *If_statementContext) SetAlternative(v IExpressionContext) { s.alternative = v }

func (s *If_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *If_statementContext) IF() antlr.TerminalNode {
	return s.GetToken(RParserIF, 0)
}

func (s *If_statementContext) AllExpression() []IExpressionContext {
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

func (s *If_statementContext) Expression(i int) IExpressionContext {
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

func (s *If_statementContext) ELSE() antlr.TerminalNode {
	return s.GetToken(RParserELSE, 0)
}

type Double_index_operatorContext struct {
	ExpressionContext
	object IExpressionContext
	index  ISubscript_listContext
}

func NewDouble_index_operatorContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Double_index_operatorContext {
	p := &Double_index_operatorContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Double_index_operatorContext) GetObject() IExpressionContext { return s.object }

func (s *Double_index_operatorContext) GetIndex() ISubscript_listContext { return s.index }

func (s *Double_index_operatorContext) SetObject(v IExpressionContext) { s.object = v }

func (s *Double_index_operatorContext) SetIndex(v ISubscript_listContext) { s.index = v }

func (s *Double_index_operatorContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Double_index_operatorContext) AllLBRACK() []antlr.TerminalNode {
	return s.GetTokens(RParserLBRACK)
}

func (s *Double_index_operatorContext) LBRACK(i int) antlr.TerminalNode {
	return s.GetToken(RParserLBRACK, i)
}

func (s *Double_index_operatorContext) AllRBRACK() []antlr.TerminalNode {
	return s.GetTokens(RParserRBRACK)
}

func (s *Double_index_operatorContext) RBRACK(i int) antlr.TerminalNode {
	return s.GetToken(RParserRBRACK, i)
}

func (s *Double_index_operatorContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Double_index_operatorContext) Subscript_list() ISubscript_listContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(ISubscript_listContext); ok {
			return child
		}
	}
	return nil
}

type While_statementContext struct {
	ExpressionContext
	condition IExpressionContext
	body      IExpressionContext
}

func NewWhile_statementContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *While_statementContext {
	p := &While_statementContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *While_statementContext) GetCondition() IExpressionContext { return s.condition }

func (s *While_statementContext) GetBody() IExpressionContext { return s.body }

func (s *While_statementContext) SetCondition(v IExpressionContext) { s.condition = v }

func (s *While_statementContext) SetBody(v IExpressionContext) { s.body = v }

func (s *While_statementContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *While_statementContext) WHILE() antlr.TerminalNode {
	return s.GetToken(RParserWHILE, 0)
}

func (s *While_statementContext) AllExpression() []IExpressionContext {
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

func (s *While_statementContext) Expression(i int) IExpressionContext {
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

type Function_definitionContext struct {
	ExpressionContext
	ld   IFunction_keywordContext
	body IExpressionContext
}

func NewFunction_definitionContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *Function_definitionContext {
	p := &Function_definitionContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *Function_definitionContext) GetLd() IFunction_keywordContext { return s.ld }

func (s *Function_definitionContext) GetBody() IExpressionContext { return s.body }

func (s *Function_definitionContext) SetLd(v IFunction_keywordContext) { s.ld = v }

func (s *Function_definitionContext) SetBody(v IExpressionContext) { s.body = v }

func (s *Function_definitionContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Function_definitionContext) Function_keyword() IFunction_keywordContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IFunction_keywordContext); ok {
			return child
		}
	}
	return nil
}

func (s *Function_definitionContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Function_definitionContext) Parameters() IParametersContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IParametersContext); ok {
			return child
		}
	}
	return nil
}

func (p *RParser) Expression() (localctx IExpressionContext) {
	return p.expression(0)
}

func (p *RParser) expression(_p int) (localctx IExpressionContext) {
	this := p
	_ = this

	var _parentctx antlr.ParserRuleContext = p.GetParserRuleContext()

	_parentState := p.GetState()
	var _ruleEntry antlr.ParserRuleContext
	_entry, _reuseEntry := p.TakeRuleEntryContext(RParserRULE_expression)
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
	_startState := 4
	p.EnterRecursionRule(localctx, 4, RParserRULE_expression, _p)
	var _la int

	var _alt int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(93)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case RParserT__6, RParserT__7, RParserT__8, RParserT__9:
			localctx = NewUnary_operatorContext(p, localctx)
			p.SetParserRuleContext(localctx)
			if _ruleEntry != nil {
				p.RecycleRuleEntryContext(_ruleEntry)
				_ruleEntry = nil
			}
			_prevctx = localctx

			{
				p.SetState(36)

				var _lt = p.GetTokenStream().LT(1)

				localctx.(*Unary_operatorContext).operator = _lt

				_la = p.GetTokenStream().LA(1)

				if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&1920) != 0) {
					var _ri = p.GetErrorHandler().RecoverInline(p)

					localctx.(*Unary_operatorContext).operator = _ri
				} else {
					p.GetErrorHandler().ReportMatch(p)
					p.Consume()
				}
			}
			{
				p.SetState(37)

				var _x = p.expression(26)

				localctx.(*Unary_operatorContext).rhs = _x
			}

		case RParserT__39, RParserT__40:
			localctx = NewFunction_definitionContext(p, localctx)
			p.SetParserRuleContext(localctx)
			if _ruleEntry != nil {
				p.RecycleRuleEntryContext(_ruleEntry)
				_ruleEntry = nil
			}
			_prevctx = localctx
			{
				p.SetState(38)

				var _x = p.Function_keyword()

				localctx.(*Function_definitionContext).ld = _x
			}
			{
				p.SetState(39)
				p.MatchFast(RParserT__30)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(41)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == RParserELLIPSIS || _la == RParserID {
				{
					p.SetState(40)
					p.Parameters()
				}

			}
			{
				p.SetState(43)
				p.MatchFast(RParserT__31)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(44)

				var _x = p.expression(16)

				localctx.(*Function_definitionContext).body = _x
			}

		case RParserT__30:
			localctx = NewParenthesized_expressionContext(p, localctx)
			p.SetParserRuleContext(localctx)
			if _ruleEntry != nil {
				p.RecycleRuleEntryContext(_ruleEntry)
				_ruleEntry = nil
			}
			_prevctx = localctx
			{
				p.SetState(46)
				p.MatchFast(RParserT__30)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(47)
				p.expression(0)
			}
			{
				p.SetState(48)
				p.MatchFast(RParserT__31)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case RParserT__32:
			localctx = NewBraced_expressionContext(p, localctx)
			p.SetParserRuleContext(localctx)
			if _ruleEntry != nil {
				p.RecycleRuleEntryContext(_ruleEntry)
				_ruleEntry = nil
			}
			_prevctx = localctx
			{
				p.SetState(50)
				p.MatchFast(RParserT__32)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(55)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			for (int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&-17179869186) != 0 {
				p.SetState(53)
				p.SyncParser(p)
				if p.HasError() {
					goto errorExit
				}

				switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 3, p.GetParserRuleContext()) {
				case 1:
					{
						p.SetState(51)

						var _x = p.expression(0)

						localctx.(*Braced_expressionContext)._expression = _x
					}
					localctx.(*Braced_expressionContext).body = append(localctx.(*Braced_expressionContext).body, localctx.(*Braced_expressionContext)._expression)

				case 2:
					{
						p.SetState(52)
						p.BlockToken()
					}

				case antlr.ATNInvalidAltNumber:
					goto errorExit
				}

				p.SetState(57)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

			}
			{
				p.SetState(58)
				p.MatchFast(RParserT__33)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case RParserIF:
			localctx = NewIf_statementContext(p, localctx)
			p.SetParserRuleContext(localctx)
			if _ruleEntry != nil {
				p.RecycleRuleEntryContext(_ruleEntry)
				_ruleEntry = nil
			}
			_prevctx = localctx
			{
				p.SetState(59)
				p.MatchFast(RParserIF)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(60)
				p.MatchFast(RParserT__30)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(61)

				var _x = p.expression(0)

				localctx.(*If_statementContext).condition = _x
			}
			{
				p.SetState(62)
				p.MatchFast(RParserT__31)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(63)

				var _x = p.expression(0)

				localctx.(*If_statementContext).consequence = _x
			}
			p.SetState(66)
			p.SyncParser(p)

			if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 5, p.GetParserRuleContext()) == 1 {
				{
					p.SetState(64)
					p.MatchFast(RParserELSE)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(65)

					var _x = p.expression(0)

					localctx.(*If_statementContext).alternative = _x
				}

			} else if p.HasError() { // JIM
				goto errorExit
			}

		case RParserFOR:
			localctx = NewFor_statementContext(p, localctx)
			p.SetParserRuleContext(localctx)
			if _ruleEntry != nil {
				p.RecycleRuleEntryContext(_ruleEntry)
				_ruleEntry = nil
			}
			_prevctx = localctx
			{
				p.SetState(68)
				p.MatchFast(RParserFOR)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(69)
				p.MatchFast(RParserT__30)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(70)

				var _x = p.Ident()

				localctx.(*For_statementContext).variable = _x
			}
			{
				p.SetState(71)
				p.MatchFast(RParserIN)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(72)

				var _x = p.expression(0)

				localctx.(*For_statementContext).sequence = _x
			}
			{
				p.SetState(73)
				p.MatchFast(RParserT__31)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(74)

				var _x = p.expression(12)

				localctx.(*For_statementContext).body = _x
			}

		case RParserWHILE:
			localctx = NewWhile_statementContext(p, localctx)
			p.SetParserRuleContext(localctx)
			if _ruleEntry != nil {
				p.RecycleRuleEntryContext(_ruleEntry)
				_ruleEntry = nil
			}
			_prevctx = localctx
			{
				p.SetState(76)
				p.MatchFast(RParserWHILE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(77)
				p.MatchFast(RParserT__30)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(78)

				var _x = p.expression(0)

				localctx.(*While_statementContext).condition = _x
			}
			{
				p.SetState(79)
				p.MatchFast(RParserT__31)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(80)

				var _x = p.expression(11)

				localctx.(*While_statementContext).body = _x
			}

		case RParserREPEAT:
			localctx = NewRepeat_statementContext(p, localctx)
			p.SetParserRuleContext(localctx)
			if _ruleEntry != nil {
				p.RecycleRuleEntryContext(_ruleEntry)
				_ruleEntry = nil
			}
			_prevctx = localctx
			{
				p.SetState(82)
				p.MatchFast(RParserREPEAT)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(83)

				var _x = p.expression(10)

				localctx.(*Repeat_statementContext).body = _x
			}

		case RParserT__34:
			localctx = NewBreakContext(p, localctx)
			p.SetParserRuleContext(localctx)
			if _ruleEntry != nil {
				p.RecycleRuleEntryContext(_ruleEntry)
				_ruleEntry = nil
			}
			_prevctx = localctx
			{
				p.SetState(84)
				p.MatchFast(RParserT__34)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case RParserT__35:
			localctx = NewNextContext(p, localctx)
			p.SetParserRuleContext(localctx)
			if _ruleEntry != nil {
				p.RecycleRuleEntryContext(_ruleEntry)
				_ruleEntry = nil
			}
			_prevctx = localctx
			{
				p.SetState(85)
				p.MatchFast(RParserT__35)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case RParserID:
			localctx = NewIdentifierContext(p, localctx)
			p.SetParserRuleContext(localctx)
			if _ruleEntry != nil {
				p.RecycleRuleEntryContext(_ruleEntry)
				_ruleEntry = nil
			}
			_prevctx = localctx
			{
				p.SetState(86)
				p.Ident()
			}

		case RParserINT:
			localctx = NewIntegerContext(p, localctx)
			p.SetParserRuleContext(localctx)
			if _ruleEntry != nil {
				p.RecycleRuleEntryContext(_ruleEntry)
				_ruleEntry = nil
			}
			_prevctx = localctx
			{
				p.SetState(87)
				p.MatchFast(RParserINT)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case RParserFLOAT:
			localctx = NewFloatContext(p, localctx)
			p.SetParserRuleContext(localctx)
			if _ruleEntry != nil {
				p.RecycleRuleEntryContext(_ruleEntry)
				_ruleEntry = nil
			}
			_prevctx = localctx
			{
				p.SetState(88)
				p.MatchFast(RParserFLOAT)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case RParserSTRING:
			localctx = NewStringContext(p, localctx)
			p.SetParserRuleContext(localctx)
			if _ruleEntry != nil {
				p.RecycleRuleEntryContext(_ruleEntry)
				_ruleEntry = nil
			}
			_prevctx = localctx
			{
				p.SetState(89)
				p.MatchFast(RParserSTRING)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case RParserT__36:
			localctx = NewTrueContext(p, localctx)
			p.SetParserRuleContext(localctx)
			if _ruleEntry != nil {
				p.RecycleRuleEntryContext(_ruleEntry)
				_ruleEntry = nil
			}
			_prevctx = localctx
			{
				p.SetState(90)
				p.MatchFast(RParserT__36)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case RParserT__37:
			localctx = NewFalseContext(p, localctx)
			p.SetParserRuleContext(localctx)
			if _ruleEntry != nil {
				p.RecycleRuleEntryContext(_ruleEntry)
				_ruleEntry = nil
			}
			_prevctx = localctx
			{
				p.SetState(91)
				p.MatchFast(RParserT__37)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case RParserT__38:
			localctx = NewNullContext(p, localctx)
			p.SetParserRuleContext(localctx)
			if _ruleEntry != nil {
				p.RecycleRuleEntryContext(_ruleEntry)
				_ruleEntry = nil
			}
			_prevctx = localctx
			{
				p.SetState(92)
				p.MatchFast(RParserT__38)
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

	p.GetParserRuleContext().SetStop(p.GetTokenStream().LT(-1))
	p.SetState(149)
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
			if len(p.GetParseListeners()) != 0 {
				p.TriggerExitRuleEvent()
			}
			_prevctx = localctx
			p.SetState(147)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 9, p.GetParserRuleContext()) {
			case 1:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(95)

				if !(p.Precpred(p.GetParserRuleContext(), 28)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 28)", ""))
					goto errorExit
				}
				{
					p.SetState(96)

					var _m = p.MatchFast(RParserT__4)

					localctx.(*Binary_operatorContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(97)

					var _x = p.expression(28)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 2:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(98)

				if !(p.Precpred(p.GetParserRuleContext(), 27)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 27)", ""))
					goto errorExit
				}
				{
					p.SetState(99)

					var _m = p.MatchFast(RParserT__5)

					localctx.(*Binary_operatorContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(100)

					var _x = p.expression(27)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 3:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(101)

				if !(p.Precpred(p.GetParserRuleContext(), 25)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 25)", ""))
					goto errorExit
				}
				{
					p.SetState(102)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_operatorContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&14336) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_operatorContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(103)

					var _x = p.expression(26)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 4:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(104)

				if !(p.Precpred(p.GetParserRuleContext(), 24)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 24)", ""))
					goto errorExit
				}
				{
					p.SetState(105)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_operatorContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !(_la == RParserT__8 || _la == RParserT__9) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_operatorContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(106)

					var _x = p.expression(25)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 5:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(107)

				if !(p.Precpred(p.GetParserRuleContext(), 23)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 23)", ""))
					goto errorExit
				}
				{
					p.SetState(108)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_operatorContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&1032192) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_operatorContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(109)

					var _x = p.expression(24)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 6:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(110)

				if !(p.Precpred(p.GetParserRuleContext(), 22)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 22)", ""))
					goto errorExit
				}
				{
					p.SetState(111)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_operatorContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&15728640) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_operatorContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(112)

					var _x = p.expression(23)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 7:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(113)

				if !(p.Precpred(p.GetParserRuleContext(), 21)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 21)", ""))
					goto errorExit
				}
				{
					p.SetState(114)

					var _m = p.MatchFast(RParserT__23)

					localctx.(*Binary_operatorContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(115)

					var _x = p.expression(22)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 8:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(116)

				if !(p.Precpred(p.GetParserRuleContext(), 20)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 20)", ""))
					goto errorExit
				}
				{
					p.SetState(117)

					var _m = p.MatchFast(RParserT__7)

					localctx.(*Binary_operatorContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(118)

					var _x = p.expression(21)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 9:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(119)

				if !(p.Precpred(p.GetParserRuleContext(), 19)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 19)", ""))
					goto errorExit
				}
				{
					p.SetState(120)

					var _m = p.MatchFast(RParserT__24)

					localctx.(*Binary_operatorContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(121)

					var _x = p.expression(20)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 10:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(122)

				if !(p.Precpred(p.GetParserRuleContext(), 18)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 18)", ""))
					goto errorExit
				}
				{
					p.SetState(123)

					var _m = p.MatchFast(RParserUSER_OP)

					localctx.(*Binary_operatorContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(124)

					var _x = p.expression(19)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 11:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(125)

				if !(p.Precpred(p.GetParserRuleContext(), 17)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 17)", ""))
					goto errorExit
				}
				{
					p.SetState(126)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_operatorContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&2080374784) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_operatorContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(127)

					var _x = p.expression(17)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 12:
				localctx = func() *Extract_operatorContext {
					return NewExtract_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Extract_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(128)

				if !(p.Precpred(p.GetParserRuleContext(), 32)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 32)", ""))
					goto errorExit
				}
				{
					p.SetState(129)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Extract_operatorContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&30) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Extract_operatorContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(130)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Extract_operatorContext).member = _lt

					_la = p.GetTokenStream().LA(1)

					if !(_la == RParserSTRING || _la == RParserID) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Extract_operatorContext).member = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}

			case 13:
				localctx = func() *Index_operatorContext {
					return NewIndex_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Index_operatorContext).object = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(131)

				if !(p.Precpred(p.GetParserRuleContext(), 31)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 31)", ""))
					goto errorExit
				}
				{
					p.SetState(132)
					p.MatchFast(RParserLBRACK)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				p.SetState(134)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				if (int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&274301739228727168) != 0 {
					{
						p.SetState(133)

						var _x = p.Subscript_list()

						localctx.(*Index_operatorContext).index = _x
					}

				}
				{
					p.SetState(136)
					p.MatchFast(RParserRBRACK)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 14:
				localctx = func() *Double_index_operatorContext {
					return NewDouble_index_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Double_index_operatorContext).object = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(137)

				if !(p.Precpred(p.GetParserRuleContext(), 30)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 30)", ""))
					goto errorExit
				}
				{
					p.SetState(138)
					p.MatchFast(RParserLBRACK)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(139)
					p.MatchFast(RParserLBRACK)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				p.SetState(141)
				_la = p.SyncLA1For(p)
				if p.HasError() {
					goto errorExit
				}

				if (int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&274301739228727168) != 0 {
					{
						p.SetState(140)

						var _x = p.Subscript_list()

						localctx.(*Double_index_operatorContext).index = _x
					}

				}
				{
					p.SetState(143)
					p.MatchFast(RParserRBRACK)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(144)
					p.MatchFast(RParserRBRACK)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			case 15:
				localctx = func() *CallContext {
					return NewCallContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*CallContext).function = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(145)

				if !(p.Precpred(p.GetParserRuleContext(), 29)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 29)", ""))
					goto errorExit
				}
				{
					p.SetState(146)

					var _x = p.Argument_list()

					localctx.(*CallContext).arguments = _x
				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

		}
		p.SetState(151)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 10, p.GetParserRuleContext())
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

// IBlockTokenContext is an interface to support dynamic dispatch.
type IBlockTokenContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	EOF() antlr.TerminalNode

	// IsBlockTokenContext differentiates from other interfaces.
	IsBlockTokenContext()
}

type BlockTokenContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyBlockTokenContext() *BlockTokenContext {
	var p = new(BlockTokenContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_blockToken
	return p
}

func InitEmptyBlockTokenContext(p *BlockTokenContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_blockToken
}

func (*BlockTokenContext) IsBlockTokenContext() {}

func NewBlockTokenContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *BlockTokenContext {
	var p = new(BlockTokenContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RParserRULE_blockToken

	return p
}

func (s *BlockTokenContext) GetParser() antlr.Parser { return s.parser }

func (s *BlockTokenContext) EOF() antlr.TerminalNode {
	return s.GetToken(RParserEOF, 0)
}

func (s *BlockTokenContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *BlockTokenContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RParser) BlockToken() (localctx IBlockTokenContext) {
	this := p
	_ = this

	localctx = NewBlockTokenContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 6, RParserRULE_blockToken)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(152)
		_la = p.GetTokenStream().LA(1)

		if _la <= 0 || _la == RParserEOF || _la == RParserT__33 {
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

// IFunction_keywordContext is an interface to support dynamic dispatch.
type IFunction_keywordContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser
	// IsFunction_keywordContext differentiates from other interfaces.
	IsFunction_keywordContext()
}

type Function_keywordContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyFunction_keywordContext() *Function_keywordContext {
	var p = new(Function_keywordContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_function_keyword
	return p
}

func InitEmptyFunction_keywordContext(p *Function_keywordContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_function_keyword
}

func (*Function_keywordContext) IsFunction_keywordContext() {}

func NewFunction_keywordContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Function_keywordContext {
	var p = new(Function_keywordContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RParserRULE_function_keyword

	return p
}

func (s *Function_keywordContext) GetParser() antlr.Parser { return s.parser }
func (s *Function_keywordContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Function_keywordContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RParser) Function_keyword() (localctx IFunction_keywordContext) {
	this := p
	_ = this

	localctx = NewFunction_keywordContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 8, RParserRULE_function_keyword)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(154)
		_la = p.GetTokenStream().LA(1)

		if !(_la == RParserT__39 || _la == RParserT__40) {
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

// IArgument_listContext is an interface to support dynamic dispatch.
type IArgument_listContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllArgument() []IArgumentContext
	Argument(i int) IArgumentContext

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
	p.RuleIndex = RParserRULE_argument_list
	return p
}

func InitEmptyArgument_listContext(p *Argument_listContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_argument_list
}

func (*Argument_listContext) IsArgument_listContext() {}

func NewArgument_listContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Argument_listContext {
	var p = new(Argument_listContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RParserRULE_argument_list

	return p
}

func (s *Argument_listContext) GetParser() antlr.Parser { return s.parser }

func (s *Argument_listContext) AllArgument() []IArgumentContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IArgumentContext); ok {
			len++
		}
	}

	tst := make([]IArgumentContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IArgumentContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Argument_listContext) Argument(i int) IArgumentContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IArgumentContext); ok {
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

func (p *RParser) Argument_list() (localctx IArgument_listContext) {
	this := p
	_ = this

	localctx = NewArgument_listContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 10, RParserRULE_argument_list)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(156)
		p.MatchFast(RParserT__30)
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

	if (int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&274301739228727168) != 0 {
		{
			p.SetState(157)
			p.Argument()
		}
		p.SetState(162)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == RParserT__41 {
			{
				p.SetState(158)
				p.MatchFast(RParserT__41)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(159)
				p.Argument()
			}

			p.SetState(164)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	}
	{
		p.SetState(167)
		p.MatchFast(RParserT__31)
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

// ISubscript_listContext is an interface to support dynamic dispatch.
type ISubscript_listContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllArgument() []IArgumentContext
	Argument(i int) IArgumentContext

	// IsSubscript_listContext differentiates from other interfaces.
	IsSubscript_listContext()
}

type Subscript_listContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptySubscript_listContext() *Subscript_listContext {
	var p = new(Subscript_listContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_subscript_list
	return p
}

func InitEmptySubscript_listContext(p *Subscript_listContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_subscript_list
}

func (*Subscript_listContext) IsSubscript_listContext() {}

func NewSubscript_listContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Subscript_listContext {
	var p = new(Subscript_listContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RParserRULE_subscript_list

	return p
}

func (s *Subscript_listContext) GetParser() antlr.Parser { return s.parser }

func (s *Subscript_listContext) AllArgument() []IArgumentContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IArgumentContext); ok {
			len++
		}
	}

	tst := make([]IArgumentContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IArgumentContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *Subscript_listContext) Argument(i int) IArgumentContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IArgumentContext); ok {
			if j == i {
				return child
			}
			j++
		}
	}
	return nil
}

func (s *Subscript_listContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Subscript_listContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RParser) Subscript_list() (localctx ISubscript_listContext) {
	this := p
	_ = this

	localctx = NewSubscript_listContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 12, RParserRULE_subscript_list)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(169)
		p.Argument()
	}
	p.SetState(174)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == RParserT__41 {
		{
			p.SetState(170)
			p.MatchFast(RParserT__41)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(171)
			p.Argument()
		}

		p.SetState(176)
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

// IArgumentContext is an interface to support dynamic dispatch.
type IArgumentContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetName returns the name rule contexts.
	GetName() IArgument_nameContext

	// GetValue returns the value rule contexts.
	GetValue() IExpressionContext

	// SetName sets the name rule contexts.
	SetName(IArgument_nameContext)

	// SetValue sets the value rule contexts.
	SetValue(IExpressionContext)

	// Getter signatures
	Expression() IExpressionContext
	ASSIGN() antlr.TerminalNode
	Argument_name() IArgument_nameContext

	// IsArgumentContext differentiates from other interfaces.
	IsArgumentContext()
}

type ArgumentContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
	name   IArgument_nameContext
	value  IExpressionContext
}

func NewEmptyArgumentContext() *ArgumentContext {
	var p = new(ArgumentContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_argument
	return p
}

func InitEmptyArgumentContext(p *ArgumentContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_argument
}

func (*ArgumentContext) IsArgumentContext() {}

func NewArgumentContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *ArgumentContext {
	var p = new(ArgumentContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RParserRULE_argument

	return p
}

func (s *ArgumentContext) GetParser() antlr.Parser { return s.parser }

func (s *ArgumentContext) GetName() IArgument_nameContext { return s.name }

func (s *ArgumentContext) GetValue() IExpressionContext { return s.value }

func (s *ArgumentContext) SetName(v IArgument_nameContext) { s.name = v }

func (s *ArgumentContext) SetValue(v IExpressionContext) { s.value = v }

func (s *ArgumentContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *ArgumentContext) ASSIGN() antlr.TerminalNode {
	return s.GetToken(RParserASSIGN, 0)
}

func (s *ArgumentContext) Argument_name() IArgument_nameContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IArgument_nameContext); ok {
			return child
		}
	}
	return nil
}

func (s *ArgumentContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *ArgumentContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RParser) Argument() (localctx IArgumentContext) {
	this := p
	_ = this

	localctx = NewArgumentContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 14, RParserRULE_argument)
	p.EnterOuterAlt(localctx, 1)
	p.SetState(180)
	p.SyncParser(p)

	if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 14, p.GetParserRuleContext()) == 1 {
		{
			p.SetState(177)

			var _x = p.Argument_name()

			localctx.(*ArgumentContext).name = _x
		}
		{
			p.SetState(178)
			p.MatchFast(RParserASSIGN)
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

		var _x = p.expression(0)

		localctx.(*ArgumentContext).value = _x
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

// IArgument_nameContext is an interface to support dynamic dispatch.
type IArgument_nameContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	ID() antlr.TerminalNode
	STRING() antlr.TerminalNode

	// IsArgument_nameContext differentiates from other interfaces.
	IsArgument_nameContext()
}

type Argument_nameContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyArgument_nameContext() *Argument_nameContext {
	var p = new(Argument_nameContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_argument_name
	return p
}

func InitEmptyArgument_nameContext(p *Argument_nameContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_argument_name
}

func (*Argument_nameContext) IsArgument_nameContext() {}

func NewArgument_nameContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Argument_nameContext {
	var p = new(Argument_nameContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RParserRULE_argument_name

	return p
}

func (s *Argument_nameContext) GetParser() antlr.Parser { return s.parser }

func (s *Argument_nameContext) ID() antlr.TerminalNode {
	return s.GetToken(RParserID, 0)
}

func (s *Argument_nameContext) STRING() antlr.TerminalNode {
	return s.GetToken(RParserSTRING, 0)
}

func (s *Argument_nameContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Argument_nameContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RParser) Argument_name() (localctx IArgument_nameContext) {
	this := p
	_ = this

	localctx = NewArgument_nameContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 16, RParserRULE_argument_name)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(184)
		_la = p.GetTokenStream().LA(1)

		if !(_la == RParserSTRING || _la == RParserID) {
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

// IParametersContext is an interface to support dynamic dispatch.
type IParametersContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllParameter() []IParameterContext
	Parameter(i int) IParameterContext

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
	p.RuleIndex = RParserRULE_parameters
	return p
}

func InitEmptyParametersContext(p *ParametersContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_parameters
}

func (*ParametersContext) IsParametersContext() {}

func NewParametersContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *ParametersContext {
	var p = new(ParametersContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RParserRULE_parameters

	return p
}

func (s *ParametersContext) GetParser() antlr.Parser { return s.parser }

func (s *ParametersContext) AllParameter() []IParameterContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IParameterContext); ok {
			len++
		}
	}

	tst := make([]IParameterContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IParameterContext); ok {
			tst[i] = t
			i++
		}
	}

	return tst
}

func (s *ParametersContext) Parameter(i int) IParameterContext {
	j := 0
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IParameterContext); ok {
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

func (p *RParser) Parameters() (localctx IParametersContext) {
	this := p
	_ = this

	localctx = NewParametersContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 18, RParserRULE_parameters)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(186)
		p.Parameter()
	}
	p.SetState(191)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == RParserT__41 {
		{
			p.SetState(187)
			p.MatchFast(RParserT__41)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(188)
			p.Parameter()
		}

		p.SetState(193)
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

// IParameterContext is an interface to support dynamic dispatch.
type IParameterContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetName returns the name rule contexts.
	GetName() IIdentContext

	// SetName sets the name rule contexts.
	SetName(IIdentContext)

	// Getter signatures
	Ident() IIdentContext
	ASSIGN() antlr.TerminalNode
	Expression() IExpressionContext
	ELLIPSIS() antlr.TerminalNode

	// IsParameterContext differentiates from other interfaces.
	IsParameterContext()
}

type ParameterContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
	name   IIdentContext
}

func NewEmptyParameterContext() *ParameterContext {
	var p = new(ParameterContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_parameter
	return p
}

func InitEmptyParameterContext(p *ParameterContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_parameter
}

func (*ParameterContext) IsParameterContext() {}

func NewParameterContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *ParameterContext {
	var p = new(ParameterContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RParserRULE_parameter

	return p
}

func (s *ParameterContext) GetParser() antlr.Parser { return s.parser }

func (s *ParameterContext) GetName() IIdentContext { return s.name }

func (s *ParameterContext) SetName(v IIdentContext) { s.name = v }

func (s *ParameterContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *ParameterContext) ASSIGN() antlr.TerminalNode {
	return s.GetToken(RParserASSIGN, 0)
}

func (s *ParameterContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *ParameterContext) ELLIPSIS() antlr.TerminalNode {
	return s.GetToken(RParserELLIPSIS, 0)
}

func (s *ParameterContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *ParameterContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RParser) Parameter() (localctx IParameterContext) {
	this := p
	_ = this

	localctx = NewParameterContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 20, RParserRULE_parameter)
	var _la int

	p.SetState(200)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case RParserID:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(194)

				var _x = p.Ident()

				localctx.(*ParameterContext).name = _x
			}
			p.SetState(197)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

			if _la == RParserASSIGN {
				{
					p.SetState(195)
					p.MatchFast(RParserASSIGN)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(196)
					p.expression(0)
				}

			}

		case RParserELLIPSIS:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(199)
				p.MatchFast(RParserELLIPSIS)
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
	p.RuleIndex = RParserRULE_ident
	return p
}

func InitEmptyIdentContext(p *IdentContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_ident
}

func (*IdentContext) IsIdentContext() {}

func NewIdentContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *IdentContext {
	var p = new(IdentContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RParserRULE_ident

	return p
}

func (s *IdentContext) GetParser() antlr.Parser { return s.parser }

func (s *IdentContext) ID() antlr.TerminalNode {
	return s.GetToken(RParserID, 0)
}

func (s *IdentContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *IdentContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RParser) Ident() (localctx IIdentContext) {
	this := p
	_ = this

	localctx = NewIdentContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 22, RParserRULE_ident)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(202)
		p.MatchFast(RParserID)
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

func (p *RParser) Sempred(localctx antlr.RuleContext, ruleIndex, predIndex int) bool {
	switch ruleIndex {
	case 2:
		var t *ExpressionContext = nil
		if localctx != nil {
			t = localctx.(*ExpressionContext)
		}
		return p.Expression_Sempred(t, predIndex)

	default:
		panic("No predicate with index: " + fmt.Sprint(ruleIndex))
	}
}

func (p *RParser) Expression_Sempred(localctx antlr.RuleContext, predIndex int) bool {
	this := p
	_ = this

	switch predIndex {
	case 0:
		return p.Precpred(p.GetParserRuleContext(), 28)

	case 1:
		return p.Precpred(p.GetParserRuleContext(), 27)

	case 2:
		return p.Precpred(p.GetParserRuleContext(), 25)

	case 3:
		return p.Precpred(p.GetParserRuleContext(), 24)

	case 4:
		return p.Precpred(p.GetParserRuleContext(), 23)

	case 5:
		return p.Precpred(p.GetParserRuleContext(), 22)

	case 6:
		return p.Precpred(p.GetParserRuleContext(), 21)

	case 7:
		return p.Precpred(p.GetParserRuleContext(), 20)

	case 8:
		return p.Precpred(p.GetParserRuleContext(), 19)

	case 9:
		return p.Precpred(p.GetParserRuleContext(), 18)

	case 10:
		return p.Precpred(p.GetParserRuleContext(), 17)

	case 11:
		return p.Precpred(p.GetParserRuleContext(), 32)

	case 12:
		return p.Precpred(p.GetParserRuleContext(), 31)

	case 13:
		return p.Precpred(p.GetParserRuleContext(), 30)

	case 14:
		return p.Precpred(p.GetParserRuleContext(), 29)

	default:
		panic("No predicate with index: " + fmt.Sprint(predIndex))
	}
}
