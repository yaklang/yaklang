package kotlin2ssa

import (
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const kotlinMaxFilesPerUnit = 64

type kotlinFileScan struct {
	pkg       string
	imports   []string
	qualified []string
}

type kotlinToken struct {
	kind byte // 'i' identifier, 's' symbol/newline
	text string
}

func isKotlinIdentStart(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r)
}

func isKotlinIdentPart(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func lexKotlin(src string) []kotlinToken {
	var tokens []kotlinToken
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '\n':
			tokens = append(tokens, kotlinToken{kind: 's', text: "\n"})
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
				i++
			}
		case c == '"':
			triple := i+2 < len(src) && src[i+1] == '"' && src[i+2] == '"'
			if triple {
				i += 3
				for i < len(src) {
					if i+2 < len(src) && src[i] == '"' && src[i+1] == '"' && src[i+2] == '"' {
						i += 3
						break
					}
					i++
				}
			} else {
				i++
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
		case c == '\'':
			i++
			for i < len(src) {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == '\'' {
					i++
					break
				}
				if src[i] == '\n' {
					break
				}
				i++
			}
		case c == '`':
			i++
			start := i
			for i < len(src) && src[i] != '`' {
				i++
			}
			if i < len(src) {
				tokens = append(tokens, kotlinToken{kind: 'i', text: src[start:i]})
				i++
			}
		default:
			r, size := utf8.DecodeRuneInString(src[i:])
			if isKotlinIdentStart(r) {
				start := i
				i += size
				for i < len(src) {
					r, size = utf8.DecodeRuneInString(src[i:])
					if !isKotlinIdentPart(r) {
						break
					}
					i += size
				}
				tokens = append(tokens, kotlinToken{kind: 'i', text: src[start:i]})
				continue
			}
			if unicode.IsDigit(r) {
				start := i
				i += size
				for i < len(src) {
					r, size = utf8.DecodeRuneInString(src[i:])
					if !isKotlinIdentPart(r) {
						break
					}
					i += size
				}
				tokens = append(tokens, kotlinToken{kind: 's', text: src[start:i]})
				continue
			}
			tokens = append(tokens, kotlinToken{kind: 's', text: string(r)})
			i += size
		}
	}
	return tokens
}

func parseKotlinDotted(tokens []kotlinToken, i int) (string, int, bool) {
	var parts []string
	if i >= len(tokens) || tokens[i].kind != 'i' {
		return "", i, false
	}
	parts = append(parts, tokens[i].text)
	i++
	for i+1 < len(tokens) && tokens[i].kind == 's' && tokens[i].text == "." && tokens[i+1].kind == 'i' {
		parts = append(parts, tokens[i+1].text)
		i += 2
	}
	return strings.Join(parts, "."), i, true
}

func scanKotlinFile(src string, includeDependencies bool) kotlinFileScan {
	tokens := lexKotlin(src)
	scan := kotlinFileScan{}
	braceDepth := 0
	for i := 0; i < len(tokens); {
		tok := tokens[i]
		if tok.kind == 's' && tok.text == "{" {
			braceDepth++
			i++
			continue
		}
		if tok.kind == 's' && tok.text == "}" {
			if braceDepth > 0 {
				braceDepth--
			}
			i++
			continue
		}
		if braceDepth == 0 && tok.kind == 'i' && tok.text == "package" {
			if pkg, next, ok := parseKotlinDotted(tokens, i+1); ok {
				scan.pkg = strings.Clone(pkg)
				i = next
			} else {
				i++
			}
			for i < len(tokens) && !(tokens[i].kind == 's' && (tokens[i].text == "\n" || tokens[i].text == ";")) {
				i++
			}
			continue
		}
		if braceDepth == 0 && tok.kind == 'i' && tok.text == "import" {
			if raw, next, ok := parseKotlinDotted(tokens, i+1); ok {
				i = next
				if i+1 < len(tokens) && tokens[i].kind == 's' && tokens[i].text == "." && tokens[i+1].kind == 's' && tokens[i+1].text == "*" {
					i += 2
				}
				if includeDependencies {
					scan.imports = append(scan.imports, strings.Clone(raw))
				}
			} else {
				i++
			}
			for i < len(tokens) && !(tokens[i].kind == 's' && (tokens[i].text == "\n" || tokens[i].text == ";")) {
				i++
			}
			continue
		}
		if includeDependencies && tok.kind == 'i' {
			if raw, next, ok := parseKotlinDotted(tokens, i); ok && strings.Contains(raw, ".") {
				scan.qualified = append(scan.qualified, strings.Clone(raw))
				i = next
				continue
			}
		}
		i++
	}
	return scan
}

func resolveKotlinImport(packageToKey map[string]string, raw string) string {
	for raw != "" {
		if key := packageToKey[raw]; key != "" {
			return key
		}
		end := strings.LastIndexByte(raw, '.')
		if end < 0 {
			break
		}
		raw = raw[:end]
	}
	return ""
}

// CompileCapabilities reports a complete static package/import graph for
// Kotlin source files.
func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{DependencyGraphComplete: true}
}

// PlanCompileUnits scans each Kotlin file once. Files with a package header
// form package units; scripts and package-less files stay directory units.
func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	sort.Strings(files)
	scans := make(map[string]kotlinFileScan)
	units := make(map[string]*ssa.CompileUnit)
	order := make([]*ssa.CompileUnit, 0)
	add := func(key, unitPath, file string) {
		if key == "" {
			key = "unit:" + ssa.NormalizeUnitPath(fs, unitPath)
		}
		unit := units[key]
		if unit == nil {
			unit = &ssa.CompileUnit{Key: key, Path: unitPath, Language: ssaconfig.KOTLIN}
			units[key] = unit
			order = append(order, unit)
		}
		if len(unit.Files) >= kotlinMaxFilesPerUnit && (strings.HasPrefix(key, "dir:") || strings.HasPrefix(key, "unit:")) {
			for shard := 2; ; shard++ {
				shardKey := key + "/__shard" + strconv.Itoa(shard)
				next := units[shardKey]
				if next == nil {
					next = &ssa.CompileUnit{Key: shardKey, Path: unitPath, Language: ssaconfig.KOTLIN}
					units[shardKey] = next
					order = append(order, next)
				}
				unit = next
				if len(unit.Files) < kotlinMaxFilesPerUnit {
					break
				}
			}
		}
		unit.Files = append(unit.Files, file)
		if info, err := fs.Stat(file); err == nil && info != nil {
			unit.Bytes += info.Size()
		}
	}
	for _, file := range files {
		unitPath := ssa.UnitDir(fs, file)
		key := "dir:" + ssa.NormalizeUnitPath(fs, unitPath)
		ext := strings.ToLower(fs.Ext(file))
		if ext == ".kt" || ext == ".kts" {
			needScan := ext == ".kt" || opts.IncludeDependencies
			var scan kotlinFileScan
			if needScan {
				scan = scanKotlinFile(ssa.ReadUnitSource(fs, file), opts.IncludeDependencies)
				scans[ssa.NormalizeUnitPath(fs, file)] = scan
			}
			if ext == ".kt" && scan.pkg != "" {
				key = "kotlin:" + scan.pkg
				unitPath = ssa.PackagePath(scan.pkg)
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
	return order, kotlinUnitDependencies(fs, order, scans)
}

func kotlinUnitDependencies(fs fi.FileSystem, units []*ssa.CompileUnit, scans map[string]kotlinFileScan) []ssa.UnitRef {
	packageToKey := make(map[string]string)
	for _, unit := range units {
		if unit != nil && strings.HasPrefix(unit.Key, "kotlin:") {
			packageToKey[strings.TrimPrefix(unit.Key, "kotlin:")] = unit.Key
		}
	}
	var edges []ssa.UnitRef
	for _, unit := range units {
		if unit == nil {
			continue
		}
		for _, file := range unit.Files {
			ext := strings.ToLower(fs.Ext(file))
			if ext != ".kt" && ext != ".kts" {
				continue
			}
			scan, ok := scans[ssa.NormalizeUnitPath(fs, file)]
			if !ok {
				continue
			}
			for _, raw := range scan.imports {
				if to := resolveKotlinImport(packageToKey, raw); to != "" && to != unit.Key {
					edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "import", Raw: raw})
				}
			}
			for _, raw := range scan.qualified {
				if to := resolveKotlinImport(packageToKey, raw); to != "" && to != unit.Key {
					edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "qualified", Raw: raw})
				}
			}
		}
	}
	return ssa.DedupeUnitRefs(edges)
}
