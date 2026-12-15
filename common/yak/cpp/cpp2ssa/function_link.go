package cpp2ssa

import (
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Prototypes and definitions share one instruction even if the first call
// was emitted in a different translation unit. Keep static and unnamed-
// namespace functions in the per-file table.
type functionKey struct {
	program      *ssa.Program
	name, params string
	variadic     bool
}

// Parameter names and top-level cv qualifiers are not part of a function
// signature. Preserve qualifiers on the referent of a pointer or reference.
func parameterSignature(params []paramInfo) string {
	var sig strings.Builder
	for _, p := range params {
		if p.source != nil {
			if spec := p.source.DeclSpecifierSeq(); spec != nil {
				simple := p.source.AbstractDeclarator() == nil && (p.source.Declarator() == nil || p.source.Declarator().GetText() == p.name)
				for _, tok := range spec.AllDeclSpecifier() {
					part := tok.GetText()
					if simple && (part == "const" || part == "volatile") {
						continue
					}
					sig.WriteString(part)
				}
			}
			sig.WriteByte(':')
			if decl := p.source.Declarator(); decl != nil {
				sig.WriteString(strings.TrimSuffix(decl.GetText(), p.name))
			} else if abs := p.source.AbstractDeclarator(); abs != nil {
				sig.WriteString(abs.GetText())
			}
		}
		sig.WriteByte(0)
	}
	return sig.String()
}

func (b *singleFileBuilder) freeFunction(d declaratorInfo, name string, defining bool) *ssa.Function {
	key := functionKey{program: b.GetProgram(), name: name, params: parameterSignature(d.params), variadic: d.variadic}
	var symbols map[functionKey]*ssa.Function
	local := d.isStatic || b.unnamed > 0 || b.internal[key] != nil
	if local || b.project == nil {
		if b.internal == nil {
			b.internal = make(map[functionKey]*ssa.Function)
		}
		symbols = b.internal
	} else {
		b.project.mu.Lock()
		defer b.project.mu.Unlock()
		if b.project.functions == nil {
			b.project.functions = make(map[functionKey]*ssa.Function)
		}
		symbols = b.project.functions
	}
	fn := symbols[key]
	if fn == nil || defining && fn.IsFinished() {
		fn = b.NewFunc(name)
		fn.SetMethodName(d.name)
		fn.ParamLength = len(d.params)
		symbols[key] = fn
	} else if defining {
		fn.SetFunc(b.Function)
		fn.SetBlock(b.CurrentBlock)
		fn.SetRange(b.CurrentRange)
	}
	if !local {
		b.GetProgram().SetExportValue(name, fn)
	}
	if b.visible == nil {
		b.visible = make(map[string][]overload)
	}
	for _, prev := range b.visible[name] {
		if prev.fn == fn {
			return fn
		}
	}
	entry := overload{fn: fn, params: d.params}
	b.visible[name] = append(b.visible[name], entry)
	return fn
}

type overload struct {
	fn     *ssa.Function
	params []paramInfo
}

// Argument-dependent lookup augments the ordinary overload set for
// unqualified free calls. Only use a visible declaration in an associated
// namespace. A local value can shadow the function name.
func (b *singleFileBuilder) associatedOverloads(name string, args []ssa.Value, choices []overload) []overload {
	if !isPlainCppIdentifier(name) {
		return choices
	}
	var seen map[string]bool
	for _, arg := range args {
		if utils.IsNil(arg) {
			continue
		}
		bp, ok := ssa.ToClassBluePrintType(arg.GetType())
		if !ok || bp == nil {
			continue
		}
		sep := strings.LastIndex(bp.Name, "::")
		if sep < 0 {
			continue
		}
		qualified := bp.Name[:sep+2] + name
		if seen[qualified] || len(b.visible[qualified]) == 0 {
			continue
		}
		if seen == nil {
			seen = make(map[string]bool)
			choices = append([]overload(nil), choices...)
		}
		seen[qualified] = true
		choices = append(choices, b.visible[qualified]...)
	}
	return choices
}

// Prefer a unique exact match among declarations visible in this unit.
// Conversions and ambiguous type families retain the arity fallback.
func (b *singleFileBuilder) resolveCallWithArguments(name string, args []ssa.Value) ssa.Value {
	fallback := b.resolveCallableValue(name, len(args))
	if _, fn := ssa.ToFunction(fallback); !fn && !utils.IsNil(fallback) && fallback.GetOpcode() != ssa.SSAOpcodeUndefined {
		return fallback
	}
	ordinary := b.visible[name]
	choices := b.associatedOverloads(name, args, ordinary)
	if len(choices) == len(ordinary) && len(choices) < 2 {
		return fallback
	}
	var match *ssa.Function
next:
	for _, candidate := range choices {
		if len(candidate.params) != len(args) {
			continue
		}
		for i, param := range candidate.params {
			t := param.typ
			// References are represented by an extra pointer in the callee.
			// Overload resolution compares the referent with the actual argument.
			if ref, ok := t.(*ssa.ObjectType); param.isReference && ok && ref != nil && ref.GetTypeKind() == ssa.PointerKind {
				t = ref.FieldType
			}
			if utils.IsNil(args[i]) || t == nil || args[i].GetType() == nil || t.GetTypeKind() == ssa.AnyTypeKind || t.GetTypeKind() != args[i].GetType().GetTypeKind() {
				continue next
			}
			if bp, ok := ssa.ToClassBluePrintType(t); ok && args[i].GetType() != bp {
				continue next
			}
		}
		if match != nil {
			return fallback
		}
		match = candidate.fn
	}
	if match != nil {
		return match
	}
	return fallback
}
