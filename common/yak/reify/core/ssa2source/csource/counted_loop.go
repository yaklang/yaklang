package csource

import (
	"fmt"
	"regexp"
	"strings"
)

type loopLocals struct {
	zero, counter string
}

var emptyLoopGuard = regexp.MustCompile(`^    if \((p[0-9]+)(?:->([A-Za-z_][A-Za-z0-9_]*))? == 0\) \{\n        (v[0-9]+) = 0;\n    \} else \{\n`)
var loopSetupRead = regexp.MustCompile(`^        (v[0-9]+) = p[0-9]+->[A-Za-z_][A-Za-z0-9_]*;\n`)
var loopStart = regexp.MustCompile(`^        (v[0-9]+) = 0;\n        while \(1\) \{\n`)

// A nonempty range enters a bottom-tested loop after loading its setup
// values. The first test is implied by the guard: no intervening call or
// store can change the bound. Keep the reload after every iteration.
func (e *ssaEmitter) recoverCountedLoop(firstRange int) loopLocals {
	body := e.body.String()
	if e.model == nil || e.model.HasDWARF || !strings.HasPrefix(body, "    if (") ||
		!strings.Contains(body, "while (1)") || strings.Contains(body, "goto ") || strings.Contains(body, "continue;") {
		return loopLocals{}
	}
	m := emptyLoopGuard.FindStringSubmatch(body)
	if m == nil || !copyScalar(e.declNameTypes[m[3]]) || e.isParamName(m[3]) || !e.loopResultDeclared(m[3]) {
		return loopLocals{}
	}
	bound, typ := m[1], e.declaredType(m[1])
	if m[2] != "" {
		if typ == nil || typ.Kind != TypePointer || typ.Elem == nil {
			return loopLocals{}
		}
		bound += "->" + m[2]
		fields := e.structFields(typ.Elem)
		typ = nil
		for _, field := range fields {
			if field.Name == m[2] {
				typ = field.Type
				break
			}
		}
	}
	if !integerCType(typ) || typ.Bits > 64 || !copyScalar(typ) {
		return loopLocals{}
	}

	// The zero arm only defines a result. Its initializer is harmless on
	// the other path only if a setup read overwrites it before any use.
	start := len(m[0])
	overwritten := false
	for {
		load := loopSetupRead.FindStringSubmatch(body[start:])
		if load == nil {
			break
		}
		if !copyScalar(e.declNameTypes[load[1]]) {
			return loopLocals{}
		}
		overwritten = overwritten || load[1] == m[3]
		start += len(load[0])
	}
	head := loopStart.FindStringSubmatch(body[start:])
	if !overwritten || head == nil {
		return loopLocals{}
	}
	i := head[1]
	counter := e.declNameTypes[i]
	if !sameCType(counter, unsignedType(8)) || !copyScalar(counter) || e.isParamName(i) ||
		bodyIdentifiers(body[:start])[i] || strings.Contains(body, "&"+i) || strings.Contains(body, "&("+i) {
		return loopLocals{}
	}
	inner := start + len(head[0])
	at := strings.Index(body[inner:], "\n        }\n")
	if at < 0 {
		return loopLocals{}
	}
	end := inner + at + 1
	step := "            " + i + " = (" + i + " + 0x1ULL);\n            if (" + i + " >= " + bound + ") break;\n"
	if !strings.HasSuffix(body[inner:end], step) || bodyIdentifiers(body[end:])[i] {
		return loopLocals{}
	}

	header := fmt.Sprintf("        for (%s = 0; %s < %s; ++%s) {\n", Declare(counter, i), i, bound, i)
	if len(header) > maxSourceLine+1 {
		return loopLocals{}
	}
	// Associate the seed, step and exit comparison with the for header.
	tail := end - len(step)
	for j := firstRange; j < len(e.sourceRanges); j++ {
		r := &e.sourceRanges[j]
		if r.start >= r.end {
			continue
		}
		if r.start >= start && r.end <= inner || r.start >= tail && r.end <= end {
			r.start, r.end = start, inner
		} else if r.end <= len(m[0]) {
			r.start, r.end = 0, len(m[0])
		}
	}
	e.editBody(firstRange, []textEdit{
		{start: 0, end: len(m[0]), text: "    if (" + bound + " != 0) {\n"},
		{start: start, end: inner, text: header},
		{start: tail, end: end},
	})
	return loopLocals{zero: m[3], counter: i}
}

func (e *ssaEmitter) loopResultDeclared(name string) bool {
	for _, n := range e.written {
		if n == name {
			return true
		}
	}
	return false
}
