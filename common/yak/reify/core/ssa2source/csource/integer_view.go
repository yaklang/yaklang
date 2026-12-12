package csource

import (
	"regexp"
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

var valueNamePattern = regexp.MustCompile(`\bv[0-9]+\b`)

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
		if count.all != count.integer+count.writes && count.integer < 2*(count.all-count.integer-count.writes) {
			// A pointer read stays a cast per occurrence, so the integer view
			// is only worth taking when the integer reads outnumber them.
			continue
		}
		if typ := e.valueType(id); typ == nil || !pointerCType(typ) {
			continue
		}
		e.integerViews[id] = true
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

// integerCastBefore reports that the text at start is the operand of the cast
// the integer view renders.
func integerCastBefore(body string, start int) bool {
	const cast = "(uint64_t)("
	if start < len(cast) {
		return false
	}
	return strings.HasSuffix(body[:start], cast)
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
		before := len(e.integerViews)
		e.planIntegerViews(e.body.String())
		if len(e.integerViews) == before {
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
