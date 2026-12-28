package scala2ssa

import (
	"sort"
	"strings"

	"github.com/yaklang/minirehs"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type scalaRawRef struct {
	raw string
	pkg string
}

type scalaFileScan struct {
	packages  []string
	primary   string
	imports   []scalaRawRef
	qualified []scalaRawRef
	decls     []string
	refs      []string
}

const (
	scalaRulePkgObj minirehs.PatternID = iota
	scalaRulePkg
	scalaRuleImport
	scalaRuleDecl
)

var scalaPlanRules = planscan.MustRuleSet("scala",
	planscan.Rule{
		ID:   scalaRulePkgObj,
		Expr: `\bpackage\s+object\s+(?:` + "`[^`\r\n]+`" + `|[A-Za-z_$][A-Za-z0-9_$]*)`,
	},
	planscan.Rule{
		ID:   scalaRulePkg,
		Expr: `\bpackage[ \t]+[^\r\n;{]+`,
	},
	planscan.Rule{
		ID:             scalaRuleImport,
		Expr:           `(?m)^[ \t]*import[ \t]+[^\r\n;]+`,
		DependencyOnly: true,
	},
	planscan.Rule{
		ID:             scalaRuleDecl,
		Expr:           `\b(?:object|class|trait|enum)[ \t]+(?:` + "`[^`\r\n]+`" + `|[A-Za-z_$][A-Za-z0-9_$]*)`,
		DependencyOnly: true,
	},
)

var scalaMaskConfig = planscan.MaskConfig{NestedBlockComments: true, KeepBackticks: true}

func scalaSkipSpace(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r' || s[i] == '\n') {
		i++
	}
	return i
}

func scalaReadIdent(s string, i int) (string, int, bool) {
	if i >= len(s) {
		return "", i, false
	}
	if s[i] == '`' {
		start := i + 1
		end := start
		for end < len(s) && s[end] != '`' && s[end] != '\n' && s[end] != '\r' {
			end++
		}
		if end >= len(s) || s[end] != '`' {
			return "", i, false
		}
		return s[start:end], end + 1, true
	}
	start := i
	c := s[i]
	if !(c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80) {
		return "", i, false
	}
	i++
	for i < len(s) {
		c = s[i]
		if c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80 {
			i++
			continue
		}
		break
	}
	return s[start:i], i, true
}

func scalaParseDottedText(text string) (string, bool) {
	s := strings.TrimSpace(text)
	i := 0
	var parts []string
	for i < len(s) {
		i = scalaSkipSpace(s, i)
		word, next, ok := scalaReadIdent(s, i)
		if !ok {
			return "", false
		}
		parts = append(parts, word)
		i = scalaSkipSpace(s, next)
		if i >= len(s) {
			break
		}
		if s[i] != '.' {
			return "", false
		}
		i++
		i = scalaSkipSpace(s, i)
		if i >= len(s) {
			return "", false
		}
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, "."), true
}

func scalaParsePkgObjText(snippet string) string {
	i := strings.Index(snippet, "package")
	if i < 0 {
		return ""
	}
	i = scalaSkipSpace(snippet, i+len("package"))
	word, next, ok := scalaReadIdent(snippet, i)
	if !ok || word != "object" {
		return ""
	}
	i = scalaSkipSpace(snippet, next)
	word, _, ok = scalaReadIdent(snippet, i)
	if !ok {
		return ""
	}
	return word
}

func scalaParseDeclName(snippet string) (string, int, int, bool) {
	i := 0
	for i < len(snippet) {
		c := snippet[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}
		break
	}
	word, next, ok := scalaReadIdent(snippet, i)
	if !ok || (word != "object" && word != "class" && word != "trait" && word != "enum") {
		return "", 0, 0, false
	}
	i = next
	for i < len(snippet) && (snippet[i] == ' ' || snippet[i] == '\t') {
		i++
	}
	nameStart := i
	name, next, ok := scalaReadIdent(snippet, i)
	if !ok {
		return "", 0, 0, false
	}
	return name, nameStart, next, true
}

func scalaSelectorText(prefix, inner string) []string {
	var out []string
	depth := 0
	start := 0
	var parts []string
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, inner[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, inner[start:])
	for _, part := range parts {
		sel := strings.TrimSpace(part)
		if sel == "" {
			continue
		}
		if sel == "*" {
			out = append(out, prefix+".*")
			continue
		}
		if sel == "_" {
			out = append(out, prefix+"._")
			continue
		}
		if sel == "given" || strings.HasPrefix(sel, "given ") || strings.HasPrefix(sel, "given\t") || strings.HasPrefix(sel, "given\n") {
			out = append(out, prefix+".given")
			continue
		}
		// Selector path up to an alias arrow / keyword / whitespace.
		i := 0
		var segs []string
		valid := true
		for {
			word, next, ok := scalaReadIdent(sel, i)
			if !ok {
				valid = false
				break
			}
			if word == "given" && len(segs) == 0 {
				out = append(out, prefix+".given")
				valid = false
				break
			}
			segs = append(segs, word)
			i = scalaSkipSpace(sel, next)
			if i < len(sel) && sel[i] == '.' {
				i = scalaSkipSpace(sel, i+1)
				continue
			}
			break
		}
		if valid && len(segs) > 0 {
			out = append(out, prefix+"."+strings.Join(segs, "."))
		}
	}
	return out
}

func scalaImportClauseText(clause string) []string {
	s := strings.TrimSpace(clause)
	if s == "" {
		return nil
	}
	var out []string
	var prefix []string
	join := func() string { return strings.Join(prefix, ".") }
	i := 0
	for i < len(s) {
		i = scalaSkipSpace(s, i)
		if i >= len(s) {
			break
		}
		c := s[i]
		if c == '.' {
			i = scalaSkipSpace(s, i+1)
			if i < len(s) && s[i] == '{' {
				depth := 1
				j := i + 1
				for j < len(s) && depth > 0 {
					if s[j] == '{' {
						depth++
					} else if s[j] == '}' {
						depth--
						if depth == 0 {
							break
						}
					}
					j++
				}
				if depth != 0 {
					return append(out, join())
				}
				return append(out, scalaSelectorText(join(), s[i+1:j])...)
			}
			if i < len(s) && s[i] == '*' {
				return append(out, join()+".*")
			}
			if i < len(s) && s[i] == '_' {
				if i+1 >= len(s) || !(s[i+1] == '_' || s[i+1] == '$' || s[i+1] >= 'a' && s[i+1] <= 'z' || s[i+1] >= 'A' && s[i+1] <= 'Z' || s[i+1] >= '0' && s[i+1] <= '9' || s[i+1] >= 0x80) {
					return append(out, join()+"._")
				}
			}
			continue
		}
		word, next, ok := scalaReadIdent(s, i)
		if !ok {
			break
		}
		if word == "as" {
			if len(prefix) > 0 {
				out = append(out, join())
			}
			return out
		}
		if word == "given" {
			if len(prefix) > 0 {
				out = append(out, join()+".given")
			}
			return out
		}
		if word == "_" && len(prefix) == 0 {
			return out
		}
		prefix = append(prefix, word)
		i = next
	}
	if len(prefix) > 0 {
		out = append(out, join())
	}
	return out
}

func scalaSplitImportClauses(text string) []string {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, text[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, text[start:])
	return parts
}

func scalaParseImportText(stmt string) []string {
	s := strings.TrimSpace(stmt)
	s = strings.TrimPrefix(s, "import")
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, ";")
	var out []string
	for _, clause := range scalaSplitImportClauses(s) {
		out = append(out, scalaImportClauseText(clause)...)
	}
	return out
}

func scalaLookaheadBrace(code []byte, pos int) int {
	for pos < len(code) {
		switch code[pos] {
		case ' ', '\t', '\r', '\n':
			pos++
		default:
			if code[pos] == '{' {
				return pos
			}
			return -1
		}
	}
	return -1
}

func scalaPreviousMeaningful(code []byte, pos int) byte {
	for pos > 0 {
		pos--
		switch code[pos] {
		case ' ', '\t', '\r', '\n':
			continue
		default:
			return code[pos]
		}
	}
	return 0
}

type scalaPkgEvent struct {
	pos int
	pkg string
}

type scalaSkipRange struct {
	start int
	end   int
}

func scalaIdentStartForPrimary(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func scalaIdentPartForPrimary(c byte) bool {
	return scalaIdentStartForPrimary(c) || c >= '0' && c <= '9'
}

func scalaInSkipRanges(ranges []scalaSkipRange, offset int) bool {
	for _, r := range ranges {
		if offset >= r.start && offset < r.end {
			return true
		}
	}
	return false
}

func scanScalaFileWithSession(session *planscan.Session, src string, includeDependencies bool) scalaFileScan {
	scan := scalaFileScan{}
	raw := []byte(src)
	masked, matches, err := session.ScanSource(raw, planscan.CommentFamilyC, scalaMaskConfig)
	if err != nil {
		return scan
	}
	code := planscan.MaskCommentsAndStrings(raw, planscan.CommentFamilyC, scalaMaskConfig)
	currentPkg := ""
	var braceStack []string
	events := []scalaPkgEvent{{pos: 0, pkg: ""}}
	recordPkg := func(pos int, pkg string) {
		if len(events) > 0 && events[len(events)-1].pkg == pkg {
			return
		}
		events = append(events, scalaPkgEvent{pos: pos, pkg: pkg})
	}
	var skipRanges []scalaSkipRange
	appendPackage := func(pkg string) {
		if pkg == "" {
			return
		}
		scan.packages = appendUniqueScala(scan.packages, pkg)
	}
	cursor := 0
	advanceBraces := func(to int) {
		if to > len(code) {
			to = len(code)
		}
		for cursor < to {
			switch code[cursor] {
			case '{':
				braceStack = append(braceStack, currentPkg)
			case '}':
				if len(braceStack) > 0 {
					currentPkg = braceStack[len(braceStack)-1]
					braceStack = braceStack[:len(braceStack)-1]
					recordPkg(cursor+1, currentPkg)
				}
			}
			cursor++
		}
	}
	handlePackageBrace := func(m minirehs.Match, effective string) (int, bool) {
		look := scalaLookaheadBrace(code, m.To)
		if look >= 0 {
			braceStack = append(braceStack, currentPkg)
			currentPkg = effective
			recordPkg(look+1, currentPkg)
			return look + 1, true
		}
		currentPkg = effective
		recordPkg(m.To, currentPkg)
		return m.To, false
	}
	for _, m := range matches {
		if m.From < cursor {
			continue
		}
		advanceBraces(m.From)
		snippet := string(planscan.MaskedSlice(masked, m))
		switch m.ID {
		case scalaRulePkgObj:
			name := scalaParsePkgObjText(snippet)
			if name == "" {
				cursor = m.To
				continue
			}
			effective := name
			if currentPkg != "" {
				effective = currentPkg + "." + name
			}
			appendPackage(effective)
			scan.decls = appendUniqueScala(scan.decls, name)
			if scan.primary == "" {
				scan.primary = effective
			}
			end, _ := handlePackageBrace(m, effective)
			skipRanges = append(skipRanges, scalaSkipRange{start: m.From, end: end})
			cursor = end
		case scalaRulePkg:
			rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimLeft(snippet, " \t"), "package"))
			if strings.HasPrefix(rest, "object") {
				// package object is handled by scalaRulePkgObj.
				continue
			}
			name, ok := scalaParseDottedText(rest)
			if !ok {
				continue
			}
			effective := name
			if currentPkg != "" {
				effective = currentPkg + "." + name
			}
			appendPackage(effective)
			end, _ := handlePackageBrace(m, effective)
			skipRanges = append(skipRanges, scalaSkipRange{start: m.From, end: end})
			cursor = end
		case scalaRuleImport:
			extEnd := m.To
			depth := 0
			for i := m.From; i < m.To && i < len(masked); i++ {
				if masked[i] == '{' {
					depth++
				} else if masked[i] == '}' && depth > 0 {
					depth--
				}
			}
			if depth > 0 {
				for pos := m.To; pos < len(code); pos++ {
					if code[pos] == '{' {
						depth++
					} else if code[pos] == '}' {
						depth--
						if depth == 0 {
							extEnd = pos + 1
							break
						}
					}
				}
				if extEnd == m.To {
					extEnd = len(code)
				}
			}
			if extEnd > len(masked) {
				extEnd = len(masked)
			}
			if includeDependencies {
				stmt := string(masked[m.From:extEnd])
				for _, rawImport := range scalaParseImportText(stmt) {
					scan.imports = append(scan.imports, scalaRawRef{raw: strings.Clone(rawImport), pkg: currentPkg})
				}
			}
			skipRanges = append(skipRanges, scalaSkipRange{start: m.From, end: extEnd})
			cursor = extEnd
		case scalaRuleDecl:
			if scalaPreviousMeaningful(code, m.From) == '.' {
				cursor = m.To
				continue
			}
			name, nameStart, _, ok := scalaParseDeclName(snippet)
			if !ok {
				cursor = m.To
				continue
			}
			scan.decls = appendUniqueScala(scan.decls, name)
			if scan.primary == "" && currentPkg != "" {
				scan.primary = currentPkg
			}
			skipRanges = append(skipRanges, scalaSkipRange{start: m.From + nameStart, end: m.To})
			cursor = m.To
		default:
			cursor = m.To
		}
	}
	advanceBraces(len(code))
	packageAt := func(offset int) string {
		pkg := ""
		for _, ev := range events {
			if ev.pos <= offset {
				pkg = ev.pkg
			} else {
				break
			}
		}
		return pkg
	}
	inSkip := func(offset int) bool {
		for _, r := range skipRanges {
			if offset >= r.start && offset < r.end {
				return true
			}
		}
		return false
	}
	if scan.primary == "" && len(scan.packages) > 0 {
		// Mirror the old setPrimary trigger on declaration keywords without a
		// full tokenizer. This keeps AST-only partitioning identical when the
		// dependency-only declaration rule is disabled.
		declKeywords := map[string]bool{
			"object": true, "class": true, "trait": true, "enum": true,
			"def": true, "val": true, "var": true, "type": true,
		}
		for i := 0; i < len(code) && scan.primary == ""; {
			if !scalaIdentStartForPrimary(code[i]) {
				i++
				continue
			}
			start := i
			i++
			for i < len(code) && scalaIdentPartForPrimary(code[i]) {
				i++
			}
			if inSkip(start) {
				continue
			}
			if declKeywords[string(code[start:i])] {
				if pkg := packageAt(start); pkg != "" {
					scan.primary = pkg
				}
			}
		}
	}
	if scan.primary == "" && len(scan.packages) > 0 {
		scan.primary = scan.packages[len(scan.packages)-1]
	}
	if !includeDependencies {
		return scan
	}
	for _, ref := range planscan.ScanQualifiedRefsWithOffsets(code) {
		if inSkip(ref.Offset) {
			continue
		}
		scan.qualified = append(scan.qualified, scalaRawRef{raw: strings.Clone(ref.Raw), pkg: packageAt(ref.Offset)})
		root := ref.Raw
		if dot := strings.IndexByte(root, '.'); dot >= 0 {
			root = root[:dot]
		}
		if root != "" {
			scan.refs = appendUniqueScala(scan.refs, strings.Clone(root))
		}
	}
	// Single-identifier call/new references feed package-less directory
	// template matching, which the old token pass collected alongside chains.
	scalaIdentByte := func(c byte) bool {
		return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
	}
	scalaIdentStartByte := func(c byte) bool {
		return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
	}
	for i := 0; i < len(code); {
		if code[i] == '`' {
			j := i + 1
			for j < len(code) && code[j] != '`' && code[j] != '\n' && code[j] != '\r' {
				j++
			}
			if j < len(code) && code[j] == '`' {
				name := string(code[i+1 : j])
				if !inSkip(i) && name != "" {
					prev := scalaPreviousMeaningful(code, i)
					after := scalaSkipSpace(string(code[j+1:]), 0)
					nextChar := byte(0)
					if j+1+after < len(code) {
						nextChar = code[j+1+after]
					}
					if prev != '.' && nextChar != '.' && (nextChar == '(' || nextChar == '[' || scalaPrevWordIsNew(code, i)) {
						scan.refs = appendUniqueScala(scan.refs, strings.Clone(name))
					}
				}
				i = j + 1
				continue
			}
			i++
			continue
		}
		if !scalaIdentStartByte(code[i]) {
			i++
			continue
		}
		start := i
		i++
		for i < len(code) && scalaIdentByte(code[i]) {
			i++
		}
		if inSkip(start) {
			continue
		}
		prev := scalaPreviousMeaningful(code, start)
		next := scalaSkipSpace(string(code[i:]), 0)
		nextChar := byte(0)
		if i+next < len(code) {
			nextChar = code[i+next]
		}
		if prev == '.' || nextChar == '.' {
			continue
		}
		if nextChar == '(' || nextChar == '[' || scalaPrevWordIsNew(code, start) {
			scan.refs = appendUniqueScala(scan.refs, strings.Clone(string(code[start:i])))
		}
	}
	return scan
}

func scalaPrevWordIsNew(code []byte, start int) bool {
	i := start - 1
	for i >= 0 && (code[i] == ' ' || code[i] == '\t' || code[i] == '\r' || code[i] == '\n') {
		i--
	}
	if i < 2 || code[i] != 'w' {
		return false
	}
	end := i + 1
	i -= 2
	if i < 0 || code[i] != 'n' || (i > 0 && (code[i-1] == '_' || code[i-1] >= 'a' && code[i-1] <= 'z' || code[i-1] >= 'A' && code[i-1] <= 'Z' || code[i-1] >= '0' && code[i-1] <= '9')) {
		return false
	}
	return string(code[i:end]) == "new"
}

func scanScalaFile(src string, includeDependencies bool) scalaFileScan {
	session, err := planscan.OpenSession(scalaPlanRules, scalaPlanRules.Allowed(includeDependencies))
	if err != nil {
		return scalaFileScan{}
	}
	defer session.Close()
	return scanScalaFileWithSession(session, src, includeDependencies)
}

func appendUniqueScala(list []string, value string) []string {
	for _, item := range list {
		if item == value {
			return list
		}
	}
	return append(list, value)
}

func resolveScalaPackages(packageToKeys map[string]map[string]bool, currentPkg, raw string) []string {
	raw = strings.TrimSpace(strings.TrimPrefix(raw, "_root_."))
	if raw == "" {
		return nil
	}
	segments := strings.Split(raw, ".")
	for end := len(segments); end >= 1; end-- {
		suffix := strings.Join(segments[:end], ".")
		if suffix == "" {
			continue
		}
		if currentPkg != "" {
			if keys := packageToKeys[currentPkg+"."+suffix]; len(keys) > 0 {
				return sortedScalaKeys(keys)
			}
		}
		if keys := packageToKeys[suffix]; len(keys) > 0 {
			return sortedScalaKeys(keys)
		}
	}
	return nil
}

func sortedScalaKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for key := range set {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

// CompileCapabilities preserves split-cycle predeclaration. Package/import and
// enclosing edges are modeled, but given/implicit lookup and reflection stay
// beyond a complete static graph, so reachability pruning remains disabled.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{PredeclareSplitCycles: true}
}

// PlanCompileUnits groups Scala sources into package units (directory units for
// package-less or multi-package files) and scans each file once.
func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	sort.Strings(files)
	scans := make(map[string]scalaFileScan)
	session, err := planscan.OpenSession(scalaPlanRules, scalaPlanRules.Allowed(opts.IncludeDependencies))
	if err != nil {
		return nil, nil
	}
	defer session.Close()
	units := make(map[string]*ssa.CompileUnit)
	order := make([]*ssa.CompileUnit, 0)
	add := func(key, unitPath, file string) {
		unit := units[key]
		if unit == nil {
			unit = &ssa.CompileUnit{Key: key, Path: unitPath, Language: ssaconfig.SCALA}
			units[key] = unit
			order = append(order, unit)
		}
		unit.Files = append(unit.Files, file)
		if info, err := fs.Stat(file); err == nil && info != nil {
			unit.Bytes += info.Size()
		}
	}
	for _, file := range files {
		unitPath := ssa.UnitDir(fs, file)
		key := "dir:" + ssa.NormalizeUnitPath(fs, unitPath)
		if strings.EqualFold(fs.Ext(file), ".scala") {
			scan := scanScalaFileWithSession(session, ssa.ReadUnitSource(fs, file), opts.IncludeDependencies)
			scans[ssa.NormalizeUnitPath(fs, file)] = scan
			if scan.primary != "" {
				key = "scala:" + scan.primary
				unitPath = ssa.PackagePath(scan.primary)
			}
		}
		add(key, unitPath, file)
	}
	for _, unit := range order {
		sort.Strings(unit.Files)
	}
	if !opts.IncludeDependencies {
		return order, nil
	}
	return order, scalaUnitDependencies(fs, order, scans)
}

func scalaUnitDependencies(fs fi.FileSystem, units []*ssa.CompileUnit, scans map[string]scalaFileScan) []ssa.UnitRef {
	packageToKeys := make(map[string]map[string]bool)
	dirProviders := make(map[string]map[string]bool)
	unitScans := make(map[string][]scalaFileScan)
	for _, unit := range units {
		if unit == nil {
			continue
		}
		for _, file := range unit.Files {
			scan, ok := scans[ssa.NormalizeUnitPath(fs, file)]
			if !ok {
				continue
			}
			unitScans[unit.Key] = append(unitScans[unit.Key], scan)
			for _, pkg := range scan.packages {
				if packageToKeys[pkg] == nil {
					packageToKeys[pkg] = make(map[string]bool)
				}
				packageToKeys[pkg][unit.Key] = true
			}
			if strings.HasPrefix(unit.Key, "scala:") {
				pkg := strings.TrimPrefix(unit.Key, "scala:")
				if packageToKeys[pkg] == nil {
					packageToKeys[pkg] = make(map[string]bool)
				}
				packageToKeys[pkg][unit.Key] = true
			} else {
				for _, decl := range scan.decls {
					if dirProviders[decl] == nil {
						dirProviders[decl] = make(map[string]bool)
					}
					dirProviders[decl][unit.Key] = true
				}
			}
		}
	}
	var edges []ssa.UnitRef
	appendEdges := func(from, kind, raw string, targets []string) {
		for _, to := range targets {
			if to != "" && to != from {
				edges = append(edges, ssa.UnitRef{From: from, To: to, Kind: kind, Raw: raw})
			}
		}
	}
	for _, unit := range units {
		if unit == nil {
			continue
		}
		for _, scan := range unitScans[unit.Key] {
			for _, ref := range scan.imports {
				appendEdges(unit.Key, "import", ref.raw, resolveScalaPackages(packageToKeys, ref.pkg, ref.raw))
			}
			for _, ref := range scan.qualified {
				appendEdges(unit.Key, "qualified", ref.raw, resolveScalaPackages(packageToKeys, ref.pkg, ref.raw))
			}
		}
		if strings.HasPrefix(unit.Key, "scala:") {
			pkg := strings.TrimPrefix(unit.Key, "scala:")
			parts := strings.Split(pkg, ".")
			for end := len(parts) - 1; end >= 1; end-- {
				parent := strings.Join(parts[:end], ".")
				if targets := packageToKeys[parent]; len(targets) > 0 {
					appendEdges(unit.Key, "enclosing-package", parent, sortedScalaKeys(targets))
				}
			}
		} else {
			for _, scan := range unitScans[unit.Key] {
				for _, ref := range scan.refs {
					if targets := dirProviders[ref]; len(targets) > 0 {
						appendEdges(unit.Key, "template", ref, sortedScalaKeys(targets))
					}
				}
			}
		}
	}
	return ssa.DedupeUnitRefs(edges)
}
