// Code generated from ./SuricataRuleParser.g4 by ANTLR 4.13.2. DO NOT EDIT.

package parser // SuricataRuleParser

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

type SuricataRuleParser struct {
	*antlr.BaseParser
}

var SuricataRuleParserParserStaticData struct {
	once                   sync.Once
	serializedATN          []int32
	LiteralNames           []string
	SymbolicNames          []string
	RuleNames              []string
	PredictionContextCache *antlr.PredictionContextCache
	atn                    *antlr.ATN
	decisionToDFA          []*antlr.DFA
}

func suricataruleparserParserInit() {
	staticData := &SuricataRuleParserParserStaticData
	staticData.LiteralNames = []string{
		"", "'any'", "", "'$'", "'->'", "'<>'", "'=>'", "'*'", "'/'", "'%'",
		"'&'", "'+'", "'-'", "'^'", "'<'", "'>'", "'<='", "'>='", "", "'::'",
		"'['", "']'", "'('", "'{'", "'}'", "", "'='", "'~'", "'.'", "", "",
		"", "", "", "", "", "", "", "", "')'",
	}
	staticData.SymbolicNames = []string{
		"", "Any", "Negative", "Dollar", "Arrow", "BothDirect", "TransDirect",
		"Mul", "Div", "Mod", "Amp", "Plus", "Sub", "Power", "Lt", "Gt", "LtEq",
		"GtEq", "Colon", "DoubleColon", "LBracket", "RBracket", "ParamStart",
		"LBrace", "RBrace", "Comma", "Eq", "NotSymbol", "Dot", "LINE_COMMENT",
		"NORMALSTRING", "INT", "HEX", "ID", "HexDigit", "WS", "NonSemiColon",
		"SHEBANG", "ParamWS", "ParamEnd", "ParamColon", "ParamNegative", "ParamComma",
		"ParamSep", "ParamCommonString", "QuotedString", "UntilSEPParamWS",
		"NonQuotedString", "ANY",
	}
	staticData.RuleNames = []string{
		"rules", "rule", "address", "ipv4", "ipv6", "ipv6full", "ipv6compact",
		"ipv6part", "ipv6block", "port", "params",
	}
	staticData.PredictionContextCache = antlr.NewPredictionContextCache()
	staticData.serializedATN = []int32{
		4, 1, 48, 171, 2, 0, 7, 0, 2, 1, 7, 1, 2, 2, 7, 2, 2, 3, 7, 3, 2, 4, 7,
		4, 2, 5, 7, 5, 2, 6, 7, 6, 2, 7, 7, 7, 2, 8, 7, 8, 2, 9, 7, 9, 2, 10, 7,
		10, 1, 0, 5, 0, 24, 8, 0, 10, 0, 12, 0, 27, 9, 0, 1, 0, 1, 0, 1, 1, 1,
		1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 2, 1, 2, 1, 2, 1, 2, 1,
		2, 1, 2, 1, 2, 1, 2, 1, 2, 5, 2, 49, 8, 2, 10, 2, 12, 2, 52, 9, 2, 1, 2,
		1, 2, 1, 2, 1, 2, 3, 2, 58, 8, 2, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 1, 3, 1,
		3, 1, 3, 1, 3, 3, 3, 69, 8, 3, 1, 4, 1, 4, 3, 4, 73, 8, 4, 1, 4, 1, 4,
		3, 4, 77, 8, 4, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1,
		5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 5, 1, 6, 1, 6, 1, 6, 1, 6, 1, 7, 1,
		7, 1, 7, 5, 7, 102, 8, 7, 10, 7, 12, 7, 105, 9, 7, 3, 7, 107, 8, 7, 1,
		8, 1, 8, 1, 9, 1, 9, 1, 9, 1, 9, 1, 9, 1, 9, 3, 9, 117, 8, 9, 3, 9, 119,
		8, 9, 1, 9, 1, 9, 1, 9, 1, 9, 1, 9, 1, 9, 5, 9, 127, 8, 9, 10, 9, 12, 9,
		130, 9, 9, 1, 9, 1, 9, 1, 9, 1, 9, 3, 9, 136, 8, 9, 1, 10, 1, 10, 1, 10,
		1, 10, 1, 10, 1, 10, 3, 10, 144, 8, 10, 3, 10, 146, 8, 10, 3, 10, 148,
		8, 10, 1, 10, 1, 10, 1, 10, 1, 10, 1, 10, 1, 10, 3, 10, 156, 8, 10, 3,
		10, 158, 8, 10, 3, 10, 160, 8, 10, 3, 10, 162, 8, 10, 5, 10, 164, 8, 10,
		10, 10, 12, 10, 167, 9, 10, 1, 10, 1, 10, 1, 10, 0, 0, 11, 0, 2, 4, 6,
		8, 10, 12, 14, 16, 18, 20, 0, 2, 1, 0, 4, 6, 1, 0, 31, 32, 187, 0, 25,
		1, 0, 0, 0, 2, 30, 1, 0, 0, 0, 4, 57, 1, 0, 0, 0, 6, 59, 1, 0, 0, 0, 8,
		72, 1, 0, 0, 0, 10, 78, 1, 0, 0, 0, 12, 94, 1, 0, 0, 0, 14, 106, 1, 0,
		0, 0, 16, 108, 1, 0, 0, 0, 18, 135, 1, 0, 0, 0, 20, 137, 1, 0, 0, 0, 22,
		24, 3, 2, 1, 0, 23, 22, 1, 0, 0, 0, 24, 27, 1, 0, 0, 0, 25, 23, 1, 0, 0,
		0, 25, 26, 1, 0, 0, 0, 26, 28, 1, 0, 0, 0, 27, 25, 1, 0, 0, 0, 28, 29,
		5, 0, 0, 1, 29, 1, 1, 0, 0, 0, 30, 31, 5, 33, 0, 0, 31, 32, 5, 33, 0, 0,
		32, 33, 3, 4, 2, 0, 33, 34, 3, 18, 9, 0, 34, 35, 7, 0, 0, 0, 35, 36, 3,
		4, 2, 0, 36, 37, 3, 18, 9, 0, 37, 38, 3, 20, 10, 0, 38, 3, 1, 0, 0, 0,
		39, 58, 5, 1, 0, 0, 40, 41, 5, 3, 0, 0, 41, 58, 5, 33, 0, 0, 42, 58, 3,
		6, 3, 0, 43, 58, 3, 8, 4, 0, 44, 45, 5, 20, 0, 0, 45, 50, 3, 4, 2, 0, 46,
		47, 5, 25, 0, 0, 47, 49, 3, 4, 2, 0, 48, 46, 1, 0, 0, 0, 49, 52, 1, 0,
		0, 0, 50, 48, 1, 0, 0, 0, 50, 51, 1, 0, 0, 0, 51, 53, 1, 0, 0, 0, 52, 50,
		1, 0, 0, 0, 53, 54, 5, 21, 0, 0, 54, 58, 1, 0, 0, 0, 55, 56, 5, 2, 0, 0,
		56, 58, 3, 4, 2, 0, 57, 39, 1, 0, 0, 0, 57, 40, 1, 0, 0, 0, 57, 42, 1,
		0, 0, 0, 57, 43, 1, 0, 0, 0, 57, 44, 1, 0, 0, 0, 57, 55, 1, 0, 0, 0, 58,
		5, 1, 0, 0, 0, 59, 60, 5, 31, 0, 0, 60, 61, 5, 28, 0, 0, 61, 62, 5, 31,
		0, 0, 62, 63, 5, 28, 0, 0, 63, 64, 5, 31, 0, 0, 64, 65, 5, 28, 0, 0, 65,
		68, 5, 31, 0, 0, 66, 67, 5, 8, 0, 0, 67, 69, 5, 31, 0, 0, 68, 66, 1, 0,
		0, 0, 68, 69, 1, 0, 0, 0, 69, 7, 1, 0, 0, 0, 70, 73, 3, 10, 5, 0, 71, 73,
		3, 12, 6, 0, 72, 70, 1, 0, 0, 0, 72, 71, 1, 0, 0, 0, 73, 76, 1, 0, 0, 0,
		74, 75, 5, 8, 0, 0, 75, 77, 5, 31, 0, 0, 76, 74, 1, 0, 0, 0, 76, 77, 1,
		0, 0, 0, 77, 9, 1, 0, 0, 0, 78, 79, 3, 16, 8, 0, 79, 80, 5, 18, 0, 0, 80,
		81, 3, 16, 8, 0, 81, 82, 5, 18, 0, 0, 82, 83, 3, 16, 8, 0, 83, 84, 5, 18,
		0, 0, 84, 85, 3, 16, 8, 0, 85, 86, 5, 18, 0, 0, 86, 87, 3, 16, 8, 0, 87,
		88, 5, 18, 0, 0, 88, 89, 3, 16, 8, 0, 89, 90, 5, 18, 0, 0, 90, 91, 3, 16,
		8, 0, 91, 92, 5, 18, 0, 0, 92, 93, 3, 16, 8, 0, 93, 11, 1, 0, 0, 0, 94,
		95, 3, 14, 7, 0, 95, 96, 5, 19, 0, 0, 96, 97, 3, 14, 7, 0, 97, 13, 1, 0,
		0, 0, 98, 103, 3, 16, 8, 0, 99, 100, 5, 18, 0, 0, 100, 102, 3, 16, 8, 0,
		101, 99, 1, 0, 0, 0, 102, 105, 1, 0, 0, 0, 103, 101, 1, 0, 0, 0, 103, 104,
		1, 0, 0, 0, 104, 107, 1, 0, 0, 0, 105, 103, 1, 0, 0, 0, 106, 98, 1, 0,
		0, 0, 106, 107, 1, 0, 0, 0, 107, 15, 1, 0, 0, 0, 108, 109, 7, 1, 0, 0,
		109, 17, 1, 0, 0, 0, 110, 136, 5, 1, 0, 0, 111, 112, 5, 3, 0, 0, 112, 136,
		5, 33, 0, 0, 113, 118, 5, 31, 0, 0, 114, 116, 5, 18, 0, 0, 115, 117, 5,
		31, 0, 0, 116, 115, 1, 0, 0, 0, 116, 117, 1, 0, 0, 0, 117, 119, 1, 0, 0,
		0, 118, 114, 1, 0, 0, 0, 118, 119, 1, 0, 0, 0, 119, 136, 1, 0, 0, 0, 120,
		121, 5, 18, 0, 0, 121, 136, 5, 31, 0, 0, 122, 123, 5, 20, 0, 0, 123, 128,
		3, 18, 9, 0, 124, 125, 5, 25, 0, 0, 125, 127, 3, 18, 9, 0, 126, 124, 1,
		0, 0, 0, 127, 130, 1, 0, 0, 0, 128, 126, 1, 0, 0, 0, 128, 129, 1, 0, 0,
		0, 129, 131, 1, 0, 0, 0, 130, 128, 1, 0, 0, 0, 131, 132, 5, 21, 0, 0, 132,
		136, 1, 0, 0, 0, 133, 134, 5, 2, 0, 0, 134, 136, 3, 18, 9, 0, 135, 110,
		1, 0, 0, 0, 135, 111, 1, 0, 0, 0, 135, 113, 1, 0, 0, 0, 135, 120, 1, 0,
		0, 0, 135, 122, 1, 0, 0, 0, 135, 133, 1, 0, 0, 0, 136, 19, 1, 0, 0, 0,
		137, 138, 5, 22, 0, 0, 138, 147, 5, 44, 0, 0, 139, 145, 5, 40, 0, 0, 140,
		146, 5, 45, 0, 0, 141, 143, 5, 47, 0, 0, 142, 144, 5, 45, 0, 0, 143, 142,
		1, 0, 0, 0, 143, 144, 1, 0, 0, 0, 144, 146, 1, 0, 0, 0, 145, 140, 1, 0,
		0, 0, 145, 141, 1, 0, 0, 0, 146, 148, 1, 0, 0, 0, 147, 139, 1, 0, 0, 0,
		147, 148, 1, 0, 0, 0, 148, 165, 1, 0, 0, 0, 149, 161, 5, 43, 0, 0, 150,
		159, 5, 44, 0, 0, 151, 157, 5, 40, 0, 0, 152, 158, 5, 45, 0, 0, 153, 155,
		5, 47, 0, 0, 154, 156, 5, 45, 0, 0, 155, 154, 1, 0, 0, 0, 155, 156, 1,
		0, 0, 0, 156, 158, 1, 0, 0, 0, 157, 152, 1, 0, 0, 0, 157, 153, 1, 0, 0,
		0, 158, 160, 1, 0, 0, 0, 159, 151, 1, 0, 0, 0, 159, 160, 1, 0, 0, 0, 160,
		162, 1, 0, 0, 0, 161, 150, 1, 0, 0, 0, 161, 162, 1, 0, 0, 0, 162, 164,
		1, 0, 0, 0, 163, 149, 1, 0, 0, 0, 164, 167, 1, 0, 0, 0, 165, 163, 1, 0,
		0, 0, 165, 166, 1, 0, 0, 0, 166, 168, 1, 0, 0, 0, 167, 165, 1, 0, 0, 0,
		168, 169, 5, 39, 0, 0, 169, 21, 1, 0, 0, 0, 20, 25, 50, 57, 68, 72, 76,
		103, 106, 116, 118, 128, 135, 143, 145, 147, 155, 157, 159, 161, 165,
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

// SuricataRuleParserInit initializes any static state used to implement SuricataRuleParser. By default the
// static state used to implement the parser is lazily initialized during the first call to
// NewSuricataRuleParser(). You can call this function if you wish to initialize the static state ahead
// of time.
func SuricataRuleParserInit() {
	staticData := &SuricataRuleParserParserStaticData
	staticData.once.Do(suricataruleparserParserInit)
}

// NewSuricataRuleParser produces a new parser instance for the optional input antlr.TokenStream.
func NewSuricataRuleParser(input antlr.TokenStream) *SuricataRuleParser {
	SuricataRuleParserInit()
	this := new(SuricataRuleParser)
	this.BaseParser = antlr.NewBaseParser(input)
	staticData := &SuricataRuleParserParserStaticData
	this.Interpreter = antlr.NewParserATNSimulator(this, staticData.atn, staticData.decisionToDFA, staticData.PredictionContextCache)
	this.RuleNames = staticData.RuleNames
	this.LiteralNames = staticData.LiteralNames
	this.SymbolicNames = staticData.SymbolicNames
	this.GrammarFileName = "SuricataRuleParser.g4"

	return this
}

// SuricataRuleParser tokens.
const (
	SuricataRuleParserEOF               = antlr.TokenEOF
	SuricataRuleParserAny               = 1
	SuricataRuleParserNegative          = 2
	SuricataRuleParserDollar            = 3
	SuricataRuleParserArrow             = 4
	SuricataRuleParserBothDirect        = 5
	SuricataRuleParserTransDirect       = 6
	SuricataRuleParserMul               = 7
	SuricataRuleParserDiv               = 8
	SuricataRuleParserMod               = 9
	SuricataRuleParserAmp               = 10
	SuricataRuleParserPlus              = 11
	SuricataRuleParserSub               = 12
	SuricataRuleParserPower             = 13
	SuricataRuleParserLt                = 14
	SuricataRuleParserGt                = 15
	SuricataRuleParserLtEq              = 16
	SuricataRuleParserGtEq              = 17
	SuricataRuleParserColon             = 18
	SuricataRuleParserDoubleColon       = 19
	SuricataRuleParserLBracket          = 20
	SuricataRuleParserRBracket          = 21
	SuricataRuleParserParamStart        = 22
	SuricataRuleParserLBrace            = 23
	SuricataRuleParserRBrace            = 24
	SuricataRuleParserComma             = 25
	SuricataRuleParserEq                = 26
	SuricataRuleParserNotSymbol         = 27
	SuricataRuleParserDot               = 28
	SuricataRuleParserLINE_COMMENT      = 29
	SuricataRuleParserNORMALSTRING      = 30
	SuricataRuleParserINT               = 31
	SuricataRuleParserHEX               = 32
	SuricataRuleParserID                = 33
	SuricataRuleParserHexDigit          = 34
	SuricataRuleParserWS                = 35
	SuricataRuleParserNonSemiColon      = 36
	SuricataRuleParserSHEBANG           = 37
	SuricataRuleParserParamWS           = 38
	SuricataRuleParserParamEnd          = 39
	SuricataRuleParserParamColon        = 40
	SuricataRuleParserParamNegative     = 41
	SuricataRuleParserParamComma        = 42
	SuricataRuleParserParamSep          = 43
	SuricataRuleParserParamCommonString = 44
	SuricataRuleParserQuotedString      = 45
	SuricataRuleParserUntilSEPParamWS   = 46
	SuricataRuleParserNonQuotedString   = 47
	SuricataRuleParserANY               = 48
)

// SuricataRuleParser rules.
const (
	SuricataRuleParserRULE_rules       = 0
	SuricataRuleParserRULE_rule        = 1
	SuricataRuleParserRULE_address     = 2
	SuricataRuleParserRULE_ipv4        = 3
	SuricataRuleParserRULE_ipv6        = 4
	SuricataRuleParserRULE_ipv6full    = 5
	SuricataRuleParserRULE_ipv6compact = 6
	SuricataRuleParserRULE_ipv6part    = 7
	SuricataRuleParserRULE_ipv6block   = 8
	SuricataRuleParserRULE_port        = 9
	SuricataRuleParserRULE_params      = 10
)

// IRulesContext is an interface to support dynamic dispatch.
type IRulesContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Get_rule returns the _rule rule contexts.
	Get_rule() IRuleContext

	// Set_rule sets the _rule rule contexts.
	Set_rule(IRuleContext)

	// GetR returns the r rule context list.
	GetR() []IRuleContext

	// SetR sets the r rule context list.
	SetR([]IRuleContext)

	// Getter signatures
	EOF() antlr.TerminalNode
	AllRule_() []IRuleContext
	Rule_(i int) IRuleContext

	// IsRulesContext differentiates from other interfaces.
	IsRulesContext()
}

type RulesContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
	_rule  IRuleContext
	r      []IRuleContext
}

func NewEmptyRulesContext() *RulesContext {
	var p = new(RulesContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_rules
	return p
}

func InitEmptyRulesContext(p *RulesContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_rules
}

func (*RulesContext) IsRulesContext() {}

func NewRulesContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *RulesContext {
	var p = new(RulesContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = SuricataRuleParserRULE_rules

	return p
}

func (s *RulesContext) GetParser() antlr.Parser { return s.parser }

func (s *RulesContext) Get_rule() IRuleContext { return s._rule }

func (s *RulesContext) Set_rule(v IRuleContext) { s._rule = v }

func (s *RulesContext) GetR() []IRuleContext { return s.r }

func (s *RulesContext) SetR(v []IRuleContext) { s.r = v }

func (s *RulesContext) EOF() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserEOF, 0)
}

func (s *RulesContext) AllRule_() []IRuleContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IRuleContext); ok {
			len++
		}
	}

	tst := make([]IRuleContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IRuleContext); ok {
			tst[i] = t.(IRuleContext)
			i++
		}
	}

	return tst
}

func (s *RulesContext) Rule_(i int) IRuleContext {
	var t antlr.RuleContext
	j := 0
	for _, ctx := range s.GetChildren() {
		if _, ok := ctx.(IRuleContext); ok {
			if j == i {
				t = ctx.(antlr.RuleContext)
				break
			}
			j++
		}
	}

	if t == nil {
		return nil
	}

	return t.(IRuleContext)
}

func (s *RulesContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *RulesContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *SuricataRuleParser) Rules() (localctx IRulesContext) {
	this := p
	_ = this

	localctx = NewRulesContext(p, p.GetParserRuleContext(), p.GetState())
	p.EnterRule(localctx, 0, SuricataRuleParserRULE_rules)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(25)
	p.GetErrorHandler().Sync(p)
	if p.HasError() {
		goto errorExit
	}
	_la = p.GetTokenStream().LA(1)

	for _la == SuricataRuleParserID {
		{
			p.SetState(22)

			var _x = p.Rule_()

			localctx.(*RulesContext)._rule = _x
		}
		localctx.(*RulesContext).r = append(localctx.(*RulesContext).r, localctx.(*RulesContext)._rule)

		p.SetState(27)
		p.GetErrorHandler().Sync(p)
		if p.HasError() {
			goto errorExit
		}
		_la = p.GetTokenStream().LA(1)
	}
	{
		p.SetState(28)
		p.Match(SuricataRuleParserEOF)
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

// IRuleContext is an interface to support dynamic dispatch.
type IRuleContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetAct returns the act token.
	GetAct() antlr.Token

	// GetProto returns the proto token.
	GetProto() antlr.Token

	// GetDir returns the dir token.
	GetDir() antlr.Token

	// SetAct sets the act token.
	SetAct(antlr.Token)

	// SetProto sets the proto token.
	SetProto(antlr.Token)

	// SetDir sets the dir token.
	SetDir(antlr.Token)

	// GetSrcAddr returns the srcAddr rule contexts.
	GetSrcAddr() IAddressContext

	// GetSrcPort returns the srcPort rule contexts.
	GetSrcPort() IPortContext

	// GetDstAddr returns the dstAddr rule contexts.
	GetDstAddr() IAddressContext

	// GetDstPort returns the dstPort rule contexts.
	GetDstPort() IPortContext

	// GetPrm returns the prm rule contexts.
	GetPrm() IParamsContext

	// SetSrcAddr sets the srcAddr rule contexts.
	SetSrcAddr(IAddressContext)

	// SetSrcPort sets the srcPort rule contexts.
	SetSrcPort(IPortContext)

	// SetDstAddr sets the dstAddr rule contexts.
	SetDstAddr(IAddressContext)

	// SetDstPort sets the dstPort rule contexts.
	SetDstPort(IPortContext)

	// SetPrm sets the prm rule contexts.
	SetPrm(IParamsContext)

	// Getter signatures
	AllID() []antlr.TerminalNode
	ID(i int) antlr.TerminalNode
	AllAddress() []IAddressContext
	Address(i int) IAddressContext
	AllPort() []IPortContext
	Port(i int) IPortContext
	Params() IParamsContext
	Arrow() antlr.TerminalNode
	BothDirect() antlr.TerminalNode
	TransDirect() antlr.TerminalNode

	// IsRuleContext differentiates from other interfaces.
	IsRuleContext()
}

type RuleContext struct {
	antlr.BaseParserRuleContext
	parser  antlr.Parser
	act     antlr.Token
	proto   antlr.Token
	srcAddr IAddressContext
	srcPort IPortContext
	dir     antlr.Token
	dstAddr IAddressContext
	dstPort IPortContext
	prm     IParamsContext
}

func NewEmptyRuleContext() *RuleContext {
	var p = new(RuleContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_rule
	return p
}

func InitEmptyRuleContext(p *RuleContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_rule
}

func (*RuleContext) IsRuleContext() {}

func NewRuleContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *RuleContext {
	var p = new(RuleContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = SuricataRuleParserRULE_rule

	return p
}

func (s *RuleContext) GetParser() antlr.Parser { return s.parser }

func (s *RuleContext) GetAct() antlr.Token { return s.act }

func (s *RuleContext) GetProto() antlr.Token { return s.proto }

func (s *RuleContext) GetDir() antlr.Token { return s.dir }

func (s *RuleContext) SetAct(v antlr.Token) { s.act = v }

func (s *RuleContext) SetProto(v antlr.Token) { s.proto = v }

func (s *RuleContext) SetDir(v antlr.Token) { s.dir = v }

func (s *RuleContext) GetSrcAddr() IAddressContext { return s.srcAddr }

func (s *RuleContext) GetSrcPort() IPortContext { return s.srcPort }

func (s *RuleContext) GetDstAddr() IAddressContext { return s.dstAddr }

func (s *RuleContext) GetDstPort() IPortContext { return s.dstPort }

func (s *RuleContext) GetPrm() IParamsContext { return s.prm }

func (s *RuleContext) SetSrcAddr(v IAddressContext) { s.srcAddr = v }

func (s *RuleContext) SetSrcPort(v IPortContext) { s.srcPort = v }

func (s *RuleContext) SetDstAddr(v IAddressContext) { s.dstAddr = v }

func (s *RuleContext) SetDstPort(v IPortContext) { s.dstPort = v }

func (s *RuleContext) SetPrm(v IParamsContext) { s.prm = v }

func (s *RuleContext) AllID() []antlr.TerminalNode {
	return s.GetTokens(SuricataRuleParserID)
}

func (s *RuleContext) ID(i int) antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserID, i)
}

func (s *RuleContext) AllAddress() []IAddressContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IAddressContext); ok {
			len++
		}
	}

	tst := make([]IAddressContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IAddressContext); ok {
			tst[i] = t.(IAddressContext)
			i++
		}
	}

	return tst
}

func (s *RuleContext) Address(i int) IAddressContext {
	var t antlr.RuleContext
	j := 0
	for _, ctx := range s.GetChildren() {
		if _, ok := ctx.(IAddressContext); ok {
			if j == i {
				t = ctx.(antlr.RuleContext)
				break
			}
			j++
		}
	}

	if t == nil {
		return nil
	}

	return t.(IAddressContext)
}

func (s *RuleContext) AllPort() []IPortContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IPortContext); ok {
			len++
		}
	}

	tst := make([]IPortContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IPortContext); ok {
			tst[i] = t.(IPortContext)
			i++
		}
	}

	return tst
}

func (s *RuleContext) Port(i int) IPortContext {
	var t antlr.RuleContext
	j := 0
	for _, ctx := range s.GetChildren() {
		if _, ok := ctx.(IPortContext); ok {
			if j == i {
				t = ctx.(antlr.RuleContext)
				break
			}
			j++
		}
	}

	if t == nil {
		return nil
	}

	return t.(IPortContext)
}

func (s *RuleContext) Params() IParamsContext {
	var t antlr.RuleContext
	for _, ctx := range s.GetChildren() {
		if _, ok := ctx.(IParamsContext); ok {
			t = ctx.(antlr.RuleContext)
			break
		}
	}

	if t == nil {
		return nil
	}

	return t.(IParamsContext)
}

func (s *RuleContext) Arrow() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserArrow, 0)
}

func (s *RuleContext) BothDirect() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserBothDirect, 0)
}

func (s *RuleContext) TransDirect() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserTransDirect, 0)
}

func (s *RuleContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *RuleContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *SuricataRuleParser) Rule_() (localctx IRuleContext) {
	this := p
	_ = this

	localctx = NewRuleContext(p, p.GetParserRuleContext(), p.GetState())
	p.EnterRule(localctx, 2, SuricataRuleParserRULE_rule)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(30)

		var _m = p.Match(SuricataRuleParserID)

		localctx.(*RuleContext).act = _m
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(31)

		var _m = p.Match(SuricataRuleParserID)

		localctx.(*RuleContext).proto = _m
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(32)

		var _x = p.Address()

		localctx.(*RuleContext).srcAddr = _x
	}
	{
		p.SetState(33)

		var _x = p.Port()

		localctx.(*RuleContext).srcPort = _x
	}
	{
		p.SetState(34)

		var _lt = p.GetTokenStream().LT(1)

		localctx.(*RuleContext).dir = _lt

		_la = p.GetTokenStream().LA(1)

		if !((int64(_la) & ^0x3f) == 0 && ((int64(1)<<_la)&112) != 0) {
			var _ri = p.GetErrorHandler().RecoverInline(p)

			localctx.(*RuleContext).dir = _ri
		} else {
			p.GetErrorHandler().ReportMatch(p)
			p.Consume()
		}
	}
	{
		p.SetState(35)

		var _x = p.Address()

		localctx.(*RuleContext).dstAddr = _x
	}
	{
		p.SetState(36)

		var _x = p.Port()

		localctx.(*RuleContext).dstPort = _x
	}
	{
		p.SetState(37)

		var _x = p.Params()

		localctx.(*RuleContext).prm = _x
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

// IAddressContext is an interface to support dynamic dispatch.
type IAddressContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetAnyTok returns the anyTok token.
	GetAnyTok() antlr.Token

	// GetDollar returns the dollar token.
	GetDollar() antlr.Token

	// GetEnv returns the env token.
	GetEnv() antlr.Token

	// GetNeg returns the neg token.
	GetNeg() antlr.Token

	// SetAnyTok sets the anyTok token.
	SetAnyTok(antlr.Token)

	// SetDollar sets the dollar token.
	SetDollar(antlr.Token)

	// SetEnv sets the env token.
	SetEnv(antlr.Token)

	// SetNeg sets the neg token.
	SetNeg(antlr.Token)

	// GetV4 returns the v4 rule contexts.
	GetV4() IIpv4Context

	// GetV6 returns the v6 rule contexts.
	GetV6() IIpv6Context

	// Get_address returns the _address rule contexts.
	Get_address() IAddressContext

	// GetSub returns the sub rule contexts.
	GetSub() IAddressContext

	// SetV4 sets the v4 rule contexts.
	SetV4(IIpv4Context)

	// SetV6 sets the v6 rule contexts.
	SetV6(IIpv6Context)

	// Set_address sets the _address rule contexts.
	Set_address(IAddressContext)

	// SetSub sets the sub rule contexts.
	SetSub(IAddressContext)

	// GetItems returns the items rule context list.
	GetItems() []IAddressContext

	// SetItems sets the items rule context list.
	SetItems([]IAddressContext)

	// Getter signatures
	Any() antlr.TerminalNode
	Dollar() antlr.TerminalNode
	ID() antlr.TerminalNode
	Ipv4() IIpv4Context
	Ipv6() IIpv6Context
	LBracket() antlr.TerminalNode
	RBracket() antlr.TerminalNode
	AllAddress() []IAddressContext
	Address(i int) IAddressContext
	AllComma() []antlr.TerminalNode
	Comma(i int) antlr.TerminalNode
	Negative() antlr.TerminalNode

	// IsAddressContext differentiates from other interfaces.
	IsAddressContext()
}

type AddressContext struct {
	antlr.BaseParserRuleContext
	parser   antlr.Parser
	anyTok   antlr.Token
	dollar   antlr.Token
	env      antlr.Token
	v4       IIpv4Context
	v6       IIpv6Context
	_address IAddressContext
	items    []IAddressContext
	neg      antlr.Token
	sub      IAddressContext
}

func NewEmptyAddressContext() *AddressContext {
	var p = new(AddressContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_address
	return p
}

func InitEmptyAddressContext(p *AddressContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_address
}

func (*AddressContext) IsAddressContext() {}

func NewAddressContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *AddressContext {
	var p = new(AddressContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = SuricataRuleParserRULE_address

	return p
}

func (s *AddressContext) GetParser() antlr.Parser { return s.parser }

func (s *AddressContext) GetAnyTok() antlr.Token { return s.anyTok }

func (s *AddressContext) GetDollar() antlr.Token { return s.dollar }

func (s *AddressContext) GetEnv() antlr.Token { return s.env }

func (s *AddressContext) GetNeg() antlr.Token { return s.neg }

func (s *AddressContext) SetAnyTok(v antlr.Token) { s.anyTok = v }

func (s *AddressContext) SetDollar(v antlr.Token) { s.dollar = v }

func (s *AddressContext) SetEnv(v antlr.Token) { s.env = v }

func (s *AddressContext) SetNeg(v antlr.Token) { s.neg = v }

func (s *AddressContext) GetV4() IIpv4Context { return s.v4 }

func (s *AddressContext) GetV6() IIpv6Context { return s.v6 }

func (s *AddressContext) Get_address() IAddressContext { return s._address }

func (s *AddressContext) GetSub() IAddressContext { return s.sub }

func (s *AddressContext) SetV4(v IIpv4Context) { s.v4 = v }

func (s *AddressContext) SetV6(v IIpv6Context) { s.v6 = v }

func (s *AddressContext) Set_address(v IAddressContext) { s._address = v }

func (s *AddressContext) SetSub(v IAddressContext) { s.sub = v }

func (s *AddressContext) GetItems() []IAddressContext { return s.items }

func (s *AddressContext) SetItems(v []IAddressContext) { s.items = v }

func (s *AddressContext) Any() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserAny, 0)
}

func (s *AddressContext) Dollar() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserDollar, 0)
}

func (s *AddressContext) ID() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserID, 0)
}

func (s *AddressContext) Ipv4() IIpv4Context {
	var t antlr.RuleContext
	for _, ctx := range s.GetChildren() {
		if _, ok := ctx.(IIpv4Context); ok {
			t = ctx.(antlr.RuleContext)
			break
		}
	}

	if t == nil {
		return nil
	}

	return t.(IIpv4Context)
}

func (s *AddressContext) Ipv6() IIpv6Context {
	var t antlr.RuleContext
	for _, ctx := range s.GetChildren() {
		if _, ok := ctx.(IIpv6Context); ok {
			t = ctx.(antlr.RuleContext)
			break
		}
	}

	if t == nil {
		return nil
	}

	return t.(IIpv6Context)
}

func (s *AddressContext) LBracket() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserLBracket, 0)
}

func (s *AddressContext) RBracket() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserRBracket, 0)
}

func (s *AddressContext) AllAddress() []IAddressContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IAddressContext); ok {
			len++
		}
	}

	tst := make([]IAddressContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IAddressContext); ok {
			tst[i] = t.(IAddressContext)
			i++
		}
	}

	return tst
}

func (s *AddressContext) Address(i int) IAddressContext {
	var t antlr.RuleContext
	j := 0
	for _, ctx := range s.GetChildren() {
		if _, ok := ctx.(IAddressContext); ok {
			if j == i {
				t = ctx.(antlr.RuleContext)
				break
			}
			j++
		}
	}

	if t == nil {
		return nil
	}

	return t.(IAddressContext)
}

func (s *AddressContext) AllComma() []antlr.TerminalNode {
	return s.GetTokens(SuricataRuleParserComma)
}

func (s *AddressContext) Comma(i int) antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserComma, i)
}

func (s *AddressContext) Negative() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserNegative, 0)
}

func (s *AddressContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *AddressContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *SuricataRuleParser) Address() (localctx IAddressContext) {
	this := p
	_ = this

	localctx = NewAddressContext(p, p.GetParserRuleContext(), p.GetState())
	p.EnterRule(localctx, 4, SuricataRuleParserRULE_address)
	var _la int

	p.SetState(57)
	p.GetErrorHandler().Sync(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 2, p.GetParserRuleContext()) {
	case 1:
		p.EnterOuterAlt(localctx, 1)
		{
			p.SetState(39)

			var _m = p.Match(SuricataRuleParserAny)

			localctx.(*AddressContext).anyTok = _m
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 2:
		p.EnterOuterAlt(localctx, 2)
		{
			p.SetState(40)

			var _m = p.Match(SuricataRuleParserDollar)

			localctx.(*AddressContext).dollar = _m
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(41)

			var _m = p.Match(SuricataRuleParserID)

			localctx.(*AddressContext).env = _m
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 3:
		p.EnterOuterAlt(localctx, 3)
		{
			p.SetState(42)

			var _x = p.Ipv4()

			localctx.(*AddressContext).v4 = _x
		}

	case 4:
		p.EnterOuterAlt(localctx, 4)
		{
			p.SetState(43)

			var _x = p.Ipv6()

			localctx.(*AddressContext).v6 = _x
		}

	case 5:
		p.EnterOuterAlt(localctx, 5)
		{
			p.SetState(44)
			p.Match(SuricataRuleParserLBracket)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(45)

			var _x = p.Address()

			localctx.(*AddressContext)._address = _x
		}
		localctx.(*AddressContext).items = append(localctx.(*AddressContext).items, localctx.(*AddressContext)._address)
		p.SetState(50)
		p.GetErrorHandler().Sync(p)
		if p.HasError() {
			goto errorExit
		}
		_la = p.GetTokenStream().LA(1)

		for _la == SuricataRuleParserComma {
			{
				p.SetState(46)
				p.Match(SuricataRuleParserComma)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(47)

				var _x = p.Address()

				localctx.(*AddressContext)._address = _x
			}
			localctx.(*AddressContext).items = append(localctx.(*AddressContext).items, localctx.(*AddressContext)._address)

			p.SetState(52)
			p.GetErrorHandler().Sync(p)
			if p.HasError() {
				goto errorExit
			}
			_la = p.GetTokenStream().LA(1)
		}
		{
			p.SetState(53)
			p.Match(SuricataRuleParserRBracket)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case 6:
		p.EnterOuterAlt(localctx, 6)
		{
			p.SetState(55)

			var _m = p.Match(SuricataRuleParserNegative)

			localctx.(*AddressContext).neg = _m
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(56)

			var _x = p.Address()

			localctx.(*AddressContext).sub = _x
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

// IIpv4Context is an interface to support dynamic dispatch.
type IIpv4Context interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllINT() []antlr.TerminalNode
	INT(i int) antlr.TerminalNode
	AllDot() []antlr.TerminalNode
	Dot(i int) antlr.TerminalNode
	Div() antlr.TerminalNode

	// IsIpv4Context differentiates from other interfaces.
	IsIpv4Context()
}

type Ipv4Context struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyIpv4Context() *Ipv4Context {
	var p = new(Ipv4Context)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_ipv4
	return p
}

func InitEmptyIpv4Context(p *Ipv4Context) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_ipv4
}

func (*Ipv4Context) IsIpv4Context() {}

func NewIpv4Context(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Ipv4Context {
	var p = new(Ipv4Context)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = SuricataRuleParserRULE_ipv4

	return p
}

func (s *Ipv4Context) GetParser() antlr.Parser { return s.parser }

func (s *Ipv4Context) AllINT() []antlr.TerminalNode {
	return s.GetTokens(SuricataRuleParserINT)
}

func (s *Ipv4Context) INT(i int) antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserINT, i)
}

func (s *Ipv4Context) AllDot() []antlr.TerminalNode {
	return s.GetTokens(SuricataRuleParserDot)
}

func (s *Ipv4Context) Dot(i int) antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserDot, i)
}

func (s *Ipv4Context) Div() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserDiv, 0)
}

func (s *Ipv4Context) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Ipv4Context) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *SuricataRuleParser) Ipv4() (localctx IIpv4Context) {
	this := p
	_ = this

	localctx = NewIpv4Context(p, p.GetParserRuleContext(), p.GetState())
	p.EnterRule(localctx, 6, SuricataRuleParserRULE_ipv4)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(59)
		p.Match(SuricataRuleParserINT)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(60)
		p.Match(SuricataRuleParserDot)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(61)
		p.Match(SuricataRuleParserINT)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(62)
		p.Match(SuricataRuleParserDot)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(63)
		p.Match(SuricataRuleParserINT)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(64)
		p.Match(SuricataRuleParserDot)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(65)
		p.Match(SuricataRuleParserINT)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(68)
	p.GetErrorHandler().Sync(p)
	if p.HasError() {
		goto errorExit
	}
	_la = p.GetTokenStream().LA(1)

	if _la == SuricataRuleParserDiv {
		{
			p.SetState(66)
			p.Match(SuricataRuleParserDiv)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(67)
			p.Match(SuricataRuleParserINT)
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

// IIpv6Context is an interface to support dynamic dispatch.
type IIpv6Context interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	Ipv6full() IIpv6fullContext
	Ipv6compact() IIpv6compactContext
	Div() antlr.TerminalNode
	INT() antlr.TerminalNode

	// IsIpv6Context differentiates from other interfaces.
	IsIpv6Context()
}

type Ipv6Context struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyIpv6Context() *Ipv6Context {
	var p = new(Ipv6Context)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_ipv6
	return p
}

func InitEmptyIpv6Context(p *Ipv6Context) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_ipv6
}

func (*Ipv6Context) IsIpv6Context() {}

func NewIpv6Context(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Ipv6Context {
	var p = new(Ipv6Context)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = SuricataRuleParserRULE_ipv6

	return p
}

func (s *Ipv6Context) GetParser() antlr.Parser { return s.parser }

func (s *Ipv6Context) Ipv6full() IIpv6fullContext {
	var t antlr.RuleContext
	for _, ctx := range s.GetChildren() {
		if _, ok := ctx.(IIpv6fullContext); ok {
			t = ctx.(antlr.RuleContext)
			break
		}
	}

	if t == nil {
		return nil
	}

	return t.(IIpv6fullContext)
}

func (s *Ipv6Context) Ipv6compact() IIpv6compactContext {
	var t antlr.RuleContext
	for _, ctx := range s.GetChildren() {
		if _, ok := ctx.(IIpv6compactContext); ok {
			t = ctx.(antlr.RuleContext)
			break
		}
	}

	if t == nil {
		return nil
	}

	return t.(IIpv6compactContext)
}

func (s *Ipv6Context) Div() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserDiv, 0)
}

func (s *Ipv6Context) INT() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserINT, 0)
}

func (s *Ipv6Context) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Ipv6Context) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *SuricataRuleParser) Ipv6() (localctx IIpv6Context) {
	this := p
	_ = this

	localctx = NewIpv6Context(p, p.GetParserRuleContext(), p.GetState())
	p.EnterRule(localctx, 8, SuricataRuleParserRULE_ipv6)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(72)
	p.GetErrorHandler().Sync(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 4, p.GetParserRuleContext()) {
	case 1:
		{
			p.SetState(70)
			p.Ipv6full()
		}

	case 2:
		{
			p.SetState(71)
			p.Ipv6compact()
		}

	case antlr.ATNInvalidAltNumber:
		goto errorExit
	}
	p.SetState(76)
	p.GetErrorHandler().Sync(p)
	if p.HasError() {
		goto errorExit
	}
	_la = p.GetTokenStream().LA(1)

	if _la == SuricataRuleParserDiv {
		{
			p.SetState(74)
			p.Match(SuricataRuleParserDiv)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(75)
			p.Match(SuricataRuleParserINT)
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

// IIpv6fullContext is an interface to support dynamic dispatch.
type IIpv6fullContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllIpv6block() []IIpv6blockContext
	Ipv6block(i int) IIpv6blockContext
	AllColon() []antlr.TerminalNode
	Colon(i int) antlr.TerminalNode

	// IsIpv6fullContext differentiates from other interfaces.
	IsIpv6fullContext()
}

type Ipv6fullContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyIpv6fullContext() *Ipv6fullContext {
	var p = new(Ipv6fullContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_ipv6full
	return p
}

func InitEmptyIpv6fullContext(p *Ipv6fullContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_ipv6full
}

func (*Ipv6fullContext) IsIpv6fullContext() {}

func NewIpv6fullContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Ipv6fullContext {
	var p = new(Ipv6fullContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = SuricataRuleParserRULE_ipv6full

	return p
}

func (s *Ipv6fullContext) GetParser() antlr.Parser { return s.parser }

func (s *Ipv6fullContext) AllIpv6block() []IIpv6blockContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IIpv6blockContext); ok {
			len++
		}
	}

	tst := make([]IIpv6blockContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IIpv6blockContext); ok {
			tst[i] = t.(IIpv6blockContext)
			i++
		}
	}

	return tst
}

func (s *Ipv6fullContext) Ipv6block(i int) IIpv6blockContext {
	var t antlr.RuleContext
	j := 0
	for _, ctx := range s.GetChildren() {
		if _, ok := ctx.(IIpv6blockContext); ok {
			if j == i {
				t = ctx.(antlr.RuleContext)
				break
			}
			j++
		}
	}

	if t == nil {
		return nil
	}

	return t.(IIpv6blockContext)
}

func (s *Ipv6fullContext) AllColon() []antlr.TerminalNode {
	return s.GetTokens(SuricataRuleParserColon)
}

func (s *Ipv6fullContext) Colon(i int) antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserColon, i)
}

func (s *Ipv6fullContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Ipv6fullContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *SuricataRuleParser) Ipv6full() (localctx IIpv6fullContext) {
	this := p
	_ = this

	localctx = NewIpv6fullContext(p, p.GetParserRuleContext(), p.GetState())
	p.EnterRule(localctx, 10, SuricataRuleParserRULE_ipv6full)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(78)
		p.Ipv6block()
	}
	{
		p.SetState(79)
		p.Match(SuricataRuleParserColon)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(80)
		p.Ipv6block()
	}
	{
		p.SetState(81)
		p.Match(SuricataRuleParserColon)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(82)
		p.Ipv6block()
	}
	{
		p.SetState(83)
		p.Match(SuricataRuleParserColon)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(84)
		p.Ipv6block()
	}
	{
		p.SetState(85)
		p.Match(SuricataRuleParserColon)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(86)
		p.Ipv6block()
	}
	{
		p.SetState(87)
		p.Match(SuricataRuleParserColon)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(88)
		p.Ipv6block()
	}
	{
		p.SetState(89)
		p.Match(SuricataRuleParserColon)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(90)
		p.Ipv6block()
	}
	{
		p.SetState(91)
		p.Match(SuricataRuleParserColon)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(92)
		p.Ipv6block()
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

// IIpv6compactContext is an interface to support dynamic dispatch.
type IIpv6compactContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllIpv6part() []IIpv6partContext
	Ipv6part(i int) IIpv6partContext
	DoubleColon() antlr.TerminalNode

	// IsIpv6compactContext differentiates from other interfaces.
	IsIpv6compactContext()
}

type Ipv6compactContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyIpv6compactContext() *Ipv6compactContext {
	var p = new(Ipv6compactContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_ipv6compact
	return p
}

func InitEmptyIpv6compactContext(p *Ipv6compactContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_ipv6compact
}

func (*Ipv6compactContext) IsIpv6compactContext() {}

func NewIpv6compactContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Ipv6compactContext {
	var p = new(Ipv6compactContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = SuricataRuleParserRULE_ipv6compact

	return p
}

func (s *Ipv6compactContext) GetParser() antlr.Parser { return s.parser }

func (s *Ipv6compactContext) AllIpv6part() []IIpv6partContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IIpv6partContext); ok {
			len++
		}
	}

	tst := make([]IIpv6partContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IIpv6partContext); ok {
			tst[i] = t.(IIpv6partContext)
			i++
		}
	}

	return tst
}

func (s *Ipv6compactContext) Ipv6part(i int) IIpv6partContext {
	var t antlr.RuleContext
	j := 0
	for _, ctx := range s.GetChildren() {
		if _, ok := ctx.(IIpv6partContext); ok {
			if j == i {
				t = ctx.(antlr.RuleContext)
				break
			}
			j++
		}
	}

	if t == nil {
		return nil
	}

	return t.(IIpv6partContext)
}

func (s *Ipv6compactContext) DoubleColon() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserDoubleColon, 0)
}

func (s *Ipv6compactContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Ipv6compactContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *SuricataRuleParser) Ipv6compact() (localctx IIpv6compactContext) {
	this := p
	_ = this

	localctx = NewIpv6compactContext(p, p.GetParserRuleContext(), p.GetState())
	p.EnterRule(localctx, 12, SuricataRuleParserRULE_ipv6compact)
	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(94)
		p.Ipv6part()
	}
	{
		p.SetState(95)
		p.Match(SuricataRuleParserDoubleColon)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(96)
		p.Ipv6part()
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

// IIpv6partContext is an interface to support dynamic dispatch.
type IIpv6partContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	AllIpv6block() []IIpv6blockContext
	Ipv6block(i int) IIpv6blockContext
	AllColon() []antlr.TerminalNode
	Colon(i int) antlr.TerminalNode

	// IsIpv6partContext differentiates from other interfaces.
	IsIpv6partContext()
}

type Ipv6partContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyIpv6partContext() *Ipv6partContext {
	var p = new(Ipv6partContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_ipv6part
	return p
}

func InitEmptyIpv6partContext(p *Ipv6partContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_ipv6part
}

func (*Ipv6partContext) IsIpv6partContext() {}

func NewIpv6partContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Ipv6partContext {
	var p = new(Ipv6partContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = SuricataRuleParserRULE_ipv6part

	return p
}

func (s *Ipv6partContext) GetParser() antlr.Parser { return s.parser }

func (s *Ipv6partContext) AllIpv6block() []IIpv6blockContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IIpv6blockContext); ok {
			len++
		}
	}

	tst := make([]IIpv6blockContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IIpv6blockContext); ok {
			tst[i] = t.(IIpv6blockContext)
			i++
		}
	}

	return tst
}

func (s *Ipv6partContext) Ipv6block(i int) IIpv6blockContext {
	var t antlr.RuleContext
	j := 0
	for _, ctx := range s.GetChildren() {
		if _, ok := ctx.(IIpv6blockContext); ok {
			if j == i {
				t = ctx.(antlr.RuleContext)
				break
			}
			j++
		}
	}

	if t == nil {
		return nil
	}

	return t.(IIpv6blockContext)
}

func (s *Ipv6partContext) AllColon() []antlr.TerminalNode {
	return s.GetTokens(SuricataRuleParserColon)
}

func (s *Ipv6partContext) Colon(i int) antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserColon, i)
}

func (s *Ipv6partContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Ipv6partContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *SuricataRuleParser) Ipv6part() (localctx IIpv6partContext) {
	this := p
	_ = this

	localctx = NewIpv6partContext(p, p.GetParserRuleContext(), p.GetState())
	p.EnterRule(localctx, 14, SuricataRuleParserRULE_ipv6part)
	var _alt int

	p.EnterOuterAlt(localctx, 1)
	p.SetState(106)
	p.GetErrorHandler().Sync(p)

	if p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 7, p.GetParserRuleContext()) == 1 {
		{
			p.SetState(98)
			p.Ipv6block()
		}
		p.SetState(103)
		p.GetErrorHandler().Sync(p)
		if p.HasError() {
			goto errorExit
		}
		_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 6, p.GetParserRuleContext())
		if p.HasError() {
			goto errorExit
		}
		for _alt != 2 && _alt != antlr.ATNInvalidAltNumber {
			if _alt == 1 {
				{
					p.SetState(99)
					p.Match(SuricataRuleParserColon)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				{
					p.SetState(100)
					p.Ipv6block()
				}

			}
			p.SetState(105)
			p.GetErrorHandler().Sync(p)
			if p.HasError() {
				goto errorExit
			}
			_alt = p.GetInterpreter().AdaptivePredict(p.BaseParser, p.GetTokenStream(), 6, p.GetParserRuleContext())
			if p.HasError() {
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

// IIpv6blockContext is an interface to support dynamic dispatch.
type IIpv6blockContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	HEX() antlr.TerminalNode
	INT() antlr.TerminalNode

	// IsIpv6blockContext differentiates from other interfaces.
	IsIpv6blockContext()
}

type Ipv6blockContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyIpv6blockContext() *Ipv6blockContext {
	var p = new(Ipv6blockContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_ipv6block
	return p
}

func InitEmptyIpv6blockContext(p *Ipv6blockContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_ipv6block
}

func (*Ipv6blockContext) IsIpv6blockContext() {}

func NewIpv6blockContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *Ipv6blockContext {
	var p = new(Ipv6blockContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = SuricataRuleParserRULE_ipv6block

	return p
}

func (s *Ipv6blockContext) GetParser() antlr.Parser { return s.parser }

func (s *Ipv6blockContext) HEX() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserHEX, 0)
}

func (s *Ipv6blockContext) INT() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserINT, 0)
}

func (s *Ipv6blockContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *Ipv6blockContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *SuricataRuleParser) Ipv6block() (localctx IIpv6blockContext) {
	this := p
	_ = this

	localctx = NewIpv6blockContext(p, p.GetParserRuleContext(), p.GetState())
	p.EnterRule(localctx, 16, SuricataRuleParserRULE_ipv6block)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(108)
		_la = p.GetTokenStream().LA(1)

		if !(_la == SuricataRuleParserINT || _la == SuricataRuleParserHEX) {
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

// IPortContext is an interface to support dynamic dispatch.
type IPortContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// GetAnyTok returns the anyTok token.
	GetAnyTok() antlr.Token

	// GetDollar returns the dollar token.
	GetDollar() antlr.Token

	// GetEnv returns the env token.
	GetEnv() antlr.Token

	// GetP1 returns the p1 token.
	GetP1() antlr.Token

	// GetColon returns the colon token.
	GetColon() antlr.Token

	// GetP2 returns the p2 token.
	GetP2() antlr.Token

	// GetNeg returns the neg token.
	GetNeg() antlr.Token

	// SetAnyTok sets the anyTok token.
	SetAnyTok(antlr.Token)

	// SetDollar sets the dollar token.
	SetDollar(antlr.Token)

	// SetEnv sets the env token.
	SetEnv(antlr.Token)

	// SetP1 sets the p1 token.
	SetP1(antlr.Token)

	// SetColon sets the colon token.
	SetColon(antlr.Token)

	// SetP2 sets the p2 token.
	SetP2(antlr.Token)

	// SetNeg sets the neg token.
	SetNeg(antlr.Token)

	// Get_port returns the _port rule contexts.
	Get_port() IPortContext

	// GetSub returns the sub rule contexts.
	GetSub() IPortContext

	// Set_port sets the _port rule contexts.
	Set_port(IPortContext)

	// SetSub sets the sub rule contexts.
	SetSub(IPortContext)

	// GetItems returns the items rule context list.
	GetItems() []IPortContext

	// SetItems sets the items rule context list.
	SetItems([]IPortContext)

	// Getter signatures
	Any() antlr.TerminalNode
	Dollar() antlr.TerminalNode
	ID() antlr.TerminalNode
	AllINT() []antlr.TerminalNode
	INT(i int) antlr.TerminalNode
	Colon() antlr.TerminalNode
	LBracket() antlr.TerminalNode
	RBracket() antlr.TerminalNode
	AllPort() []IPortContext
	Port(i int) IPortContext
	AllComma() []antlr.TerminalNode
	Comma(i int) antlr.TerminalNode
	Negative() antlr.TerminalNode

	// IsPortContext differentiates from other interfaces.
	IsPortContext()
}

type PortContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
	anyTok antlr.Token
	dollar antlr.Token
	env    antlr.Token
	p1     antlr.Token
	colon  antlr.Token
	p2     antlr.Token
	_port  IPortContext
	items  []IPortContext
	neg    antlr.Token
	sub    IPortContext
}

func NewEmptyPortContext() *PortContext {
	var p = new(PortContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_port
	return p
}

func InitEmptyPortContext(p *PortContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_port
}

func (*PortContext) IsPortContext() {}

func NewPortContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *PortContext {
	var p = new(PortContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = SuricataRuleParserRULE_port

	return p
}

func (s *PortContext) GetParser() antlr.Parser { return s.parser }

func (s *PortContext) GetAnyTok() antlr.Token { return s.anyTok }

func (s *PortContext) GetDollar() antlr.Token { return s.dollar }

func (s *PortContext) GetEnv() antlr.Token { return s.env }

func (s *PortContext) GetP1() antlr.Token { return s.p1 }

func (s *PortContext) GetColon() antlr.Token { return s.colon }

func (s *PortContext) GetP2() antlr.Token { return s.p2 }

func (s *PortContext) GetNeg() antlr.Token { return s.neg }

func (s *PortContext) SetAnyTok(v antlr.Token) { s.anyTok = v }

func (s *PortContext) SetDollar(v antlr.Token) { s.dollar = v }

func (s *PortContext) SetEnv(v antlr.Token) { s.env = v }

func (s *PortContext) SetP1(v antlr.Token) { s.p1 = v }

func (s *PortContext) SetColon(v antlr.Token) { s.colon = v }

func (s *PortContext) SetP2(v antlr.Token) { s.p2 = v }

func (s *PortContext) SetNeg(v antlr.Token) { s.neg = v }

func (s *PortContext) Get_port() IPortContext { return s._port }

func (s *PortContext) GetSub() IPortContext { return s.sub }

func (s *PortContext) Set_port(v IPortContext) { s._port = v }

func (s *PortContext) SetSub(v IPortContext) { s.sub = v }

func (s *PortContext) GetItems() []IPortContext { return s.items }

func (s *PortContext) SetItems(v []IPortContext) { s.items = v }

func (s *PortContext) Any() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserAny, 0)
}

func (s *PortContext) Dollar() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserDollar, 0)
}

func (s *PortContext) ID() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserID, 0)
}

func (s *PortContext) AllINT() []antlr.TerminalNode {
	return s.GetTokens(SuricataRuleParserINT)
}

func (s *PortContext) INT(i int) antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserINT, i)
}

func (s *PortContext) Colon() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserColon, 0)
}

func (s *PortContext) LBracket() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserLBracket, 0)
}

func (s *PortContext) RBracket() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserRBracket, 0)
}

func (s *PortContext) AllPort() []IPortContext {
	children := s.GetChildren()
	len := 0
	for _, ctx := range children {
		if _, ok := ctx.(IPortContext); ok {
			len++
		}
	}

	tst := make([]IPortContext, len)
	i := 0
	for _, ctx := range children {
		if t, ok := ctx.(IPortContext); ok {
			tst[i] = t.(IPortContext)
			i++
		}
	}

	return tst
}

func (s *PortContext) Port(i int) IPortContext {
	var t antlr.RuleContext
	j := 0
	for _, ctx := range s.GetChildren() {
		if _, ok := ctx.(IPortContext); ok {
			if j == i {
				t = ctx.(antlr.RuleContext)
				break
			}
			j++
		}
	}

	if t == nil {
		return nil
	}

	return t.(IPortContext)
}

func (s *PortContext) AllComma() []antlr.TerminalNode {
	return s.GetTokens(SuricataRuleParserComma)
}

func (s *PortContext) Comma(i int) antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserComma, i)
}

func (s *PortContext) Negative() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserNegative, 0)
}

func (s *PortContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *PortContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *SuricataRuleParser) Port() (localctx IPortContext) {
	this := p
	_ = this

	localctx = NewPortContext(p, p.GetParserRuleContext(), p.GetState())
	p.EnterRule(localctx, 18, SuricataRuleParserRULE_port)
	var _la int

	p.SetState(135)
	p.GetErrorHandler().Sync(p)
	if p.HasError() {
		goto errorExit
	}

	switch p.GetTokenStream().LA(1) {
	case SuricataRuleParserAny:
		p.EnterOuterAlt(localctx, 1)
		{
			p.SetState(110)

			var _m = p.Match(SuricataRuleParserAny)

			localctx.(*PortContext).anyTok = _m
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case SuricataRuleParserDollar:
		p.EnterOuterAlt(localctx, 2)
		{
			p.SetState(111)

			var _m = p.Match(SuricataRuleParserDollar)

			localctx.(*PortContext).dollar = _m
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(112)

			var _m = p.Match(SuricataRuleParserID)

			localctx.(*PortContext).env = _m
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case SuricataRuleParserINT:
		p.EnterOuterAlt(localctx, 3)
		{
			p.SetState(113)

			var _m = p.Match(SuricataRuleParserINT)

			localctx.(*PortContext).p1 = _m
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(118)
		p.GetErrorHandler().Sync(p)
		if p.HasError() {
			goto errorExit
		}
		_la = p.GetTokenStream().LA(1)

		if _la == SuricataRuleParserColon {
			{
				p.SetState(114)

				var _m = p.Match(SuricataRuleParserColon)

				localctx.(*PortContext).colon = _m
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(116)
			p.GetErrorHandler().Sync(p)
			if p.HasError() {
				goto errorExit
			}
			_la = p.GetTokenStream().LA(1)

			if _la == SuricataRuleParserINT {
				{
					p.SetState(115)

					var _m = p.Match(SuricataRuleParserINT)

					localctx.(*PortContext).p2 = _m
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			}

		}

	case SuricataRuleParserColon:
		p.EnterOuterAlt(localctx, 4)
		{
			p.SetState(120)

			var _m = p.Match(SuricataRuleParserColon)

			localctx.(*PortContext).colon = _m
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(121)

			var _m = p.Match(SuricataRuleParserINT)

			localctx.(*PortContext).p2 = _m
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case SuricataRuleParserLBracket:
		p.EnterOuterAlt(localctx, 5)
		{
			p.SetState(122)
			p.Match(SuricataRuleParserLBracket)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(123)

			var _x = p.Port()

			localctx.(*PortContext)._port = _x
		}
		localctx.(*PortContext).items = append(localctx.(*PortContext).items, localctx.(*PortContext)._port)
		p.SetState(128)
		p.GetErrorHandler().Sync(p)
		if p.HasError() {
			goto errorExit
		}
		_la = p.GetTokenStream().LA(1)

		for _la == SuricataRuleParserComma {
			{
				p.SetState(124)
				p.Match(SuricataRuleParserComma)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			{
				p.SetState(125)

				var _x = p.Port()

				localctx.(*PortContext)._port = _x
			}
			localctx.(*PortContext).items = append(localctx.(*PortContext).items, localctx.(*PortContext)._port)

			p.SetState(130)
			p.GetErrorHandler().Sync(p)
			if p.HasError() {
				goto errorExit
			}
			_la = p.GetTokenStream().LA(1)
		}
		{
			p.SetState(131)
			p.Match(SuricataRuleParserRBracket)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}

	case SuricataRuleParserNegative:
		p.EnterOuterAlt(localctx, 6)
		{
			p.SetState(133)

			var _m = p.Match(SuricataRuleParserNegative)

			localctx.(*PortContext).neg = _m
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		{
			p.SetState(134)

			var _x = p.Port()

			localctx.(*PortContext).sub = _x
		}

	default:
		p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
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

// IParamsContext is an interface to support dynamic dispatch.
type IParamsContext interface {
	antlr.ParserRuleContext

	// GetParser returns the parser.
	GetParser() antlr.Parser

	// Getter signatures
	ParamStart() antlr.TerminalNode
	AllParamCommonString() []antlr.TerminalNode
	ParamCommonString(i int) antlr.TerminalNode
	ParamEnd() antlr.TerminalNode
	AllParamColon() []antlr.TerminalNode
	ParamColon(i int) antlr.TerminalNode
	AllParamSep() []antlr.TerminalNode
	ParamSep(i int) antlr.TerminalNode
	AllQuotedString() []antlr.TerminalNode
	QuotedString(i int) antlr.TerminalNode
	AllNonQuotedString() []antlr.TerminalNode
	NonQuotedString(i int) antlr.TerminalNode

	// IsParamsContext differentiates from other interfaces.
	IsParamsContext()
}

type ParamsContext struct {
	antlr.BaseParserRuleContext
	parser antlr.Parser
}

func NewEmptyParamsContext() *ParamsContext {
	var p = new(ParamsContext)
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_params
	return p
}

func InitEmptyParamsContext(p *ParamsContext) {
	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, nil, -1)
	p.RuleIndex = SuricataRuleParserRULE_params
}

func (*ParamsContext) IsParamsContext() {}

func NewParamsContext(parser antlr.Parser, parent antlr.ParserRuleContext, invokingState int) *ParamsContext {
	var p = new(ParamsContext)

	antlr.InitBaseParserRuleContext(&p.BaseParserRuleContext, parent, invokingState)

	p.parser = parser
	p.RuleIndex = SuricataRuleParserRULE_params

	return p
}

func (s *ParamsContext) GetParser() antlr.Parser { return s.parser }

func (s *ParamsContext) ParamStart() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserParamStart, 0)
}

func (s *ParamsContext) AllParamCommonString() []antlr.TerminalNode {
	return s.GetTokens(SuricataRuleParserParamCommonString)
}

func (s *ParamsContext) ParamCommonString(i int) antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserParamCommonString, i)
}

func (s *ParamsContext) ParamEnd() antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserParamEnd, 0)
}

func (s *ParamsContext) AllParamColon() []antlr.TerminalNode {
	return s.GetTokens(SuricataRuleParserParamColon)
}

func (s *ParamsContext) ParamColon(i int) antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserParamColon, i)
}

func (s *ParamsContext) AllParamSep() []antlr.TerminalNode {
	return s.GetTokens(SuricataRuleParserParamSep)
}

func (s *ParamsContext) ParamSep(i int) antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserParamSep, i)
}

func (s *ParamsContext) AllQuotedString() []antlr.TerminalNode {
	return s.GetTokens(SuricataRuleParserQuotedString)
}

func (s *ParamsContext) QuotedString(i int) antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserQuotedString, i)
}

func (s *ParamsContext) AllNonQuotedString() []antlr.TerminalNode {
	return s.GetTokens(SuricataRuleParserNonQuotedString)
}

func (s *ParamsContext) NonQuotedString(i int) antlr.TerminalNode {
	return s.GetToken(SuricataRuleParserNonQuotedString, i)
}

func (s *ParamsContext) GetRuleContext() antlr.RuleContext {
	return s
}

func (s *ParamsContext) ToStringTree(ruleNames []string, recog antlr.Recognizer) string {
	return antlr.TreesStringTree(s, ruleNames, recog)
}

func (p *SuricataRuleParser) Params() (localctx IParamsContext) {
	this := p
	_ = this

	localctx = NewParamsContext(p, p.GetParserRuleContext(), p.GetState())
	p.EnterRule(localctx, 20, SuricataRuleParserRULE_params)
	var _la int

	p.EnterOuterAlt(localctx, 1)
	{
		p.SetState(137)
		p.Match(SuricataRuleParserParamStart)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	{
		p.SetState(138)
		p.Match(SuricataRuleParserParamCommonString)
		if p.HasError() {
			// Recognition error - abort rule
			goto errorExit
		}
	}
	p.SetState(147)
	p.GetErrorHandler().Sync(p)
	if p.HasError() {
		goto errorExit
	}
	_la = p.GetTokenStream().LA(1)

	if _la == SuricataRuleParserParamColon {
		{
			p.SetState(139)
			p.Match(SuricataRuleParserParamColon)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(145)
		p.GetErrorHandler().Sync(p)
		if p.HasError() {
			goto errorExit
		}

		switch p.GetTokenStream().LA(1) {
		case SuricataRuleParserQuotedString:
			{
				p.SetState(140)
				p.Match(SuricataRuleParserQuotedString)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}

		case SuricataRuleParserNonQuotedString:
			{
				p.SetState(141)
				p.Match(SuricataRuleParserNonQuotedString)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(143)
			p.GetErrorHandler().Sync(p)
			if p.HasError() {
				goto errorExit
			}
			_la = p.GetTokenStream().LA(1)

			if _la == SuricataRuleParserQuotedString {
				{
					p.SetState(142)
					p.Match(SuricataRuleParserQuotedString)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}

			}

		default:
			p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
			goto errorExit
		}

	}
	p.SetState(165)
	p.GetErrorHandler().Sync(p)
	if p.HasError() {
		goto errorExit
	}
	_la = p.GetTokenStream().LA(1)

	for _la == SuricataRuleParserParamSep {
		{
			p.SetState(149)
			p.Match(SuricataRuleParserParamSep)
			if p.HasError() {
				// Recognition error - abort rule
				goto errorExit
			}
		}
		p.SetState(161)
		p.GetErrorHandler().Sync(p)
		if p.HasError() {
			goto errorExit
		}
		_la = p.GetTokenStream().LA(1)

		if _la == SuricataRuleParserParamCommonString {
			{
				p.SetState(150)
				p.Match(SuricataRuleParserParamCommonString)
				if p.HasError() {
					// Recognition error - abort rule
					goto errorExit
				}
			}
			p.SetState(159)
			p.GetErrorHandler().Sync(p)
			if p.HasError() {
				goto errorExit
			}
			_la = p.GetTokenStream().LA(1)

			if _la == SuricataRuleParserParamColon {
				{
					p.SetState(151)
					p.Match(SuricataRuleParserParamColon)
					if p.HasError() {
						// Recognition error - abort rule
						goto errorExit
					}
				}
				p.SetState(157)
				p.GetErrorHandler().Sync(p)
				if p.HasError() {
					goto errorExit
				}

				switch p.GetTokenStream().LA(1) {
				case SuricataRuleParserQuotedString:
					{
						p.SetState(152)
						p.Match(SuricataRuleParserQuotedString)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}

				case SuricataRuleParserNonQuotedString:
					{
						p.SetState(153)
						p.Match(SuricataRuleParserNonQuotedString)
						if p.HasError() {
							// Recognition error - abort rule
							goto errorExit
						}
					}
					p.SetState(155)
					p.GetErrorHandler().Sync(p)
					if p.HasError() {
						goto errorExit
					}
					_la = p.GetTokenStream().LA(1)

					if _la == SuricataRuleParserQuotedString {
						{
							p.SetState(154)
							p.Match(SuricataRuleParserQuotedString)
							if p.HasError() {
								// Recognition error - abort rule
								goto errorExit
							}
						}

					}

				default:
					p.SetError(antlr.NewNoViableAltException(p, nil, nil, nil, nil, nil))
					goto errorExit
				}

			}

		}

		p.SetState(167)
		p.GetErrorHandler().Sync(p)
		if p.HasError() {
			goto errorExit
		}
		_la = p.GetTokenStream().LA(1)
	}
	{
		p.SetState(168)
		p.Match(SuricataRuleParserParamEnd)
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
