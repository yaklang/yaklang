package csource

import (
	"regexp"
	"strconv"
	"strings"
)

// The spelling is what survives phi coalescing. A single name can be written
// by several SSA values and by several incoming edges.
type phiCopySite struct {
	textEdit
	target string
	source string
}

// Only a constant displacement of the compiler-generated frame is pure.
// Loads, indexed addresses and calls must remain observable.
var frameAddressRHS = regexp.MustCompile(`^\(frame - 0x[0-9a-f]+\)$`)
var slotReadRHS = regexp.MustCompile(`^\(void \*\)\((slot_[0-9a-f]+)\)$`)
var maskedSlotRHS = regexp.MustCompile(`^\(([vp][0-9]+) & 0x[0-9a-f]+ULL\)$`)

var simpleCopyRHS = regexp.MustCompile(`^(?:([vp][0-9]+)|0|0x[0-9a-fA-F]+ULL|"(?:[^"\\\r\n]|\\.)*")$`)

func copyScalar(t *CType) bool {
	return t != nil && (integerCType(t) || t.Kind == TypePointer) &&
		!strings.Contains(t.Alias, "volatile") && !strings.Contains(t.Alias, "_Atomic")
}

// Record complete statements as they are written, before line wrapping can
// make part of another expression look like a standalone assignment.
func (e *ssaEmitter) notePhiCopy(start int, text string) {
	e.recordCopySite(start, e.body.Len(), text)
}

// Match the constant-index form emitted by frameElement. An index expression
// may itself have effects and must never be dropped with the store.
func (e *ssaEmitter) frameElementTarget(target string) bool {
	if e.frameStorage == "" {
		return false
	}
	base, field, ok := strings.Cut(target, ".")
	if !ok || base != e.frameStorage {
		return false
	}
	name, index, ok := strings.Cut(field, "[")
	if !ok || !strings.HasSuffix(index, "]") {
		return false
	}
	if _, err := strconv.ParseUint(index[:len(index)-1], 10, 64); err != nil {
		return false
	}
	for _, view := range frameViews {
		if name == view.field {
			return true
		}
	}
	return false
}

func (e *ssaEmitter) recordCopySite(start, end int, text string) {
	if !strings.HasSuffix(text, ";") {
		return
	}
	target, rhs, ok := strings.Cut(strings.TrimSpace(text[:len(text)-1]), " = ")
	if !ok {
		return
	}
	frameStore := e.frameElementTarget(target) || strings.Contains(target, "(frame - ") ||
		strings.Contains(target, "(frame)) - ") || strings.Contains(target, "((frame)) - ")
	if frameStore && e.isParamName(strings.TrimSpace(rhs)) {
		e.copySites = append(e.copySites, phiCopySite{
			textEdit: textEdit{start: start, end: end},
			target:   "frame",
		})
		return
	}
	_, ok = parseValueName(target)
	// Only the non-debug stack recovery creates these standalone scalar
	// slots. An address taken anywhere in the body keeps all their writes.
	slot := !ok && e.model != nil && !e.model.HasDWARF && strings.HasPrefix(target, "slot_")
	if (!ok && !slot) || !copyScalar(e.declNameTypes[target]) || e.isParamName(target) {
		return
	}
	if strings.HasPrefix(rhs, "(") && strings.HasSuffix(rhs, ")") {
		for _, typ := range integerCastNames {
			if inner, ok := strings.CutPrefix(rhs, "("+typ+")("); ok {
				rhs = inner[:len(inner)-1]
				break
			}
		}
	}
	var source string
	if e.frameUsed && e.frameSize > 0 && frameAddressRHS.MatchString(rhs) {
		source = "frame"
	} else if match := slotReadRHS.FindStringSubmatch(rhs); match != nil {
		source = match[1]
	} else if match := simpleCopyRHS.FindStringSubmatch(rhs); match != nil && (slot || len(e.phiValues) != 0) {
		source = match[1]
	} else if slot {
		match := maskedSlotRHS.FindStringSubmatch(rhs)
		if match == nil || !integerCType(e.declNameTypes[match[1]]) {
			return
		}
		source = match[1]
	} else {
		return
	}
	if source != "" && source != "frame" && !copyScalar(e.declNameTypes[source]) {
		return
	}
	e.copySites = append(e.copySites, phiCopySite{
		textEdit: textEdit{start: start, end: end},
		target:   target, source: source,
	})
}

// Indentation and label insertion change offsets after individual statements
// are rendered. Only offsets in the assembled body are valid for text edits.
func (e *ssaEmitter) collectBodyCopySites() {
	e.copySites = e.copySites[:0]
	text := e.body.String()
	for start := 0; start < len(text); {
		end := strings.IndexByte(text[start:], '\n')
		if end < 0 {
			end = len(text)
		} else {
			end += start + 1
		}
		line := strings.TrimSpace(text[start:end])
		if line != "" && strings.Contains(line, " = ") {
			e.recordCopySite(start, end, line)
		}
		start = end
	}
}

// A name used outside these pure copies is live on every path. Propagating
// backwards along copies retains every possible writer, including loop
// latches. A group whose values only feed one another can disappear together.
func (e *ssaEmitter) stripDeadPhiCopies(firstRange int) []sourceRange {
	if len(e.copySites) == 0 {
		return nil
	}
	targets := map[string]bool{"frame": true}
	for id, name := range e.written {
		if e.phiValues[id] {
			targets[name] = true
		}
	}
	body := e.body.String()
	deps := make(map[string][]string)
	edits := make([]textEdit, 0, len(e.copySites))
	for _, site := range e.copySites {
		// Keep every writer of a recovered slot together, even in a
		// function without phis.
		if strings.HasPrefix(site.target, "slot_") {
			// A live frame pointer can escape without a temporary. Keep
			// these stores even when the read uses no local name.
			deps["frame"] = append(deps["frame"], site.target)
			targets[site.target] = true
		} else if site.source == "frame" || strings.HasPrefix(site.source, "slot_") {
			targets[site.target] = true
		}
	}
	for _, site := range e.copySites {
		if !targets[site.target] {
			continue
		}
		edits = append(edits, site.textEdit)
		if site.source != "" {
			deps[site.target] = append(deps[site.target], site.source)
		}
	}
	live := bodyIdentifiers(applyTextEdits(body, edits))
	// An indexed access reads the same storage as the byte pointer.
	if e.frameStorage != "" && live[e.frameStorage] {
		live["frame"] = true
	}
	var todo []string
	for target := range deps {
		if live[target] {
			todo = append(todo, target)
		}
	}
	for i := 0; i < len(todo); i++ {
		for _, source := range deps[todo[i]] {
			if !live[source] {
				live[source] = true
				todo = append(todo, source)
			}
		}
	}
	var frameOrigins []sourceRange
	edits = edits[:0]
	for _, site := range e.copySites {
		if targets[site.target] && !live[site.target] {
			edits = append(edits, site.textEdit)
			// Keep the frame setup traceable on the declaration that now
			// supplies the base for the remaining accesses.
			if site.source == "frame" && live["frame"] {
				for _, item := range e.sourceRanges[firstRange:] {
					if item.start >= site.start && item.end <= site.end && item.end > item.start {
						frameOrigins = append(frameOrigins, item)
					}
				}
			}
		}
	}
	e.editBody(firstRange, edits)
	return frameOrigins
}
