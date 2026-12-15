package csharp2ssa

import (
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	csharpparser "github.com/yaklang/yaklang/common/yak/csharp/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// An extension is declared on a helper class, but is only visible at a
// call site if its namespace and receiver both match. Do not install it
// in the receiver blueprint or overwrite an actual instance member.
type extensionReceiver struct {
	namespace string
	name      string
	raw       string
	typ       ssa.Type
}
type csharpExtension struct {
	receiver *extensionReceiver
	fn       *ssa.Function
	static   bool
}

func (b *singleFileBuilder) declareExtension(raw csharpparser.IExtension_declarationContext, class *ssa.Blueprint) {
	receiver := raw.Extension_receiver_parameter()
	if receiver == nil || receiver.Type_() == nil {
		return
	}
	defer b.SetRange(raw)()
	ext := &extensionReceiver{namespace: strings.Join(b.selfPkgPath, "."), name: identText(receiver.Identifier()), raw: receiver.Type_().GetText(), typ: b.VisitType(receiver.Type_())}
	for _, m := range raw.AllExtension_member_declaration() {
		switch {
		case m.Method_declaration() != nil:
			b.visitDeclaredMethod(m.Method_declaration(), class, ext)
		case m.Property_declaration() != nil:
			b.declareProperty(m.Property_declaration(), class, ext)
		case m.Operator_declaration() != nil:
			b.VisitOperatorDeclaration(m.Operator_declaration(), class)
		}
	}
}
func (b *singleFileBuilder) extensionParameter(ext *extensionReceiver, static bool) {
	if ext == nil || static || ext.name == "" {
		return
	}
	p := b.NewParam(ext.name)
	if !utils.IsNil(ext.typ) {
		p.SetType(ext.typ)
	}
}
func (b *singleFileBuilder) registerExtension(ext *extensionReceiver, f *ssa.Function, name string, static bool) {
	r := b.constructors
	if r == nil || f == nil || !static && ext.name == "" {
		return
	}
	if !static {
		f.SetMethod(true, ext.typ)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.extensions == nil {
		r.extensions = make(map[string][]csharpExtension)
	}
	r.extensions[name] = append(r.extensions[name], csharpExtension{ext, f, static})
}
func (b *singleFileBuilder) extensionCallee(obj ssa.Value, name string) (ssa.Value, bool) {
	r := b.constructors
	if r == nil || utils.IsNil(obj) {
		return nil, false
	}
	r.mu.RLock()
	members := r.extensions[name]
	r.mu.RUnlock()
	if len(members) == 0 {
		return nil, false
	}
	static := false
	if typ, ok := ssa.ToBluePrintType(obj.GetType()); ok && typ != nil {
		if c := typ.Container(); !utils.IsNil(c) && c.GetId() == obj.GetId() {
			static = true
		}
		key := strings.TrimPrefix(strings.TrimPrefix(name, "get_"), "set_")
		if static {
			if !utils.IsNil(typ.GetStaticMethod(name)) || !utils.IsNil(typ.GetStaticMember(key)) {
				return nil, false
			}
		} else if !utils.IsNil(typ.GetNormalMethod(name)) || !utils.IsNil(typ.GetNormalMember(key)) {
			return nil, false
		}
	}
	here := strings.Join(b.selfPkgPath, ".")
	imports := b.visibleUsings()
	var best *ssa.Function
	top := 0
	for _, m := range members {
		if m.static != static {
			continue
		}
		ext := m.receiver
		score := csharpConstructorTypeScore(ext.raw, obj)
		if score <= 0 {
			continue
		}
		if here == ext.namespace {
			score += 100
		} else {
			visible := ext.namespace == "" || strings.HasPrefix(here, ext.namespace+".")
			for _, use := range imports {
				if use == ext.namespace {
					visible = true
					break
				}
			}
			if !visible {
				continue
			}
		}
		if score > top {
			top, best = score, m.fn
		} else if score == top && best != m.fn {
			best = nil
		}
	}
	if best == nil {
		return nil, false
	}
	if static {
		return best, true
	}
	return b.bindInstanceMethod(obj, name, best), true
}
