package objc2ssa

import (
	objcparser "github.com/yaklang/yaklang/common/yak/objc/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type functionKey struct {
	program *ssa.Program
	name    string
}

func (s *SSABuilder) Clearup() {
	s.mu.Lock()
	s.functions = nil
	s.mu.Unlock()
	s.PreHandlerBase.Clearup()
}

// A declaration and its definition have one identity, even when the
// declaration is included in several translation units. A static function
// belongs to the including translation unit, including later redeclarations.
func (b *astbuilder) fileFunction(ds objcparser.IDeclarationSpecifierContext, name string, defining bool) *ssa.Function {
	if b.fileFunctions == nil {
		b.fileFunctions = make(map[string]*ssa.Function)
	}
	if ds != nil {
		for _, spec := range ds.AllStorageClassSpecifier() {
			if spec.GetText() == "static" {
				if b.internal == nil {
					b.internal = make(map[string]bool)
				}
				b.internal[name] = true
				break
			}
		}
	}
	fn := b.fileFunctions[name]
	local := b.internal[name] || b.project == nil
	key := functionKey{b.GetProgram(), name}
	if !local {
		b.project.mu.Lock()
		defer b.project.mu.Unlock()
		if b.project.functions == nil {
			b.project.functions = make(map[functionKey]*ssa.Function)
		}
		fn = b.project.functions[key]
	}
	if fn == nil || defining && fn.IsFinished() {
		fn = b.NewFunc(name)
		if !local {
			b.project.functions[key] = fn
		}
	} else if defining {
		fn.SetFunc(b.Function)
		fn.SetBlock(b.CurrentBlock)
		fn.SetRange(b.CurrentRange)
	}
	b.fileFunctions[name] = fn
	return fn
}
