package java2ssa

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/yaklang/antlr/v4"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	javaparser "github.com/yaklang/yaklang/common/yak/java/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type javaParamSignature struct {
	key string
	typ ssa.Type
}

type javaCallableCandidate struct {
	function     *ssa.Function
	paramTypeKey []string
	paramType    []ssa.Type
	variadic     bool
	static       bool
	order        int
}

// Declarations and calls can be lowered by different file builders. The
// registry lives for one compilation, including across package batches.
type javaCallableRegistry struct {
	mu                   sync.RWMutex
	methodOverloads      map[*ssa.Blueprint]map[string][]*javaCallableCandidate
	constructorOverloads map[*ssa.Blueprint][]*javaCallableCandidate
}

func newJavaCallableRegistry() *javaCallableRegistry {
	return &javaCallableRegistry{
		methodOverloads:      make(map[*ssa.Blueprint]map[string][]*javaCallableCandidate),
		constructorOverloads: make(map[*ssa.Blueprint][]*javaCallableCandidate),
	}
}

func (y *singleFileBuilder) nextJavaStableTemp(prefix string) string {
	y.stableTempCounter++
	if prefix == "" {
		prefix = "tmp"
	}
	return fmt.Sprintf("%s_%d", prefix, y.stableTempCounter)
}

func (y *singleFileBuilder) nextJavaAnonymousClassName(parentName string) string {
	y.stableAnonClassSeq++
	base := ssa.SanitizeStableNamePart(parentName)
	if base == "" {
		base = "anonymous_class"
	}
	return fmt.Sprintf("%s$anonymous_%d", base, y.stableAnonClassSeq)
}

func (y *singleFileBuilder) javaStableCallableName(
	kind string,
	class *ssa.Blueprint,
	methodName string,
	params []javaParamSignature,
	variadic bool,
	raw antlr.ParserRuleContext,
) string {
	ownerName := "unknown_owner"
	if class != nil && class.Name != "" {
		ownerName = class.Name
	}
	paramKey := make([]string, 0, len(params))
	for _, param := range params {
		paramKey = append(paramKey, param.key)
	}
	signature := strings.Join(paramKey, ",")
	if variadic {
		signature += "|variadic"
	}
	seed := strings.Join([]string{
		kind,
		ownerName,
		methodName,
		signature,
		javaContextPosKey(raw),
	}, "|")
	hash := utils.CalcSha1(seed)
	if len(hash) > 12 {
		hash = hash[:12]
	}
	base := fmt.Sprintf(
		"%s_%s_%s",
		ssa.SanitizeStableNamePart(ownerName),
		ssa.SanitizeStableNamePart(methodName),
		hash,
	)
	suffix := y.stableNameCollision[base]
	y.stableNameCollision[base] = suffix + 1
	if suffix > 0 {
		return fmt.Sprintf("%s_%d", base, suffix)
	}
	return base
}

func javaContextPosKey(raw antlr.ParserRuleContext) string {
	if raw == nil || raw.GetStart() == nil {
		return "0:0"
	}
	return fmt.Sprintf("%d:%d", raw.GetStart().GetLine(), raw.GetStart().GetColumn())
}

func (y *singleFileBuilder) collectJavaFormalParameterSignatures(raw javaparser.IFormalParametersContext) ([]javaParamSignature, bool) {
	params := make([]javaParamSignature, 0)
	if y == nil || raw == nil {
		return params, false
	}
	i, _ := raw.(*javaparser.FormalParametersContext)
	if i == nil {
		return params, false
	}

	if i.FormalParameterList() == nil {
		return params, false
	}
	list, _ := i.FormalParameterList().(*javaparser.FormalParameterListContext)
	if list == nil {
		return params, false
	}

	for _, formal := range list.AllFormalParameter() {
		params = append(params, y.collectJavaFormalParameterSignature(formal))
	}
	variadic := false
	if last := list.LastFormalParameter(); last != nil {
		lastParam, isVariadic := y.collectJavaLastFormalParameterSignature(last)
		params = append(params, lastParam)
		variadic = isVariadic
	}
	return params, variadic
}

func (y *singleFileBuilder) collectJavaFormalParameterSignature(raw javaparser.IFormalParameterContext) javaParamSignature {
	sign := javaParamSignature{
		key: "any",
		typ: ssa.CreateAnyType(),
	}
	if y == nil || raw == nil {
		return sign
	}
	i, _ := raw.(*javaparser.FormalParameterContext)
	if i == nil {
		return sign
	}

	return y.javaParameterSignature(i.TypeType(), i.VariableDeclaratorId())
}

func (y *singleFileBuilder) collectJavaLastFormalParameterSignature(raw javaparser.ILastFormalParameterContext) (javaParamSignature, bool) {
	sign := javaParamSignature{
		key: "any",
		typ: ssa.CreateAnyType(),
	}
	if y == nil || raw == nil {
		return sign, false
	}
	i, _ := raw.(*javaparser.LastFormalParameterContext)
	if i == nil {
		return sign, false
	}

	return y.javaParameterSignature(i.TypeType(), i.VariableDeclaratorId()), i.ELLIPSIS() != nil
}

func (y *singleFileBuilder) javaParameterSignature(typeType javaparser.ITypeTypeContext, id javaparser.IVariableDeclaratorIdContext) javaParamSignature {
	var typCtx antlr.ParserRuleContext
	var sourceType ssa.Type
	var text string
	brackets := 0
	if p, ok := id.(*javaparser.VariableDeclaratorIdContext); ok && p != nil {
		brackets = len(p.AllLBRACK())
		typCtx = p
	}
	if typeType != nil {
		text = typeType.GetText()
		// Project imports use their declared name even if the provider
		// has already published a blueprint with other inferred names.
		if key := y.projectTypeImports[text]; key != "" && brackets == 0 {
			return javaParamSignature{key: key, typ: javaImportedParameterType(y.GetProgram(), key)}
		}
		sourceType = y.VisitTypeType(typeType)
		typCtx, _ = typeType.(antlr.ParserRuleContext)
	}
	sourceType = TypeAddBracketLevel(sourceType, brackets)
	return javaParamSignature{key: y.buildJavaTypeSignatureKey(text, sourceType, typCtx), typ: sourceType}
}

// The post-skeleton import pass links declarations before method bodies
// run. Consult the declaring package, even for calls from another file.
func (c *javaCallableCandidate) parameterType(i int) ssa.Type {
	if typ := c.paramType[i]; typ != nil {
		return typ
	}
	if c.function == nil {
		return nil
	}
	return javaImportedParameterType(c.function.GetProgram(), c.paramTypeKey[i])
}

func javaImportedParameterType(p *ssa.Program, key string) ssa.Type {
	dot := strings.LastIndexByte(key, '.')
	if p == nil || dot <= 0 {
		return nil
	}
	typ, _ := p.ReadImportTypeWithPkg(key[:dot], key[dot+1:])
	return typ
}

func (y *singleFileBuilder) buildJavaTypeSignatureKey(sourceTypeText string, typ ssa.Type, ctx antlr.ParserRuleContext) string {
	if typ != nil {
		fullNames := append([]string(nil), typ.GetFullTypeNames()...)
		if len(fullNames) > 0 {
			sort.Strings(fullNames)
			return fullNames[0]
		}
		if kind := typ.GetTypeKind(); kind != ssa.AnyTypeKind {
			if name := strings.TrimSpace(typ.String()); name != "" {
				return name
			}
		}
	}
	sourceTypeText = strings.TrimSpace(sourceTypeText)
	if sourceTypeText != "" {
		return sourceTypeText
	}
	return "unknown@" + javaContextPosKey(ctx)
}

func (y *singleFileBuilder) registerJavaMethodOverload(
	class *ssa.Blueprint,
	methodName string,
	function *ssa.Function,
	params []javaParamSignature,
	variadic bool,
	static ...bool,
) {
	if y == nil || class == nil || function == nil {
		return
	}
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.methodOverloads[class] == nil {
		y.methodOverloads[class] = make(map[string][]*javaCallableCandidate)
	}
	candidate := &javaCallableCandidate{
		function:     function,
		paramTypeKey: make([]string, 0, len(params)),
		paramType:    make([]ssa.Type, 0, len(params)),
		variadic:     variadic,
		static:       len(static) > 0 && static[0],
		order:        y.callableDeclOrder,
	}
	y.callableDeclOrder++
	for _, param := range params {
		candidate.paramTypeKey = append(candidate.paramTypeKey, param.key)
		candidate.paramType = append(candidate.paramType, param.typ)
	}
	y.methodOverloads[class][methodName] = append(y.methodOverloads[class][methodName], candidate)
}

func (y *singleFileBuilder) registerJavaConstructorOverload(
	class *ssa.Blueprint,
	function *ssa.Function,
	params []javaParamSignature,
	variadic bool,
) {
	if y == nil || class == nil || function == nil {
		return
	}
	y.mu.Lock()
	defer y.mu.Unlock()
	candidate := &javaCallableCandidate{
		function:     function,
		paramTypeKey: make([]string, 0, len(params)),
		paramType:    make([]ssa.Type, 0, len(params)),
		variadic:     variadic,
		order:        y.callableDeclOrder,
	}
	y.callableDeclOrder++
	for _, param := range params {
		candidate.paramTypeKey = append(candidate.paramTypeKey, param.key)
		candidate.paramType = append(candidate.paramType, param.typ)
	}
	y.constructorOverloads[class] = append(y.constructorOverloads[class], candidate)
}

// A method reference does not carry the call arguments needed for overload
// selection. Resolve only an unambiguous static declaration.
func (y *singleFileBuilder) staticMethodReference(owner, name string) *ssa.Function {
	class := y.GetBluePrint(owner)
	if class == nil {
		return nil
	}
	y.mu.RLock()
	defer y.mu.RUnlock()
	candidates := y.methodOverloads[class][name]
	if len(candidates) == 1 && candidates[0].static {
		return candidates[0].function
	}
	return nil
}

// Select the overload on the declared type, then look up that
// signature starting at the allocation class (JLS 15.12). A subclass
// can introduce overloads that are not visible through the declared type.
func (y *singleFileBuilder) allocatedMethod(object, allocation ssa.Value, name string, args []ssa.Value) *ssa.Function {
	ctor, ok := ssa.ToCall(allocation)
	if !ok || len(ctor.Args) == 0 {
		return nil
	}
	ref := ctor.GetReference()
	if ref == nil || ref.GetId() != ctor.Args[0] {
		return nil
	}
	concrete, ok := ssa.ToClassBluePrintType(ref.GetType())
	if !ok {
		return nil
	}
	declared, ok := ssa.ToBluePrintType(object.GetType())
	if !ok {
		return nil
	}
	seen := y.javaCandidates(declared, name)
	selected, ambiguous := y.selectBestJavaCallable(seen, args)
	// The type model can miss assignment conversions (e.g. a
	// string literal to an external reference type). A single declared
	// arity match still determines the signature of a valid call.
	if selected == nil && len(seen) == 1 && !seen[0].variadic && len(seen[0].paramType) == len(args) {
		selected = seen[0]
	}
	if selected == nil || selected.static || ambiguous {
		return nil
	}
	for _, method := range y.javaCandidates(concrete, name) {
		if method.static || !slices.Equal(selected.paramTypeKey, method.paramTypeKey) {
			continue
		}
		method.function.Build()
		return method.function
	}
	return nil
}

func (y *singleFileBuilder) javaCandidates(class *ssa.Blueprint, methodName string, staticOnly ...bool) []*javaCallableCandidate {
	candidates := make([]*javaCallableCandidate, 0)
	visited := make(map[*ssa.Blueprint]struct{})
	var own []*javaCallableCandidate
	queue := []*ssa.Blueprint{class}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if current == nil {
			continue
		}
		if _, ok := visited[current]; ok {
			continue
		}
		visited[current] = struct{}{}
		y.mu.RLock()
		for _, candidate := range y.methodOverloads[current][methodName] {
			if len(staticOnly) > 0 && staticOnly[0] && !candidate.static {
				continue
			}
			// A subclass override and its inherited declaration are one
			// signature. Keep unrelated overloads in the candidate set.
			if slices.ContainsFunc(own, func(m *javaCallableCandidate) bool {
				return m.static == candidate.static && slices.Equal(m.paramTypeKey, candidate.paramTypeKey)
			}) {
				continue
			}
			candidates = append(candidates, candidate)
		}
		y.mu.RUnlock()
		if current == class {
			own = candidates
		}
		queue = append(queue, current.GetParentBlueprint()...)
	}

	return candidates
}

func (y *singleFileBuilder) resolveJavaMethodOverload(class *ssa.Blueprint, methodName string, args []ssa.Value, staticOnly ...bool) *ssa.Function {
	if y == nil || class == nil || methodName == "" {
		return nil
	}

	candidates := y.javaCandidates(class, methodName, staticOnly...)
	best, ambiguous := y.selectBestJavaCallable(candidates, args)
	if ambiguous {
		log.Warnf("java overload ambiguous: %s.%s with %d args", class.Name, methodName, len(args))
	}
	if best == nil {
		return nil
	}
	best.function.Build()
	return best.function
}

func (y *singleFileBuilder) resolveJavaConstructorOverload(class *ssa.Blueprint, args []ssa.Value) *ssa.Function {
	if y == nil || class == nil {
		return nil
	}
	y.mu.RLock()
	candidates := slices.Clone(y.constructorOverloads[class])
	y.mu.RUnlock()
	best, ambiguous := y.selectBestJavaCallable(candidates, args)
	if ambiguous {
		log.Warnf("java constructor overload ambiguous: %s with %d args", class.Name, len(args))
	}
	if best == nil {
		return nil
	}
	best.function.Build()
	return best.function
}

func (y *singleFileBuilder) selectBestJavaCallable(
	candidates []*javaCallableCandidate,
	args []ssa.Value,
) (*javaCallableCandidate, bool) {
	var first [1]*javaCallableCandidate
	tied := first[:0]
	bestScore, bestArityDiff := -1, -1
	for _, candidate := range candidates {
		score, arityDiff, ok := y.scoreJavaCallableCandidate(candidate, args)
		if !ok {
			continue
		}
		if len(tied) == 0 || score > bestScore || (score == bestScore && arityDiff < bestArityDiff) {
			tied = tied[:0]
			bestScore = score
			bestArityDiff = arityDiff
		}
		if score == bestScore && arityDiff == bestArityDiff {
			tied = append(tied, candidate)
		}
	}

	// JLS 15.12.2.5: discard every overload with a strictly more specific
	// competitor. Declaration order is the fallback among the remaining ties.
	var best *javaCallableCandidate
	maximal := 0
	for _, candidate := range tied {
		if slices.ContainsFunc(tied, func(other *javaCallableCandidate) bool {
			return other != candidate && javaCallableMoreSpecific(other, candidate)
		}) {
			continue
		}
		maximal++
		if best == nil || candidate.order < best.order {
			best = candidate
		}
	}
	return best, maximal > 1
}

func javaCallableMoreSpecific(a, b *javaCallableCandidate) bool {
	aCount, bCount := len(a.paramType), len(b.paramType)
	if aCount == 0 || bCount == 0 || a.variadic != b.variadic || (!a.variadic && aCount != bCount) {
		return false
	}
	strict := false
	for i := 0; i < max(aCount, bCount); i++ {
		ai, bi := min(i, aCount-1), min(i, bCount-1)
		child, childOK := ssa.ToBluePrintType(a.parameterType(ai))
		parent, parentOK := ssa.ToBluePrintType(b.parameterType(bi))
		if childOK && parentOK {
			if child == parent {
				continue
			}
			if !slices.Contains(child.GetAllParentsBlueprint(), parent) || slices.Contains(parent.GetAllParentsBlueprint(), child) {
				return false
			}
			strict = true
		} else if a.paramTypeKey[ai] != b.paramTypeKey[bi] {
			return false
		}
	}
	return strict
}

func (y *singleFileBuilder) scoreJavaCallableCandidate(candidate *javaCallableCandidate, args []ssa.Value) (int, int, bool) {
	if candidate == nil {
		return 0, 0, false
	}
	paramCount := len(candidate.paramTypeKey)
	argCount := len(args)

	if candidate.variadic {
		if argCount < paramCount-1 {
			return 0, 0, false
		}
	} else if argCount != paramCount {
		return 0, 0, false
	}

	score := 0
	arityDiff := 0
	if candidate.variadic && argCount > paramCount {
		arityDiff = argCount - paramCount
	}

	for idx := 0; idx < argCount; idx++ {
		paramIndex := idx
		if candidate.variadic && paramCount > 0 && paramIndex >= paramCount-1 {
			paramIndex = paramCount - 1
		}

		arg := args[idx]
		argType := ssa.Type(nil)
		if !utils.IsNil(arg) {
			argType = arg.GetType()
		}

		partScore, ok := y.matchJavaTypeForOverload(argType, candidate.parameterType(paramIndex), candidate.paramTypeKey[paramIndex])
		if !ok {
			return 0, 0, false
		}
		score += partScore
	}
	if candidate.variadic {
		score--
	}
	return score, arityDiff, true
}

func (y *singleFileBuilder) matchJavaTypeForOverload(argType ssa.Type, paramType ssa.Type, paramKey string) (int, bool) {
	if argType == nil || argType.GetTypeKind() == ssa.AnyTypeKind {
		return 1, true
	}
	if paramType == nil || paramType.GetTypeKind() == ssa.AnyTypeKind {
		return 1, true
	}
	if argType.GetTypeKind() == ssa.NullTypeKind {
		switch paramType.GetTypeKind() {
		case ssa.BooleanTypeKind, ssa.NumberTypeKind:
			return 0, false
		default:
			return 2, true
		}
	}
	// Java class arguments use nominal assignment conversion. Structural
	// equality would tie unrelated marker classes, and a symmetric type
	// comparison would allow narrowing to a subclass without a cast.
	if from, ok := ssa.ToBluePrintType(argType); ok && from != nil {
		if to, ok := ssa.ToBluePrintType(paramType); ok && to != nil {
			if from == to {
				return 8, true
			}
			if slices.Contains(from.GetAllParentsBlueprint(), to) || slices.Contains(from.GetAllInterfaceBlueprints(), to) {
				return 6, true
			}
			if argKey := y.buildJavaTypeSignatureKey("", argType, nil); argKey == paramKey && strings.Contains(argKey, ".") {
				return 5, true
			}
			if paramKey == "java.lang.Object" {
				return 2, true
			}
			return 0, false
		}
	}
	if ssa.TypeEqual(argType, paramType) {
		return 8, true
	}
	if ssa.TypeCompare(argType, paramType) || ssa.TypeCompare(paramType, argType) {
		return 6, true
	}

	argKey := y.buildJavaTypeSignatureKey("", argType, nil)
	if argKey == paramKey {
		return 5, true
	}
	if javaSimpleTypeName(argKey) == javaSimpleTypeName(paramKey) {
		return 3, true
	}
	return 0, false
}

func javaSimpleTypeName(name string) string {
	if idx := strings.LastIndex(name, "."); idx >= 0 && idx < len(name)-1 {
		return name[idx+1:]
	}
	return name
}

// The primitive wrapper parsers have fixed return types across their
// overloads. Keep the call and use that type when resolving its consumers.
func (y *singleFileBuilder) javaPrimitiveParserType(object ssa.Value, method string) ssa.Type {
	var owner, primitive string
	switch method {
	case "parseInt", "parseUnsignedInt":
		owner, primitive = "Integer", "int"
	case "parseLong", "parseUnsignedLong":
		owner, primitive = "Long", "long"
	case "parseShort":
		owner, primitive = "Short", "short"
	case "parseByte":
		owner, primitive = "Byte", "byte"
	case "parseFloat":
		owner, primitive = "Float", "float"
	case "parseDouble":
		owner, primitive = "Double", "double"
	case "parseBoolean":
		owner, primitive = "Boolean", "boolean"
	default:
		return nil
	}
	qualified := "java.lang." + owner
	if !ssa.UnresolvedPath(object, "java", "lang", owner) {
		if class, ok := ssa.ToBluePrintType(object.GetType()); ok && ssa.SameValue(class.Container(), object) {
			if !slices.Contains(class.GetFullTypeNames(), qualified) {
				return nil
			}
		} else if !ssa.UnresolvedPath(object, owner) ||
			(len(y.fullTypeNameMap[owner]) != 0 && strings.Join(y.fullTypeNameMap[owner], ".") != qualified) {
			return nil
		}
	}
	var typ ssa.Type
	switch primitive {
	case "boolean":
		typ = ssa.CreateBooleanType()
	case "byte":
		typ = ssa.CreateByteType()
	default:
		typ = ssa.CreateNumberType()
	}
	typ.AddFullTypeName(primitive)
	return typ
}

func (y *singleFileBuilder) callJavaConstructorWithOverload(
	class *ssa.Blueprint,
	args []ssa.Value,
	withDeferDestructor bool,
) ssa.Value {
	if y == nil || class == nil {
		return nil
	}
	if len(args) == 0 {
		return y.ClassConstructor(class, args)
	}
	constructor := y.resolveJavaConstructorOverload(class, args[1:])
	if constructor == nil {
		if withDeferDestructor {
			return y.ClassConstructor(class, args)
		}
		method := class.GetMagicMethod(ssa.Constructor, y.FunctionBuilder)
		call := y.NewCall(method, args)
		y.EmitCall(call)
		return call
	}
	call := y.NewCall(constructor, args)
	y.EmitCall(call)
	call.SetType(class)
	if withDeferDestructor {
		destructor := class.GetMagicMethod(ssa.Destructor, y.FunctionBuilder)
		deferCall := y.NewCall(destructor, []ssa.Value{call})
		y.EmitDefer(deferCall)
	}
	return call
}

func (y *singleFileBuilder) extractJavaBlueprintFromValue(value ssa.Value) *ssa.Blueprint {
	if y == nil || utils.IsNil(value) {
		return nil
	}
	if class, ok := ssa.ToClassBluePrintType(value.GetType()); ok {
		return class
	}
	if un, ok := ssa.ToUndefined(value); ok {
		return y.GetBluePrint(un.GetName())
	}
	return nil
}

func (y *singleFileBuilder) readJavaMethod(object, key ssa.Value, resolved *ssa.Function) ssa.Value {
	if resolved == nil {
		return y.ReadMemberCallMethod(object, key)
	}
	typ, ok := ssa.ToFunctionType(resolved.GetType())
	if !ok || !typ.IsMethod {
		return resolved
	}
	// A call result can have an exact overload even before the generic
	// member lookup knows its target. Only bind a fresh, local placeholder.
	fresh := !utils.IsNil(object) && object.GetOpcode() == ssa.SSAOpcodeCall && object.GetFunc() == y.Function
	if fresh {
		_, exists := ssa.GetLatestMemberByKey(object, key)
		fresh = !exists
	}
	bound := y.ReadMemberCallMethod(object, key)
	if !utils.IsNil(bound) && ssa.SameValue(ssa.GetLatestObject(bound), object) {
		ref := bound.GetReference()
		if ssa.SameValue(ref, resolved) {
			return bound
		}
		if fresh && utils.IsNil(ref) && bound.GetFunc() == y.Function && len(bound.GetUsers()) == 0 {
			if member, ok := ssa.ToUndefined(bound); ok {
				member.Kind = ssa.UndefinedMemberValid
				member.SetTypeExact(typ)
				ssa.Point(member, resolved)
				return member
			}
		}
	}
	// One receiver can invoke multiple overloads. Each invocation must keep
	// its own binding so a later call cannot change the earlier call's target.
	name, _ := ssa.CombineMemberCallVariableName(object, key)
	proxy := y.EmitUndefined(name)
	proxy.Kind = ssa.UndefinedMemberValid
	proxy.SetTypeExact(typ)
	ssa.AddObjectKeyPair(proxy, object, key)
	ssa.Point(proxy, resolved)
	return proxy
}
