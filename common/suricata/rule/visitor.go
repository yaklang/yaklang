package rule

import (
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/suricata/config"
)

type RuleSyntaxVisitor struct {
	CompileRaw string
	ChunkASCII bool
	Input      *antlr.InputStream
	OrigLines  map[int]string
	Errors     []error
	Rules      []*Rule
	// 设置环境变量规则
	Config *config.Config

	// Per-parse caches for immutable header AddressRule / PortRule AST nodes.
	// Scoped to a single RuleSyntaxVisitor so distinct Parse(..., envs...) calls
	// remain isolated.
	addrCache map[string]*AddressRule
	portCache map[string]*PortRule
}

func (v *RuleSyntaxVisitor) tokenSpan(tok antlr.Token) string {
	if tok == nil {
		return ""
	}
	if v != nil && v.ChunkASCII {
		s, e := tok.GetStart(), tok.GetStop()
		if s >= 0 && e >= s && e < len(v.CompileRaw) {
			return v.CompileRaw[s : e+1]
		}
	}
	return tok.GetText()
}

func (v *RuleSyntaxVisitor) tokText(node antlr.TerminalNode) string {
	if node == nil {
		return ""
	}
	if v != nil && v.ChunkASCII {
		return v.tokenSpan(node.GetSymbol())
	}
	return node.GetText()
}

func hasASCIISpace(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' {
			return true
		}
	}
	return false
}

func (v *RuleSyntaxVisitor) ctxTextNoWS(ctx antlr.ParserRuleContext) string {
	if ctx == nil {
		return ""
	}
	if v != nil && v.ChunkASCII {
		startTok, stopTok := ctx.GetStart(), ctx.GetStop()
		if startTok != nil && stopTok != nil {
			s, e := startTok.GetStart(), stopTok.GetStop()
			if s >= 0 && e >= s && e < len(v.CompileRaw) {
				span := v.CompileRaw[s : e+1]
				if !hasASCIISpace(span) {
					return span
				}
			}
		}
	}
	return ctx.GetText()
}
