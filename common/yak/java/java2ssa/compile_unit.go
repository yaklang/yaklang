package java2ssa

import (
	"regexp"
	"strings"

	"github.com/yaklang/minirehs"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/java/template2java"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

var javaTemplateExtensions = []string{".jsp", ".jspx", ".ftl", ".ftlh", ".ftlx", ".vm", ".vtl", ".html", ".htm"}

func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{
		DependencyGraphComplete:  true,
		ConcurrentUnitBuild:      true,
		ConcurrentUnitPreHandler: true,
		DeferMethodBuildOnLookup: true,
	}
}

// javaMaxFilesPerUnit caps how many files one directory-backed unit holds. A jar
// of obfuscated classes carries no package declaration, so every one of its
// classes lands in a single dir: unit — and one unit is one worker, because the
// unit's files share a builder. coremail's webinst.jar put 390 classes in one
// unit and compiled them serially while the other workers sat idle. Package
// units are not sharded: their classes reference each other directly.
const javaMaxFilesPerUnit = 64

var (
	javaPackageParseRe = regexp.MustCompile(`\bpackage[ \t\r\n\f]+([A-Za-z_][A-Za-z0-9_.]*)[ \t\r\n\f]*;`)
	javaImportParseRe  = regexp.MustCompile(`\bimport[ \t\r\n\f]+(?:static[ \t\r\n\f]+)?([A-Za-z_][A-Za-z0-9_.]*(?:\.\*)?)[ \t\r\n\f]*;`)
	javaDoubleQuotedRe = regexp.MustCompile(`"((?:\\.|[^"\\\r\n])*)"`)
)

func javaStringLiterals(s string) []string {
	matches := javaDoubleQuotedRe.FindAllStringSubmatch(s, -1)
	out := make([]string, 0, len(matches))
	for _, match := range matches {
		out = append(out, match[1])
	}
	return out
}

type javaPlannerExtra struct {
	ScanPackages     []string
	TemplateLiterals []string
}

var javaHeaderStopRe = regexp.MustCompile(`(?m)^(?:import|public|class|interface|enum|abstract)\b`)

const javaRuleSpringBoot, javaRuleComponentScan minirehs.PatternID = 3, 4

var javaCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:           "java",
	Language:       ssaconfig.JAVA,
	Extensions:     []string{".java"},
	ResourcePrefix: "resource:",
	Profile:        planscan.ProfileC,
	Syntax:         planscan.SyntaxOptions{Triple: true},
	Rules: []planscan.RuleSpec{
		{ID: 0, Role: planscan.RolePackage, Expr: `\bpackage[ \t\r\n\f]+[A-Za-z_][A-Za-z0-9_.]*[ \t\r\n\f]*;`, ExtractRe: javaPackageParseRe},
		{ID: 1, Role: planscan.RoleImport, EdgeKind: "import", DependencyOnly: true,
			Expr:      `\bimport[ \t\r\n\f]+(?:static[ \t\r\n\f]+)?[A-Za-z_][A-Za-z0-9_.]*(?:\.\*)?[ \t\r\n\f]*;`,
			ExtractRe: javaImportParseRe, Normalize: func(s string) string { return strings.TrimSuffix(strings.TrimSpace(s), ".*") }},
		{ID: 2, Role: planscan.RoleImport, EdgeKind: "forName", DependencyOnly: true,
			Expr: `\bClass\s*\.\s*forName\s*\(\s*"[^"]+"`, Extract: planscan.ExtractGroup(javaDoubleQuotedRe),
			Normalize: func(s string) string { return strings.TrimSpace(s) }},
		{ID: 3, Role: planscan.RoleCustom, Expr: `@SpringBootApplication\b(?:\s*\([^)]*\))?`, DependencyOnly: true},
		{ID: 4, Role: planscan.RoleCustom, Expr: `@ComponentScan\s*\([^)]*\)`, DependencyOnly: true},
	},
	PartitionMode:      planscan.PartitionByPackage,
	UnitKeyPrefix:      "java:",
	MaxFilesPerUnit:    javaMaxFilesPerUnit,
	QualifiedRefs:      true,
	HeaderStopRe:       javaHeaderStopRe,
	HeaderStopPartOnly: true,
	ResolveMode:        planscan.ResolveByPackagePrefix,
})

func javaPostPartition(fs filesys_interface.FileSystem, units []*ssa.CompileUnit, _ map[string]*planscan.FileFacts) []*ssa.CompileUnit {
	for _, unit := range units {
		if unit == nil || strings.HasPrefix(unit.Key, "java:") {
			continue
		}
		for _, file := range unit.Files {
			switch strings.ToLower(fs.Ext(file)) {
			case ".jsp", ".jspx":
				unit.LibraryName = template2java.TemplatePackageName(file)
				unit.DeclaredLibrary = true
				goto nextUnit
			}
		}
	nextUnit:
	}
	return units
}

func javaExtractCustom(hasTemplates bool, _ string, res planscan.ScanResult, facts *planscan.FileFacts) {
	extra, _ := facts.Extra.(*javaPlannerExtra)
	if extra == nil {
		extra = &javaPlannerExtra{}
		facts.Extra = extra
	}
	springBoot := false
	var springSnippets []string
	explicit := false
	for _, m := range res.Matches {
		frag := string(res.Masked[m.From:m.To])
		switch m.ID {
		case javaRuleSpringBoot:
			springBoot = true
			springSnippets = append(springSnippets, frag)
		case javaRuleComponentScan:
			springSnippets = append(springSnippets, frag)
		}
	}
	if springBoot || len(springSnippets) > 0 {
		for _, snippet := range springSnippets {
			for _, lit := range javaStringLiterals(snippet) {
				if pkg := strings.TrimSpace(lit); pkg != "" {
					extra.ScanPackages = append(extra.ScanPackages, pkg)
					explicit = true
				}
			}
		}
		if !explicit && springBoot && len(facts.CurrentPackages) > 0 {
			extra.ScanPackages = append(extra.ScanPackages, facts.CurrentPackages[0])
		}
	}
	if hasTemplates {
		for _, raw := range javaStringLiterals(string(res.Masked)) {
			extra.TemplateLiterals = append(extra.TemplateLiterals, javaUnquoteLight(raw))
		}
	}
}

func javaResolveExtra(fs filesys_interface.FileSystem, units []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, _ planscan.PlanIndex) []ssa.UnitRef {
	var edges []ssa.UnitRef
	templates := javaTemplateResourceIndexes(fs, units)
	for _, unit := range units {
		if unit == nil {
			continue
		}
		for _, file := range unit.Files {
			if !strings.EqualFold(fs.Ext(file), ".java") {
				continue
			}
			fact := facts[ssa.NormalizeUnitPath(fs, file)]
			if fact == nil {
				continue
			}
			extra, _ := fact.Extra.(*javaPlannerExtra)
			if extra == nil {
				continue
			}
			for _, base := range extra.ScanPackages {
				basePath := ssa.PackagePath(base)
				for _, other := range units {
					if other == nil || other.Key == unit.Key || !strings.HasPrefix(other.Key, "java:") {
						continue
					}
					otherPath := ssa.NormalizeUnitPath(fs, other.Path)
					if otherPath == basePath || strings.HasPrefix(otherPath, basePath+"/") {
						edges = append(edges, ssa.UnitRef{From: unit.Key, To: other.Key, Kind: "component-scan", Raw: base})
					}
				}
			}
			if len(templates.names) == 0 {
				continue
			}
			for _, raw := range extra.TemplateLiterals {
				if to := templates.resolve(fs, raw); to != "" && to != unit.Key {
					edges = append(edges,
						ssa.UnitRef{From: unit.Key, To: to, Kind: "template", Raw: raw},
						ssa.UnitRef{From: to, To: unit.Key, Kind: "template-owner", Raw: raw},
					)
				}
			}
		}
	}
	return edges
}

// PlanCompileUnits groups .java files by declared package and resources by
// directory. Each .java file is read once; dependency facts are captured during
// that read when IncludeDependencies is requested.
func (*SSABuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	hasTemplates := false
	for _, file := range files {
		if isJavaTemplatePath(file) {
			hasTemplates = true
			break
		}
	}
	return javaCompileUnitPlanner.PlanWithHooks(fs, files, opts, planscan.PlanHooks{
		ExtractCustom: func(file string, res planscan.ScanResult, facts *planscan.FileFacts) {
			javaExtractCustom(hasTemplates, file, res, facts)
		},
		PostPartition: javaPostPartition,
		ResolveExtra:  javaResolveExtra,
	})
}

func resolveJavaImport(packageToKey map[string]string, raw string) string {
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

// javaQualifiedReferences extracts dotted identifier chains from masked code.
func javaQualifiedReferences(code []byte) []string { return planscan.ExtractQualifiedRefs(code) }

type javaTemplateIndex struct {
	files, bases map[string]string
	// Keep even ambiguous names. Two templates with the same basename may
	// still be resolved by a qualified path or extension precedence.
	names map[string]struct{}
}

func javaTemplateResourceIndexes(fs filesys_interface.FileSystem, units []*ssa.CompileUnit) javaTemplateIndex {
	names := make(map[string]struct{})
	fileIndex := ssa.NewUniqueStringIndex()
	baseIndex := ssa.NewUniqueStringIndex()
	for _, unit := range units {
		for _, file := range unit.Files {
			if !isJavaTemplatePath(file) {
				continue
			}
			normalized := ssa.NormalizeUnitPath(fs, file)
			fileIndex.Add(normalized, unit.Key)
			if stem := stripJavaTemplateExtension(normalized); stem != normalized {
				fileIndex.Add(stem, unit.Key)
			}
			base := ssa.UnitBase(fs, normalized)
			baseIndex.Add(base, unit.Key)
			names[base] = struct{}{}
			if stem := stripJavaTemplateExtension(base); stem != base {
				baseIndex.Add(stem, unit.Key)
				names[stem] = struct{}{}
				// A suffix probe can match an indexed stem as well. For
				// "card.html.ftl", probing "card" also tries "card.html".
				names[stripJavaTemplateExtension(stem)] = struct{}{}
			}
		}
	}
	return javaTemplateIndex{files: fileIndex.Values(), bases: baseIndex.Values(), names: names}
}

func (index javaTemplateIndex) resolve(fs filesys_interface.FileSystem, raw string) string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if raw == "" {
		return ""
	}
	raw = stripResourceSuffix(raw)
	trimmed := strings.TrimLeft(raw, "/")
	// Candidate prefixes leave the last component unchanged. A trailing
	// dot segment can instead resolve to an earlier component after cleaning.
	base := ssa.UnitBase(fs, trimmed)
	if _, possible := index.names[base]; !possible && base != "." && base != ".." {
		return ""
	}
	candidates := javaTemplateResourceCandidates(fs, trimmed)
	for _, candidate := range candidates {
		if key := index.files[ssa.NormalizeUnitPath(fs, candidate)]; key != "" {
			return key
		}
	}
	if key := index.bases[base]; key != "" {
		return key
	}
	return ""
}

func isJavaTemplatePath(path string) bool {
	return javaTemplateExtension(path) != ""
}

func javaTemplateResourceCandidates(fs filesys_interface.FileSystem, raw string) []string {
	raw = strings.Trim(strings.ReplaceAll(raw, "\\", "/"), "/")
	if raw == "" {
		return nil
	}
	prefixes := []string{
		raw,
		fs.Join("src/main/webapp", raw),
		fs.Join("src/main/resources/templates", raw),
		fs.Join("src/main/resources", raw),
		fs.Join("src/main/resource", raw),
	}
	seen := make(map[string]struct{})
	var candidates []string
	add := func(candidate string) {
		candidate = ssa.CleanUnitPath(fs, candidate)
		if candidate == "" || candidate == "." {
			return
		}
		if _, ok := seen[candidate]; ok {
			return
		}
		seen[candidate] = struct{}{}
		candidates = append(candidates, candidate)
	}
	for _, prefix := range prefixes {
		add(prefix)
	}
	if javaTemplateExtension(raw) == "" {
		for _, prefix := range prefixes {
			for _, ext := range javaTemplateExtensions {
				add(prefix + ext)
			}
		}
	}
	return candidates
}

func javaTemplateExtension(path string) string {
	path = strings.ToLower(stripResourceSuffix(path))
	for _, ext := range javaTemplateExtensions {
		if strings.HasSuffix(path, ext) {
			return ext
		}
	}
	return ""
}

func stripJavaTemplateExtension(path string) string {
	ext := javaTemplateExtension(path)
	if ext == "" {
		return path
	}
	return path[:len(path)-len(ext)]
}

func stripResourceSuffix(path string) string {
	if idx := strings.IndexAny(path, "?#"); idx >= 0 {
		return path[:idx]
	}
	return path
}

func javaUnquoteLight(raw string) string {
	raw = strings.ReplaceAll(raw, `\/`, `/`)
	raw = strings.ReplaceAll(raw, `\\`, `\`)
	return raw
}
