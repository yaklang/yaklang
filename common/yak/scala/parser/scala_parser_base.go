package scalaparser

import (
	"github.com/yaklang/antlr/v4"
	"strings"
)

// ScalaParserBase is ported from grammars-v4 scala/scala3/Java/Scala3ParserBase.java.
type ScalaParserBase struct {
	*antlr.BaseParser
	future   bool
	features map[antlr.Tree]map[string]bool
}

func (p *ScalaParserBase) migration30() bool {
	// Accept migration syntax until this unit opts into future syntax.
	return !p.future
}

// Only enable opt-in syntax after an import in the enclosing statement
// list. In particular, "erased" by itself is an ordinary identifier.
// Using parsed imports avoids matching comments, strings or later imports.
func (p *ScalaParserBase) importFeatures(ctx IImportDeclContext) {
	if ctx.GetParent() == nil {
		return
	}
	scope := ctx.GetParent().GetParent()
	for _, expr := range ctx.AllImportExpr() {
		path := strings.TrimPrefix(expr.GetText(), "_root_.")
		path = strings.TrimPrefix(path, "scala.")
		if names, ok := strings.CutPrefix(path, "language."); ok {
			for _, name := range strings.Split(strings.Trim(names, "{}"), ",") {
				if name != "future" && name != "`future`" {
					continue
				}
				if _, top := scope.(ITopStatsContext); !top || p.future {
					p.NotifyErrorListeners("source version must be imported once at top level", expr.GetStart(), nil)
					continue
				}
				p.future = true
			}
		}
		tail, ok := strings.CutPrefix(path, "language.experimental.")
		if !ok {
			continue
		}
		for _, key := range strings.Split(strings.Trim(tail, "{}"), ",") {
			switch key {
			case "erasedDefinitions", "captureChecking", "*", "_":
				if p.features == nil {
					p.features = make(map[antlr.Tree]map[string]bool)
				}
				if p.features[scope] == nil {
					p.features[scope] = make(map[string]bool)
				}
				p.features[scope][key] = true
			}
		}
	}
}

func (p *ScalaParserBase) experimental(key string) bool {
	if len(p.features) == 0 {
		return false
	}
	for ctx := antlr.Tree(p.GetParserRuleContext()); ctx != nil; ctx = ctx.GetParent() {
		if visible := p.features[ctx]; visible != nil && (visible[key] || visible["*"] || visible["_"]) {
			return true
		}
	}
	return false
}
