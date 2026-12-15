package bash2ssa

import (
	"github.com/yaklang/yaklang/common/yak/ssa"
	"mvdan.cc/sh/v3/syntax"
)

// A word like ${prefix}_count where prefix was bound to a positional
// argument denotes a different variable at different calls. Use a private
// capture for the symbolic name so we don't clone the body or change $@.
type arithmeticBinding struct {
	arg                  int64
	prefix, suffix, slot string
	bound                bool
	locals               map[string]bool
}

func arithmeticText(v ssa.Value) (string, bool) {
	if c, ok := ssa.ReachingConstant(v); ok {
		if text, ok := c.GetRawValue().(string); ok {
			return text, true
		}
		return c.FormatInt()
	}
	return "", false
}

func (ab *astBuilder) captureArithmetic(value ssa.Value, prefix, suffix string) string {
	p, ok := ssa.ToParameterMember(value)
	if !ok || ab.arithmeticParent == nil || p.GetFunc() != ab.Function || p.MemberCallKind != ssa.ParameterMemberCall || p.MemberCallObjectIndex != 0 {
		return ""
	}
	key, ok := p.GetValueById(p.MemberCallKey)
	if !ok {
		return ""
	}
	c, ok := ssa.ToConstInst(key)
	if !ok {
		return ""
	}
	arg, ok := c.Int64()
	if !ok || arg < 0 {
		return ""
	}
	for _, b := range ab.arithmeticNames[ab.Function] {
		if b.arg == arg && b.prefix == prefix && b.suffix == suffix {
			return b.slot
		}
	}
	// A previously built forward call cannot have bound this slot.
	if len(ab.Function.GetUsers()) != 0 {
		ab.unresolvedArithmetic()
	}
	parent := ab.arithmeticParent
	name := parent.slot("arithmetic", parent.EmitUndefined("arithmetic"))
	ab.arithmeticNames[ab.Function] = append(ab.arithmeticNames[ab.Function], &arithmeticBinding{arg: arg, prefix: prefix, suffix: suffix, slot: name, locals: ab.arithmeticLocals})
	return name
}

type arithmeticAlias struct {
	slot, target string
	before       int64
}

func (ab *astBuilder) bindArithmetic(fn *ssa.Function, fields []ssa.Value, spread bool) []arithmeticAlias {
	if len(ab.arithmeticNames[fn]) == 0 {
		return nil
	}
	var aliases []arithmeticAlias
	seen := make(map[string]bool)
	for _, b := range ab.arithmeticNames[fn] {
		text, known := "", !spread
		if known && b.arg < int64(len(fields)) {
			text, known = arithmeticText(fields[b.arg])
		}
		target := b.prefix + text + b.suffix
		// Different symbolic names can alias the same actual variable.
		// Do not report a complete expansion when the callee needs a
		// shared slot or a local binding instead.
		if !known || !syntax.ValidName(target) || b.locals[target] || seen[ab.referenceTarget(target)] || fn == ab.Function {
			ab.unresolvedArithmetic()
			ab.put(b.slot, ab.EmitUndefined("arithmetic"))
			continue
		}
		target = ab.referenceTarget(target)
		seen[target] = true
		value := ab.readOrCreate(target)
		ab.put(b.slot, value)
		aliases = append(aliases, arithmeticAlias{b.slot, target, value.GetId()})
		b.bound = true
	}
	return aliases
}
