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
}

type runtimeCollector struct {
	opts RuntimeOptions

	queue  []queuedType
	seen   map[reflect.Type]struct{}
	depth  map[reflect.Type]int
	rules  map[string]Rule
	ifaces map[reflect.Type]struct{}

	candidates map[reflect.Type]struct{}
	ifaceDepth map[reflect.Type]int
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
		seen:       make(map[reflect.Type]struct{}),
		depth:      make(map[reflect.Type]int),
		rules:      make(map[string]Rule),
		ifaces:     make(map[reflect.Type]struct{}),
		candidates: make(map[reflect.Type]struct{}),
		ifaceDepth: make(map[reflect.Type]int),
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
		c.enqueueFunc(value.Type(), 0, "global "+name, true)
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
		// concrete candidates were discovered; iterate to a fixpoint.
		progress := false
		for iface := range c.ifaces {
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
	if typ == nil {
		return
	}
	// A named composite type can declare methods of its own
	// (`type Values []*Value`, `type Header map[string][]string`). Keep it
	// reflectable AND continue into its element types.
	if isNamedConcrete(typ) {
		c.enqueueNamed(typ, depth, origin)
	}
	// Peel value wrappers. Map keys and values are both reachable from scripts.
	for {
		switch typ.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Chan:
			typ = typ.Elem()
			continue
		case reflect.Map:
			c.enqueue(typ.Key(), depth, origin)
			typ = typ.Elem()
			continue
		}
		break
	}
	if typ == nil {
		return
	}

	if typ.Kind() == reflect.Interface {
		c.enqueueInterface(typ, depth, origin)
		return
	}
	if typ.Kind() == reflect.Func {
		c.enqueueFunc(typ, depth, origin, false)
		return
	}
	if isNamedConcrete(typ) {
		c.enqueueNamed(typ, depth, origin)
	}
}

func isNamedConcrete(typ reflect.Type) bool {
	return typ != nil && typ.Kind() != reflect.Interface && typ.Kind() != reflect.Func &&
		typ.Name() != "" && typ.PkgPath() != ""
}

func (c *runtimeCollector) enqueueNamed(typ reflect.Type, depth int, origin string) {
	if _, ok := c.seen[typ]; ok {
		return
	}
	c.seen[typ] = struct{}{}
	c.depth[typ] = depth
	c.candidates[typ] = struct{}{}
	c.queue = append(c.queue, queuedType{typ: typ, depth: depth, origin: origin})
}

// visit inspects one concrete, named type reached from the script-engine API.
func (c *runtimeCollector) visit(item queuedType) {
	typ := item.typ
	pkgPath, name, ok := typeRuleIdentity(typ)
	if !ok {
		return
	}

	blocked := c.opts.Wall.Blocks(pkgPath)
	kept := c.opts.Directives.Kept(pkgPath, name)
	denied := c.opts.Directives.Denied(pkgPath, name)

	if (blocked && !kept) || denied {
		if blocked && !kept {
			c.stats.BlockedTypes[pkgPath]++
		}
		// An explicitly walled internal domain must not leak its implementation
		// types either. Denied-but-not-walled types still expand: only the type
		// rule itself is suppressed, its method returns remain script-reachable.
		if !blocked && item.depth < c.opts.Depth {
			c.expandMethods(typ, item.depth, item.origin)
		}
		return
	}

	if numMethods(typ) > 0 {
		c.addRule(typ, item.origin)
		if item.depth < c.opts.Depth {
			c.expandMethods(typ, item.depth, item.origin)
		}
	}
}

func (c *runtimeCollector) enqueueInterface(iface reflect.Type, depth int, origin string) {
	if _, ok := c.ifaces[iface]; ok {
		return
	}
	c.ifaces[iface] = struct{}{}
	if _, ok := c.ifaceDepth[iface]; !ok {
		c.ifaceDepth[iface] = depth
	}
	trivial := iface.NumMethod() == 0 || isTrivialInterface(iface)
	if trivial {
		c.stats.SkippedTrivial++
	}
	// Method signatures of EVERY interface are script-visible: a script calls
	// methods on the concrete value it receives, so the return types of the
	// interface contract are part of the API surface (e.g. reflect.Type.Kind()).
	// Implementation resolution is only meaningful for non-trivial interfaces.
	if depth < c.opts.Depth {
		for i := 0; i < iface.NumMethod(); i++ {
			method := iface.Method(i)
			c.enqueueFunc(method.Type, depth+1, fmt.Sprintf("interface %s.%s", shortType(iface), method.Name), true)
		}
	}
	if !trivial {
		c.resolveInterface(iface)
	}
}

func (c *runtimeCollector) enqueueFunc(fn reflect.Type, depth int, origin string, skipReceiver bool) {
	if fn.Kind() != reflect.Func {
		return
	}
	start := 0
	if skipReceiver && fn.NumIn() > 0 {
		start = 1
	}
	for i := start; i < fn.NumIn(); i++ {
		c.enqueueParam(fn.In(i), depth, origin)
	}
	for i := 0; i < fn.NumOut(); i++ {
		c.enqueue(fn.Out(i), depth, origin)
	}
}

// enqueueParam records the value types a callback receives. Callback parameters
// are the main way script-visible domain objects enter a script (mitm, crawler,
// fuzz hooks, ...), so they are part of the API signature closure. A callback's
// own return values are supplied by the script, not received, so they are not
// expanded.
func (c *runtimeCollector) enqueueParam(param reflect.Type, depth int, origin string) {
	if param == nil {
		return
	}
	if inner, ok := asFuncType(param); ok {
		c.enqueueCallbackParams(inner, depth, origin)
		return
	}
	c.enqueue(param, depth, origin)
}

func (c *runtimeCollector) enqueueCallbackParams(fn reflect.Type, depth int, origin string) {
	if fn == nil || fn.Kind() != reflect.Func {
		return
	}
	for i := 0; i < fn.NumIn(); i++ {
		param := fn.In(i)
		if fn.IsVariadic() && i == fn.NumIn()-1 && param.Kind() == reflect.Slice {
			param = param.Elem()
		}
		c.enqueueParam(param, depth, origin)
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

func (c *runtimeCollector) expandMethods(typ reflect.Type, depth int, origin string) {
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
			c.enqueueFunc(method.Type, depth+1,
				fmt.Sprintf("method %s.%s", shortType(typ), method.Name), true)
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
	if c.opts.Wall.Blocks(pkgPath) && !c.opts.Directives.Kept(pkgPath, name) {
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

// RuntimeMinimumRules is the explicit, small engine/framework guardrail list.
//
// Keep this list minimal: every entry must be justified by an empirical
// runtime test, and Source 1 already covers the concrete script-facing types.
func RuntimeMinimumRules() []Rule {
	return []Rule{
		{
			Keep:   linkfilter.KeepRule{Kind: linkfilter.KeepRulePackageSubtree, Package: "github.com/yaklang/gorm"},
			Source: SourceRuntimeMinimum,
			Details: []string{
				"gorm resolves model hooks and its own association/statement helpers through raw reflection",
			},
		},
		{
			Keep:   linkfilter.KeepRule{Kind: linkfilter.KeepRulePackageSubtree, Package: "github.com/yaklang/goja"},
			Source: SourceRuntimeMinimum,
			Details: []string{
				"goja bridges JavaScript values to Go host objects through raw reflection",
			},
		},
		{
			Keep:   linkfilter.KeepRule{Kind: linkfilter.KeepRulePackage, Package: "github.com/yaklang/yaklang/common/pcapx/pcapdb"},
			Source: SourceRuntimeMinimum,
			Details: []string{
				"pcapdb.ExportsWithManager hands out *DatabaseHandle leases through an alternate export table (MustPass harness and embedders); a package keep covers every lease/query type",
			},
		},
		{
			Keep:   linkfilter.KeepRule{Kind: linkfilter.KeepRuleType, Package: "os", Type: "ProcessState"},
			Source: SourceRuntimeMinimum,
			Details: []string{
				"os/exec.Cmd.Process and ProcessState are exported struct fields; scripts call ExitCode()/Success() on the process result",
			},
		},
		{
			Keep:   linkfilter.KeepRule{Kind: linkfilter.KeepRuleType, Package: "github.com/yaklang/javajive/classparser", Type: "ClassObject"},
			Source: SourceRuntimeMinimum,
			Details: []string{
				"yso.* returns *javaclassparser.ClassObject to scripts; the third-party package cannot carry an in-repo //yak:reflect-keep directive",
			},
		},
	}
}
