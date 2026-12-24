package swift

import (
	"strings"
)

// DemangledName is the structured result of decoding one Swift symbol name.
// Display is the human-readable spelling used for the symbol table, while the
// fields feed symbol.Identity so consumers can group methods by type.
type DemangledName struct {
	Display  string
	Module   string
	Receiver string
	Function string
}

type manglingParser struct {
	text  string
	pos   int
	words []string
}

func (p *manglingParser) eof() bool { return p.pos >= len(p.text) }

func (p *manglingParser) peek() byte {
	if p.eof() {
		return 0
	}
	return p.text[p.pos]
}

func (p *manglingParser) registerWords(identifier string) {
	if identifier == "" {
		return
	}
	runes := []rune(identifier)
	start := -1
	prevUpper := false
	flush := func(end int) {
		if start >= 0 && end > start {
			word := string(runes[start:end])
			if len(p.words) < 26 {
				p.words = append(p.words, word)
			}
		}
		start = -1
	}
	for index, r := range runes {
		if r == '_' {
			flush(index)
			prevUpper = false
			continue
		}
		upper := r >= 'A' && r <= 'Z'
		if start < 0 {
			start = index
		} else if upper && !prevUpper {
			flush(index)
			start = index
		}
		prevUpper = upper
	}
	flush(len(runes))
}

func (p *manglingParser) readSubstitutedIdentifier() (string, bool) {
	if p.peek() != '0' {
		return "", false
	}
	p.pos++
	if p.eof() {
		p.pos--
		return "", false
	}
	if p.peek() == '0' {
		// Punycode identifier: 00 natural [_]? chars. Keep the literal payload.
		p.pos++
		length := 0
		for !p.eof() && p.peek() >= '0' && p.peek() <= '9' {
			length = length*10 + int(p.peek()-'0')
			p.pos++
		}
		if p.peek() == '_' {
			p.pos++
		}
		if length <= 0 || p.pos+length > len(p.text) {
			return "", false
		}
		value := p.text[p.pos : p.pos+length]
		p.pos += length
		return value, true
	}
	var out strings.Builder
	for !p.eof() {
		ch := p.peek()
		switch {
		case ch == '0':
			// A trailing 0 terminates the final word reference.
			p.pos++
			if out.Len() == 0 {
				return "", false
			}
			return out.String(), true
		case ch >= '1' && ch <= '9':
			startDigits := p.pos
			length := 0
			for !p.eof() && p.peek() >= '0' && p.peek() <= '9' {
				length = length*10 + int(p.peek()-'0')
				p.pos++
				if p.pos-startDigits > 7 {
					p.pos = startDigits
					if out.Len() == 0 {
						return "", false
					}
					return out.String(), true
				}
			}
			if length <= 0 || p.pos+length > len(p.text) {
				if out.Len() == 0 {
					return "", false
				}
				return out.String(), true
			}
			literal := p.text[p.pos : p.pos+length]
			p.pos += length
			out.WriteString(literal)
			p.registerWords(literal)
		case ch >= 'a' && ch <= 'z':
			index := int(ch - 'a')
			if index >= len(p.words) {
				if out.Len() == 0 {
					return "", false
				}
				return out.String(), true
			}
			out.WriteString(p.words[index])
			p.pos++
		case ch >= 'A' && ch <= 'Z':
			index := int(ch - 'A')
			if index >= len(p.words) {
				// The letter is the next mangling kind, not part of this identifier.
				if out.Len() == 0 {
					return "", false
				}
				return out.String(), true
			}
			out.WriteString(p.words[index])
			p.pos++
		default:
			if out.Len() == 0 {
				return "", false
			}
			return out.String(), true
		}
	}
	if out.Len() == 0 {
		return "", false
	}
	return out.String(), true
}

func (p *manglingParser) readIdentifier() (string, bool) {
	if p.eof() {
		return "", false
	}
	if p.peek() == '0' {
		return p.readSubstitutedIdentifier()
	}
	if p.peek() < '0' || p.peek() > '9' {
		return "", false
	}
	startDigits := p.pos
	length := 0
	for !p.eof() && p.peek() >= '0' && p.peek() <= '9' {
		length = length*10 + int(p.peek()-'0')
		p.pos++
		if p.pos-startDigits > 7 {
			p.pos = startDigits
			return "", false
		}
	}
	if length <= 0 || p.pos+length > len(p.text) {
		p.pos = startDigits
		return "", false
	}
	value := p.text[p.pos : p.pos+length]
	p.pos += length
	p.registerWords(value)
	return value, true
}

var swiftKnownTypes = map[byte]string{
	'A': "AutoreleasingUnsafeMutablePointer",
	'a': "Array",
	'B': "BinaryFloatingPoint",
	'b': "Bool",
	'D': "Dictionary",
	'd': "Double",
	'E': "Encodable",
	'e': "Decodable",
	'F': "FloatingPoint",
	'f': "Float32",
	'G': "RandomNumberGenerator",
	'H': "Hashable",
	'h': "Set",
	'I': "DefaultIndices",
	'i': "Int",
	'J': "Character",
	'j': "Numeric",
	'K': "BidirectionalCollection",
	'k': "RandomAccessCollection",
	'L': "Comparable",
	'l': "Collection",
	'M': "MutableCollection",
	'm': "RangeReplaceableCollection",
	'N': "ClosedRange",
	'n': "Range",
	'O': "ObjectIdentifier",
	'P': "UnsafePointer",
	'p': "UnsafeMutablePointer",
	'Q': "Equatable",
	'q': "Optional",
	'R': "UnsafeBufferPointer",
	'r': "UnsafeMutableBufferPointer",
	'S': "String",
	's': "Substring",
	'T': "Sequence",
	't': "IteratorProtocol",
	'U': "UnsignedInteger",
	'u': "UInt",
	'V': "UnsafeRawPointer",
	'v': "UnsafeMutableRawPointer",
	'W': "UnsafeRawBufferPointer",
	'w': "UnsafeMutableRawBufferPointer",
	'X': "RangeExpression",
	'x': "Strideable",
	'Y': "RawRepresentable",
	'y': "StringProtocol",
	'Z': "SignedInteger",
	'z': "BinaryInteger",
}

var swiftKnownType2 = map[byte]string{
	'A': "Actor",
	'C': "CheckedContinuation",
	'c': "UnsafeContinuation",
	'E': "CancellationError",
	'e': "UnownedSerialExecutor",
	'F': "Executor",
	'f': "SerialExecutor",
	'G': "TaskGroup",
	'g': "ThrowingTaskGroup",
	'I': "AsyncIteratorProtocol",
	'i': "AsyncSequence",
	'J': "UnownedJob",
	'M': "MainActor",
	'P': "TaskPriority",
	'S': "AsyncStream",
	's': "AsyncThrowingStream",
	'T': "Task",
	't': "UnsafeCurrentTask",
}

func swiftPrefix(text string) (string, bool) {
	for _, prefix := range []string{"_$s", "_$S", "$s", "$S", "__T0", "_T0", "$e"} {
		if strings.HasPrefix(text, prefix) {
			return text[len(prefix):], true
		}
	}
	for _, prefix := range []string{"__T", "_T"} {
		if strings.HasPrefix(text, prefix) && len(text) > len(prefix) && text[len(prefix)] >= '0' && text[len(prefix)] <= '9' {
			return text[len(prefix):], true
		}
	}
	return "", false
}

// parseKnownType consumes a standard substitution such as "Si" (Swift.Int) or
// "SS" (Swift.String) and returns its qualified name.
func (p *manglingParser) parseKnownType() (string, bool) {
	if p.eof() || p.peek() != 'S' {
		return "", false
	}
	start := p.pos
	p.pos++
	if p.eof() {
		p.pos = start
		return "", false
	}
	kind := p.peek()
	p.pos++
	if kind == 'c' {
		if p.eof() {
			p.pos = start
			return "", false
		}
		second := p.peek()
		p.pos++
		name, ok := swiftKnownType2[second]
		if !ok {
			p.pos = start
			return "", false
		}
		return "Swift." + name, true
	}
	name, ok := swiftKnownTypes[kind]
	if !ok {
		p.pos = start
		return "", false
	}
	return "Swift." + name, true
}

// parseModule consumes a Swift module context: a known module abbreviation or
// a length-prefixed identifier.
func (p *manglingParser) parseModule() (string, bool) {
	if p.eof() {
		return "", false
	}
	if p.peek() == 's' {
		p.pos++
		return "Swift", true
	}
	if strings.HasPrefix(p.text[p.pos:], "So") {
		p.pos += 2
		return "__C", true
	}
	if strings.HasPrefix(p.text[p.pos:], "SC") {
		p.pos += 2
		return "Clang", true
	}
	if p.peek() == 'S' {
		return "", false
	}
	return p.readIdentifier()
}

type contextResult struct {
	module   string
	context  []string
	lastKind byte
}

func (p *manglingParser) parseContextTail(result contextResult) (contextResult, bool) {
	for {
		save := p.pos
		ident, ok := p.readIdentifier()
		if !ok {
			p.pos = save
			break
		}
		if p.eof() {
			p.pos = save
			break
		}
		kind := p.peek()
		switch kind {
		case 'C', 'V', 'O', 'P':
			p.pos++
			result.context = append(result.context, ident)
			result.lastKind = kind
		case 'E':
			// Extension-in-module context: skip the module before E; the
			// extended entity is already in result.context.
			p.pos++
		default:
			p.pos = save
			return result, true
		}
	}
	return result, true
}

func (p *manglingParser) parseContexts() (contextResult, bool) {
	if p.peek() == 'S' {
		if known, ok := p.parseKnownType(); ok {
			name := strings.TrimPrefix(known, "Swift.")
			return p.parseContextTail(contextResult{module: "Swift", context: []string{name}})
		}
	}
	module, ok := p.parseModule()
	if !ok {
		return contextResult{}, false
	}
	return p.parseContextTail(contextResult{module: module})
}

func (c contextResult) path(extra ...string) []string {
	parts := make([]string, 0, 1+len(c.context)+len(extra))
	parts = append(parts, c.module)
	parts = append(parts, c.context...)
	parts = append(parts, extra...)
	return parts
}

func joinPath(parts []string) string {
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			out = append(out, part)
		}
	}
	return strings.Join(out, ".")
}

func (p *manglingParser) rest() string { return p.text[p.pos:] }

func minInt2(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func parseFunctionSuffix(suffix string) (prefixes []string, static bool) {
	rest := suffix
	for {
		switch {
		case strings.HasPrefix(rest, "To"):
			prefixes = append(prefixes, "@objc")
			rest = rest[2:]
		case strings.HasPrefix(rest, "Tm"):
			prefixes = append(prefixes, "merged")
			rest = rest[1:]
		case strings.HasPrefix(rest, "Tj"):
			prefixes = append(prefixes, "dispatch thunk of")
			rest = rest[1:]
		case strings.HasPrefix(rest, "TA"):
			prefixes = append(prefixes, "partial apply forwarder for")
			rest = rest[1:]
		case strings.HasPrefix(rest, "Tf"):
			prefixes = append(prefixes, "specialized")
			rest = rest[1:]
		case strings.HasPrefix(rest, "Tq"):
			prefixes = append(prefixes, "thunk")
			rest = rest[1:]
		case strings.HasPrefix(rest, "Z"):
			static = true
			rest = rest[1:]
		default:
			goto done
		}
	}
done:
	if strings.HasSuffix(rest, "TA") {
		prefixes = append(prefixes, "partial apply forwarder for")
	} else if strings.Contains(rest, "Tf") && len(prefixes) == 0 {
		prefixes = append(prefixes, "specialized")
	}
	if strings.HasSuffix(rest, "Z") {
		static = true
	}
	return prefixes, static
}

func (p *manglingParser) readLabels() []string {
	var labels []string
	for !p.eof() {
		if p.peek() == '_' {
			labels = append(labels, "")
			p.pos++
			continue
		}
		if p.peek() < '0' || p.peek() > '9' {
			break
		}
		label, ok := p.readIdentifier()
		if !ok {
			break
		}
		labels = append(labels, label)
	}
	return labels
}

func formatLabels(labels []string) string {
	if len(labels) == 0 {
		return "()"
	}
	parts := make([]string, 0, len(labels))
	for _, label := range labels {
		if label == "" {
			parts = append(parts, "_")
		} else {
			parts = append(parts, label+":")
		}
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

func (p *manglingParser) descriptorName(parts []string) (DemangledName, bool) {
	rest := p.rest()
	display := ""
	switch {
	case strings.HasPrefix(rest, "Mn"):
		display = "nominal type descriptor for " + joinPath(parts)
	case strings.HasPrefix(rest, "Ma"):
		display = "type metadata accessor for " + joinPath(parts)
	case strings.HasPrefix(rest, "MF"):
		display = "reflection metadata field descriptor " + joinPath(parts)
	case strings.HasPrefix(rest, "Mp"):
		display = "protocol descriptor for " + joinPath(parts)
	case strings.HasPrefix(rest, "Mc"):
		display = "protocol conformance descriptor for " + joinPath(parts)
	case strings.HasPrefix(rest, "N"):
		display = "type metadata for " + joinPath(parts)
	default:
		return DemangledName{}, false
	}
	module := parts[0]
	receiver := ""
	if len(parts) > 1 {
		receiver = joinPath(parts[1:])
	}
	return DemangledName{Display: display, Module: module, Receiver: receiver}, true
}

func stripTrailingModifiers(rest string) (core string, prefixes []string, static bool) {
	core = rest
	for {
		switch {
		case strings.HasSuffix(core, "To"):
			prefixes = append(prefixes, "@objc")
			core = core[:len(core)-2]
		case strings.HasSuffix(core, "Tm"):
			prefixes = append(prefixes, "merged")
			core = core[:len(core)-2]
		case strings.HasSuffix(core, "Tj"):
			prefixes = append(prefixes, "dispatch thunk of")
			core = core[:len(core)-2]
		case strings.HasSuffix(core, "TA"):
			prefixes = append(prefixes, "partial apply forwarder for")
			core = core[:len(core)-2]
		case strings.HasSuffix(core, "Z"):
			static = true
			core = core[:len(core)-1]
		default:
			return core, prefixes, static
		}
	}
}

func (p *manglingParser) specialAfterContext(ctx contextResult) (DemangledName, bool) {
	if !p.eof() && p.peek() >= '0' && p.peek() <= '9' {
		return DemangledName{}, false
	}
	rest := p.rest()
	path := ctx.path()
	base := joinPath(path)
	core, mods, _ := stripTrailingModifiers(rest)
	displayWithMods := func(text string) string {
		if len(mods) > 0 {
			return strings.Join(mods, " ") + " " + text
		}
		return text
	}
	switch {
	case strings.HasSuffix(core, "cfC"):
		return DemangledName{Display: displayWithMods(base + ".__allocating_init()"), Module: ctx.module, Receiver: joinPath(ctx.context)}, true
	case strings.HasSuffix(core, "cfc"):
		return DemangledName{Display: displayWithMods(base + ".init()"), Module: ctx.module, Receiver: joinPath(ctx.context)}, true
	case strings.HasPrefix(rest, "fD"):
		return DemangledName{Display: base + ".__deallocating_deinit", Module: ctx.module, Receiver: joinPath(ctx.context)}, true
	case strings.HasPrefix(rest, "fE"):
		display := base + ".__ivar_destroyer"
		prefixes, _ := parseFunctionSuffix(rest[2:])
		if len(prefixes) > 0 {
			display = strings.Join(prefixes, " ") + " " + display
		}
		return DemangledName{Display: display, Module: ctx.module, Receiver: joinPath(ctx.context)}, true
	}
	return DemangledName{}, false
}

// Demangle decodes the common Swift stable-mangled symbol forms emitted by
// Mach-O binaries: nominal types, functions, properties/accessors, metadata
// descriptors and thunks. Complex generic signatures that the parser cannot
// classify return ok=false so callers keep the original encoded name.
func Demangle(name string) (DemangledName, bool) {
	body, ok := swiftPrefix(name)
	if !ok || body == "" {
		return DemangledName{}, false
	}
	p := &manglingParser{text: body}

	// Standard library protocol/type shorthand: $sSeMp, $sSQMp.
	if strings.HasPrefix(body, "S") && len(body) >= 3 {
		kind := body[1]
		var known string
		consumed := 2
		if kind == 'c' && len(body) >= 4 {
			known = swiftKnownType2[body[2]]
			consumed = 3
		} else {
			known = swiftKnownTypes[kind]
		}
		if known != "" {
			rest := body[consumed:]
			qualified := "Swift." + known
			switch {
			case strings.HasPrefix(rest, "Mp"):
				return DemangledName{Display: "protocol descriptor for " + qualified, Module: "Swift", Receiver: known}, true
			case strings.HasPrefix(rest, "Mc"):
				return DemangledName{Display: "protocol conformance descriptor for " + qualified, Module: "Swift", Receiver: known}, true
			case strings.HasPrefix(rest, "Ma"):
				return DemangledName{Display: "type metadata accessor for " + qualified, Module: "Swift", Receiver: known}, true
			case strings.HasPrefix(rest, "Mn"):
				return DemangledName{Display: "nominal type descriptor for " + qualified, Module: "Swift", Receiver: known}, true
			case strings.HasPrefix(rest, "MF"):
				return DemangledName{Display: "reflection metadata field descriptor " + qualified, Module: "Swift", Receiver: known}, true
			case strings.HasPrefix(rest, "N"):
				return DemangledName{Display: "type metadata for " + qualified, Module: "Swift", Receiver: known}, true
			case rest == "":
				return DemangledName{Display: qualified, Module: "Swift", Receiver: known}, true
			}
		}
	}

	// Standard substitution followed by a member, extension, or descriptor.
	if strings.HasPrefix(body, "S") {
		if known, ok := p.parseKnownType(); ok {
			name := strings.TrimPrefix(known, "Swift.")
			ctx := contextResult{module: "Swift", context: []string{name}}
			ctx, ok = p.parseContextTail(ctx)
			if !ok {
				return DemangledName{}, false
			}
			// Let the shared declaration parser below continue from p.pos.
			// Use a helper closure-free path by rewriting the context parser
			// state below.
			result, ok := p.parseDeclAfterContext(ctx)
			return result, ok
		}
	}

	ctx, ok := p.parseContexts()
	if !ok {
		return DemangledName{}, false
	}
	return p.parseDeclAfterContext(ctx)

}

func (p *manglingParser) parseDeclAfterContext(ctx contextResult) (DemangledName, bool) {
	// Descriptor symbols without a trailing declaration identifier.
	if result, ok := p.descriptorName(ctx.path()); ok {
		return result, true
	}
	if result, ok := p.specialAfterContext(ctx); ok {
		return result, true
	}

	declName, ok := p.readIdentifier()
	if !ok {
		return DemangledName{}, false
	}

	// A declaration name followed by a descriptor suffix names a protocol or
	// type descriptor (for example ...ProtocolMp).
	if result, ok := p.descriptorName(ctx.path(declName)); ok {
		return result, true
	}

	rest := p.rest()
	pathParts := ctx.path(declName)
	basePath := joinPath(pathParts)
	identityReceiver := joinPath(ctx.context)

	// Initializer forms whose label is encoded as the declaration identifier.
	coreRest, initMods, initStatic := stripTrailingModifiers(rest)
	if strings.HasSuffix(coreRest, "cfC") || strings.HasSuffix(coreRest, "cfc") {
		kind := "init"
		if strings.HasSuffix(coreRest, "cfC") {
			kind = "__allocating_init"
		}
		labels := append([]string{declName}, p.readLabels()...)
		display := joinPath(ctx.path()) + "." + kind + formatLabels(labels)
		if initStatic {
			display = "static " + display
		}
		if len(initMods) > 0 {
			display = strings.Join(initMods, " ") + " " + display
		}
		return DemangledName{Display: display, Module: ctx.module, Receiver: joinPath(ctx.context), Function: kind}, true
	}
	if strings.HasPrefix(rest, "fD") {
		return DemangledName{Display: joinPath(ctx.path()) + ".__deallocating_deinit", Module: ctx.module, Receiver: joinPath(ctx.context), Function: "deinit"}, true
	}
	if strings.HasPrefix(rest, "fE") {
		prefixes, _ := parseFunctionSuffix(rest[2:])
		display := joinPath(ctx.path()) + ".__ivar_destroyer"
		if len(prefixes) > 0 {
			display = strings.Join(prefixes, " ") + " " + display
		}
		return DemangledName{Display: display, Module: ctx.module, Receiver: joinPath(ctx.context), Function: "ivar_destroyer"}, true
	}

	// Function form: labels precede the mangled function type and the F
	// opcode. We keep labels and thunk modifiers; full parameter type decoding
	// is intentionally skipped.
	if lastF := strings.LastIndex(rest, "F"); lastF >= 0 {
		labels := p.readLabels()
		prefixes, static := parseFunctionSuffix(rest[lastF+1:])
		display := basePath + formatLabels(labels)
		if static {
			display = "static " + display
		}
		if len(prefixes) > 0 {
			display = strings.Join(prefixes, " ") + " " + display
		}
		return DemangledName{Display: display, Module: ctx.module, Receiver: identityReceiver, Function: declName}, true
	}
	// Accessor / stored property forms: suffix g (getter), s (setter), p
	// (variable / field), optionally Z for static and trailing thunk letters.
	accessRest, accessMods, staticSuffix := stripTrailingModifiers(rest)
	withAccessMods := func(display string) string {
		if staticSuffix {
			display = "static " + display
		}
		if len(accessMods) > 0 {
			display = strings.Join(accessMods, " ") + " " + display
		}
		return display
	}
	if strings.HasSuffix(accessRest, "g") || strings.HasSuffix(accessRest, "vg") || strings.HasSuffix(accessRest, "gM") {
		return DemangledName{Display: withAccessMods(basePath + ".getter"), Module: ctx.module, Receiver: identityReceiver, Function: declName + ".getter"}, true
	}
	if strings.HasSuffix(accessRest, "s") || strings.HasSuffix(accessRest, "vs") {
		return DemangledName{Display: withAccessMods(basePath + ".setter"), Module: ctx.module, Receiver: identityReceiver, Function: declName + ".setter"}, true
	}
	if strings.HasSuffix(accessRest, "vM") || strings.HasSuffix(accessRest, "M") {
		return DemangledName{Display: withAccessMods(basePath + ".modify"), Module: ctx.module, Receiver: identityReceiver, Function: declName + ".modify"}, true
	}
	if strings.HasSuffix(accessRest, "vp") || strings.HasSuffix(accessRest, "Wvd") || strings.HasSuffix(rest, "Wvd") {
		return DemangledName{Display: withAccessMods(basePath), Module: ctx.module, Receiver: identityReceiver, Function: declName}, true
	}

	// Generic/thunk forms can still expose a readable qualified base name.
	prefixes, static := parseFunctionSuffix(rest)
	display := basePath
	if static {
		display = "static " + display
	}
	if len(prefixes) > 0 {
		display = strings.Join(prefixes, " ") + " " + display
	}
	if display != basePath {
		return DemangledName{Display: display, Module: ctx.module, Receiver: identityReceiver, Function: declName}, true
	}
	return DemangledName{}, false
}

// DemangleType decodes a mangled Swift type name. It handles standard library
// substitutions and simple nominal type paths; complex generic types are
// returned unchanged.
func DemangleType(text string) (string, bool) {
	if text == "" {
		return "", false
	}
	body, hasPrefix := swiftPrefix(text)
	if !hasPrefix {
		body = text
	}
	p := &manglingParser{text: body}
	if p.peek() == 'S' {
		start := p.pos
		if known, ok := p.parseKnownType(); ok && p.eof() {
			return known, true
		}
		p.pos = start
	}
	if p.peek() == 'S' && strings.HasPrefix(body, "So") {
		// Objective-C imported nominal type, for example So8NSObjectC.
		p.pos = 2
		name, ok := p.readIdentifier()
		if ok && !p.eof() && (p.peek() == 'C' || p.peek() == 'O' || p.peek() == 'V') {
			p.pos++
			if p.eof() {
				return "__C." + name, true
			}
		}
		p.pos = 0
	}
	ctx, ok := p.parseContexts()
	if !ok {
		return "", false
	}
	parts := ctx.path()
	if len(parts) == 0 {
		return "", false
	}
	return joinPath(parts), true
}

// ProtocolSymbolName decodes an imported protocol descriptor symbol such as
// $sSeMp into Swift.Decodable. It returns false when the symbol is not a
// protocol descriptor form.
func ProtocolSymbolName(symbol string) (string, bool) {
	result, ok := Demangle(symbol)
	if !ok {
		return "", false
	}
	const prefix = "protocol descriptor for "
	if strings.HasPrefix(result.Display, prefix) {
		return strings.TrimPrefix(result.Display, prefix), true
	}
	return "", false
}
