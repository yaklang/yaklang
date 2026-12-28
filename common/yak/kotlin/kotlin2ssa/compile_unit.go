package kotlin2ssa

import (
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/minirehs"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const kotlinMaxFilesPerUnit = 64

const (
	kotlinRulePackage minirehs.PatternID = iota
	kotlinRuleImport
)

var kotlinPlanRules = planscan.MustRuleSet("kotlin",
	planscan.Rule{
		ID:   kotlinRulePackage,
		Expr: `(?m)^[ \t]*package[ \t]+[^\r\n;{]+`,
	},
	planscan.Rule{
		ID:             kotlinRuleImport,
		Expr:           `(?m)^[ \t]*import[ \t]+[^\r\n;]+`,
		DependencyOnly: true,
	},
)

var kotlinMaskConfig = planscan.MaskConfig{
	NestedBlockComments: true,
	KeepBackticks:       true,
}

type kotlinFileScan struct {
	pkg       string
	imports   []string
	qualified []string
}

func parseKotlinDottedText(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	var parts []string
	for i := 0; i < len(text); {
		for i < len(text) && (text[i] == ' ' || text[i] == '\t') {
			i++
		}
		if i >= len(text) {
			break
		}
		var part string
		if text[i] == '`' {
			i++
			start := i
			for i < len(text) && text[i] != '`' {
				i++
			}
			if i >= len(text) {
				break
			}
			part = text[start:i]
			i++
		} else {
			start := i
			for i < len(text) {
				c := text[i]
				if c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
					i++
					continue
				}
				break
			}
			if i == start {
				break
			}
			part = text[start:i]
		}
		if part == "" {
			break
		}
		parts = append(parts, part)
		for i < len(text) && (text[i] == ' ' || text[i] == '\t') {
			i++
		}
		if i >= len(text) || text[i] != '.' {
			break
		}
		i++
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, ".")
}

func kotlinImportPath(snippet string) string {
	snippet = strings.TrimSpace(snippet)
	if !strings.HasPrefix(snippet, "import") {
		return ""
	}
	snippet = strings.TrimSpace(strings.TrimPrefix(snippet, "import"))
	if idx := strings.Index(snippet, " as "); idx >= 0 {
		snippet = strings.TrimSpace(snippet[:idx])
	}
	if strings.HasSuffix(snippet, ".*") {
		snippet = strings.TrimSpace(strings.TrimSuffix(snippet, ".*"))
	}
	return parseKotlinDottedText(snippet)
}

func kotlinPackagePath(snippet string) string {
	snippet = strings.TrimSpace(snippet)
	if !strings.HasPrefix(snippet, "package") {
		return ""
	}
	return parseKotlinDottedText(strings.TrimSpace(strings.TrimPrefix(snippet, "package")))
}

func scanKotlinFileWithSession(session *planscan.Session, src []byte, includeDependencies bool) kotlinFileScan {
	scan := kotlinFileScan{}
	masked, matches, err := session.ScanSource(src, planscan.CommentFamilyC, kotlinMaskConfig)
	if err != nil {
		return scan
	}
	type span struct{ from, to int }
	var decls []span
	for _, m := range matches {
		frag := string(planscan.MaskedSlice(masked, m))
		switch m.ID {
		case kotlinRulePackage:
			decls = append(decls, span{m.From, m.To})
			if pkg := kotlinPackagePath(frag); pkg != "" {
				scan.pkg = strings.Clone(pkg)
			}
		case kotlinRuleImport:
			decls = append(decls, span{m.From, m.To})
			if includeDependencies {
				if raw := kotlinImportPath(frag); raw != "" {
					scan.imports = append(scan.imports, strings.Clone(raw))
				}
			}
		}
	}
	if !includeDependencies {
		return scan
	}
	code := planscan.MaskCommentsAndStrings(src, planscan.CommentFamilyC, kotlinMaskConfig)
	for _, ref := range planscan.ScanQualifiedRefsWithOffsets(code) {
		skip := false
		for _, d := range decls {
			if ref.Offset >= d.from && ref.Offset < d.to {
				skip = true
				break
			}
		}
		if !skip {
			scan.qualified = append(scan.qualified, strings.Clone(ref.Raw))
		}
	}
	return scan
}

func scanKotlinFile(src string, includeDependencies bool) kotlinFileScan {
	allowed := kotlinPlanRules.Allowed(includeDependencies)
	session, err := planscan.OpenSession(kotlinPlanRules, allowed)
	if err != nil {
		return kotlinFileScan{}
	}
	defer session.Close()
	return scanKotlinFileWithSession(session, []byte(src), includeDependencies)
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

// PlanCompileUnits scans each Kotlin file once with minirehs. Files with a
// package header form package units; scripts and package-less files stay
// directory units.
func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	sort.Strings(files)
	scans := make(map[string]kotlinFileScan)
	units := make(map[string]*ssa.CompileUnit)
	order := make([]*ssa.CompileUnit, 0)
	session, err := planscan.OpenSession(kotlinPlanRules, kotlinPlanRules.Allowed(opts.IncludeDependencies))
	if err == nil {
		defer session.Close()
	}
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
			if needScan && session != nil {
				scan = scanKotlinFileWithSession(session, []byte(ssa.ReadUnitSource(fs, file)), opts.IncludeDependencies)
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
