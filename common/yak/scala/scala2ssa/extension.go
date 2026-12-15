package scala2ssa

import (
	"strings"

	scalaparser "github.com/yaklang/yaklang/common/yak/scala/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type extensionMethod struct {
	receiver scalaparser.IParamContext
	def      scalaparser.IDefDefContext
	fn       *ssa.Function
}
type extensionScope struct {
	parent  *extensionScope
	methods map[string][]extensionMethod
}

type extensionStat interface {
	Extension_() scalaparser.IExtension_Context
}

// Methods can be used before their definition. Scope the declarations to
// the enclosing compilation unit, template or block, then visit each body
// in source order with the receiver as the first formal.
func declareExtensions[T extensionStat](b *singleFileBuilder, stats []T) func() {
	previous := b.extensions
	for _, stat := range stats {
		ext := stat.Extension_()
		if ext == nil || ext.DefTermParam() == nil || ext.ExtMethods() == nil {
			continue
		}
		receiver := ext.DefTermParam().Param()
		if receiver == nil || receiver.Id() == nil || receiver.ParamType() == nil {
			continue
		}
		for _, method := range ext.ExtMethods().AllExtMethod() {
			def := method.DefDef()
			if def == nil || def.DefSig() == nil || def.DefSig().Id() == nil {
				continue
			}
			if b.extensions == previous {
				b.extensions = &extensionScope{parent: previous, methods: make(map[string][]extensionMethod)}
			}
			name := def.DefSig().Id().GetText()
			restore := b.SetRange(def)
			fn := b.NewFunc(name)
			b.GetProgram().SetInstructionWithName(name, fn)
			restore()
			b.extensions.methods[name] = append(b.extensions.methods[name], extensionMethod{receiver, def, fn})
		}
	}
	return func() { b.extensions = previous }
}

func (b *singleFileBuilder) visitExtension(ext scalaparser.IExtension_Context) {
	if b.extensions == nil || ext.ExtMethods() == nil {
		return
	}
	for _, m := range ext.ExtMethods().AllExtMethod() {
		def := m.DefDef()
		if def == nil || def.DefSig() == nil || def.DefSig().Id() == nil {
			continue
		}
		for _, method := range b.extensions.methods[def.DefSig().Id().GetText()] {
			if method.def == def {
				b.buildDefDef(def, &method)
				break
			}
		}
	}
}

// Prefer real members. Limit implicit rewriting to unambiguous receiver
// types. Imported extensions, implicit conversions and right-associative
// operators need more information than the local declaration provides.
func (b *singleFileBuilder) extensionCall(member ssa.Value, args []ssa.Value, parameterless bool) ssa.Value {
	if b.extensions == nil || member == nil || member.GetOpcode() != ssa.SSAOpcodeUndefined {
		return nil
	}
	pair, ok := ssa.GetLatestObjectKeyPair(member)
	if !ok || pair.Object == nil {
		return nil
	}
	key, ok := ssa.ToConstInst(pair.Key)
	if !ok || !key.IsString() {
		return nil
	}
	name := key.VarString()
	if strings.HasSuffix(name, ":") {
		return nil
	}
	for scope := b.extensions; scope != nil; scope = scope.parent {
		var target *ssa.Function
		for _, method := range scope.methods[name] {
			if (method.def.DefSig().DefParamClauses() == nil) != parameterless {
				continue
			}
			want := method.receiver.ParamType().GetText()
			if known := b.parameterTypes[pair.Object.GetId()]; known != "" {
				if known != want {
					continue
				}
			} else {
				typ := scalaTypeFromText(want)
				if typ.GetTypeKind() == ssa.AnyTypeKind || pair.Object.GetType() == nil || pair.Object.GetType().GetTypeKind() != typ.GetTypeKind() {
					continue
				}
			}
			if target != nil {
				return nil
			}
			target = method.fn
		}
		if target != nil {
			return b.EmitCall(b.NewCall(target, append([]ssa.Value{pair.Object}, args...)))
		}
	}
	return nil
}

func (b *singleFileBuilder) addParameter(param scalaparser.IParamContext) {
	value := b.NewParam(param.Id().GetText(), param)
	if param.ParamType() == nil {
		return
	}
	text := param.ParamType().GetText()
	if b.extensions != nil || sequenceType(text) || b.lookupClass(text, true) != nil {
		if b.parameterTypes == nil {
			b.parameterTypes = make(map[int64]string)
		}
		b.parameterTypes[value.GetId()] = text
	}
}

func sequenceType(text string) bool {
	name, args, ok := strings.Cut(text, "[")
	if !ok || !strings.HasSuffix(args, "]") {
		return false
	}
	// Do not treat a function from a sequence as a sequence.
	depth := 1
	for i, r := range args {
		switch r {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 && i+1 != len(args) {
				return false
			}
		}
	}
	if depth != 0 {
		return false
	}
	name = strings.TrimPrefix(name, "scala.")
	name = strings.TrimPrefix(name, "collection.")
	name = strings.TrimPrefix(name, "immutable.")
	switch name {
	case "Seq", "IndexedSeq", "List", "Vector", "Array":
		return true
	}
	return false
}
