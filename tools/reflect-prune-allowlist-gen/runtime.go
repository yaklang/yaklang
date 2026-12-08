package main

import (
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	_ "github.com/yaklang/yaklang/common/yak" // registers the full yaklang lib table
	"github.com/yaklang/yaklang/common/yak/yaklang"
	"github.com/yaklang/yaklang/tools/reflect-prune-link/linkfilter"
)

// RuntimeOptions configures Source 1 (script-engine signature derivation).
type RuntimeOptions struct {
	// Depth is the maximum number of method-return hops from the global table.
	Depth int
	// Wall is the internal implementation boundary wall.
	Wall *BoundaryWall
	// Directives are the in-repo //yak:reflect-keep / //yak:reflect-deny rules.
	Directives DirectiveSet
	// Resolver discovers concrete in-repo implementations of an interface.
	Resolver InterfaceResolver
}

// InterfaceResolver resolves concrete implementations of an interface by
// (import path, type name). It must be deterministic.
type InterfaceResolver interface {
	Implementations(ifacePackage, ifaceName string) []string
}

// RuntimeResult is the Source 1 output.
type RuntimeResult struct {
	SignatureRules []Rule
	InterfaceRules []Rule
	Stats          Stats
}

type queuedType struct {
	typ    reflect.Type
	depth  int
	origin string
	flags  reachFlags
}

// reachFlags records HOW a type was reached. A third-party type reached through
// an in-repo/stdlib signature (fromStructField == false) enters the allowlist and
// expands its own method signatures, while a third-party type reached only
// through an exported struct field stays blocked. The flags are propagated
// through method/callback/field expansion.
type reachFlags struct {
	// fromExternal is set when the type is reached from inside a third-party
	// type (a method signature of an external concrete type or interface).
	fromExternal bool
	// fromStructField is set when the type is reached through an exported struct
	// field of an in-repo/stdlib struct.
	fromStructField bool
}

// rank orders reach flags from most permissive (0: first-hand signature) to
// most restrictive (2: second hop inside an external type and a struct field).
// A type first reached restrictively is re-visited when it is later reached
// first-hand, so a first-hand external signature still enters the allowlist.
func (f reachFlags) rank() int {
	n := 0
	if f.fromExternal {
		n++
	}
	if f.fromStructField {
		n++
	}
	return n
}

type runtimeCollector struct {
	opts RuntimeOptions

	queue  []queuedType
	seen   map[reflect.Type]reachFlags
	depth  map[reflect.Type]int
	rules  map[string]Rule
	ifaces map[reflect.Type]struct{}

	candidates map[reflect.Type]struct{}
	ifaceDepth map[reflect.Type]int
	ifaceFlags map[reflect.Type]reachFlags
	astImpls   map[reflect.Type]map[string]struct{}

	stats Stats
}

// DeriveRuntimeRules walks the live Yak script engine export table and derives
// exact `type:` rules for the script-visible Go API surface.
func DeriveRuntimeRules(opts RuntimeOptions) (*RuntimeResult, error) {
	if opts.Depth < 0 {
		return nil, fmt.Errorf("depth must be >= 0")
	}
	engine := yaklang.New()
	fntable := engine.GetFntable()
	if len(fntable) == 0 {
		return nil, fmt.Errorf("yak script engine global table is empty")
	}

	c := &runtimeCollector{
		opts:       opts,
		seen:       make(map[reflect.Type]reachFlags),
		depth:      make(map[reflect.Type]int),
		rules:      make(map[string]Rule),
		ifaces:     make(map[reflect.Type]struct{}),
		candidates: make(map[reflect.Type]struct{}),
		ifaceDepth: make(map[reflect.Type]int),
		ifaceFlags: make(map[reflect.Type]reachFlags),
		astImpls:   make(map[reflect.Type]map[string]struct{}),
		stats: Stats{
			BlockedTypes: make(map[string]int),
		},
	}

	names := make([]string, 0, len(fntable))
	for name := range fntable {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		c.walkGlobal(name, reflect.ValueOf(fntable[name]), 0)
	}

	c.drain()

	all := rulesFromMap(c.rules)
	result := &RuntimeResult{Stats: c.stats}
	for _, rule := range all {
		if rule.Source == SourceInterfaceImpl || hasInterfaceImplDetail(rule.Details) {
			rule.Source = SourceInterfaceImpl
			result.InterfaceRules = append(result.InterfaceRules, rule)
			continue
		}
		result.SignatureRules = append(result.SignatureRules, rule)
	}
	result.Stats.SeenTypes = len(c.candidates)
	result.Stats.Interfaces = len(c.ifaces)
	result.Stats.InterfaceImpls = len(result.InterfaceRules)
	return result, nil
}

func hasInterfaceImplDetail(details []string) bool {
	for _, detail := range details {
		if strings.HasPrefix(detail, "implements ") {
			return true
		}
	}
	return false
}

// walkGlobal recurses through the flattened global table. Library namespaces are
// registered as nested map[string]interface{} values, so registrations are
// unwrapped recursively.
func (c *runtimeCollector) walkGlobal(name string, value reflect.Value, depth int) {
	if depth > 8 || !value.IsValid() {
		return
	}
	if value.Kind() == reflect.Interface {
		if value.IsNil() {
			return
		}
		value = value.Elem()
	}
	switch value.Kind() {
	case reflect.Map:
		if value.IsNil() {
			return
		}
		// Deterministic iteration: map order must never change which types are
		// reached first (it decides the bounded method-return expansion depth).
		type mapEntry struct {
			key   string
			value reflect.Value
		}
		entries := make([]mapEntry, 0, value.Len())
		iter := value.MapRange()
		for iter.Next() {
			entries = append(entries, mapEntry{key: fmt.Sprint(iter.Key().Interface()), value: iter.Value()})
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].key < entries[j].key })
		for _, entry := range entries {
			c.walkGlobal(name+"."+entry.key, entry.value, depth+1)
		}
		return
	case reflect.Func:
		// A global function value has no receiver, so In(0) is a real parameter.
		c.enqueueFunc(value.Type(), 0, "global "+name, false, reachFlags{})
		return
	}
	c.enqueue(value.Type(), 0, "global "+name)
}

func (c *runtimeCollector) drain() {
	for {
		for len(c.queue) > 0 {
			item := c.queue[0]
			c.queue = c.queue[1:]
			c.visit(item)
		}
		// Interface implementations may only become resolvable after more
		// concrete candidates were discovered; iterate to a fixpoint. Trivial
		// interfaces (empty / ubiquitous protocol helpers) are never resolved:
		// every type implements `interface{}` / `driver.Value`, so resolving them
		// would reclassify the whole closure as interface implementations.
		progress := false
		// Deterministic resolution order: map iteration order must never decide
		// which interface records an implementation first (it only changes the
		// provenance comment, but the generated file must be reproducible).
		ifaces := make([]reflect.Type, 0, len(c.ifaces))
		for iface := range c.ifaces {
			ifaces = append(ifaces, iface)
		}
		sort.Slice(ifaces, func(i, j int) bool { return shortType(ifaces[i]) < shortType(ifaces[j]) })
		for _, iface := range ifaces {
			if iface.NumMethod() == 0 || isTrivialInterface(iface) {
				continue
			}
			if f, ok := c.ifaceFlags[iface]; ok && f.fromStructField {
				continue
			}
			// An external interface never resolves implementations: that would
			// crawl the third-party module (and reclassify the closure as
			// interface implementations).
			if pkgPath, _, ok := typeRuleIdentity(iface); ok && c.opts.Wall.IsExternal(pkgPath) {
				continue
			}
			if c.resolveInterface(iface) {
				progress = true
			}
		}
		if !progress {
			return
		}
	}
}

func (c *runtimeCollector) enqueue(typ reflect.Type, depth int, origin string) {
	c.enqueueWith(typ, depth, origin, reachFlags{})
}

func (c *runtimeCollector) enqueueWith(typ reflect.Type, depth int, origin string, flags reachFlags) {
	if typ == nil {
		return
	}
	// A named composite type can declare methods of its own
	// (`type Values []*Value`, `type Header map[string][]string`). Keep it
	// reflectable AND continue into its element types.
	if isNamedConcrete(typ) {
		c.enqueueNamed(typ, depth, origin, flags)
	}
	// Peel value wrappers. Map keys and values are both reachable from scripts.
	for {
		switch typ.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Chan:
			typ = typ.Elem()
			continue
		case reflect.Map:
			c.enqueueWith(typ.Key(), depth, origin, flags)
			typ = typ.Elem()
			continue
		}
		break
	}
	if typ == nil {
		return
	}

	if typ.Kind() == reflect.Interface {
		c.enqueueInterface(typ, depth, origin, flags)
		return
	}
	if typ.Kind() == reflect.Func {
		c.enqueueFunc(typ, depth, origin, false, flags)
		return
	}
	if isNamedConcrete(typ) {
		c.enqueueNamed(typ, depth, origin, flags)
	}
}

func isNamedConcrete(typ reflect.Type) bool {
	return typ != nil && typ.Kind() != reflect.Interface && typ.Kind() != reflect.Func &&
		typ.Name() != "" && typ.PkgPath() != ""
}

func (c *runtimeCollector) enqueueNamed(typ reflect.Type, depth int, origin string, flags reachFlags) {
	if typ == nil {
		return
	}
	if prev, ok := c.seen[typ]; ok {
		// Deduplicate by type, but a type first reached restrictively (second
		// hop inside an external type / struct field) is re-visited when it is
		// later reached first-hand, and a shallower path re-expands it.
		if flags.rank() >= prev.rank() && depth >= c.depth[typ] {
			return
		}
		if flags.rank() < prev.rank() {
			c.seen[typ] = flags
		}
		if depth < c.depth[typ] {
			c.depth[typ] = depth
		}
		c.queue = append(c.queue, queuedType{typ: typ, depth: depth, origin: origin, flags: flags})
		return
	}
	c.seen[typ] = flags
	c.depth[typ] = depth
	c.candidates[typ] = struct{}{}
	c.queue = append(c.queue, queuedType{typ: typ, depth: depth, origin: origin, flags: flags})
}

// visit inspects one concrete, named type reached from the script-engine API.
func (c *runtimeCollector) visit(item queuedType) {
	typ := item.typ
	pkgPath, name, ok := typeRuleIdentity(typ)
	if !ok {
		return
	}

	hardBlocked := c.opts.Wall.HardBlocks(pkgPath)
	external := c.opts.Wall.IsExternal(pkgPath)
	kept := c.opts.Directives.Kept(pkgPath, name)
	denied := c.opts.Directives.Denied(pkgPath, name)

	if hardBlocked && !kept {
		// A structural block (generated parser / internal package) or a
		// self-declared //yak:reflect-deny-pkg always stops derivation: such a
		// domain must not leak its implementation types either.
		c.stats.BlockedTypes[pkgPath]++
		return
	}
	if denied {
		// Denied-but-not-walled types still expand: only the type rule itself is
		// suppressed, its method returns remain script-reachable.
		if !hardBlocked && item.depth < c.opts.Depth {
			c.expandMethods(typ, item.depth, item.origin, item.flags)
		}
		return
	}

	if external && !kept {
		// Third-party module. A type reached only through an exported struct
		// field is a random third-party handle (*rod.Page, *grpc.ClientConn):
		// it never enters the allowlist unless explicitly kept. A type named by
		// an in-repo/stdlib function or method signature (directly, or through
		// another external type's method signature) is part of the script API
		// surface: keep it and expand its OWN method signatures within the same
		// depth budget. External struct fields are never crawled, so expansion
		// cannot pull arbitrary module internals in through exported fields.
		if item.flags.fromStructField {
			c.stats.BlockedTypes[pkgPath]++
			return
		}
		if item.flags.fromExternal {
			c.stats.ExternalSecondHop++
		} else {
			c.stats.ExternalFirstHand++
		}
		if numMethods(typ) > 0 {
			c.addRule(typ, item.origin)
			if item.depth < c.opts.Depth {
				c.expandMethods(typ, item.depth, item.origin, item.flags)
			}
		}
		return
	}

	if numMethods(typ) > 0 {
		c.addRule(typ, item.origin)
		if item.depth < c.opts.Depth {
			c.expandMethods(typ, item.depth, item.origin, item.flags)
		}
	}
	// Layer 3: exported struct fields are script-visible on every in-repo/stdlib
	// value a script receives (os.ProcessState, LowhttpResponse.TraceInfo,
	// SnapshotResult.RefMap, RAGSystem.VectorStore, ...). External structs are
	// never crawled, so no third-party handle (*rod.Page, *grpc.ClientConn) is
	// pulled in purely through a struct field.
	if !external {
		c.expandStructFields(typ, item.depth, item.origin, item.flags)
	}
}

// expandStructFields enqueues the exported struct fields of an in-repo/stdlib
// struct at depth+1. The field layer is a single exported-field read of the
// depth-bounded closure (depth <= Depth); the field type itself is terminal
// beyond that, so the field layer is bounded even when a script-visible struct
// only appears at the depth frontier (SnapshotResult is a method return at
// depth 2 and RefMap is the field scripts read on it). Exported field types are
// marked fromStructField so a third-party field type is recognised as a
// struct-field reach (blocked, never expanded).
func (c *runtimeCollector) expandStructFields(typ reflect.Type, depth int, origin string, flags reachFlags) {
	if typ.Kind() != reflect.Struct || depth > c.opts.Depth {
		return
	}
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if !field.IsExported() {
			continue
		}
		c.stats.StructFields++
		c.enqueueWith(field.Type, depth+1,
			fmt.Sprintf("field %s.%s", shortType(typ), field.Name),
			reachFlags{fromExternal: flags.fromExternal, fromStructField: true})
	}
}

func (c *runtimeCollector) enqueueInterface(iface reflect.Type, depth int, origin string, flags reachFlags) {
	// A walled domain never leaks its contract either: method signatures of an
	// interface declared in a blocked package are part of that domain (e.g. a
	// generated protobuf reflection interface). Explicit keeps still override.
	// An external third-party interface reached only through a struct field is a
	// random handle and stays blocked; one reached through an in-repo/stdlib
	// signature contributes its method contract (interfaces are never pruned) but
	// never resolves implementations inside the external module.
	external := false
	if pkgPath, name, ok := typeRuleIdentity(iface); ok {
		kept := c.opts.Directives.Kept(pkgPath, name)
		if c.opts.Wall.HardBlocks(pkgPath) && !kept {
			c.stats.BlockedTypes[pkgPath]++
			return
		}
		external = c.opts.Wall.IsExternal(pkgPath)
		if external && !kept && flags.fromStructField {
			c.stats.BlockedTypes[pkgPath]++
			return
		}
	}
	if _, ok := c.ifaces[iface]; ok {
		return
	}
	c.ifaces[iface] = struct{}{}
	if _, ok := c.ifaceDepth[iface]; !ok {
		c.ifaceDepth[iface] = depth
	}
	if _, ok := c.ifaceFlags[iface]; !ok {
		c.ifaceFlags[iface] = flags
	}
	trivial := iface.NumMethod() == 0 || isTrivialInterface(iface)
	if trivial {
		c.stats.SkippedTrivial++
	}
	// Method signatures of EVERY interface are script-visible: a script calls
	// methods on the concrete value it receives, so the return types of the
	// interface contract are part of the API surface (e.g. reflect.Type.Kind()).
	// Implementation resolution is only meaningful for non-trivial interfaces and
	// only inside this repository: an external interface never resolves its
	// implementations (that would crawl the third-party module).
	if depth < c.opts.Depth {
		methodFlags := flags
		if external {
			methodFlags.fromExternal = true
		}
		for i := 0; i < iface.NumMethod(); i++ {
			method := iface.Method(i)
			// reflect reports an interface method type WITHOUT a receiver, so
			// In(0) is a real parameter.
			c.enqueueFunc(method.Type, depth+1, fmt.Sprintf("interface %s.%s", shortType(iface), method.Name), false, methodFlags)
		}
	}
	// A struct field of interface type exposes the interface contract (interface
	// methods are never pruned), but it does not make every in-repo type that
	// implements it a script-received value. Only interfaces reached through a
	// signature resolve their concrete implementations, and an external interface
	// is never resolved at all.
	if !trivial && !flags.fromStructField && !external {
		c.resolveInterface(iface)
	}
}

func (c *runtimeCollector) enqueueFunc(fn reflect.Type, depth int, origin string, skipReceiver bool, flags reachFlags) {
	if fn.Kind() != reflect.Func {
		return
	}
	start := 0
	if skipReceiver && fn.NumIn() > 0 {
		start = 1
	}
	for i := start; i < fn.NumIn(); i++ {
		c.enqueueParam(fn.In(i), depth, origin, flags)
	}
	for i := 0; i < fn.NumOut(); i++ {
		c.enqueueWith(fn.Out(i), depth, origin, flags)
	}
}

// enqueueParam records the value types a callback receives. Callback parameters
// are the main way script-visible domain objects enter a script (mitm, crawler,
// fuzz hooks, ...), so they are part of the API signature closure. A callback's
// own return values are supplied by the script, not received, so they are not
// expanded.
func (c *runtimeCollector) enqueueParam(param reflect.Type, depth int, origin string, flags reachFlags) {
	if param == nil {
		return
	}
	if inner, ok := asFuncType(param); ok {
		c.enqueueCallbackParams(inner, depth, origin, flags)
		return
	}
	c.enqueueWith(param, depth, origin, flags)
}

func (c *runtimeCollector) enqueueCallbackParams(fn reflect.Type, depth int, origin string, flags reachFlags) {
	if fn == nil || fn.Kind() != reflect.Func {
		return
	}
	for i := 0; i < fn.NumIn(); i++ {
		param := fn.In(i)
		if fn.IsVariadic() && i == fn.NumIn()-1 && param.Kind() == reflect.Slice {
			param = param.Elem()
		}
		c.enqueueParam(param, depth, origin, flags)
	}
}

// asFuncType unwraps pointers/slices/arrays/maps and reports whether the value
// ends up being a function type.
func asFuncType(typ reflect.Type) (reflect.Type, bool) {
	for typ != nil {
		switch typ.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Chan:
			typ = typ.Elem()
			continue
		case reflect.Map:
			if inner, ok := asFuncType(typ.Elem()); ok {
				return inner, true
			}
			typ = typ.Key()
			continue
		case reflect.Func:
			return typ, true
		}
		return nil, false
	}
	return nil, false
}

func (c *runtimeCollector) expandMethods(typ reflect.Type, depth int, origin string, flags reachFlags) {
	seenNames := make(map[string]struct{})
	for _, receiver := range []reflect.Type{typ, reflect.PointerTo(typ)} {
		n, ok := utils.SafeReflectNumMethod(receiver)
		if !ok {
			continue
		}
		for i := 0; i < n; i++ {
			method, available := utils.SafeReflectMethod(receiver, i)
			if !available {
				continue
			}
			if _, done := seenNames[method.Name]; done {
				continue
			}
			seenNames[method.Name] = struct{}{}
			// A method value obtained from a concrete type carries its receiver
			// at In(0); its signature types are reached from inside that type.
			methodFlags := flags
			if c.opts.Wall.IsExternal(typePackagePath(typ)) {
				methodFlags.fromExternal = true
			}
			c.enqueueFunc(method.Type, depth+1,
				fmt.Sprintf("method %s.%s", shortType(typ), method.Name), true, methodFlags)
		}
	}
}

// resolveInterface keeps every concrete implementation of a script-visible
// interface reflectable. Candidates come from (a) the runtime closure and
// (b) deterministic in-repo AST/type discovery.
func (c *runtimeCollector) resolveInterface(iface reflect.Type) bool {
	progress := false
	var impls []reflect.Type
	for candidate := range c.candidates {
		if candidate == iface {
			continue
		}
		if candidate.Implements(iface) || reflect.PointerTo(candidate).Implements(iface) {
			impls = append(impls, candidate)
		}
	}
	sort.Slice(impls, func(i, j int) bool {
		return shortType(impls[i]) < shortType(impls[j])
	})
	for _, impl := range impls {
		if _, ok := c.seen[impl]; !ok {
			progress = true
		}
		c.enqueue(impl, c.ifaceDepth[iface], fmt.Sprintf("implements %s", shortType(iface)))
	}

	if c.opts.Resolver == nil {
		return progress
	}
	pkgPath, name, ok := typeRuleIdentity(iface)
	if !ok {
		return progress
	}
	newImpls := c.opts.Resolver.Implementations(pkgPath, name)
	prev := c.astImpls[iface]
	if prev == nil {
		c.astImpls[iface] = make(map[string]struct{})
	}
	for _, key := range newImpls {
		if _, ok := c.astImpls[iface][key]; ok {
			continue
		}
		c.astImpls[iface][key] = struct{}{}
		progress = true
		implPkg, implName, ok := splitTypeRuleKey(key)
		if !ok {
			continue
		}
		c.addNamedRule(implPkg, implName, SourceInterfaceImpl,
			fmt.Sprintf("implements %s.%s", pkgPath, name))
	}
	return progress
}

func (c *runtimeCollector) addRule(typ reflect.Type, origin string) {
	pkgPath, name, ok := typeRuleIdentity(typ)
	if !ok {
		return
	}
	c.addNamedRule(pkgPath, name, SourceSignature, origin)
}

func (c *runtimeCollector) addNamedRule(pkgPath, name string, source Source, origin string) {
	// Only a structural/self-declared block suppresses the rule here: the
	// external third-party boundary is decided in visit (a signature reach is
	// allowed and expands further, a struct-field reach never reaches this point).
	if c.opts.Wall.HardBlocks(pkgPath) && !c.opts.Directives.Kept(pkgPath, name) {
		c.stats.BlockedTypes[pkgPath]++
		return
	}
	if c.opts.Directives.Denied(pkgPath, name) {
		return
	}
	key := typeRuleKey(pkgPath, name)
	rule, ok := c.rules[key]
	if !ok {
		rule = Rule{
			Keep:   linkfilter.KeepRule{Kind: linkfilter.KeepRuleType, Package: pkgPath, Type: name},
			Source: source,
		}
	}
	rule.Details = mergeDetails(rule.Details, []string{origin})
	if len(rule.Details) > 4 {
		rule.Details = rule.Details[:4]
	}
	c.rules[key] = rule
}

func numMethods(typ reflect.Type) int {
	total := 0
	if n, ok := utils.SafeReflectNumMethod(typ); ok {
		total += n
	}
	if n, ok := utils.SafeReflectNumMethod(reflect.PointerTo(typ)); ok {
		total += n
	}
	return total
}

func typeRuleIdentity(typ reflect.Type) (pkgPath, name string, ok bool) {
	if typ == nil || typ.Name() == "" {
		return "", "", false
	}
	pkgPath = typ.PkgPath()
	if pkgPath == "" {
		return "", "", false
	}
	name = typ.Name()
	// Generic instantiations carry their type arguments in Name(); the linker
	// matcher strips them too, so emit the base type name.
	if idx := strings.IndexByte(name, '['); idx > 0 {
		name = name[:idx]
	}
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, " .*/[]") {
		return "", "", false
	}
	return pkgPath, name, true
}

// typePackagePath returns the owning package import path of a named type,
// peeling pointers first so the wall decision matches typeRuleIdentity.
func typePackagePath(typ reflect.Type) string {
	for typ != nil && typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ == nil {
		return ""
	}
	return typ.PkgPath()
}

func shortType(typ reflect.Type) string {
	for typ != nil && typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ == nil {
		return "<nil>"
	}
	if typ.Name() != "" {
		return typ.String()
	}
	return typ.String()
}

func rulesFromMap(rules map[string]Rule) []Rule {
	keys := make([]string, 0, len(rules))
	for key := range rules {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]Rule, 0, len(keys))
	for _, key := range keys {
		out = append(out, rules[key])
	}
	return out
}

// trivialInterfaces are too generic to be useful keep targets: keeping every
// implementation would keep the world. Interfaces with <= 1 method from the
// stdlib protocol packages (io, net/http, context, encoding, crypto) are also
// treated as plumbing by isTrivialInterface.
var trivialInterfaces = map[string]struct{}{
	"error":                      {},
	"fmt.Stringer":               {},
	"fmt.GoStringer":             {},
	"io.Reader":                  {},
	"io.Writer":                  {},
	"io.Closer":                  {},
	"io.ReadCloser":              {},
	"io.ReadWriter":              {},
	"io.Seeker":                  {},
	"io.ReaderAt":                {},
	"io.WriterAt":                {},
	"io.ByteReader":              {},
	"io.ByteScanner":             {},
	"io.RuneReader":              {},
	"context.Context":            {},
	"sort.Interface":             {},
	"encoding.TextMarshaler":     {},
	"encoding.TextUnmarshaler":   {},
	"encoding.BinaryMarshaler":   {},
	"encoding.BinaryUnmarshaler": {},
	"encoding/BinaryMarshaler":   {},
	"json.Marshaler":             {},
	"json.Unmarshaler":           {},
	"reflect.Type":               {},
	"reflect.Value":              {},
	"runtime.Error":              {},
	"os.Signal":                  {},
	"net.Addr":                   {},
	"net.Error":                  {},
	"sync.Locker":                {},
	"hash.Hash":                  {},
	"hash.Hash32":                {},
	"hash.Hash64":                {},
	"flag.Value":                 {},
	"context.CancelFunc":         {},
	"io/fs.FileInfo":             {},
	"io/fs.DirEntry":             {},
	"io/fs.File":                 {},
	"io/fs.FS":                   {},
	"io/fs.ReadDirFS":            {},
	"io/fs.StatFS":               {},
	"io/fs.SubFS":                {},
	"io/fs.ReadFileFS":           {},
	"io/fs.GlobFS":               {},
	"net/http.Handler":           {},
	"net/http.RoundTripper":      {},
	"net/http.CookieJar":         {},
	"net/http.ResponseWriter":    {},
	"net/http.Flusher":           {},
	"net/http.CloseNotifier":     {},
	"net/http.Hijacker":          {},
	"net/http.Pusher":            {},
	"syscall.Sockaddr":           {},
	"syscall.Conn":               {},
	"expvar.Var":                 {},
	"container/heap.Interface":   {},
	"mime/multipart.File":        {},
	"archive/tar.FileInfoNames":  {},
}

// isTrivialInterface reports whether the interface is a ubiquitous protocol
// helper whose implementations are not a meaningful script API surface.
func isTrivialInterface(iface reflect.Type) bool {
	key := shortType(iface)
	if _, ok := trivialInterfaces[key]; ok {
		return true
	}
	// Any single-method interface in net/http / io / context is protocol
	// plumbing, not a script-visible domain object.
	if iface.NumMethod() <= 1 {
		pkgPath := iface.PkgPath()
		if strings.HasPrefix(pkgPath, "net/http") || strings.HasPrefix(pkgPath, "io") ||
			strings.HasPrefix(pkgPath, "context") || strings.HasPrefix(pkgPath, "encoding") ||
			strings.HasPrefix(pkgPath, "crypto") {
			return true
		}
	}
	return false
}
