package swift2ssa

import (
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/yak/ssa"
	swiftparser "github.com/yaklang/yaklang/common/yak/swift/parser"
)

func canonicalTypeName(name string) string {
	name = strings.TrimSpace(name)
	// Strip ownership, existential and opaque type prefixes before looking at
	// generic/spacing punctuation.
	for {
		changed := false
		for _, prefix := range []string{"@", "~", "&", "inout", "borrowing", "consuming", "sending", "isolated", "some", "any", "each", "repeat"} {
			if name == prefix {
				name = ""
				changed = true
				break
			}
			if strings.HasPrefix(name, prefix) && len(name) > len(prefix) && (name[len(prefix)] == ' ' || name[len(prefix)] == '\t' || name[len(prefix)] == '@') {
				name = strings.TrimSpace(name[len(prefix):])
				changed = true
				break
			}
		}
		if !changed {
			break
		}
	}
	// Drop generic arguments, tuple/array/dictionary payloads and everything
	// after them.
	if i := strings.IndexAny(name, "<([ "); i >= 0 {
		name = name[:i]
	}
	name = strings.TrimSpace(name)
	for strings.HasSuffix(name, "?") || strings.HasSuffix(name, "!") {
		name = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(name, "?"), "!"))
	}
	if i := lastQualifiedIndex(name); i >= 0 && i+1 < len(name) {
		name = name[i+1:]
	}
	return strings.TrimSpace(name)
}

func lastQualifiedIndex(name string) int {
	dot := strings.LastIndex(name, ".")
	colon := strings.LastIndex(name, "::")
	if colon > dot {
		dot = colon + 1
	}
	return dot
}

func declarationCoreChild(raw swiftparser.IDeclarationCoreContext) any {
	c, ok := raw.(*swiftparser.DeclarationCoreContext)
	if !ok || c == nil {
		return nil
	}
	switch {
	case c.ClassDeclaration() != nil:
		return c.ClassDeclaration()
	case c.StructDeclaration() != nil:
		return c.StructDeclaration()
	case c.EnumDeclaration() != nil:
		return c.EnumDeclaration()
	case c.ProtocolDeclaration() != nil:
		return c.ProtocolDeclaration()
	case c.ExtensionDeclaration() != nil:
		return c.ExtensionDeclaration()
	case c.ActorDeclaration() != nil:
		return c.ActorDeclaration()
	case c.FunctionDeclaration() != nil:
		return c.FunctionDeclaration()
	case c.ClassFunctionDeclaration() != nil:
		return c.ClassFunctionDeclaration()
	case c.VariableDeclaration() != nil:
		return c.VariableDeclaration()
	case c.ClassVariableDeclaration() != nil:
		return c.ClassVariableDeclaration()
	case c.InitializerDeclaration() != nil:
		return c.InitializerDeclaration()
	case c.DeinitializerDeclaration() != nil:
		return c.DeinitializerDeclaration()
	case c.SubscriptDeclaration() != nil:
		return c.SubscriptDeclaration()
	case c.TypealiasDeclaration() != nil:
		return c.TypealiasDeclaration()
	case c.MacroDeclaration() != nil:
		return c.MacroDeclaration()
	}
	return nil
}

// projectSymbols stores declarations shared by the pre-handler and file build
// phases. Only source offsets and SSA objects are retained; parse trees are
// released after each phase.
type symbolKey struct{}

type projectSymbols struct {
	mu        chan struct{}
	files     map[string]map[int]*declaration
	types     map[string]*declaration
	aliases   map[string]string
	funcs     map[string][]*declaration
	builtins  map[string]struct{}
	fnMu      sync.RWMutex
	fnDecls   map[int64]*declaration
	typeDecls map[int64]*declaration
}

func newProjectSymbols() *projectSymbols {
	lock := make(chan struct{}, 1)
	lock <- struct{}{}
	return &projectSymbols{
		mu:        lock,
		files:     make(map[string]map[int]*declaration),
		types:     make(map[string]*declaration),
		aliases:   make(map[string]string),
		funcs:     make(map[string][]*declaration),
		builtins:  make(map[string]struct{}),
		fnDecls:   make(map[int64]*declaration),
		typeDecls: make(map[int64]*declaration),
	}
}

func (s *projectSymbols) lock()   { <-s.mu }
func (s *projectSymbols) unlock() { s.mu <- struct{}{} }

func (s *projectSymbols) rememberFunction(d *declaration) {
	if s == nil || d == nil || d.fn == nil {
		return
	}
	s.fnMu.Lock()
	if s.fnDecls == nil {
		s.fnDecls = make(map[int64]*declaration)
	}
	s.fnDecls[d.fn.GetId()] = d
	s.fnMu.Unlock()
}

func (s *projectSymbols) functionDeclaration(fn *ssa.Function) *declaration {
	if s == nil || fn == nil {
		return nil
	}
	s.fnMu.RLock()
	d := s.fnDecls[fn.GetId()]
	s.fnMu.RUnlock()
	return d
}

func (s *projectSymbols) rememberType(d *declaration) {
	if s == nil || d == nil || d.bp == nil {
		return
	}
	s.fnMu.Lock()
	if s.typeDecls == nil {
		s.typeDecls = make(map[int64]*declaration)
	}
	s.typeDecls[d.bp.GetId()] = d
	s.fnMu.Unlock()
}

func (s *projectSymbols) typeDeclaration(bp *ssa.Blueprint) *declaration {
	if s == nil || bp == nil {
		return nil
	}
	s.fnMu.RLock()
	d := s.typeDecls[bp.GetId()]
	s.fnMu.RUnlock()
	return d
}

func (s *projectSymbols) lookupAliasLocked(name string) string {
	if s == nil {
		return ""
	}
	return s.aliases[canonicalTypeName(name)]
}

func (s *projectSymbols) lookupAlias(name string) string {
	if s == nil {
		return ""
	}
	s.lock()
	defer s.unlock()
	return s.lookupAliasLocked(name)
}

func (s *projectSymbols) lookupType(name string) *declaration {
	s.lock()
	defer s.unlock()
	return s.lookupTypeLocked(name)
}

func (s *projectSymbols) lookupTypeLocked(name string) *declaration {
	name = canonicalTypeName(name)
	if name == "" {
		return nil
	}
	if d := s.types[name]; d != nil {
		return d
	}
	if long := s.aliases[name]; long != "" {
		if d := s.types[canonicalTypeName(long)]; d != nil {
			return d
		}
	}
	if idx := lastQualifiedIndex(name); idx >= 0 {
		if d := s.types[name[idx+1:]]; d != nil {
			return d
		}
	}
	return nil
}

func getProjectSymbols(b *ssa.FunctionBuilder) *projectSymbols {
	if b == nil {
		return nil
	}
	prog := b.GetProgram()
	if prog == nil {
		return nil
	}
	if app := prog.GetApplication(); app != nil {
		prog = app
	}
	raw, _ := prog.AnalysisCache.LoadOrStore(symbolKey{}, newProjectSymbols())
	if syms, ok := raw.(*projectSymbols); ok {
		return syms
	}
	syms := newProjectSymbols()
	prog.AnalysisCache.Store(symbolKey{}, syms)
	return syms
}

// declaration is the shared index entry for a function, type, method or
// property. Parse contexts are deliberately not stored here.
type declaration struct {
	start       int
	name        string
	file        string
	kind        declKind
	fn          *ssa.Function
	bp          *ssa.Blueprint
	owner       *declaration
	static      bool
	built       bool
	provisional bool
	hasBody     bool
	linked      bool
	params      []swiftParam
	retType     ssa.Type
	retTypeText string
	inits       []*declaration
	methods     map[string][]*declaration
	fields      []*swiftField
	fieldMap    map[string]*swiftField
	parents     []string
	enumValues  map[string]ssa.Value
	// extension's target type is stored in owner; targetName keeps lookup
	// available before the target declaration is linked.
	targetName string
}

type declKind int

const (
	declUnknown declKind = iota
	declFunction
	declType
	declMethod
	declInit
	declDeinit
	declSubscript
	declProperty
)

type swiftParam struct {
	name        string
	label       string
	typ         ssa.Type
	typeText    string
	variadic    bool
	defaultText string
	hasDefault  bool
}

type swiftField struct {
	name      string
	typ       ssa.Type
	typeText  string
	value     ssa.Value
	computed  bool
	getter    *declaration
	setter    *declaration
	static    bool
	declStart int
	built     bool
}

func (d *declaration) addMethod(name string, md *declaration) {
	if d.methods == nil {
		d.methods = make(map[string][]*declaration)
	}
	d.methods[name] = append(d.methods[name], md)
}

func (d *declaration) addField(f *swiftField) {
	if d.fieldMap == nil {
		d.fieldMap = make(map[string]*swiftField)
	}
	if old := d.fieldMap[f.name]; old != nil {
		return
	}
	d.fieldMap[f.name] = f
	d.fields = append(d.fields, f)
}

func (d *declaration) findMethod(name string) *declaration {
	if d == nil {
		return nil
	}
	if d.bp != nil {
		if fn, ok := ssa.ToFunction(d.bp.GetNormalMethod(name)); ok && fn != nil {
			if md := d.findOwnMethod(name, fn); md != nil {
				return md
			}
		}
		if fn, ok := ssa.ToFunction(d.bp.GetStaticMethod(name)); ok && fn != nil {
			if md := d.findOwnMethod(name, fn); md != nil {
				return md
			}
		}
	}
	return nil
}

func (d *declaration) findOwnMethod(name string, fn *ssa.Function) *declaration {
	for _, md := range d.methods[name] {
		if md.fn == fn {
			return md
		}
	}
	// Inline getter methods declared under a property name.
	if f := d.fieldMap[name]; f != nil {
		if f.getter != nil && f.getter.fn == fn {
			return f.getter
		}
		if f.setter != nil && f.setter.fn == fn {
			return f.setter
		}
	}
	return nil
}

func (d *declaration) field(name string) *swiftField {
	if d == nil {
		return nil
	}
	if f := d.fieldMap[name]; f != nil {
		return f
	}
	// Inherited fields are made visible lazily by walking parent declarations
	// registered through blueprint relations.
	if d.bp != nil {
		if member := d.bp.GetNormalMember(name); member != nil {
			return &swiftField{name: name, typ: member.GetType(), value: member}
		}
	}
	return nil
}
