package java2ssa

import (
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/minirehs"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/java/template2java"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const (
	javaRulePackage minirehs.PatternID = iota
	javaRuleImport
	javaRuleClassForName
	javaRuleSpringBoot
	javaRuleComponentScan
)

var javaPlanRules = planscan.MustRuleSet("java",
	planscan.Rule{
		ID:   javaRulePackage,
		Expr: `(?m)^[ \t]*package[ \t]+[A-Za-z_][A-Za-z0-9_.]*[ \t]*;`,
	},
	planscan.Rule{
		ID:             javaRuleImport,
		Expr:           `(?m)^[ \t]*import[ \t]+(?:static[ \t]+)?[A-Za-z_][A-Za-z0-9_.]*(?:\.\*)?[ \t]*;`,
		DependencyOnly: true,
	},
	planscan.Rule{
		ID:             javaRuleClassForName,
		Expr:           `\bClass\s*\.\s*forName\s*\(\s*"[^"]+"`,
		DependencyOnly: true,
	},
	planscan.Rule{
		ID:             javaRuleSpringBoot,
		Expr:           `@SpringBootApplication\b(?:\s*\([^)]*\))?`,
		DependencyOnly: true,
	},
	planscan.Rule{
		ID:             javaRuleComponentScan,
		Expr:           `@ComponentScan\s*\([^)]*\)`,
		DependencyOnly: true,
	},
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

type javaFileScan struct {
	pkg              string
	imports          []string
	qualified        []string
	forName          []string
	scanPackages     []string
	templateLiterals []string
}

func javaPackageFromSnippet(frag string) string {
	frag = strings.TrimSpace(frag)
	if !strings.HasPrefix(frag, "package") {
		return ""
	}
	rest := strings.TrimSpace(strings.TrimPrefix(frag, "package"))
	rest = strings.TrimSpace(strings.TrimSuffix(rest, ";"))
	if rest == "" {
		return ""
	}
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if c == '_' || c == '.' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			continue
		}
		return ""
	}
	return rest
}

func javaImportFromSnippet(frag string) string {
	frag = strings.TrimSpace(frag)
	if !strings.HasPrefix(frag, "import") {
		return ""
	}
	rest := strings.TrimSpace(strings.TrimPrefix(frag, "import"))
	if strings.HasPrefix(rest, "static") {
		rest = strings.TrimSpace(strings.TrimPrefix(rest, "static"))
	}
	rest = strings.TrimSpace(strings.TrimSuffix(rest, ";"))
	rest = strings.TrimSpace(strings.TrimSuffix(rest, ".*"))
	if rest == "" {
		return ""
	}
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if c == '_' || c == '.' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			continue
		}
		return ""
	}
	return rest
}

func scanJavaFileWithSession(session *planscan.Session, src []byte, includeDependencies, collectTemplates bool) javaFileScan {
	scan := javaFileScan{}
	masked, matches, err := session.ScanSource(src, planscan.CommentFamilyC, planscan.MaskConfig{})
	if err != nil {
		return scan
	}
	var springBoot bool
	var springMatches []string
	var componentScanArgs []string
	for _, m := range matches {
		frag := string(planscan.MaskedSlice(masked, m))
		switch m.ID {
		case javaRulePackage:
			if scan.pkg == "" {
				scan.pkg = strings.Clone(javaPackageFromSnippet(frag))
			}
		case javaRuleImport:
			if includeDependencies {
				if raw := javaImportFromSnippet(frag); raw != "" {
					scan.imports = append(scan.imports, strings.Clone(raw))
				}
			}
		case javaRuleClassForName:
			if includeDependencies {
				if lit := planscan.FirstStringLiteral(frag); lit != "" {
					scan.forName = append(scan.forName, strings.Clone(strings.TrimSpace(lit)))
				}
			}
		case javaRuleSpringBoot:
			springBoot = true
			if idx := strings.Index(frag, "("); idx >= 0 {
				springMatches = append(springMatches, frag[idx:])
			}
		case javaRuleComponentScan:
			componentScanArgs = append(componentScanArgs, frag)
		}
	}
	if includeDependencies && (springBoot || len(componentScanArgs) > 0) {
		explicit := false
		collect := func(snippet string) {
			for _, lit := range planscan.StringLiterals([]byte(snippet)) {
				if pkg := strings.TrimSpace(lit); pkg != "" {
					scan.scanPackages = append(scan.scanPackages, pkg)
					explicit = true
				}
			}
		}
		for _, snippet := range springMatches {
			collect(snippet)
		}
		for _, snippet := range componentScanArgs {
			collect(snippet)
		}
		if !explicit && springBoot && scan.pkg != "" {
			scan.scanPackages = append(scan.scanPackages, scan.pkg)
		}
	}
	if includeDependencies {
		for _, raw := range javaQualifiedReferences(string(src)) {
			scan.qualified = append(scan.qualified, strings.Clone(raw))
		}
	}
	if includeDependencies && collectTemplates {
		for _, raw := range planscan.StringLiterals(masked) {
			scan.templateLiterals = append(scan.templateLiterals, strings.Clone(javaUnquoteLight(raw)))
		}
	}
	return scan
}

func scanJavaFile(src string, includeDependencies bool) javaFileScan {
	allowed := javaPlanRules.Allowed(includeDependencies)
	session, err := planscan.OpenSession(javaPlanRules, allowed)
	if err != nil {
		return javaFileScan{}
	}
	defer session.Close()
	return scanJavaFileWithSession(session, []byte(src), includeDependencies, true)
}

// PlanCompileUnits groups .java files by declared package and resources by
// directory. Each .java file is read once; dependency facts are captured during
// that read when IncludeDependencies is requested.
func (*SSABuilder) PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	sort.Strings(files)
	scans := make(map[string]javaFileScan)
	units := make(map[string]*ssa.CompileUnit)
	order := make([]*ssa.CompileUnit, 0)
	add := func(key, unitPath, file string) {
		if key == "" {
			key = "unit:" + ssa.NormalizeUnitPath(fs, unitPath)
		}
		unit := units[key]
		if unit == nil {
			unit = &ssa.CompileUnit{Key: key, Path: unitPath, Language: ssaconfig.JAVA}
			units[key] = unit
			order = append(order, unit)
		}
		if len(unit.Files) >= javaMaxFilesPerUnit && isShardableUnitKey(key) {
			// Overflow into a shard so one huge directory cannot serialize the
			// whole batch. The suffix is a path segment, which keeps the library
			// name derived from the key (libraryNameFromCompileUnitKey) a legal
			// dotted name.
			for shard := 2; ; shard++ {
				shardKey := key + "/__shard" + strconv.Itoa(shard)
				next := units[shardKey]
				if next == nil {
					next = &ssa.CompileUnit{Key: shardKey, Path: unitPath, Language: ssaconfig.JAVA}
					units[shardKey] = next
					order = append(order, next)
				}
				unit = next
				if len(unit.Files) < javaMaxFilesPerUnit {
					break
				}
			}
		}
		// Keep the resource key for template dependencies. The generated
		// methods live in the directory's Java package. Without that owner
		// their lazy builders retain the page ASTs until the final Finish.
		if !unit.DeclaredLibrary {
			switch strings.ToLower(fs.Ext(file)) {
			case ".jsp", ".jspx":
				unit.LibraryName = template2java.TemplatePackageName(file)
				unit.DeclaredLibrary = true
			}
		}
		unit.Files = append(unit.Files, file)
		if info, err := fs.Stat(file); err == nil && info != nil {
			unit.Bytes += info.Size()
		}
	}
	hasTemplates := false
	for _, file := range files {
		if isJavaTemplatePath(file) {
			hasTemplates = true
			break
		}
	}
	session, sessionErr := planscan.OpenSession(javaPlanRules, javaPlanRules.Allowed(opts.IncludeDependencies))
	if sessionErr == nil {
		defer session.Close()
	}
	for _, file := range files {
		unitPath := ssa.UnitDir(fs, file)
		key := "dir:" + ssa.NormalizeUnitPath(fs, unitPath)
		if strings.EqualFold(fs.Ext(file), ".java") {
			var scan javaFileScan
			if session != nil {
				scan = scanJavaFileWithSession(session, []byte(ssa.ReadUnitSource(fs, file)), opts.IncludeDependencies, hasTemplates)
			}
			scans[ssa.NormalizeUnitPath(fs, file)] = scan
			if scan.pkg != "" {
				key = "java:" + scan.pkg
				unitPath = ssa.PackagePath(scan.pkg)
			}
		} else {
			key = "resource:" + ssa.NormalizeUnitPath(fs, unitPath)
		}
		add(key, unitPath, file)
	}
	for _, unit := range order {
		sort.Strings(unit.Files)
	}
	if !opts.IncludeDependencies {
		return order, nil
	}
	return order, javaUnitDependencies(fs, order, scans)
}

// isShardableUnitKey reports whether a unit may be split across workers. Only
// directory-backed units are: a package unit's classes are bound by the
// language's own package semantics, and a resource unit is not compiled on its
// own.
func isShardableUnitKey(key string) bool {
	return strings.HasPrefix(key, "dir:") || strings.HasPrefix(key, "unit:")
}

func javaUnitDependencies(fs filesys_interface.FileSystem, units []*ssa.CompileUnit, scans map[string]javaFileScan) []ssa.UnitRef {
	packageToKey := make(map[string]string)
	for _, unit := range units {
		if unit != nil && strings.HasPrefix(unit.Key, "java:") {
			packageToKey[strings.TrimPrefix(unit.Key, "java:")] = unit.Key
		}
	}
	templates := javaTemplateResourceIndexes(fs, units)
	var edges []ssa.UnitRef
	for _, unit := range units {
		if unit == nil {
			continue
		}
		for _, file := range unit.Files {
			if !strings.EqualFold(fs.Ext(file), ".java") {
				continue
			}
			scan, ok := scans[ssa.NormalizeUnitPath(fs, file)]
			if !ok {
				continue
			}
			for _, raw := range scan.imports {
				if to := resolveJavaImport(packageToKey, raw); to != "" && to != unit.Key {
					edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "import", Raw: raw})
				}
			}
			// Imports are not the only dependency: fully qualified type and
			// static-member references need no import declaration. Treat these
			// as edges before scheduling packages concurrently.
			for _, raw := range scan.qualified {
				if to := resolveJavaImport(packageToKey, raw); to != "" && to != unit.Key {
					edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "qualified", Raw: raw})
				}
			}
			// A literal Class.forName target is a static class reference even
			// though the compiler does not emit an import for it. Keep the
			// target package reachable from its caller.
			for _, raw := range scan.forName {
				if to := resolveJavaImport(packageToKey, raw); to != "" && to != unit.Key {
					edges = append(edges, ssa.UnitRef{From: unit.Key, To: to, Kind: "forName", Raw: raw})
				}
			}
			for _, base := range scan.scanPackages {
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
			for _, raw := range scan.templateLiterals {
				if to := templates.resolve(fs, raw); to != "" && to != unit.Key {
					edges = append(edges,
						ssa.UnitRef{From: unit.Key, To: to, Kind: "template", Raw: raw},
						ssa.UnitRef{From: to, To: unit.Key, Kind: "template-owner", Raw: raw},
					)
				}
			}
		}
	}
	return ssa.DedupeUnitRefs(edges)
}

func scanJavaPackage(fs filesys_interface.FileSystem, file string) string {
	return javaPackageOf(ssa.ReadUnitSource(fs, file))
}

func javaPackageOf(src string) string {
	session, err := planscan.OpenSession(javaPlanRules, javaPlanRules.Allowed(false))
	if err != nil {
		return ""
	}
	defer session.Close()
	return scanJavaFileWithSession(session, []byte(src), false, false).pkg
}

// javaComponentScanPackages returns the packages a Spring application scans at
// startup. @SpringBootApplication defaults to the declaring class's package;
// an explicit scanBasePackages or @ComponentScan basePackages overrides it.
func javaComponentScanPackages(src, declaredPackage string) []string {
	session, err := planscan.OpenSession(javaPlanRules, javaPlanRules.Allowed(true))
	if err != nil {
		return nil
	}
	defer session.Close()
	scan := scanJavaFileWithSession(session, []byte(src), true, false)
	if len(scan.scanPackages) == 0 {
		return nil
	}
	return append([]string(nil), scan.scanPackages...)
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

// Scan identifiers in code-masked source so comments, string literals and
// character literals cannot invent package dependencies.
func javaQualifiedReferences(source string) []string {
	masked := planscan.MaskCommentsAndStrings([]byte(source), planscan.CommentFamilyC, planscan.MaskConfig{})
	return planscan.ScanQualifiedRefs(masked)
}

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
