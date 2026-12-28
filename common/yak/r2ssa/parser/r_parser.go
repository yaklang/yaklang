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
		"", "'^'", "'**'", "'!'", "'~'", "'+'", "'-'", "'*'", "'/'", "'%%'",
		"'>='", "'<='", "'=='", "'!='", "'>'", "'<'", "'&&'", "'&'", "'||'",
		"'|'", "'<-'", "'<<-'", "'->'", "'->>'", "'='", "'$'", "'@'", "':::'",
		"'::'", "':'", "'|>'", "'('", "')'", "'{'", "'}'", "'break'", "'next'",
		"'TRUE'", "'FALSE'", "'NULL'", "'function'", "'\\'", "','", "", "'if'",
		"'else'", "'for'", "'while'", "'repeat'", "'in'", "", "", "", "", "",
		"", "", "';'",
	}
	staticData.SymbolicNames = []string{
		"", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "",
		"", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "",
		"", "", "", "", "", "", "", "", "", "USER_OP", "IF", "ELSE", "FOR",
		"WHILE", "REPEAT", "IN", "HEX", "FLOAT", "INT", "STRING", "ID", "COMMENT",
		"NL", "SEMICOLON", "WS", "UNKNOWN",
	}
	staticData.RuleNames = []string{
		"program", "anyToken", "expression", "blockToken", "function_keyword",
		"call_target", "argument_list", "argument", "parameters", "parameter",
		"ident",
	}
	staticData.PredictionContextCache = antlr.NewPredictionContextCache()
	staticData.serializedATN = []int32{
		4, 1, 59, 182, 2, 0, 7, 0, 2, 1, 7, 1, 2, 2, 7, 2, 2, 3, 7, 3, 2, 4, 7,
		4, 2, 5, 7, 5, 2, 6, 7, 6, 2, 7, 7, 7, 2, 8, 7, 8, 2, 9, 7, 9, 2, 10, 7,
		10, 1, 0, 1, 0, 5, 0, 25, 8, 0, 10, 0, 12, 0, 28, 9, 0, 1, 0, 1, 0, 1,
		1, 1, 1, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 3, 2, 40, 8, 2, 1, 2, 1, 2,
		1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 5, 2,
		55, 8, 2, 10, 2, 12, 2, 58, 9, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1,
		2, 1, 2, 3, 2, 68, 8, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2,
		1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2,
		1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 3, 2, 95, 8, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1,
		2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1,
		2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1,
		2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 1, 2, 5, 2, 136,
		8, 2, 10, 2, 12, 2, 139, 9, 2, 1, 3, 1, 3, 1, 4, 1, 4, 1, 5, 1, 5, 1, 5,
		1, 5, 1, 5, 3, 5, 150, 8, 5, 1, 6, 1, 6, 1, 6, 1, 6, 5, 6, 156, 8, 6, 10,
		6, 12, 6, 159, 9, 6, 3, 6, 161, 8, 6, 1, 6, 1, 6, 1, 7, 1, 7, 1, 8, 1,
		8, 1, 8, 5, 8, 170, 8, 8, 10, 8, 12, 8, 173, 9, 8, 1, 9, 1, 9, 1, 9, 3,
		9, 178, 8, 9, 1, 10, 1, 10, 1, 10, 0, 1, 4, 11, 0, 2, 4, 6, 8, 10, 12,
		14, 16, 18, 20, 0, 11, 0, 1, 1, 0, 3, 6, 1, 0, 7, 9, 1, 0, 5, 6, 1, 0,
		10, 15, 1, 0, 16, 19, 1, 0, 20, 24, 1, 0, 25, 26, 1, 0, 27, 28, 1, 1, 34,
		34, 1, 0, 40, 41, 211, 0, 26, 1, 0, 0, 0, 2, 31, 1, 0, 0, 0, 4, 94, 1,
		0, 0, 0, 6, 140, 1, 0, 0, 0, 8, 142, 1, 0, 0, 0, 10, 149, 1, 0, 0, 0, 12,
		151, 1, 0, 0, 0, 14, 164, 1, 0, 0, 0, 16, 166, 1, 0, 0, 0, 18, 174, 1,
		0, 0, 0, 20, 179, 1, 0, 0, 0, 22, 25, 3, 4, 2, 0, 23, 25, 3, 2, 1, 0, 24,
		22, 1, 0, 0, 0, 24, 23, 1, 0, 0, 0, 25, 28, 1, 0, 0, 0, 26, 24, 1, 0, 0,
		0, 26, 27, 1, 0, 0, 0, 27, 29, 1, 0, 0, 0, 28, 26, 1, 0, 0, 0, 29, 30,
		5, 0, 0, 1, 30, 1, 1, 0, 0, 0, 31, 32, 8, 0, 0, 0, 32, 3, 1, 0, 0, 0, 33,
		34, 6, 2, -1, 0, 34, 35, 7, 1, 0, 0, 35, 95, 3, 4, 2, 29, 36, 37, 3, 8,
		4, 0, 37, 39, 5, 31, 0, 0, 38, 40, 3, 16, 8, 0, 39, 38, 1, 0, 0, 0, 39,
		40, 1, 0, 0, 0, 40, 41, 1, 0, 0, 0, 41, 42, 5, 32, 0, 0, 42, 43, 3, 4,
		2, 17, 43, 95, 1, 0, 0, 0, 44, 45, 3, 10, 5, 0, 45, 46, 3, 12, 6, 0, 46,
		95, 1, 0, 0, 0, 47, 48, 5, 31, 0, 0, 48, 49, 3, 4, 2, 0, 49, 50, 5, 32,
		0, 0, 50, 95, 1, 0, 0, 0, 51, 56, 5, 33, 0, 0, 52, 55, 3, 4, 2, 0, 53,
		55, 3, 6, 3, 0, 54, 52, 1, 0, 0, 0, 54, 53, 1, 0, 0, 0, 55, 58, 1, 0, 0,
		0, 56, 54, 1, 0, 0, 0, 56, 57, 1, 0, 0, 0, 57, 59, 1, 0, 0, 0, 58, 56,
		1, 0, 0, 0, 59, 95, 5, 34, 0, 0, 60, 61, 5, 44, 0, 0, 61, 62, 5, 31, 0,
		0, 62, 63, 3, 4, 2, 0, 63, 64, 5, 32, 0, 0, 64, 67, 3, 4, 2, 0, 65, 66,
		5, 45, 0, 0, 66, 68, 3, 4, 2, 0, 67, 65, 1, 0, 0, 0, 67, 68, 1, 0, 0, 0,
		68, 95, 1, 0, 0, 0, 69, 70, 5, 46, 0, 0, 70, 71, 5, 31, 0, 0, 71, 72, 3,
		20, 10, 0, 72, 73, 5, 49, 0, 0, 73, 74, 3, 4, 2, 0, 74, 75, 5, 32, 0, 0,
		75, 76, 3, 4, 2, 12, 76, 95, 1, 0, 0, 0, 77, 78, 5, 47, 0, 0, 78, 79, 5,
		31, 0, 0, 79, 80, 3, 4, 2, 0, 80, 81, 5, 32, 0, 0, 81, 82, 3, 4, 2, 11,
		82, 95, 1, 0, 0, 0, 83, 84, 5, 48, 0, 0, 84, 95, 3, 4, 2, 10, 85, 95, 5,
		35, 0, 0, 86, 95, 5, 36, 0, 0, 87, 95, 3, 20, 10, 0, 88, 95, 5, 52, 0,
		0, 89, 95, 5, 51, 0, 0, 90, 95, 5, 53, 0, 0, 91, 95, 5, 37, 0, 0, 92, 95,
		5, 38, 0, 0, 93, 95, 5, 39, 0, 0, 94, 33, 1, 0, 0, 0, 94, 36, 1, 0, 0,
		0, 94, 44, 1, 0, 0, 0, 94, 47, 1, 0, 0, 0, 94, 51, 1, 0, 0, 0, 94, 60,
		1, 0, 0, 0, 94, 69, 1, 0, 0, 0, 94, 77, 1, 0, 0, 0, 94, 83, 1, 0, 0, 0,
		94, 85, 1, 0, 0, 0, 94, 86, 1, 0, 0, 0, 94, 87, 1, 0, 0, 0, 94, 88, 1,
		0, 0, 0, 94, 89, 1, 0, 0, 0, 94, 90, 1, 0, 0, 0, 94, 91, 1, 0, 0, 0, 94,
		92, 1, 0, 0, 0, 94, 93, 1, 0, 0, 0, 95, 137, 1, 0, 0, 0, 96, 97, 10, 31,
		0, 0, 97, 98, 5, 1, 0, 0, 98, 136, 3, 4, 2, 31, 99, 100, 10, 30, 0, 0,
		100, 101, 5, 2, 0, 0, 101, 136, 3, 4, 2, 30, 102, 103, 10, 28, 0, 0, 103,
		104, 7, 2, 0, 0, 104, 136, 3, 4, 2, 29, 105, 106, 10, 27, 0, 0, 106, 107,
		7, 3, 0, 0, 107, 136, 3, 4, 2, 28, 108, 109, 10, 26, 0, 0, 109, 110, 7,
		4, 0, 0, 110, 136, 3, 4, 2, 27, 111, 112, 10, 25, 0, 0, 112, 113, 7, 5,
		0, 0, 113, 136, 3, 4, 2, 26, 114, 115, 10, 24, 0, 0, 115, 116, 7, 6, 0,
		0, 116, 136, 3, 4, 2, 25, 117, 118, 10, 23, 0, 0, 118, 119, 7, 7, 0, 0,
		119, 136, 3, 4, 2, 24, 120, 121, 10, 22, 0, 0, 121, 122, 7, 8, 0, 0, 122,
		136, 3, 4, 2, 23, 123, 124, 10, 21, 0, 0, 124, 125, 5, 29, 0, 0, 125, 136,
		3, 4, 2, 22, 126, 127, 10, 20, 0, 0, 127, 128, 5, 4, 0, 0, 128, 136, 3,
		4, 2, 21, 129, 130, 10, 19, 0, 0, 130, 131, 5, 30, 0, 0, 131, 136, 3, 4,
		2, 20, 132, 133, 10, 18, 0, 0, 133, 134, 5, 43, 0, 0, 134, 136, 3, 4, 2,
		19, 135, 96, 1, 0, 0, 0, 135, 99, 1, 0, 0, 0, 135, 102, 1, 0, 0, 0, 135,
		105, 1, 0, 0, 0, 135, 108, 1, 0, 0, 0, 135, 111, 1, 0, 0, 0, 135, 114,
		1, 0, 0, 0, 135, 117, 1, 0, 0, 0, 135, 120, 1, 0, 0, 0, 135, 123, 1, 0,
		0, 0, 135, 126, 1, 0, 0, 0, 135, 129, 1, 0, 0, 0, 135, 132, 1, 0, 0, 0,
		136, 139, 1, 0, 0, 0, 137, 135, 1, 0, 0, 0, 137, 138, 1, 0, 0, 0, 138,
		5, 1, 0, 0, 0, 139, 137, 1, 0, 0, 0, 140, 141, 8, 9, 0, 0, 141, 7, 1, 0,
		0, 0, 142, 143, 7, 10, 0, 0, 143, 9, 1, 0, 0, 0, 144, 150, 3, 20, 10, 0,
		145, 146, 5, 31, 0, 0, 146, 147, 3, 4, 2, 0, 147, 148, 5, 32, 0, 0, 148,
		150, 1, 0, 0, 0, 149, 144, 1, 0, 0, 0, 149, 145, 1, 0, 0, 0, 150, 11, 1,
		0, 0, 0, 151, 160, 5, 31, 0, 0, 152, 157, 3, 14, 7, 0, 153, 154, 5, 42,
		0, 0, 154, 156, 3, 14, 7, 0, 155, 153, 1, 0, 0, 0, 156, 159, 1, 0, 0, 0,
		157, 155, 1, 0, 0, 0, 157, 158, 1, 0, 0, 0, 158, 161, 1, 0, 0, 0, 159,
		157, 1, 0, 0, 0, 160, 152, 1, 0, 0, 0, 160, 161, 1, 0, 0, 0, 161, 162,
		1, 0, 0, 0, 162, 163, 5, 32, 0, 0, 163, 13, 1, 0, 0, 0, 164, 165, 3, 4,
		2, 0, 165, 15, 1, 0, 0, 0, 166, 171, 3, 18, 9, 0, 167, 168, 5, 42, 0, 0,
		168, 170, 3, 18, 9, 0, 169, 167, 1, 0, 0, 0, 170, 173, 1, 0, 0, 0, 171,
		169, 1, 0, 0, 0, 171, 172, 1, 0, 0, 0, 172, 17, 1, 0, 0, 0, 173, 171, 1,
		0, 0, 0, 174, 177, 3, 20, 10, 0, 175, 176, 5, 24, 0, 0, 176, 178, 3, 4,
		2, 0, 177, 175, 1, 0, 0, 0, 177, 178, 1, 0, 0, 0, 178, 19, 1, 0, 0, 0,
		179, 180, 5, 54, 0, 0, 180, 21, 1, 0, 0, 0, 14, 24, 26, 39, 54, 56, 67,
		94, 135, 137, 149, 157, 160, 171, 177,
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
	RParserIF        = 44
	RParserELSE      = 45
	RParserFOR       = 46
	RParserWHILE     = 47
	RParserREPEAT    = 48
	RParserIN        = 49
	RParserHEX       = 50
	RParserFLOAT     = 51
	RParserINT       = 52
	RParserSTRING    = 53
	RParserID        = 54
	RParserCOMMENT   = 55
	RParserNL        = 56
	RParserSEMICOLON = 57
	RParserWS        = 58
	RParserUNKNOWN   = 59
)

// RParser rules.
const (
	RParserRULE_program          = 0
	RParserRULE_anyToken         = 1
	RParserRULE_expression       = 2
	RParserRULE_blockToken       = 3
	RParserRULE_function_keyword = 4
	RParserRULE_call_target      = 5
	RParserRULE_argument_list    = 6
	RParserRULE_argument         = 7
	RParserRULE_parameters       = 8
	RParserRULE_parameter        = 9
	RParserRULE_ident            = 10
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
	p.SetState(26)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for (int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&1152921504606846974) != 0 {
		p.SetState(24)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}

		switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 0, p.GetParserRuleContext()) {
		case 1:
			{
				p.SetState(22)
				p.expression(0)
			}

		case 2:
			{
				p.SetState(23)
				p.AnyToken()
			}

		case antlr.ATNInvalidAltNumber:
			goto errorExit
		}

		p.SetState(28)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

	}
	{
		p.SetState(29)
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
		p.SetState(31)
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

type CallContext struct {
	ExpressionContext
	function  ICall_targetContext
	arguments IArgument_listContext
}

func NewCallContext(parser antlr.Parser, ctx antlr.ParserRuleContext) *CallContext {
	p := &CallContext{ExpressionContext: *ctx.(*ExpressionContext)}
	p.BaseParserRuleContext.ResetForAlternative(RParserRULE_expression)
	p.parser = parser

	return p
}

func (s *CallContext) GetFunction() ICall_targetContext { return s.function }

func (s *CallContext) GetArguments() IArgument_listContext { return s.arguments }

func (s *CallContext) SetFunction(v ICall_targetContext) { s.function = v }

func (s *CallContext) SetArguments(v IArgument_listContext) { s.arguments = v }

func (s *CallContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *CallContext) Call_target() ICall_targetContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(ICall_targetContext); ok {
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
	p.SetState(94)
	p.SyncParser(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 6, p.GetParserRuleContext()) {
	case 1:
		localctx = NewUnary_operatorContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx

		{
			p.SetState(34)

			var _lt = p.GetTokenStream().LT(1)

			localctx.(*Unary_operatorContext).operator = _lt

			_la = p.GetTokenStream().LA(1)

			if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&120) != 0) {
				var _ri = p.GetErrorHandler().RecoverInline(p)

				localctx.(*Unary_operatorContext).operator = _ri
			} else {
				p.GetErrorHandler().ReportMatch(p)
				p.Consume()
			}
		}
		{
			p.SetState(35)

			var _x = p.expression(29)

			localctx.(*Unary_operatorContext).rhs = _x
		}

	case 2:
		localctx = NewFunction_definitionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(36)

			var _x = p.Function_keyword()

			localctx.(*Function_definitionContext).ld = _x
		}
		{
			p.SetState(37)
			p.MatchFast(RParserT__30)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(39)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		if _la == RParserID {
			{
				p.SetState(38)
				p.Parameters()
			}

		}
		{
			p.SetState(41)
			p.MatchFast(RParserT__31)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(42)

			var _x = p.expression(17)

			localctx.(*Function_definitionContext).body = _x
		}

	case 3:
		localctx = NewCallContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(44)

			var _x = p.Call_target()

			localctx.(*CallContext).function = _x
		}
		{
			p.SetState(45)

			var _x = p.Argument_list()

			localctx.(*CallContext).arguments = _x
		}

	case 4:
		localctx = NewParenthesized_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(47)
			p.MatchFast(RParserT__30)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(48)
			p.expression(0)
		}
		{
			p.SetState(49)
			p.MatchFast(RParserT__31)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 5:
		localctx = NewBraced_expressionContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(51)
			p.MatchFast(RParserT__32)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(56)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for (int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&1152921487426977790) != 0 {
			p.SetState(54)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 3, p.GetParserRuleContext()) {
			case 1:
				{
					p.SetState(52)

					var _x = p.expression(0)

					localctx.(*Braced_expressionContext)._expression = _x
				}
				localctx.(*Braced_expressionContext).body = append(localctx.(*Braced_expressionContext).body, localctx.(*Braced_expressionContext)._expression)

			case 2:
				{
					p.SetState(53)
					p.BlockToken()
				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

			p.SetState(58)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}
		{
			p.SetState(59)
			p.MatchFast(RParserT__33)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 6:
		localctx = NewIf_statementContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(60)
			p.MatchFast(RParserIF)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(61)
			p.MatchFast(RParserT__30)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(62)

			var _x = p.expression(0)

			localctx.(*If_statementContext).condition = _x
		}
		{
			p.SetState(63)
			p.MatchFast(RParserT__31)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(64)

			var _x = p.expression(0)

			localctx.(*If_statementContext).consequence = _x
		}
		p.SetState(67)
		p.SyncParser(p)

		if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 5, p.GetParserRuleContext()) == 1 {
			{
				p.SetState(65)
				p.MatchFast(RParserELSE)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(66)

				var _x = p.expression(0)

				localctx.(*If_statementContext).alternative = _x
			}

		} else if p.HasError() { // JIM
			goto errorExit
		}

	case 7:
		localctx = NewFor_statementContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(69)
			p.MatchFast(RParserFOR)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(70)
			p.MatchFast(RParserT__30)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(71)

			var _x = p.Ident()

			localctx.(*For_statementContext).variable = _x
		}
		{
			p.SetState(72)
			p.MatchFast(RParserIN)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(73)

			var _x = p.expression(0)

			localctx.(*For_statementContext).sequence = _x
		}
		{
			p.SetState(74)
			p.MatchFast(RParserT__31)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(75)

			var _x = p.expression(12)

			localctx.(*For_statementContext).body = _x
		}

	case 8:
		localctx = NewWhile_statementContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(77)
			p.MatchFast(RParserWHILE)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(78)
			p.MatchFast(RParserT__30)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(79)

			var _x = p.expression(0)

			localctx.(*While_statementContext).condition = _x
		}
		{
			p.SetState(80)
			p.MatchFast(RParserT__31)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(81)

			var _x = p.expression(11)

			localctx.(*While_statementContext).body = _x
		}

	case 9:
		localctx = NewRepeat_statementContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(83)
			p.MatchFast(RParserREPEAT)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(84)

			var _x = p.expression(10)

			localctx.(*Repeat_statementContext).body = _x
		}

	case 10:
		localctx = NewBreakContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(85)
			p.MatchFast(RParserT__34)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 11:
		localctx = NewNextContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(86)
			p.MatchFast(RParserT__35)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 12:
		localctx = NewIdentifierContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(87)
			p.Ident()
		}

	case 13:
		localctx = NewIntegerContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(88)
			p.MatchFast(RParserINT)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 14:
		localctx = NewFloatContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(89)
			p.MatchFast(RParserFLOAT)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 15:
		localctx = NewStringContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(90)
			p.MatchFast(RParserSTRING)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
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
			p.SetState(91)
			p.MatchFast(RParserT__36)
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
			p.SetState(92)
			p.MatchFast(RParserT__37)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 18:
		localctx = NewNullContext(p, localctx)
		p.SetParserRuleContext(localctx)
		if _ruleEntry != nil {
			p.RecycleRuleEntryContext(_ruleEntry)
			_ruleEntry = nil
		}
		_prevctx = localctx
		{
			p.SetState(93)
			p.MatchFast(RParserT__38)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case antlr.ATNInvalidAltNumber:
		goto errorExit
	}
	p.GetParserRuleContext().SetStop(p.GetTokenStream().LT(-1))
	p.SetState(137)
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
			if len(p.GetParseListeners()) != 0 {
				p.TriggerExitRuleEvent()
			}
			_prevctx = localctx
			p.SetState(135)
			p.SyncParser(p)
			if p.HasError() {
				goto errorExit
			}

			switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 7, p.GetParserRuleContext()) {
			case 1:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(96)

				if !(p.Precpred(p.GetParserRuleContext(), 31)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 31)", ""))
					goto errorExit
				}
				{
					p.SetState(97)

					var _m = p.MatchFast(RParserT__0)

					localctx.(*Binary_operatorContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(98)

					var _x = p.expression(31)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 2:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(99)

				if !(p.Precpred(p.GetParserRuleContext(), 30)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 30)", ""))
					goto errorExit
				}
				{
					p.SetState(100)

					var _m = p.MatchFast(RParserT__1)

					localctx.(*Binary_operatorContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(101)

					var _x = p.expression(30)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 3:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(102)

				if !(p.Precpred(p.GetParserRuleContext(), 28)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 28)", ""))
					goto errorExit
				}
				{
					p.SetState(103)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_operatorContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&896) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_operatorContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(104)

					var _x = p.expression(29)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 4:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(105)

				if !(p.Precpred(p.GetParserRuleContext(), 27)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 27)", ""))
					goto errorExit
				}
				{
					p.SetState(106)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_operatorContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !(_la == RParserT__4 || _la == RParserT__5) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_operatorContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(107)

					var _x = p.expression(28)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 5:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(108)

				if !(p.Precpred(p.GetParserRuleContext(), 26)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 26)", ""))
					goto errorExit
				}
				{
					p.SetState(109)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_operatorContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&64512) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_operatorContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(110)

					var _x = p.expression(27)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 6:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(111)

				if !(p.Precpred(p.GetParserRuleContext(), 25)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 25)", ""))
					goto errorExit
				}
				{
					p.SetState(112)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_operatorContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&983040) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_operatorContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(113)

					var _x = p.expression(26)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 7:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(114)

				if !(p.Precpred(p.GetParserRuleContext(), 24)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 24)", ""))
					goto errorExit
				}
				{
					p.SetState(115)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_operatorContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&32505856) != 0) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_operatorContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(116)

					var _x = p.expression(25)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 8:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(117)

				if !(p.Precpred(p.GetParserRuleContext(), 23)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 23)", ""))
					goto errorExit
				}
				{
					p.SetState(118)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_operatorContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !(_la == RParserT__24 || _la == RParserT__25) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_operatorContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(119)

					var _x = p.expression(24)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 9:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(120)

				if !(p.Precpred(p.GetParserRuleContext(), 22)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 22)", ""))
					goto errorExit
				}
				{
					p.SetState(121)

					var _lt = p.GetTokenStream().LT(1)

					localctx.(*Binary_operatorContext).operator = _lt

					_la = p.GetTokenStream().LA(1)

					if !(_la == RParserT__26 || _la == RParserT__27) {
						var _ri = p.GetErrorHandler().RecoverInline(p)

						localctx.(*Binary_operatorContext).operator = _ri
					} else {
						p.GetErrorHandler().ReportMatch(p)
						p.Consume()
					}
				}
				{
					p.SetState(122)

					var _x = p.expression(23)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 10:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(123)

				if !(p.Precpred(p.GetParserRuleContext(), 21)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 21)", ""))
					goto errorExit
				}
				{
					p.SetState(124)

					var _m = p.MatchFast(RParserT__28)

					localctx.(*Binary_operatorContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(125)

					var _x = p.expression(22)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 11:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(126)

				if !(p.Precpred(p.GetParserRuleContext(), 20)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 20)", ""))
					goto errorExit
				}
				{
					p.SetState(127)

					var _m = p.MatchFast(RParserT__3)

					localctx.(*Binary_operatorContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(128)

					var _x = p.expression(21)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 12:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(129)

				if !(p.Precpred(p.GetParserRuleContext(), 19)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 19)", ""))
					goto errorExit
				}
				{
					p.SetState(130)

					var _m = p.MatchFast(RParserT__29)

					localctx.(*Binary_operatorContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(131)

					var _x = p.expression(20)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case 13:
				localctx = func() *Binary_operatorContext {
					return NewBinary_operatorContext(p, NewExpressionContext(p, _parentctx, _parentState))
				}()
				localctx.(*Binary_operatorContext).lhs = _prevctx

				p.PushNewRecursionContext(localctx, _startState, RParserRULE_expression)
				p.SetState(132)

				if !(p.Precpred(p.GetParserRuleContext(), 18)) {
					p.SetError(antlr.NewFailedPredicateException(p, "p.Precpred(p.GetParserRuleContext(), 18)", ""))
					goto errorExit
				}
				{
					p.SetState(133)

					var _m = p.MatchFast(RParserUSER_OP)

					localctx.(*Binary_operatorContext).operator = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(134)

					var _x = p.expression(19)

					localctx.(*Binary_operatorContext).rhs = _x
				}

			case antlr.ATNInvalidAltNumber:
				goto errorExit
			}

		}
		p.SetState(139)
		p.SyncParser(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 8, p.GetParserRuleContext())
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
		p.SetState(140)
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
		p.SetState(142)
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

// ICall_targetContext is an interface to support dynamic dispatch.
type ICall_targetContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Ident() IIdentContext
	Expression() IExpressionContext

	// IsCall_targetContext differentiates from other interfaces.
	IsCall_targetContext()
}

type Call_targetContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyCall_targetContext() *Call_targetContext {
	var p = new(Call_targetContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_call_target
	return p
}

func InitEmptyCall_targetContext(p *Call_targetContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = RParserRULE_call_target
}

func (*Call_targetContext) IsCall_targetContext() {}

func NewCall_targetContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Call_targetContext {
	var p = new(Call_targetContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = RParserRULE_call_target

	return p
}

func (s *Call_targetContext) GetParser() antlr.Parser { return s.parser }

func (s *Call_targetContext) Ident() IIdentContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IIdentContext); ok {
			return child
		}
	}
	return nil
}

func (s *Call_targetContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
}

func (s *Call_targetContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Call_targetContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *RParser) Call_target() (localctx ICall_targetContext) {
	this := p
	_ = this

	localctx = NewCall_targetContext(p, p.GetParserRuleContext(), p.GetState())

	p.EnterRule(localctx, 10, RParserRULE_call_target)
	p.SetState(149)
	{
		_lookahead := p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		switch _lookahead {
		case RParserID:
			p.EnterOuterAlt(localctx, 1)
			{
				p.SetState(144)
				p.Ident()
			}

		case RParserT__30:
			p.EnterOuterAlt(localctx, 2)
			{
				p.SetState(145)
				p.MatchFast(RParserT__30)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(146)
				p.expression(0)
			}
			{
				p.SetState(147)
				p.MatchFast(RParserT__31)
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

	p.EnterRule(localctx, 12, RParserRULE_argument_list)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(151)
		p.MatchFast(RParserT__30)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(160)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if (int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&34291545024757880) != 0 {
		{
			p.SetState(152)
			p.Argument()
		}
		p.SetState(157)
		_la = p.SyncLA1For(p)
		if p.HasError() {
			goto errorExit
		}

		for _la == RParserT__41 {
			{
				p.SetState(153)
				p.MatchFast(RParserT__41)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(154)
				p.Argument()
			}

			p.SetState(159)
			_la = p.SyncLA1For(p)
			if p.HasError() {
				goto errorExit
			}

		}

	}
	{
		p.SetState(162)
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

// IArgumentContext is an interface to support dynamic dispatch.
type IArgumentContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetValue returns the value rule contexts.
	GetValue() IExpressionContext

	// SetValue sets the value rule contexts.
	SetValue(IExpressionContext)

	// Getter signatures
	Expression() IExpressionContext

	// IsArgumentContext differentiates from other interfaces.
	IsArgumentContext()
}

type ArgumentContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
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

func (s *ArgumentContext) GetValue() IExpressionContext { return s.value }

func (s *ArgumentContext) SetValue(v IExpressionContext) { s.value = v }

func (s *ArgumentContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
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
	{
		p.SetState(164)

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

	p.EnterRule(localctx, 16, RParserRULE_parameters)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(166)
		p.Parameter()
	}
	p.SetState(171)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	for _la == RParserT__41 {
		{
			p.SetState(167)
			p.MatchFast(RParserT__41)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(168)
			p.Parameter()
		}

		p.SetState(173)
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
	Expression() IExpressionContext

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

func (s *ParameterContext) Expression() IExpressionContext {
	for _, ctx := range s.GetChildren() {
		if child, ok := ctx.(IExpressionContext); ok {
			return child
		}
	}
	return nil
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

	p.EnterRule(localctx, 18, RParserRULE_parameter)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(174)

		var _x = p.Ident()

		localctx.(*ParameterContext).name = _x
	}
	p.SetState(177)
	_la = p.SyncLA1For(p)
	if p.HasError() {
		goto errorExit
	}

	if _la == RParserT__23 {
		{
			p.SetState(175)
			p.MatchFast(RParserT__23)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(176)
			p.expression(0)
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

	p.EnterRule(localctx, 20, RParserRULE_ident)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(179)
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
		return p.Precpred(p.GetParserRuleContext(), 31)

	case 1:
		return p.Precpred(p.GetParserRuleContext(), 30)

	case 2:
		return p.Precpred(p.GetParserRuleContext(), 28)

	case 3:
		return p.Precpred(p.GetParserRuleContext(), 27)

	case 4:
		return p.Precpred(p.GetParserRuleContext(), 26)

	case 5:
		return p.Precpred(p.GetParserRuleContext(), 25)

	case 6:
		return p.Precpred(p.GetParserRuleContext(), 24)

	case 7:
		return p.Precpred(p.GetParserRuleContext(), 23)

	case 8:
		return p.Precpred(p.GetParserRuleContext(), 22)

	case 9:
		return p.Precpred(p.GetParserRuleContext(), 21)

	case 10:
		return p.Precpred(p.GetParserRuleContext(), 20)

	case 11:
		return p.Precpred(p.GetParserRuleContext(), 19)

	case 12:
		return p.Precpred(p.GetParserRuleContext(), 18)

	default:
		panic("No predicate with index: " + fmt.Sprint(predIndex))
	}
}
