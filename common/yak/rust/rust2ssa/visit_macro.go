package rust2ssa

import (
	"strings"

	rustparser "github.com/yaklang/yaklang/common/yak/rust/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A macro has its own namespace. Preserve its matchers and token trees for
// inspection without treating the transcriber as executed code.
func (b *singleFileBuilder) visitMacroItem(item rustparser.IMacroItemContext) {
	if call := item.MacroInvocationSemi(); call != nil {
		b.visitMacroStatement(call)
		return
	}
	def := item.MacroRulesDefinition()
	if def == nil || def.Identifier() == nil || def.MacroRulesDef() == nil {
		return
	}
	rules := def.MacroRulesDef().MacroRules()
	if rules == nil {
		return
	}
	name := def.Identifier().GetText() + "!"
	table := b.EmitEmptyContainer()
	b.AssignVariable(b.CreateVariable(name), table)
	for index, rule := range rules.AllMacroRule() {
		if b.IsStop() {
			return
		}
		if rule.MacroMatcher() == nil || rule.MacroTranscriber() == nil {
			continue
		}
		restore := b.SetRange(rule)
		arm := b.EmitEmptyContainer()
		b.AssignVariable(b.CreateMemberCallVariable(table, b.EmitConstInst(index)), arm)
		b.AssignVariable(b.CreateMemberCallVariable(arm, b.EmitConstInst("matcher")), b.EmitConstInst(rule.MacroMatcher().GetText()))
		b.AssignVariable(b.CreateMemberCallVariable(arm, b.EmitConstInst("transcriber")), b.EmitConstInst(rule.MacroTranscriber().GetText()))
		restore()
	}
}

func (b *singleFileBuilder) visitMacroStatement(call rustparser.IMacroInvocationSemiContext) {
	if call == nil {
		return
	}
	restore := b.SetRange(call)
	defer restore()
	b.emitMacroCall(call.SimplePath(), call.AllTokenTree())
}

func (b *singleFileBuilder) visitMacro(call rustparser.IMacroInvocationContext) ssa.Value {
	if call == nil || call.DelimTokenTree() == nil {
		return nil
	}
	return b.emitMacroCall(call.SimplePath(), call.DelimTokenTree().AllTokenTree())
}

// Split only top-level commas. Simple arguments are ordinary value uses.
// Other token trees stay opaque. Expansion, repetition and hygiene require a
// Rust macro expander and cannot be inferred from the invocation alone.
func (b *singleFileBuilder) emitMacroCall(path rustparser.ISimplePathContext, trees []rustparser.ITokenTreeContext) ssa.Value {
	if path == nil {
		return nil
	}
	name := path.GetText() + "!"
	target := b.ReadValue(name)
	if target == nil {
		target = b.EmitUndefined(name)
	}
	var args []ssa.Value
	var text strings.Builder
	var single rustparser.ITokenTreeTokenContext
	flush := func() {
		if text.Len() == 0 {
			return
		}
		var arg ssa.Value
		if single != nil {
			restore := b.SetRange(single)
			defer restore()
			if literal := single.MacroLiteralToken(); literal != nil {
				arg = b.visitLiteral(literal.LiteralExpression())
			} else if ident := single.MacroIdentifierLikeToken(); ident != nil && (ident.Identifier() != nil || ident.GetText() == "self") {
				arg = b.ReadValue(ident.GetText())
			}
		}
		if arg == nil {
			arg = b.EmitConstInst(text.String())
		}
		args = append(args, arg)
		single = nil
		text.Reset()
	}
	for _, tree := range trees {
		if nested := tree.DelimTokenTree(); nested != nil {
			single = nil
			text.WriteString(nested.GetText())
			continue
		}
		for _, tok := range tree.AllTokenTreeToken() {
			if punct := tok.MacroPunctuationToken(); punct != nil && punct.COMMA() != nil {
				flush()
				continue
			}
			if text.Len() == 0 {
				single = tok
			} else {
				single = nil
			}
			text.WriteString(tok.GetText())
		}
	}
	flush()
	return b.EmitCall(b.NewCall(target, args))
}
