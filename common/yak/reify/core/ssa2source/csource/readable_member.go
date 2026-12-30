package csource

import (
	"strings"
)

type renderedStructField struct {
	kind    string // "struct" or "union" for aggregate fields
	name    string // aggregate name
	pointer bool
}

// collectReadableVoidPointerMemberEdits repairs a common recovered-type gap:
// an 8-byte memcpy from an embedded recovered subobject into a void * local
// loses the pointer's structure type, yet the following code uses recovered
// member names on that local. Infer the subobject's aggregate type from the
// origin expression and route field accesses through the per-type helper.
func collectReadableVoidPointerMemberEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || e.p == nil || e.p.bits != 64 || e.isBigEndian() {
		return nil
	}
	if !strings.Contains(text, "__reify_lv") || (!strings.Contains(text, ".field_") && !strings.Contains(text, "->field_")) {
		return nil
	}
	spans, masked := e.readableTextInfo(text)
	if len(spans) == 0 {
		return nil
	}
	scopes := e.readableDeclScopes(text, masked)
	if len(scopes) == 0 {
		return nil
	}
	structs := renderedStructFieldsFromModel(e)
	if len(structs) == 0 {
		return nil
	}

	var edits []textEdit
	for _, scope := range scopes {
		startOff := scope.start
		if nl := strings.IndexByte(masked[startOff:scope.end], '\n'); nl >= 0 {
			startOff += nl + 1
		}
		varType := make(map[string]structTypeRef)
		for pos := startOff; pos < scope.end; {
			rel := strings.Index(masked[pos:scope.end], "__reify_lv")
			if rel < 0 {
				break
			}
			p := pos + rel
			lineStart := p
			for lineStart > startOff && masked[lineStart-1] != '\n' {
				lineStart--
			}
			lineEnd := scope.end
			if nl := strings.IndexByte(masked[p:scope.end], '\n'); nl >= 0 {
				lineEnd = p + nl
			}
			line := masked[lineStart:lineEnd]
			pos = lineEnd + 1
			if !strings.Contains(line, "memcpy") {
				continue
			}
			memcpyAt := strings.Index(line, "memcpy")
			openAt := strings.IndexByte(line[memcpyAt:], '(')
			if openAt < 0 {
				continue
			}
			openAt += memcpyAt
			closeMem := matchingParenMasked(line, openAt)
			if closeMem <= openAt {
				continue
			}
			tail := closeMem + 1
			for tail < len(line) && (line[tail] == ' ' || line[tail] == '\t') {
				tail++
			}
			if tail < len(line) && line[tail] == ';' {
				tail++
			}
			for tail < len(line) && (line[tail] == ' ' || line[tail] == '\t') {
				tail++
			}
			stmtEnd := strings.IndexByte(line[tail:], ';')
			if stmtEnd < 0 {
				continue
			}
			stmt := line[tail : tail+stmtEnd]
			eq := strings.IndexByte(stmt, '=')
			if eq <= 0 {
				continue
			}
			rhs := strings.TrimSpace(stmt[eq+1:])
			if !strings.Contains(rhs, "__reify_lv") {
				continue
			}
			targetPart := strings.TrimSpace(stmt[:eq])
			tStart := len(targetPart)
			for tStart > 0 && isIdentByte(targetPart[tStart-1]) {
				tStart--
			}
			target := targetPart[tStart:]
			if target == "" || target == "__reify_lv" {
				continue
			}
			originAt := strings.Index(line, "&(")
			if originAt < 0 {
				continue
			}
			open := lineStart + originAt + 1
			close := matchingParenMasked(masked, open)
			if close <= open || close > lineEnd {
				continue
			}
			origin := strings.TrimSpace(text[open+1 : close])
			ref, ok := resolveMemberOriginType(e, scopes, scope, structs, origin, lineStart)
			if !ok {
				continue
			}
			varType[target] = ref
		}
		if len(varType) == 0 {
			continue
		}
		// Rewrite member accesses of inferred locals.
		for p := startOff; p < scope.end; {
			if !isIdentByte(masked[p]) {
				p++
				continue
			}
			s := p
			for p < scope.end && isIdentByte(masked[p]) {
				p++
			}
			name := masked[s:p]
			ref, ok := varType[name]
			if !ok {
				continue
			}
			q := p
			for q < scope.end && (masked[q] == ' ' || masked[q] == '\t') {
				q++
			}
			member := ""
			if q+1 < scope.end && masked[q] == '-' && masked[q+1] == '>' {
				member = strings.TrimSpace(masked[q+2:])
			} else if q < scope.end && masked[q] == '.' {
				member = strings.TrimSpace(masked[q+1:])
			} else {
				continue
			}
			if !strings.HasPrefix(member, "field_") {
				continue
			}
			fieldEnd := 0
			for fieldEnd < len(member) && isIdentByte(member[fieldEnd]) {
				fieldEnd++
			}
			fieldName := member[:fieldEnd]
			if _, exists := structs[ref.kind+" "+ref.name][fieldName]; !exists {
				continue
			}
			macro := e.readableStructPointerMacro(ref.kind, ref.name)
			if macro == "" {
				continue
			}
			dotEnd := q
			if masked[q] == '-' {
				dotEnd = q + 2
			} else {
				dotEnd = q + 1
			}
			edits = append(edits, textEdit{
				start: s,
				end:   dotEnd,
				text:  macro + "(" + name + ")->",
			})
			p = dotEnd
		}
	}
	return edits
}

func renderedStructFieldsFromModel(e *ssaEmitter) map[string]map[string]renderedStructField {
	out := make(map[string]map[string]renderedStructField)
	if e == nil || e.model == nil {
		return out
	}
	for name, def := range e.model.Structs {
		if def == nil {
			continue
		}
		kind := "struct"
		if def.Union {
			kind = "union"
		}
		fields := make(map[string]renderedStructField, len(def.Fields))
		for _, field := range def.Fields {
			if field.Name == "" || field.Type == nil {
				continue
			}
			var ref renderedStructField
			t := field.Type
			if t.Kind == TypeStruct && (t.Name != "") {
				if t.Union {
					ref.kind = "union"
				} else {
					ref.kind = "struct"
				}
				ref.name = t.Name
			} else if t.Kind == TypePointer && t.Elem != nil && t.Elem.Kind == TypeStruct && t.Elem.Name != "" {
				if t.Elem.Union {
					ref.kind = "union"
				} else {
					ref.kind = "struct"
				}
				ref.name = t.Elem.Name
				ref.pointer = true
			}
			fields[field.Name] = ref
		}
		out[kind+" "+name] = fields
	}
	return out
}

func resolveMemberOriginType(e *ssaEmitter, scopes []renderedDeclScope, scope renderedDeclScope, structs map[string]map[string]renderedStructField, origin string, pos int) (structTypeRef, bool) {
	origin = strings.TrimSpace(origin)
	for {
		if !strings.HasPrefix(origin, "(") {
			break
		}
		close := matchingParen(origin, 0)
		if close <= 0 {
			break
		}
		if close == len(origin)-1 {
			origin = strings.TrimSpace(origin[1:close])
			continue
		}
		rest := strings.TrimSpace(origin[close+1:])
		if strings.HasPrefix(rest, "->") || strings.HasPrefix(rest, ".") {
			origin = strings.TrimSpace(origin[1:close]) + rest
			continue
		}
		break
	}
	if origin == "" {
		return structTypeRef{}, false
	}
	var kind, name string
	rest := origin
	if strings.HasPrefix(origin, "__reify_ptr_struct_") || strings.HasPrefix(origin, "__reify_ptr_union_") {
		kind = "struct"
		prefix := "__reify_ptr_struct_"
		if strings.HasPrefix(origin, "__reify_ptr_union_") {
			kind = "union"
			prefix = "__reify_ptr_union_"
		}
		rest = origin[len(prefix):]
		open := strings.IndexByte(rest, '(')
		if open <= 0 {
			return structTypeRef{}, false
		}
		name = rest[:open]
		close := matchingParen(rest, open)
		if close <= open {
			return structTypeRef{}, false
		}
		rest = rest[close+1:]
	} else {
		identEnd := 0
		for identEnd < len(rest) && isIdentByte(rest[identEnd]) {
			identEnd++
		}
		if identEnd == 0 {
			return structTypeRef{}, false
		}
		base := rest[:identEnd]
		info, found := lookupRenderedDecl(scopes, pos, base, e.declNameTypes)
		if !found {
			if d, ok := scope.decls[base]; ok {
				info = d
				found = true
			}
		}
		if !found {
			return structTypeRef{}, false
		}
		if kind == "" {
			tag := strings.TrimSpace(info.typeTag)
			for strings.HasSuffix(tag, "*") {
				tag = strings.TrimSpace(strings.TrimSuffix(tag, "*"))
			}
			if strings.HasPrefix(tag, "struct ") || strings.HasPrefix(tag, "union ") {
				parts := strings.SplitN(tag, " ", 2)
				kind, name = parts[0], strings.TrimSpace(parts[1])
			}
		}
		if name == "" {
			return structTypeRef{}, false
		}
		rest = rest[identEnd:]
	}
	var last renderedStructField
	for {
		rest = strings.TrimSpace(rest)
		if rest == "" {
			break
		}
		if strings.HasPrefix(rest, "->") {
			rest = rest[2:]
		} else if strings.HasPrefix(rest, ".") {
			rest = rest[1:]
		} else {
			break
		}
		rest = strings.TrimSpace(rest)
		memberEnd := 0
		for memberEnd < len(rest) && isIdentByte(rest[memberEnd]) {
			memberEnd++
		}
		if memberEnd == 0 {
			break
		}
		fieldName := rest[:memberEnd]
		field, ok := structs[kind+" "+name][fieldName]
		if !ok {
			return structTypeRef{}, false
		}
		if field.kind == "" {
			return structTypeRef{}, false
		}
		kind, name = field.kind, field.name
		last = field
		rest = rest[memberEnd:]
	}
	if last.kind == "" || name == "" {
		return structTypeRef{}, false
	}
	return structTypeRef{kind: kind, name: name}, true
}

type structTypeRef struct {
	kind string
	name string
}
