package java2ssa

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"text/scanner"

	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/java/template2java"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

var (
	javaPackageRe      = regexp.MustCompile(`(?m)^\s*package\s+([A-Za-z_][A-Za-z0-9_.]*)\s*;`)
	javaImportRe       = regexp.MustCompile(`(?m)^\s*import\s+(?:static\s+)?([A-Za-z_][A-Za-z0-9_.]*)(?:\.\*)?\s*;`)
	javaStringRe       = regexp.MustCompile(`"((?:\\.|[^"\\])*)"`)
	javaClassForNameRe = regexp.MustCompile(`\bClass\s*\.\s*forName\s*\(\s*"([^"]+)"`)

	// Spring scans packages at startup. The convention is static, so the graph
	// must encode it: an application class otherwise looks reachable only from
	// itself and entry pruning would compile a single file.
	javaSpringBootAppRe  = regexp.MustCompile(`@SpringBootApplication\b`)
	javaSpringBootArgsRe = regexp.MustCompile(`(?s)@SpringBootApplication\s*\(([^)]*)\)`)
	javaComponentScanRe  = regexp.MustCompile(`(?s)@ComponentScan\s*\(([^)]*)\)`)
	javaQuotedLiteralRe  = regexp.MustCompile(`"([^"]*)"`)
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

func scanJavaFile(src string, includeDependencies bool) javaFileScan {
	scan := javaFileScan{pkg: strings.Clone(javaPackageOf(src))}
	if !includeDependencies {
		return scan
	}
	for _, match := range javaImportRe.FindAllStringSubmatch(src, -1) {
		scan.imports = append(scan.imports, strings.Clone(match[1]))
	}
	for _, raw := range javaQualifiedReferences(src) {
		scan.qualified = append(scan.qualified, strings.Clone(raw))
	}
	for _, match := range javaClassForNameRe.FindAllStringSubmatch(src, -1) {
		scan.forName = append(scan.forName, strings.Clone(strings.TrimSpace(match[1])))
	}
	for _, base := range javaComponentScanPackages(src, scan.pkg) {
		scan.scanPackages = append(scan.scanPackages, strings.Clone(base))
	}
	for _, match := range javaStringRe.FindAllStringSubmatch(src, -1) {
		scan.templateLiterals = append(scan.templateLiterals, strings.Clone(javaUnquoteLight(match[1])))
	}
	return scan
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
	for _, file := range files {
		unitPath := ssa.UnitDir(fs, file)
		key := "dir:" + ssa.NormalizeUnitPath(fs, unitPath)
		if strings.EqualFold(fs.Ext(file), ".java") {
			scan := scanJavaFile(ssa.ReadUnitSource(fs, file), opts.IncludeDependencies)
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
	match := javaPackageRe.FindStringSubmatch(src)
	if len(match) < 2 {
		return ""
	}
	return match[1]
}

// javaComponentScanPackages returns the packages a Spring application scans at
// startup. @SpringBootApplication defaults to the declaring class's package;
// an explicit scanBasePackages or @ComponentScan basePackages overrides it.
func javaComponentScanPackages(src, declaredPackage string) []string {
	var packages []string
	explicit := false
	collect := func(arguments string) {
		for _, literal := range javaQuotedLiteralRe.FindAllStringSubmatch(arguments, -1) {
			if pkg := strings.TrimSpace(literal[1]); pkg != "" {
				packages = append(packages, pkg)
				explicit = true
			}
		}
	}
	if match := javaSpringBootArgsRe.FindStringSubmatch(src); match != nil {
		collect(match[1])
	}
	for _, match := range javaComponentScanRe.FindAllStringSubmatch(src, -1) {
		collect(match[1])
	}
	if !explicit && declaredPackage != "" && javaSpringBootAppRe.MatchString(src) {
		packages = append(packages, declaredPackage)
	}
	return packages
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

// Scan identifiers rather than matching arbitrary source text, so comments,
// string literals and character literals cannot invent package dependencies.
// This is a conservative graph pass; the Java frontend remains the parser.
func javaQualifiedReferences(source string) []string {
	var lex scanner.Scanner
	lex.Init(strings.NewReader(source))
	lex.Mode = scanner.ScanIdents | scanner.ScanStrings | scanner.ScanChars | scanner.ScanComments | scanner.SkipComments
	lex.Error = func(*scanner.Scanner, string) {} // Java escapes are validated by the frontend.
	var refs []string
	var name strings.Builder
	expectIdent := true
	qualified := false
	flush := func() {
		if qualified {
			refs = append(refs, strings.TrimSuffix(name.String(), "."))
		}
		name.Reset()
		expectIdent = true
		qualified = false
	}
	for tok := lex.Scan(); tok != scanner.EOF; tok = lex.Scan() {
		if tok == scanner.Ident {
			if !expectIdent {
				flush()
			}
			name.WriteString(lex.TokenText())
			expectIdent = false
		} else if tok == '.' && !expectIdent {
			name.WriteByte('.')
			expectIdent = true
			qualified = true
		} else {
			flush()
		}
	}
	flush()
	return refs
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
