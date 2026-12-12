package csource

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// valueNameUse counts the occurrences of one value name in a rendered body.
type valueNameUse struct {
	all     int
	integer int
	pointer int
	writes  int
}

var valueNamePattern = regexp.MustCompile(`\b(?:v[0-9]+|slot_[0-9a-f]+)\b`)

// derefPattern matches a dereference of a bare name with one pointee type.
var derefPattern = regexp.MustCompile(`\(\*\(\(([A-Za-z_][\w ]*?) \*\)\(((?:v[0-9]+|slot_[0-9a-f]+))\)\)\)`)

// derefSignature spells the name-keyed vote. The names a pass hands out can
// shift when a vote changes which values the body renders, so a stable count
// alone does not mean the vote settled.
func (e *ssaEmitter) derefSignature() string {
	if len(e.derefPointees) == 0 {
		return ""
	}
	names := make([]string, 0, len(e.derefPointees))
	for name, pointee := range e.derefPointees {
		names = append(names, name+"="+pointee)
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

// viewCount reports how many declarations the votes have changed.
func (e *ssaEmitter) viewCount() int {
	return len(e.integerViews) + len(e.pointerViews) + len(e.derefViews) + len(e.paramViews)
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
	for _, loc := range valueNamePattern.FindAllStringIndex(body, -1) {
		name := body[loc[0]:loc[1]]
		count := counts[name]
		if count == nil {
			count = &valueNameUse{}
			counts[name] = count
		}
		count.all++
		switch {
		case integerCastBefore(body, loc[0]):
			count.integer++
		case pointerCastAround(body, loc[0], loc[1]):
			count.pointer++
		case assignedAt(body, loc[1]):
			count.writes++
		}
	}
	for id := range e.written {
		name := e.written[id]
		count := counts[name]
		if count == nil || count.integer < 2 {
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
	e.planDerefPointees(body, counts)
	e.planPointerViews(counts)
	e.planParamViews(counts)
	for id, name := range e.valueNames {
		if pointee, ok := e.derefPointees[name]; ok {
			e.derefViews[id] = pointee
		}
	}
}

// planDerefPointees declares a name as the pointer type its dereferences use.
// A name the body only ever reads through one pointee type, and only ever
// writes, does not need a cast per access: the declaration states the type.
func (e *ssaEmitter) planDerefPointees(body string, counts map[string]*valueNameUse) {
	// The names a pass hands out shift when a vote changes the body, so this
	// vote is derived again from every pass instead of accumulating.
	e.derefPointees = make(map[string]string)
	e.derefViews = make(map[int64]string)
	pointee := make(map[string]string)
	accesses := make(map[string]int)
	for _, match := range derefPattern.FindAllStringSubmatch(body, -1) {
		name := match[2]
		if previous, ok := pointee[name]; ok && previous != match[1] {
			pointee[name] = ""
			continue
		}
		pointee[name] = match[1]
		accesses[name]++
	}
	for name, typ := range pointee {
		if typ == "" {
			continue
		}
		count := counts[name]
		if count == nil || accesses[name] < 1 {
			continue
		}
		if other := count.all - accesses[name] - count.writes; other > 0 && accesses[name] < other {
			// Every other occurrence becomes a cast on a pointer declaration,
			// so the dereferences have to outnumber them.
			continue
		}
		e.derefPointees[name] = typ
	}
}

// planPointerViews takes the other direction: a value the body always casts to
// a pointer does not need an integer declaration. The pointer type is what the
// readers state, and an integer declaration would keep one cast per reader.
func (e *ssaEmitter) planPointerViews(counts map[string]*valueNameUse) {
	for id := range e.written {
		if _, dereferenced := e.derefPointees[e.written[id]]; dereferenced {
			// The dereference states the pointee type; a void pointer would
			// leave the access untyped.
			continue
		}
		count := counts[e.written[id]]
		if count == nil || count.pointer < 1 {
			continue
		}
		if other := count.all - count.pointer - count.writes; other > 0 && count.pointer < other {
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
// planParamViews takes the parameters whose every occurrence is an integer
// cast: the declaration states the pointer-sized integer, so the readers spell
// nothing.
func (e *ssaEmitter) planParamViews(counts map[string]*valueNameUse) {
	if e.fn == nil {
		return
	}
	for index, id := range e.fn.Params {
		if index >= len(e.params) || e.params[index] == nil {
			continue
		}
		name := e.params[index].Name
		if !validIdentifier(name) {
			name = fmt.Sprintf("p%d", index)
		}
		count := counts[name]
		if count == nil || count.integer < 1 || count.all != count.integer {
			continue
		}
		if !pointerCType(e.params[index].Type) {
			continue
		}
		e.paramViews[id] = true
	}
}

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
var integerCastPattern = regexp.MustCompile(`\((?:u?int(?:8|16|32|64|128)_t|uintptr_t)\)\($`)

// integerCastBefore reports that the text at start is the operand of an
// integer cast: the reader converts the value to an integer, so the value can
// carry that width itself.
func integerCastBefore(body string, start int) bool {
	if start <= 0 {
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

func parseValueID(name string) (int64, bool) {
	if len(name) < 2 || name[0] != 'v' {
		return 0, false
	}
	id, err := strconv.ParseInt(name[1:], 10, 64)
	if err != nil {
		return 0, false
	}
	return id, true
}

// emitBodyWithIntegerViews renders the body twice: the first pass records the
// values only integers read, the second declares those values at that width.
// The two passes are identical otherwise, and a function without such a value
// rerenders the same text.
func (e *ssaEmitter) emitBodyWithIntegerViews() {
	if len(e.blocks) == 0 || e.integerViews == nil {
		e.emitStructuredBody()
		return
	}
	firstRange := len(e.sourceRanges)
	e.emitStructuredBody()
	for round := 0; round < 6; round++ {
		before := e.viewCount()
		beforeNames := e.derefSignature()
		e.planIntegerViews(e.body.String())
		if e.viewCount() == before && e.derefSignature() == beforeNames {
			// The last pass already used every view the body reveals.
			return
		}
		e.resetEmissionPass(firstRange)
		e.emitStructuredBody()
	}
}

// resetEmissionPass retires everything one body pass registers. The planning
// tables stay: names, types, inlining and layouts are answers for the whole
// function, not for one pass.
func (e *ssaEmitter) resetEmissionPass(sourceRanges int) {
	e.body.Reset()
	e.emitted = nil
	e.regions = nil
	e.runtimeLabels = nil
	e.written = make(map[int64]string)
	e.indent = 0
	e.frameUsed = e.referencesFrame()
	e.lineNotes = nil
	e.pendingSource = nil
	e.startEmitted = false
	if len(e.sourceRanges) > sourceRanges {
		e.sourceRanges = e.sourceRanges[:sourceRanges]
	}
}

// voidPointerCType is the type a value takes when every reader casts it to a
// pointer.
func voidPointerCType() *CType {
	return &CType{Kind: TypePointer, Bits: 64, Size: 8, Elem: &CType{Kind: TypeVoid}}
}
