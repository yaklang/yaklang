package rule

import (
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/suricata/config"
)

type RuleSyntaxVisitor struct {
	CompileRaw string
	ChunkASCII bool
	CharStream antlr.CharStream
	Tokens     []antlr.Token
	OrigLines  map[int]string
	Errors     []error
	Rules      []*Rule
	// 设置环境变量规则
	Config *config.Config

	// Per-parse caches for immutable header AddressRule / PortRule AST nodes.
	// Scoped to a single RuleSyntaxVisitor so distinct Parse(..., envs...) calls
	// remain isolated.
	addrCache   map[string]*AddressRule
	portCache   map[string]*PortRule
	contentSlab []ContentRule
}

func (v *RuleSyntaxVisitor) ensureContentSlab(capHint int) {
	if v == nil || v.contentSlab != nil {
		return
	}
	if capHint < 4 {
		capHint = 4
	} else if capHint > 512 {
		capHint = 512
	}
	v.contentSlab = make([]ContentRule, 0, capHint)
}

func (v *RuleSyntaxVisitor) reclaimContentRule(cr *ContentRule) {
	if v == nil || cr == nil || len(v.contentSlab) == 0 {
		return
	}
	if &v.contentSlab[len(v.contentSlab)-1] == cr {
		*cr = ContentRule{}
		v.contentSlab = v.contentSlab[:len(v.contentSlab)-1]
	}
}

func (v *RuleSyntaxVisitor) allocContentRule() *ContentRule {
	if v == nil {
		return new(ContentRule)
	}
	if len(v.contentSlab) == cap(v.contentSlab) {
		nextCap := cap(v.contentSlab) * 2
		if nextCap < 4 {
			nextCap = 4
		} else if nextCap > 512 {
			nextCap = 512
		}
		v.contentSlab = make([]ContentRule, 0, nextCap)
	}
	idx := len(v.contentSlab)
	v.contentSlab = v.contentSlab[:idx+1]
	return &v.contentSlab[idx]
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
