package scala2ssa

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type scalaToken struct {
	kind byte // 'i' identifier, 'p' punctuation, 'n' newline, 's' string/char
	text string
}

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

func scalaIdentStart(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r)
}

func scalaIdentPart(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func lexScala(src string) []scalaToken {
	var tokens []scalaToken
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '\n':
			tokens = append(tokens, scalaToken{kind: 'n', text: "\n"})
			i++
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			i += 2
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			i += 2
			depth := 1
			for i < len(src) && depth > 0 {
				if i+1 < len(src) && src[i] == '/' && src[i+1] == '*' {
					depth++
					i += 2
					continue
				}
				if i+1 < len(src) && src[i] == '*' && src[i+1] == '/' {
					depth--
					i += 2
					continue
				}
				if src[i] == '\n' {
					tokens = append(tokens, scalaToken{kind: 'n', text: "\n"})
				}
				i++
			}
		case c == '"':
			start := i
			i++
			if i+1 < len(src) && src[i] == '"' && src[i+1] == '"' {
				i += 2
				for i+1 < len(src) && !(src[i] == '"' && src[i+1] == '"' && i+2 < len(src) && src[i+2] == '"') {
					i++
				}
				if i+2 < len(src) {
					i += 3
				} else {
					i = len(src)
				}
			} else {
				for i < len(src) {
					if src[i] == '\\' {
						i += 2
						continue
					}
					if src[i] == '"' {
						i++
						break
					}
					if src[i] == '\n' {
						break
					}
					i++
				}
			}
			_ = start
			tokens = append(tokens, scalaToken{kind: 's'})
		case c == '\'':
			i++
			if i < len(src) && src[i] == '\\' {
				i += 2
			} else if i < len(src) {
				_, size := utf8.DecodeRuneInString(src[i:])
				i += size
			}
			if i < len(src) && src[i] == '\'' {
				i++
			} else {
				for i < len(src) {
					r, size := utf8.DecodeRuneInString(src[i:])
					if !scalaIdentPart(r) {
						break
					}
					i += size
				}
			}
			tokens = append(tokens, scalaToken{kind: 's'})
		case c == '`':
			i++
			start := i
			for i < len(src) && src[i] != '`' {
				i++
			}
			if i < len(src) {
				tokens = append(tokens, scalaToken{kind: 'i', text: src[start:i]})
				i++
			}
		default:
			r, size := utf8.DecodeRuneInString(src[i:])
			if scalaIdentStart(r) {
				start := i
				i += size
				for i < len(src) {
					r, size = utf8.DecodeRuneInString(src[i:])
					if !scalaIdentPart(r) {
						break
					}
					i += size
				}
				tokens = append(tokens, scalaToken{kind: 'i', text: src[start:i]})
				continue
			}
			tokens = append(tokens, scalaToken{kind: 'p', text: string(r)})
			i += size
		}
	}
	return tokens
}

func appendUniqueScala(list []string, value string) []string {
	for _, item := range list {
		if item == value {
			return list
		}
	}
	return append(list, value)
}

func parseScalaDotted(tokens []scalaToken, i int) ([]string, int) {
	var parts []string
	if i >= len(tokens) || tokens[i].kind != 'i' {
		return nil, i
	}
	parts = append(parts, tokens[i].text)
	i++
	for i+1 < len(tokens) && tokens[i].kind == 'p' && tokens[i].text == "." && tokens[i+1].kind == 'i' {
		parts = append(parts, tokens[i+1].text)
		i += 2
	}
	return parts, i
}

func scalaImportStatementEnd(tokens []scalaToken, start int) int {
	depth := 0
	for i := start + 1; i < len(tokens); i++ {
		tok := tokens[i]
		if tok.kind == 'p' && tok.text == "{" {
			depth++
			continue
		}
		if tok.kind == 'p' && tok.text == "}" {
			if depth == 0 {
				return i
			}
			depth--
			continue
		}
		if depth == 0 && (tok.kind == 'n' || (tok.kind == 'p' && tok.text == ";")) {
			return i
		}
	}
	return len(tokens)
}

func splitScalaImportClauses(stmt []scalaToken) [][]scalaToken {
	var clauses [][]scalaToken
	start, depth := 0, 0
	for i, tok := range stmt {
		if tok.kind == 'p' && tok.text == "{" {
			depth++
			continue
		}
		if tok.kind == 'p' && tok.text == "}" {
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth == 0 && tok.kind == 'p' && tok.text == "," {
			if start < i {
				clauses = append(clauses, stmt[start:i])
			}
			start = i + 1
		}
	}
	if start < len(stmt) {
		clauses = append(clauses, stmt[start:])
	}
	return clauses
}

func parseScalaSelectorGroup(tokens []scalaToken, start int, prefix string) []string {
	var out []string
	i := start
	for i < len(tokens) {
		for i < len(tokens) && (tokens[i].kind == 'n' || (tokens[i].kind == 'p' && tokens[i].text == ",")) {
			i++
		}
		if i >= len(tokens) {
			break
		}
		tok := tokens[i]
		if tok.kind == 'p' && tok.text == "}" {
			break
		}
		if tok.kind == 'p' && tok.text == "*" {
			out = append(out, prefix+".*")
			i++
			continue
		}
		if tok.kind == 'i' && tok.text == "_" {
			out = append(out, prefix+"._")
			i++
			continue
		}
		if tok.kind == 'i' && tok.text == "given" {
			out = append(out, prefix+".given")
			i++
			for i < len(tokens) && !(tokens[i].kind == 'p' && (tokens[i].text == "," || tokens[i].text == "}")) {
				i++
			}
			continue
		}
		if tok.kind == 'i' {
			var selector []string
			for i < len(tokens) && tokens[i].kind == 'i' {
				if tokens[i].text == "as" {
					break
				}
				selector = append(selector, tokens[i].text)
				i++
				if i < len(tokens) && tokens[i].kind == 'p' && tokens[i].text == "." {
					i++
					continue
				}
				break
			}
			if len(selector) > 0 {
				out = append(out, prefix+"."+strings.Join(selector, "."))
			}
			for i < len(tokens) && !(tokens[i].kind == 'p' && (tokens[i].text == "," || tokens[i].text == "}")) {
				i++
			}
			continue
		}
		i++
	}
	return out
}

func parseScalaImportClause(tokens []scalaToken) []string {
	var out []string
	var prefix []string
	for i := 0; i < len(tokens); {
		tok := tokens[i]
		if tok.kind == 'n' {
			i++
			continue
		}
		if tok.kind == 'p' && tok.text == "," {
			break
		}
		if tok.kind == 'i' {
			if tok.text == "as" {
				if len(prefix) > 0 {
					out = append(out, strings.Join(prefix, "."))
				}
				return out
			}
			if tok.text == "given" {
				if len(prefix) > 0 {
					out = append(out, strings.Join(prefix, ".")+".given")
				}
				return out
			}
			if tok.text == "_" && len(prefix) == 0 {
				return out
			}
			prefix = append(prefix, tok.text)
			i++
			continue
		}
		if tok.kind == 'p' && tok.text == "." {
			if i+1 < len(tokens) {
				next := tokens[i+1]
				if next.kind == 'p' && next.text == "{" {
					return append(out, parseScalaSelectorGroup(tokens, i+2, strings.Join(prefix, "."))...)
				}
				if next.kind == 'p' && next.text == "*" {
					return append(out, strings.Join(prefix, ".")+".*")
				}
				if next.kind == 'i' && next.text == "_" {
					return append(out, strings.Join(prefix, ".")+"._")
				}
			}
			i++
			continue
		}
		if tok.kind == 'p' && (tok.text == "{" || tok.text == "*") {
			return out
		}
		if tok.kind == 'p' && tok.text == "=" {
			if len(prefix) > 0 {
				out = append(out, strings.Join(prefix, "."))
			}
			return out
		}
		i++
	}
	if len(prefix) > 0 {
		out = append(out, strings.Join(prefix, "."))
	}
	return out
}

func parseScalaImportStatement(tokens []scalaToken, start int) ([]string, int) {
	end := scalaImportStatementEnd(tokens, start)
	stmt := tokens[start+1 : end]
	var imports []string
	for _, clause := range splitScalaImportClauses(stmt) {
		imports = append(imports, parseScalaImportClause(clause)...)
	}
	return imports, end
}

func scanScalaFile(src string, includeDependencies bool) scalaFileScan {
	tokens := lexScala(src)
	skip := make([]bool, len(tokens))
	pkgAt := make([]string, len(tokens))
	scan := scalaFileScan{}
	currentPkg := ""
	var braceStack []string
	appendPackage := func(pkg string) {
		if pkg == "" {
			return
		}
		scan.packages = appendUniqueScala(scan.packages, pkg)
	}
	setPrimary := func() {
		if scan.primary == "" && currentPkg != "" {
			scan.primary = currentPkg
		}
	}
	markRange := func(start, end int) {
		if end > len(tokens) {
			end = len(tokens)
		}
		for k := start; k < end; k++ {
			skip[k] = true
		}
	}
	for i := 0; i < len(tokens); {
		pkgAt[i] = currentPkg
		tok := tokens[i]
		if tok.kind == 'n' {
			i++
			continue
		}
		if tok.kind == 'p' && tok.text == "{" {
			braceStack = append(braceStack, currentPkg)
			i++
			continue
		}
		if tok.kind == 'p' && tok.text == "}" {
			if len(braceStack) > 0 {
				currentPkg = braceStack[len(braceStack)-1]
				braceStack = braceStack[:len(braceStack)-1]
			}
			i++
			continue
		}
		if tok.kind == 'i' && tok.text == "package" {
			start := i
			if i+1 < len(tokens) && tokens[i+1].kind == 'i' && tokens[i+1].text == "object" {
				if i+2 < len(tokens) && tokens[i+2].kind == 'i' {
					name := tokens[i+2].text
					effective := name
					if currentPkg != "" {
						effective = currentPkg + "." + name
					}
					appendPackage(effective)
					scan.decls = appendUniqueScala(scan.decls, name)
					if scan.primary == "" {
						scan.primary = effective
					}
					end := i + 3
					look := end
					for look < len(tokens) && tokens[look].kind == 'n' {
						look++
					}
					if look < len(tokens) && tokens[look].kind == 'p' && tokens[look].text == "{" {
						braceStack = append(braceStack, currentPkg)
						currentPkg = effective
						end = look + 1
					} else {
						currentPkg = effective
					}
					markRange(start, end)
					i = end
					continue
				}
			}
			parts, next := parseScalaDotted(tokens, i+1)
			if len(parts) > 0 {
				effective := strings.Join(parts, ".")
				if currentPkg != "" {
					effective = currentPkg + "." + effective
				}
				appendPackage(effective)
				end := next
				look := next
				for look < len(tokens) && tokens[look].kind == 'n' {
					look++
				}
				if look < len(tokens) && tokens[look].kind == 'p' && tokens[look].text == "{" {
					braceStack = append(braceStack, currentPkg)
					currentPkg = effective
					end = look + 1
				} else {
					currentPkg = effective
				}
				markRange(start, end)
				i = end
				continue
			}
			i++
			continue
		}
		if tok.kind == 'i' && tok.text == "import" {
			raws, end := parseScalaImportStatement(tokens, i)
			if includeDependencies {
				for _, raw := range raws {
					scan.imports = append(scan.imports, scalaRawRef{raw: strings.Clone(raw), pkg: currentPkg})
				}
			}
			markRange(i, end)
			i = end
			continue
		}
		if tok.kind == 'i' {
			switch tok.text {
			case "object", "class", "trait", "enum", "def", "val", "var", "type":
				setPrimary()
				if tok.text == "object" || tok.text == "class" || tok.text == "trait" || tok.text == "enum" {
					prevDot := i > 0 && tokens[i-1].kind == 'p' && tokens[i-1].text == "."
					if !prevDot && i+1 < len(tokens) && tokens[i+1].kind == 'i' {
						name := tokens[i+1].text
						scan.decls = appendUniqueScala(scan.decls, name)
						skip[i+1] = true
					}
				}
			}
		}
		i++
	}
	if scan.primary == "" && len(scan.packages) > 0 {
		scan.primary = scan.packages[len(scan.packages)-1]
	}
	if !includeDependencies {
		return scan
	}
	// Scan dotted references on tokens outside package/import/declaration headers.
	for i := 0; i < len(tokens); {
		if skip[i] || tokens[i].kind != 'i' {
			i++
			continue
		}
		if i > 0 && tokens[i-1].kind == 'p' && tokens[i-1].text == "." {
			i++
			continue
		}
		parts := []string{tokens[i].text}
		j := i + 1
		for j+1 < len(tokens) && !skip[j] && tokens[j].kind == 'p' && tokens[j].text == "." && tokens[j+1].kind == 'i' && !skip[j+1] {
			parts = append(parts, tokens[j+1].text)
			j += 2
		}
		if len(parts) > 1 {
			raw := strings.Join(parts, ".")
			scan.qualified = append(scan.qualified, scalaRawRef{raw: strings.Clone(raw), pkg: pkgAt[i]})
			scan.refs = appendUniqueScala(scan.refs, strings.Clone(parts[0]))
			i = j
			continue
		}
		if (j < len(tokens) && tokens[j].kind == 'p' && (tokens[j].text == "(" || tokens[j].text == "[")) ||
			(i > 0 && tokens[i-1].kind == 'i' && tokens[i-1].text == "new") {
			scan.refs = appendUniqueScala(scan.refs, strings.Clone(tokens[i].text))
		}
		i++
	}
	return scan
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
			scan := scanScalaFile(ssa.ReadUnitSource(fs, file), opts.IncludeDependencies)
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
