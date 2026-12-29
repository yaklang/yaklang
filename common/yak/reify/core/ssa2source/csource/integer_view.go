package csource

import (
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// valueNameUse counts the occurrences of one value name in a rendered body.
type valueNameUse struct {
	all           int
	integer       int
	pointer       int
	writes        int
	compared      bool
	integerTyped  int
	integerTarget *CType
	integerMixed  bool
	edges         int
}

// valueNameScanner visits temporary and stack-slot names without collecting
// a slice of all matches. Offsets refer to the original C text.
type valueNameScanner struct {
	start, end int
}

func (s *valueNameScanner) next(text string) bool {
	for i := s.end; i < len(text); i++ {
		if text[i] != 'v' && text[i] != 's' || i > 0 && isIdentifierByte(text[i-1]) {
			continue
		}
		slot := text[i] == 's'
		digits := i + 1
		if slot {
			if !strings.HasPrefix(text[i:], "slot_") {
				continue
			}
			digits = i + len("slot_")
		}
		end := digits
		for end < len(text) {
			c := text[end]
			if !(c >= '0' && c <= '9' || slot && c >= 'a' && c <= 'f') {
				break
			}
			end++
		}
		if end > digits && (end == len(text) || !isIdentifierByte(text[end])) {
			s.start, s.end = i, end
			return true
		}
	}
	return false
}

// viewCount reports how many declarations the votes have changed.
func (e *ssaEmitter) viewCount() int {
	spills := 0
	for _, slot := range e.locals {
		if slot.spill.active {
			spills++
		}
	}
	return spills + len(e.savedOrigins) + len(e.absoluteNames) + len(e.integerViews) + len(e.integerNames) + len(e.pointerViews) + len(e.derefViews)
}

// sharedValueNames counts live definitions that write the same C variable.
// A value-numbering alias merely reads the canonical name; it is not a write.
func (e *ssaEmitter) sharedValueNames() map[string]bool {
	counts := make(map[string]int, len(e.written))
	for id, name := range e.written {
		if len(e.live[id]) != 0 && e.aliasIDs[id] == 0 {
			counts[name]++
		}
	}
	shared := make(map[string]bool, len(counts))
	for name, count := range counts {
		if count > 1 {
			shared[name] = true
		}
	}
	return shared
}

// planIntegerViews reads the body of a trial pass and notes the values whose
// every occurrence is the operand of an integer cast. A pointer value that only
// ever feeds integer arithmetic does not need a pointer declaration: declaring
// it at the width the readers want removes the cast at every occurrence, and
// the write sites then carry the one conversion the declaration performs.
func (e *ssaEmitter) planIntegerViews(body string) {
	if body == "" || e.written == nil {
		return
	}
	counts := make(map[string]*valueNameUse)
	shared := e.sharedValueNames()
	var match valueNameScanner
	for match.next(body) {
		name := body[match.start:match.end]
		count := counts[name]
		if count == nil {
			count = &valueNameUse{}
			counts[name] = count
		}
		count.all++
		switch {
		case match.end < len(body) && body[match.end] == ')' && integerCastBefore(body, match.start):
			count.integer++
		case pointerCastAround(body, match.start, match.end):
			count.pointer++
		case strings.HasPrefix(body[match.end:], " == ") || strings.HasPrefix(body[match.end:], " != "):
			// A direct comparison is not a dereference. A trial expression
			// may have visited a memory operand more than once.
			count.compared = true
		case assignedAt(body, match.end):
			count.writes++
		}
	}
	for id, name := range e.written {
		count := counts[name]
		if count != nil && count.all == 2 && count.writes == 1 && count.integer <= 1 && !shared[name] {
			if !e.planSingleIntegerRead(id) {
				e.planNarrowIntegerRead(id)
			}
		}
		if count == nil || count.integer < 2 || count.integer <= count.writes {
			// Converting many pointer writes costs more than the saved reads.
			continue
		}
		if shared[name] {
			if _, temporary := parseValueName(name); temporary && count.all == count.integer+count.writes && pointerCType(e.declNameTypes[name]) {
				e.integerNames[name] = true
			}
			continue
		}
		if count.integer <= count.all-count.integer-count.writes {
			// A pointer read stays a cast per occurrence, so the integer view
			// is only worth taking when the integer reads outnumber them.
			continue
		}
		if typ := e.valueType(id); typ == nil || !pointerCType(typ) {
			continue
		}
		e.integerViews[id] = true
	}
	e.planFrameArguments(body, counts, shared)
	e.planAbsoluteViews()
	e.planPointerSpills(counts)
	e.planDerefPointees(counts, shared)
	e.planPointerViews(counts, shared)
	for id, name := range e.valueNames {
		if pointee, ok := e.derefPointees[name]; ok {
			// A link cursor can reuse the name of its initial load.
			// Keep the load itself a void * read. Widening its pointee
			// would read the slot through a different aliasing type.
			if pointee == "void *" && e.loadResultIDs[id] && e.elementUses[name].count == 0 {
				continue
			}
			e.derefViews[id] = pointee
		}
	}
	for id, name := range e.written {
		if _, ok := e.derefViews[id]; ok {
			continue
		}
		if pointee, ok := e.derefPointees[name]; ok {
			if pointee == "void *" && e.loadResultIDs[id] && e.elementUses[name].count == 0 {
				continue
			}
			e.derefViews[id] = pointee
		}
	}
}

// Infer a pointee for a loaded address only when all reads of the
// resulting name are compatible memory accesses. Never change a shared
// declaration or replace a concrete type from the model.
func (e *ssaEmitter) planDerefPointees(counts map[string]*valueNameUse, shared map[string]bool) {
	e.derefPointees = make(map[string]string)
	e.derefViews = make(map[int64]string)
	for id, name := range e.written {
		if shared[name] {
			continue
		}
		use := e.elementUses[name]
		if e.phiValues[id] && (use.pointee == "uint8_t" || use.anyPointee == "uint8_t" || use.anyPointee == "!conflict") && e.planLinkCursor(id, shared) {
			e.derefPointees[name] = "void *"
			continue
		}
		if e.phiValues[id] && use.anyPointee != "" && use.anyPointee != "!conflict" && use.count >= 1 {
			e.planByteCursor(id, shared, use.anyPointee)
			continue
		}
		if !e.loadResultIDs[id] {
			continue
		}
		count := counts[name]
		if use.pointee == "" || count == nil || count.compared || count.all-count.writes != use.count {
			continue
		}
		decl := e.declNameTypes[name]
		if decl != nil && decl.Kind == TypePointer && decl.Elem != nil && decl.Elem.Kind != TypeVoid {
			continue
		}
		// A recovered field can supply a concrete pointer even when the
		// register holding the load is still declared as void *.
		if fx := e.loadResults[id]; fx != nil && fx.Address != nil {
			info := e.analyze(fx.Address, 0)
			if t := e.lvalueType(info, nil); t != nil && t.Kind == TypePointer && t.Elem != nil && t.Elem.Kind != TypeVoid {
				continue
			}
		}
		e.derefPointees[name] = use.pointee
	}
}

// A cursor's inferred stride overrides aggregate recovery in this function
// only. The model is shared by all renderers, including concurrent ones.
func (e *ssaEmitter) markByteCursor(id int64) {
	if e.model == nil || e.model.Recovered[id] == nil {
		return
	}
	if e.byteCursors == nil {
		e.byteCursors = make(map[int64]bool)
	}
	e.byteCursors[id] = true
}

func (e *ssaEmitter) recoveredType(id int64) *CType {
	if e.model == nil || e.byteCursors[id] {
		return nil
	}
	return e.model.Recovered[id]
}

// Repeated byte accesses through a loop cursor establish its stride.
// Give each private increment the same type so a backedge copy can
// still use the cursor's declaration. Leave shared updates alone.
func (e *ssaEmitter) planByteCursor(id int64, shared map[string]bool, pointee string) {
	if e.model == nil || e.model.HasDWARF || e.p.pointerSize != 8 || !e.untypedPointer(id) {
		return
	}
	phi, ok := ssa.ToPhi(e.instructionValue(id))
	if !ok {
		return
	}
	var steps []string
	for _, edge := range phi.Edge {
		op, ok := ssa.ToBinOp(e.instructionValue(edge))
		if !ok || op.Op != ssa.OpAdd || op.X != id {
			continue
		}
		n, ok := constInt(e.instructionValue(op.Y))
		name := e.valueName(edge)
		if !ok || n != 1 || shared[name] || e.aliasIDs[edge] != 0 || !e.untypedPointer(edge) || len(e.live[edge]) != 1 {
			return
		}
		steps = append(steps, name)
	}
	if len(steps) == 0 {
		return
	}
	e.derefPointees[e.valueName(id)] = pointee
	e.derefViews[id] = pointee
	e.markByteCursor(id)
	for _, name := range steps {
		e.derefPointees[name] = pointee
	}
	for _, edge := range phi.Edge {
		if op, ok := ssa.ToBinOp(e.instructionValue(edge)); ok && op.Op == ssa.OpAdd && op.X == id {
			e.derefViews[edge] = pointee
			e.markByteCursor(edge)
		}
	}
}

// planPointerViews takes the other direction: a value the body always casts to
// a pointer does not need an integer declaration. The pointer type is what the
// readers state, and an integer declaration would keep one cast per reader.
func (e *ssaEmitter) planPointerViews(counts map[string]*valueNameUse, shared map[string]bool) {
	for id, name := range e.written {
		if shared[name] {
			continue
		}
		if _, dereferenced := e.derefPointees[name]; dereferenced {
			// The dereference states the pointee type; a void pointer would
			// leave the access untyped.
			continue
		}
		count := counts[name]
		if count == nil || count.pointer < 1 {
			continue
		}
		// On a tie keep the original integer declaration. A pointer view
		// would trade the conversions at its readers for conversions at writes.
		if other := count.all - count.pointer - count.writes; count.pointer <= other {
			continue
		}
		if typ := e.valueType(id); typ == nil || !integerCType(typ) {
			continue
		}
		e.pointerViews[id] = true
	}
}

// pointerCastAround reports that a name is the whole operand of a pointer
// cast: the reader already states the pointer type it wants.
func pointerCastAround(body string, start, end int) bool {
	if end >= len(body) || body[end] != ')' {
		return false
	}
	if start < 2 || !strings.HasSuffix(body[:start], ")(") {
		return false
	}
	open := strings.LastIndex(body[:start-2], "(")
	if open < 0 {
		return false
	}
	return strings.HasSuffix(strings.TrimSpace(body[open+1:start-2]), "*")
}

// assignedAt reports that the text at the end of a name is the left side of an
// assignment: the value is being written, not read.
func assignedAt(body string, end int) bool {
	for end < len(body) && body[end] == ' ' {
		end++
	}
	if end >= len(body) || body[end] != '=' {
		return false
	}
	return end+1 >= len(body) || body[end+1] != '='
}

// integerCastPattern matches the cast the integer view renders.
var integerCastPattern = regexp.MustCompile(`\((?:u?int(?:8|16|32|64|128)_t)\)\($`)

// integerCastBefore reports that the text at start is the operand of an
// integer cast: the reader converts the value to an integer, so the value can
// carry that width itself.
func integerCastBefore(body string, start int) bool {
	if start < len("(int8_t)(") || !strings.HasSuffix(body[:start], "_t)(") {
		return false
	}
	from := start - 32
	if from < 0 {
		from = 0
	}
	return integerCastPattern.MatchString(body[from:start])
}

// integerViewType is the declaration the integer view needs. The value carries
// a 64-bit register that holds an address or an offset, so the declaration uses
// the pointer-sized integer type.
func integerViewType() *CType {
	return &CType{Kind: TypeUInt, Bits: 64, Size: 8, Alias: "uintptr_t"}
}

// derefViewType builds the declaration for a recovered pointee spelling.
func derefViewType(pointee string) *CType {
	if pointee == "void *" {
		return &CType{Kind: TypePointer, Bits: 64, Size: 8, Elem: voidPointerCType()}
	}
	return &CType{Kind: TypePointer, Bits: 64, Size: 8, Alias: pointee + " *"}
}

// resetEmissionPass retires everything one body pass registers. The planning
// tables stay: names, types, inlining and layouts are answers for the whole
// function, not for one pass.
func (e *ssaEmitter) resetEmissionPass(sourceRanges int) {
	e.body.Reset()
	e.copySites = e.copySites[:0]
	// Cached names refer to assignments in the discarded body. Reusing
	// one at its own definition would turn the assignment into x = x.
	clear(e.cseValues)
	// Both sides of the access count comparison must describe this pass.
	// Discard reads from the previous body along with its assignments.
	clear(e.elementUses)
	clear(e.written)
	e.lineNotes = nil
	e.pendingSource = nil
	e.startEmitted = false
	e.edgeTemps = e.edgeTemps[:0]
	// Cached addresses include expression text from the old declarations.
	e.resetAddrCache()
	if len(e.sourceRanges) > sourceRanges {
		e.sourceRanges = e.sourceRanges[:sourceRanges]
	}
}

// voidPointerCType is the type a value takes when every reader casts it to a
// pointer.
func voidPointerCType() *CType {
	return &CType{Kind: TypePointer, Bits: 64, Size: 8, Elem: &CType{Kind: TypeVoid}}
}

// planDeclNameTypes records one declaration per spelling. Parameters and
// locals take precedence, then the lowest value ID owns a shared spelling.
func (e *ssaEmitter) planDeclNameTypes() []int64 {
	// The plan already needs sorted IDs. Compact adjacent duplicates instead
	// of building a second map for each rendering pass.
	ids := make([]int64, 0, len(e.named)+len(e.valueNames))
	for id := range e.named {
		ids = append(ids, id)
	}
	// Include operands that only the final declaration safety net sees.
	for id := range e.valueNames {
		ids = append(ids, id)
	}
	if e.fn != nil {
		for _, blockID := range e.fn.Blocks {
			block, ok := e.getBlock(blockID)
			if !ok {
				continue
			}
			ids = append(ids, block.Phis...)
			ids = append(ids, block.Insts...)
		}
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	e.assignDeclNameTypes(ids)
	return ids
}

// Declaration owners and their order are fixed by SSA and coalescing.
// Subsequent passes can change their types without sorting the IDs again.
func (e *ssaEmitter) assignDeclNameTypes(ids []int64) {
	e.declNameTypes = reuseMap(e.declNameTypes, len(ids)+len(e.params)+len(e.locals))
	for _, param := range e.params {
		if param != nil && param.Name != "" && param.Type != nil {
			e.declNameTypes[param.Name] = param.Type
		}
	}
	for _, local := range e.locals {
		if local.Name != "" && local.Local.Type != nil {
			e.declNameTypes[local.Name] = local.declarationType()
		}
	}
	for _, id := range ids {
		name := e.valueName(id)
		if name == "" || name == "0" || name == "frame" {
			continue
		}
		if _, taken := e.declNameTypes[name]; taken {
			continue
		}
		typ := e.valueType(id)
		if e.integerNames[name] || (integerCType(typ) && typ.Alias != "size_t" && e.p.pointerSize == 8 && callResultInt(e.fn, id)) {
			typ = integerViewType()
		} else if pointee, ok := e.derefPointees[name]; ok {
			typ = derefViewType(pointee)
		}
		e.declNameTypes[name] = typ
	}
	e.descriptorResults()
}

// callResultInt reports a value whose only definition is a call and whose
// declared C type is a plain integer: a call returns a machine word, so the
// temporary is spelled as one instead of an integer type the call never had.
func callResultInt(fn *ssa.Function, id int64) bool {
	if fn == nil {
		return false
	}
	value, ok := fn.GetValueById(id)
	if !ok || value == nil {
		return false
	}
	if _, call := value.(*ssa.Call); !call {
		return false
	}
	switch value.GetType().GetTypeKind() {
	case ssa.NumberTypeKind:
		return true
	}
	return false
}

// Copy coalescing can leave a register declared as a pointer even when
// every remaining read converts it back to an unsigned machine word.
// Check the final name, including assignments from different branches.
func (e *ssaEmitter) recoverWordCopies(firstRange int) {
	if e.p == nil || e.p.pointerSize != 8 || e.model == nil || e.model.HasDWARF {
		return
	}
	body := e.body.String()
	if !strings.Contains(body, " = (void *)(") {
		return
	}
	type uses struct {
		reads, writes int
		reject        bool
		edits         []textEdit
	}
	seen := make(map[string]*uses)
	var match valueNameScanner
	for match.next(body) {
		i, end := match.start, match.end
		name := body[i:end]
		if name[0] != 'v' || !isVoidPointerCType(e.declNameTypes[name]) {
			continue
		}
		u := seen[name]
		if u == nil {
			u = &uses{}
			seen[name] = u
		}
		if u.reject {
			continue
		}
		start := strings.LastIndexByte(body[:i], '\n') + 1
		tail, _, _ := strings.Cut(body[end:], "\n")
		line := body[start : end+len(tail)]
		if strings.ContainsAny(line, "\"'") || strings.Contains(line, "/*") || strings.Contains(line, "//") {
			u.reject = true
			continue
		}
		if rhs, ok := strings.CutPrefix(tail, " = "); ok && strings.TrimSpace(body[start:i]) == "" {
			edits, ok := e.wordCopyEdits(end+len(" = "), rhs)
			if !ok {
				u.reject = true
				continue
			}
			u.edits = append(u.edits, edits...)
			u.writes++
			continue
		}
		prefix := wordReadPrefix(body[:i], tail)
		readBefore := body[start : i-len(prefix)]
		if prefix == "" || strings.Contains(readBefore, "(*") || strings.HasSuffix(readBefore, "*)") {
			u.reject = true
			continue
		}
		u.edits = append(u.edits, textEdit{start: i - len(prefix), end: end + 1, text: name})
		u.reads++
	}
	var edits []textEdit
	for name, u := range seen {
		if u.reject || u.writes == 0 || u.reads < 2 {
			continue
		}
		e.declNameTypes[name] = integerViewType()
		for id, written := range e.written {
			if written == name {
				e.integerViews[id] = true
			}
		}
		for id, rendered := range e.valueNames {
			if rendered == name {
				e.integerViews[id] = true
			}
		}
		edits = append(edits, u.edits...)
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	e.editBody(firstRange, edits)
}

// Edit only the cast and its parentheses. Arguments can contain other
// names with independent edits and source ranges.
func (e *ssaEmitter) wordCopyEdits(start int, rhs string) ([]textEdit, bool) {
	text, ok := strings.CutSuffix(rhs, ";")
	if !ok {
		return nil, false
	}
	// Address recovery can represent a negated, masked register as a
	// byte pointer. The mask already gives the negation an unsigned word
	// operand. Remove only its pointer wrapper, leaving inner edits disjoint.
	const bytePointer = "(uint8_t *)"
	if strings.HasPrefix(text, "("+bytePointer+"(") && strings.HasSuffix(text, "))") {
		inner, ok := castOperand(stripOuterParens(text), bytePointer)
		neg, negative := strings.CutPrefix(stripOuterParens(inner), "-")
		if !ok || !negative || !maskedWord(neg) {
			return nil, false
		}
		last := start + len(text) - 2
		return []textEdit{{start: start, end: start + len(bytePointer) + 2}, {start: last, end: last + 2}}, true
	}
	const prefix = "(void *)"
	end := start + len(prefix)
	if _, ok := castOperand(text, prefix+"(uintptr_t)"); ok {
		return []textEdit{{start: start, end: end}}, true
	}
	inner, ok := castOperand(text, prefix)
	if !ok {
		return nil, false
	}
	if constantCastFits(integerViewType(), inner) {
		last := start + len(text) - 1
		return []textEdit{{start: start, end: end + 1}, {start: last, end: last + 1}}, true
	}
	name, _, call := strings.Cut(inner, "(")
	if !call || !validIdentifier(name) {
		return nil, false
	}
	if _, ok := castOperand(inner, name); !ok && inner != name+"()" {
		return nil, false
	}
	// Only the fallback declarations guarantee a uint64_t return here.
	if slices.Contains(e.wordExterns, name) {
		last := start + len(text) - 1
		return []textEdit{{start: start, end: end + 1}, {start: last, end: last + 1}}, true
	}
	return []textEdit{{start: start, end: end, text: "(uintptr_t)"}}, true
}

// A postfix operator binds before the cast: (uint64_t)(v1)[i] converts
// the element, not the address. Accept only known expression boundaries.
func wordReadPrefix(before, tail string) string {
	after, ok := strings.CutPrefix(tail, ")")
	after = strings.TrimLeft(after, " \t")
	if !ok || after == "" || !strings.ContainsRune(");,=&|!<>", rune(after[0])) {
		return ""
	}
	for _, prefix := range []string{"(uint64_t)(", "(uintptr_t)("} {
		if strings.HasSuffix(before, prefix) {
			return prefix
		}
	}
	return ""
}

// A narrow load can inherit void * from a register copy. When the only
// use is an inlined pointer cast read back as an integer, keep the
// original load width and bypass just that pointer copy.
// A pointer-typed local that is written once and read once through an
// integer cast carries no pointer meaning. Declare it at the cast width so
// both the assignment and the read lose their conversions.
func (e *ssaEmitter) planSingleIntegerRead(id int64) bool {
	typ := e.valueType(id)
	if typ == nil || !pointerCType(typ) {
		return false
	}
	uses := e.live[id]
	if len(uses) != 1 || uses[0].effect || uses[0].edge {
		return false
	}
	inst, _ := e.fn.GetInstructionById(uses[0].at)
	cast, ok := ssa.ToTypeCast(inst)
	if !ok || cast.Value != id {
		return false
	}
	target := e.cType(cast.GetType())
	if target == nil || !integerCType(target) || target.Bits <= 0 || target.Bits > int64(e.p.pointerSize)*8 {
		return false
	}
	e.integerViewTypes[id] = target
	return true
}

func (e *ssaEmitter) planNarrowIntegerRead(id int64) {
	fx := e.loadResults[id]
	if fx == nil || fx.Bytes != nil || fx.Signed || (fx.Width != 8 && fx.Width != 16 && fx.Width != 32) || e.inlineLoads[id] || e.aliasIDs[id] != 0 {
		return
	}
	uses := e.live[id]
	if len(uses) != 1 || uses[0].effect || uses[0].edge || e.model == nil || e.model.HasDWARF || e.p.pointerSize != 8 || !e.untypedPointer(id) {
		return
	}
	next := uses[0].at
	copy, ok := ssa.ToTypeCast(e.instructionValue(next))
	if !ok || copy.Value != id || !e.inlineIDs[next] || e.aliasIDs[next] != 0 || len(e.live[next]) != 1 || !isVoidPointerCType(e.cType(copy.GetType())) {
		return
	}
	// Only forward a cast chain ending in a call argument. Pointer
	// arithmetic and comparisons keep their original operands.
	for depth, src := 0, next; depth < maxInlineExprDepth && len(e.live[src]) == 1; depth++ {
		use := e.live[src][0]
		if use.effect || use.edge {
			return
		}
		value := e.instructionValue(use.at)
		if call, ok := ssa.ToCall(value); ok && call.Method != src {
			e.integerViews[id] = true
			e.aliasIDs[next] = id
			return
		}
		if cast, ok := ssa.ToTypeCast(value); !ok || cast.Value != src || !integerCType(e.cType(cast.GetType())) {
			return
		}
		src = use.at
	}
}

// A cursor receives an initial pointer and the link loaded from
// the current node. Its other memory accesses are byte offsets.
// Require a fixed, aligned link and private, untyped pointers.
func (e *ssaEmitter) planLinkCursor(id int64, shared map[string]bool) bool {
	if e.model == nil || e.model.HasDWARF || e.p.pointerSize != 8 || !e.untypedPointer(id) {
		return false
	}
	phi, ok := ssa.ToPhi(e.instructionValue(id))
	if !ok || len(phi.Edge) != 2 {
		return false
	}
	for _, read := range e.live[id] {
		if !e.linkCursorUse(id, read) {
			return false
		}
	}
	entry := ""
	next := false
	for _, edge := range phi.Edge {
		if !e.untypedPointer(edge) || shared[e.valueName(edge)] || e.aliasIDs[edge] != 0 {
			return false
		}
		fx := e.loadResults[edge]
		if fx == nil || fx.Address == nil || fx.Width != 64 {
			return false
		}
		info := e.analyze(fx.Address, 0)
		base := info.base
		if base == "" {
			base = info.raw
		}
		if info.failed || info.index != "" || info.local != nil || info.isAbsolute {
			return false
		}
		if base == e.valueName(id) {
			if info.disp < 0 || info.disp%e.p.pointerSize != 0 {
				return false
			}
			next = true
		} else {
			// An entry pointer may be tested for null before the merge.
			for _, read := range e.live[edge] {
				if read.edge && read.at == id {
					continue
				}
				if read.effect || read.edge {
					return false
				}
				inst, _ := e.fn.GetInstructionById(read.at)
				if _, branch := inst.(*ssa.If); branch {
					continue
				}
				op, ok := inst.(*ssa.BinOp)
				if !ok || op.Op != ssa.OpAnd || op.X != edge || op.Y != edge {
					return false
				}
			}
			entry = e.valueName(edge)
		}
	}
	if !next || entry == "" || e.elementUses[entry].count != 0 {
		return false
	}
	e.derefPointees[entry] = "void *"
	return true
}

// Changing void * to void ** changes the stride of pointer arithmetic.
// Only a memory read with an explicit displacement may consume the sum.
func (e *ssaEmitter) linkCursorUse(id int64, read liveUse) bool {
	if read.effect || read.edge {
		return false
	}
	user, _ := e.fn.GetInstructionById(read.at)
	if call, ok := user.(*ssa.Call); ok {
		return call.Method != id
	}
	if cast, ok := user.(*ssa.TypeCast); ok {
		refs := e.live[read.at]
		if cast.Value != id || !isPointerSSA(cast.GetType()) || len(refs) != 1 || refs[0].edge || refs[0].effect {
			return false
		}
		id, read = read.at, refs[0]
		user, _ = e.fn.GetInstructionById(read.at)
	}
	add, ok := user.(*ssa.BinOp)
	if !ok || add.Op != ssa.OpAdd || add.X != id {
		return false
	}
	if _, ok := constInt(e.instructionValue(add.Y)); !ok {
		return false
	}
	refs := e.live[read.at]
	if len(refs) != 1 || !refs[0].effect {
		return false
	}
	for _, fx := range e.effects[refs[0].at] {
		if fx.Address != nil && fx.Address.GetId() == read.at && fx.Result != nil && e.loadResults[fx.Result.GetId()] == fx {
			return true
		}
	}
	return false
}
