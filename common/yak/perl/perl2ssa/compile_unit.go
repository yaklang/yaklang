package perl2ssa

import (
	"path"
	"regexp"
	"strings"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/planscan"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func (*SSABuilder) CompileCapabilities() ssa.CompileCapabilities {
	return ssa.CompileCapabilities{DependencyGraphComplete: true}
}

var (
	perlPackageCaptureRe = regexp.MustCompile(`(?m)^[ \t]*package[ \t]+([A-Za-z_][A-Za-z0-9_:]*)`)
	perlUseCaptureRe     = regexp.MustCompile(`(?m)^[ \t]*use[ \t]+([A-Za-z_][A-Za-z0-9_:]*)`)
	perlRequireCaptureRe = regexp.MustCompile(`\brequire[ \t]+([A-Za-z_][A-Za-z0-9_:]*)`)
	perlVersionPragmaRe  = regexp.MustCompile(`^v\d+$`)
	perlQwListRe         = regexp.MustCompile(`\bqw\s*\(([^)]*)\)`)
)

var perlPragmaNames = map[string]bool{
	"strict": true, "warnings": true, "utf8": true, "vars": true, "constant": true,
	"lib": true, "feature": true, "Exporter": true, "base": true, "parent": true,
}

func perlModuleName(s string) string {
	if m := perlUseCaptureRe.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

func perlNormalizeModule(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || perlPragmaNames[s] || perlVersionPragmaRe.MatchString(s) {
		return ""
	}
	return s
}

func perlExtractParentModules(s string) []string {
	out := planscan.ExtractQuoted(s)
	if len(out) == 0 {
		if m := perlQwListRe.FindStringSubmatch(s); m != nil {
			out = strings.Fields(m[1])
		}
	}
	return out
}

var perlCompileUnitPlanner = planscan.NewPlanner(planscan.PlannerConfig{
	Name:       "perl",
	Language:   ssaconfig.PERL,
	Profile:    planscan.ProfileHash,
	Extensions: nil,
	Rules: []planscan.RuleSpec{
		{ID: 0, Role: planscan.RolePackage,
			Expr:    `(?m)^[ \t]*package[ \t]+[A-Za-z_][A-Za-z0-9_:]*`,
			Extract: planscan.ExtractGroup(perlPackageCaptureRe)},
		{ID: 1, Role: planscan.RoleImport, EdgeKind: "use", DependencyOnly: true,
			Expr:      `(?m)^[ \t]*use[ \t]+[A-Za-z_][A-Za-z0-9_:]*`,
			Extract:   planscan.ExtractGroup(perlUseCaptureRe),
			Normalize: perlNormalizeModule},
		{ID: 2, Role: planscan.RoleImport, EdgeKind: "use", DependencyOnly: true,
			Expr:    `(?m)^[ \t]*use[ \t]+(?:base|parent)[ \t]+[^\r\n;]+`,
			Extract: perlExtractParentModules},
		{ID: 3, Role: planscan.RoleImport, EdgeKind: "require", DependencyOnly: true,
			Expr:    `(?m)(?:^|[;{=(])[ \t]*(?:require|do)[ \t]*\(?\s*(?:"[^"\r\n]+"|'[^'\r\n]+')`,
			Extract: planscan.ExtractQuoted},
		{ID: 4, Role: planscan.RoleImport, EdgeKind: "require", DependencyOnly: true,
			Expr:      `(?m)(?:^|[;{=(])[ \t]*require[ \t]+([A-Za-z_][A-Za-z0-9_:]*)[ \t]*;`,
			ExtractRe: perlRequireCaptureRe},
		{ID: 5, Role: planscan.RoleDynamicFallback, DependencyOnly: true,
			Expr: `(?m)(?:^|[;{=(])[ \t]*(?:require[ \t]+[^\r\n;]|do[ \t]+[^\{\r\n;])`},
		{ID: 6, Role: planscan.RoleDynamicAll, DependencyOnly: true,
			Expr: `@INC\b|use[ \t]+lib[ \t]+[^'"\r\n;]*\$`},
	},
	PartitionMode: planscan.PartitionByDirectory,
	ResolveMode:   planscan.ResolveNone,
})

func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
	return perlCompileUnitPlanner.PlanWithHooks(fs, files, opts, planscan.PlanHooks{ResolveExtra: perlResolveExtra})
}

func perlResolveExtra(fs fi.FileSystem, units []*ssa.CompileUnit, facts map[string]*planscan.FileFacts, idx planscan.PlanIndex) (edges []ssa.UnitRef) {
	pkgToKey := map[string]string{}
	for _, u := range units {
		for _, f := range u.Files {
			if fact := facts[ssa.NormalizeUnitPath(fs, f)]; fact != nil {
				for _, p := range fact.CurrentPackages {
					if p != "" {
						pkgToKey[p] = u.Key
					}
				}
			}
		}
	}
	add := func(u *ssa.CompileUnit, kind, raw, to string) {
		if to != "" && to != u.Key {
			edges = append(edges, ssa.UnitRef{From: u.Key, To: to, Kind: kind, Raw: raw})
		}
	}
	for _, u := range units {
		for _, f := range u.Files {
			fact := facts[ssa.NormalizeUnitPath(fs, f)]
			if fact == nil {
				continue
			}
			for _, imp := range fact.Imports {
				switch imp.Kind {
				case "use":
					add(u, imp.Kind, imp.Raw, perlResolveModule(fs, pkgToKey, idx.FileToKey, f, imp.Raw))
				case "require":
					to := ""
					if strings.Contains(imp.Raw, "/") || strings.Contains(imp.Raw, ".") && !strings.Contains(imp.Raw, "::") {
						to = perlResolveLiteral(fs, idx.FileToKey, f, imp.Raw)
					} else {
						to = perlResolveModule(fs, pkgToKey, idx.FileToKey, f, imp.Raw)
					}
					add(u, imp.Kind, imp.Raw, to)
				}
			}
		}
	}
	return
}

func perlResolveLiteral(fs fi.FileSystem, fileToKey map[string]string, importer, raw string) string {
	raw = strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	dir := ssa.UnitDir(fs, importer)
	var candidates []string
	for _, base := range []string{path.Join(dir, raw), raw} {
		candidates = append(candidates, base)
		if fs.Ext(base) == "" {
			candidates = append(candidates, base+".pm", base+".pl")
		}
	}
	for _, c := range candidates {
		if key := fileToKey[ssa.NormalizeUnitPath(fs, ssa.CleanUnitPath(fs, c))]; key != "" {
			return key
		}
	}
	return ""
}

func perlResolveModule(fs fi.FileSystem, pkgToKey, fileToKey map[string]string, importer, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if key := pkgToKey[raw]; key != "" {
		return key
	}
	rel := strings.TrimPrefix(strings.ReplaceAll(raw, "::", "/"), "/")
	if !strings.HasSuffix(strings.ToLower(rel), ".pm") {
		rel += ".pm"
	}
	dir := ssa.UnitDir(fs, importer)
	for _, base := range []string{path.Join(dir, rel), path.Join(dir, "lib", rel), path.Join("lib", rel), rel} {
		if key := fileToKey[ssa.NormalizeUnitPath(fs, ssa.CleanUnitPath(fs, base))]; key != "" {
			return key
		}
	}
	for file, key := range fileToKey {
		if strings.HasSuffix(file, "/"+rel) || file == rel {
			return key
		}
	}
	return ""
}
