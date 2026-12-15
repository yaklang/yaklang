package rust2ssa

import (
	"strings"

	rustparser "github.com/yaklang/yaklang/common/yak/rust/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Evaluate the scrutinee once, then project only the positions bound
// by the pattern. Wildcards still consume one position.
func (b *singleFileBuilder) bindPattern(raw rustparser.IPatternNoTopAltContext, value ssa.Value) {
	if value == nil || raw == nil || raw.PatternWithoutRange() == nil {
		return
	}
	pattern := raw.PatternWithoutRange()
	if name := rustPatternNoTopAltName(raw); name != "" && name != "None" {
		b.AssignVariable(b.CreateLocalVariable(name), value)
		return
	}
	if group := pattern.GroupedPattern(); group != nil {
		b.bindPattern(onlyPattern(group.Pattern()), value)
		return
	}
	if fields := pattern.StructPattern(); fields != nil && fields.StructPatternElements() != nil {
		if ids := fields.StructPatternElements().StructPatternFields(); ids != nil {
			for _, field := range ids.AllStructPatternField() {
				var key ssa.Value
				if field.TupleIndex() != nil {
					key = b.tupleIndex(field.TupleIndex())
				} else if field.Identifier() != nil {
					key = b.EmitConstInst(field.Identifier().GetText())
				} else {
					continue
				}
				val := b.ReadMemberCallValue(value, key)
				if field.Pattern() != nil {
					b.bindPattern(onlyPattern(field.Pattern()), val)
				} else if field.Identifier() != nil && val != nil {
					b.AssignVariable(b.CreateLocalVariable(field.Identifier().GetText()), val)
				}
			}
		}
		return
	}
	var items []rustparser.IPatternContext
	if tuple := pattern.TuplePattern(); tuple != nil && tuple.TuplePatternItems() != nil {
		items = tuple.TuplePatternItems().AllPattern()
	} else if slice := pattern.SlicePattern(); slice != nil && slice.SlicePatternItems() != nil {
		items = slice.SlicePatternItems().AllPattern()
	} else if tuple := pattern.TupleStructPattern(); tuple != nil && tuple.TupleStructItems() != nil {
		items = tuple.TupleStructItems().AllPattern()
		if len(items) == 1 {
			if name, item := b.variant(value); name != "" && name == variantName(raw) && item != nil {
				b.bindPattern(onlyPattern(items[0]), item)
				return
			}
		}
	}
	index := 0
	for i, p := range items {
		sub := onlyPattern(p)
		if sub != nil && sub.PatternWithoutRange() != nil {
			part := sub.PatternWithoutRange()
			if part.RestPattern() != nil {
				size, known := b.indexed.Length(value)
				if !known || size < len(items)-1 {
					return
				}
				index = size - (len(items) - i - 1)
				continue
			}
			if part.WildcardPattern() == nil {
				b.bindPattern(sub, b.ReadMemberCallValue(value, b.EmitConstInst(int64(index))))
			}
		}
		index++
	}
}

func variantName(raw rustparser.IPatternNoTopAltContext) string {
	if raw == nil || raw.PatternWithoutRange() == nil {
		return ""
	}
	if tuple := raw.PatternWithoutRange().TupleStructPattern(); tuple != nil && tuple.PathInExpression() != nil {
		name := tuple.PathInExpression().GetText()
		if i := strings.LastIndex(name, "::"); i >= 0 {
			return name[i+2:]
		}
		return name
	}
	if rustPatternNoTopAltName(raw) == "None" {
		return "None"
	}
	return ""
}

func (b *singleFileBuilder) variant(value ssa.Value) (string, ssa.Value) {
	if value == nil {
		return "", nil
	}
	if value.GetOpcode() == ssa.SSAOpcodeUndefined && value.GetName() == "None" && !value.IsMember() {
		return "None", nil
	}
	call, ok := ssa.ToCall(value)
	if !ok || len(call.Args) != 1 {
		return "", nil
	}
	callee, ok := call.GetValueById(call.Method)
	if !ok || callee == nil || callee.IsMember() || callee.GetOpcode() != ssa.SSAOpcodeUndefined {
		return "", nil
	}
	name := callee.GetName()
	if b.module != nil && b.module.tupleStructs[name] {
		return "", nil
	}
	switch name {
	case "Some", "Ok", "Err":
		item, _ := call.GetValueById(call.Args[0])
		return name, item
	}
	return "", nil
}

func (b *singleFileBuilder) variantMatch(raw rustparser.IPatternNoTopAltContext, value ssa.Value) (bool, bool) {
	want := variantName(raw)
	if want == "" {
		return false, false
	}
	have, payload := b.variant(value)
	if have == "" {
		return false, false
	}
	if want != have {
		return false, (want == "Some" && have == "None" || want == "None" && have == "Some" || want == "Ok" && have == "Err" || want == "Err" && have == "Ok")
	}
	if want == "None" {
		return true, true
	}
	tuple := raw.PatternWithoutRange().TupleStructPattern()
	if tuple == nil || tuple.TupleStructItems() == nil || len(tuple.TupleStructItems().AllPattern()) != 1 {
		return false, false
	}
	sub := onlyPattern(tuple.TupleStructItems().Pattern(0))
	if sub == nil || sub.PatternWithoutRange() == nil {
		return false, false
	}
	if variantName(sub) != "" {
		return b.variantMatch(sub, payload)
	}
	return true, irrefutable(sub)
}

func irrefutable(raw rustparser.IPatternNoTopAltContext) bool {
	if raw == nil || raw.PatternWithoutRange() == nil {
		return false
	}
	p := raw.PatternWithoutRange()
	if p.WildcardPattern() != nil || p.RestPattern() != nil {
		return true
	}
	if name := rustPatternNoTopAltName(raw); name != "" && name != "None" {
		return p.IdentifierPattern().Pattern() == nil
	}
	if tuple := p.TuplePattern(); tuple != nil {
		if items := tuple.TuplePatternItems(); items != nil {
			for _, part := range items.AllPattern() {
				if !irrefutable(onlyPattern(part)) {
					return false
				}
			}
		}
		return true
	}
	return false
}

func (b *singleFileBuilder) unwrap(receiver ssa.Value, method string, args []ssa.Value) ssa.Value {
	switch method {
	case "unwrap", "unwrap_err":
		if len(args) != 0 {
			return nil
		}
	case "unwrap_or":
		if len(args) != 1 {
			return nil
		}
	default:
		return nil
	}
	kind, item := b.variant(receiver)
	if kind == "Err" && method == "unwrap_err" {
		return item
	}
	if method != "unwrap_err" && (kind == "Ok" || kind == "Some") {
		return item
	}
	if method == "unwrap_or" && (kind == "None" || kind == "Err") {
		return args[0]
	}
	return nil
}
