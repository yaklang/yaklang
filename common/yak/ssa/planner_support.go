package ssa

import (
	"bytes"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type PlannerPartitionOptions struct {
	Language          ssaconfig.Language
	Extensions        []string
	DepOnlyExtensions []string
	ResourcePrefix    string
	UnitKeyPrefix     string
	Mode              int
	MaxFiles          int
	DeclaredLibrary   bool
}

func extSet(xs []string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[strings.ToLower(x)] = true
	}
	return m
}

func PartitionPlannerUnits(fs fi.FileSystem, files []string, packagesByFile map[string][]string, o PlannerPartitionOptions) []*CompileUnit {
	sources, depOnly := extSet(o.Extensions), extSet(o.DepOnlyExtensions)
	isSource := func(f string) bool {
		ext := strings.ToLower(fs.Ext(f))
		if depOnly[ext] {
			return false
		}
		return len(sources) == 0 || sources[ext]
	}
	units := map[string]*CompileUnit{}
	var order []*CompileUnit
	add := func(key, unitPath, file string) {
		u := units[key]
		if u == nil {
			u = &CompileUnit{Key: key, Path: unitPath, Language: o.Language, DeclaredLibrary: o.DeclaredLibrary}
			units[key] = u
			order = append(order, u)
		}
		if o.MaxFiles > 0 && len(u.Files) >= o.MaxFiles && (strings.HasPrefix(key, "dir:") || strings.HasPrefix(key, "unit:")) {
			for shard := 2; ; shard++ {
				sk := key + "/__shard" + strconv.Itoa(shard)
				if units[sk] == nil {
					units[sk] = &CompileUnit{Key: sk, Path: unitPath, Language: o.Language, DeclaredLibrary: o.DeclaredLibrary}
					order = append(order, units[sk])
				}
				if u = units[sk]; len(u.Files) < o.MaxFiles {
					break
				}
			}
		}
		u.Files = append(u.Files, file)
		if info, err := fs.Stat(file); err == nil && info != nil {
			u.Bytes += info.Size()
		}
	}
	for _, file := range files {
		dir := UnitDir(fs, file)
		norm := NormalizeUnitPath(fs, file)
		key, unitPath := "dir:"+NormalizeUnitPath(fs, dir), dir
		if !isSource(file) && o.ResourcePrefix != "" && !depOnly[strings.ToLower(fs.Ext(file))] {
			key = o.ResourcePrefix + NormalizeUnitPath(fs, dir)
		} else if !depOnly[strings.ToLower(fs.Ext(file))] {
			switch o.Mode {
			case 1:
				if pkgs := packagesByFile[norm]; len(pkgs) > 0 && pkgs[0] != "" {
					key, unitPath = o.UnitKeyPrefix+pkgs[0], PackagePath(pkgs[0])
				}
			case 2:
				key = o.UnitKeyPrefix + norm
			}
		}
		add(key, unitPath, file)
	}
	for _, u := range order {
		sort.Strings(u.Files)
	}
	return order
}

func ResolvePlannerPackage(packageToKey map[string]string, raw string) string {
	raw = strings.TrimSuffix(strings.TrimSpace(raw), ".*")
	for raw != "" {
		if key := packageToKey[raw]; key != "" {
			return key
		}
		dot := strings.LastIndexByte(raw, '.')
		if dot < 0 {
			break
		}
		raw = raw[:dot]
	}
	return ""
}

func ResolvePlannerFile(fs fi.FileSystem, pathToKey, fileToKey map[string]string, importer, raw string, exts []string) string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, ".") {
		if key := ResolveRelativeImportUnit(fs, pathToKey, fileToKey, importer, raw, exts); key != "" {
			return key
		}
	}
	dir := UnitDir(fs, importer)
	for _, base := range []string{raw, strings.TrimPrefix(raw, "/"), path.Join(dir, strings.TrimPrefix(raw, "/"))} {
		base = CleanUnitPath(fs, base)
		lookups := []string{base}
		if fs.Ext(base) == "" {
			for _, ext := range exts {
				if !strings.HasPrefix(ext, ".") {
					ext = "." + ext
				}
				lookups = append(lookups, base+ext, path.Join(base, "index"+ext))
			}
		}
		for _, c := range lookups {
			norm := NormalizeUnitPath(fs, c)
			if key := fileToKey[norm]; key != "" {
				return key
			}
			if key := pathToKey[strings.Trim(norm, "/")]; key != "" {
				return key
			}
		}
		if key := pathToKey[strings.Trim(base, "/")]; key != "" {
			return key
		}
		if d := CleanUnitPath(fs, UnitDir(fs, base)); d != "" && d != "." {
			if key := pathToKey[d]; key != "" {
				return key
			}
		}
	}
	return ""
}

func ResolvePlannerModulePath(fs fi.FileSystem, units []*CompileUnit, pathToKey map[string]string, raw string) []string {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if raw == "" {
		return nil
	}
	var out []string
	add := func(key string) {
		if key != "" && !containsStringUtil(out, key) {
			out = append(out, key)
		}
	}
	mp := strings.ReplaceAll(raw, ".", "/")
	candidates := []string{mp}
	if i := strings.IndexByte(mp, '/'); i > 0 {
		candidates = append(candidates, mp[:i])
	}
	for _, c := range candidates {
		c = strings.Trim(CleanUnitPath(fs, c), "/")
		if c == "" {
			continue
		}
		if key := pathToKey[c]; key != "" {
			add(key)
		}
		for _, u := range units {
			if u == nil || u.Path == "" {
				continue
			}
			up := strings.Trim(CleanUnitPath(fs, strings.ReplaceAll(u.Path, "\\", "/")), "/")
			if up == c || strings.HasSuffix(up, "/"+c) {
				add(u.Key)
			}
		}
	}
	return out
}

func containsStringUtil(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

type PlannerPlanIndex struct{ PackageToKey, FileToKey, PathToKey map[string]string }

func BuildPlannerIndex(fs fi.FileSystem, units []*CompileUnit, packages map[string][]string) PlannerPlanIndex {
	idx := PlannerPlanIndex{PackageToKey: map[string]string{}, FileToKey: map[string]string{}, PathToKey: UnitPathIndex(units)}
	pkgs := NewUniqueStringIndex()
	for _, u := range units {
		for _, f := range u.Files {
			norm := NormalizeUnitPath(fs, f)
			if _, ok := idx.FileToKey[norm]; !ok {
				idx.FileToKey[norm] = u.Key
			}
			for _, pkg := range packages[norm] {
				pkgs.Add(pkg, u.Key)
			}
		}
	}
	idx.PackageToKey = pkgs.Values()
	return idx
}

var (
	QualifiedRefRe = regexp.MustCompile("(?:(?:(?:`[^`\\r\\n]+`|[a-z_][a-z0-9_$]*)\\.){2,}(?:`[^`\\r\\n]+`|[A-Za-z_$][A-Za-z0-9_$]*)(?:\\.(?:`[^`\\r\\n]+`|[A-Za-z_$][A-Za-z0-9_$]*))*|(?:`[^`\\r\\n]+`|[a-z_][a-z0-9_$]*)\\.[A-Z][A-Za-z0-9_$]*(?:\\.(?:`[^`\\r\\n]+`|[A-Za-z_$][A-Za-z0-9_$]*))*)")
	quotedRe       = regexp.MustCompile("\"(?:\\\\.|[^\"\\\\\\r\\n])*\"|'(?:\\\\.|[^'\\\\\\r\\n])*'|`[^`]*`")
	importRefRe    = regexp.MustCompile(`(?m)^[ \t]*import[ \t]+(?:static[ \t]+)?([A-Za-z_][A-Za-z0-9_.]*)`)
)

func ExtractQuoted(s string) (out []string) {
	for _, m := range quotedRe.FindAllString(s, -1) {
		v, err := strconv.Unquote(m)
		if err != nil && len(m) >= 2 {
			v = strings.ReplaceAll(strings.ReplaceAll(m[1:len(m)-1], `\\`, `\`), `\'`, `'`)
		}
		if v != "" {
			out = append(out, v)
		}
	}
	return
}

func ExtractGroup(re *regexp.Regexp) func(string) []string {
	return func(s string) []string {
		if m := re.FindStringSubmatch(s); len(m) > 1 {
			for _, g := range m[1:] {
				if g != "" {
					return []string{g}
				}
			}
		}
		return nil
	}
}

func ExtractQualifiedRefs(code []byte) (out []string) {
	seen := map[string]bool{}
	add := func(raw string) {
		raw = strings.TrimSuffix(strings.TrimSuffix(strings.ReplaceAll(raw, "`", ""), ".*"), ".")
		if raw != "" && !seen[raw] {
			seen[raw] = true
			out = append(out, raw)
		}
	}
	s := string(code)
	for _, raw := range QualifiedRefRe.FindAllString(s, -1) {
		add(raw)
	}
	for _, m := range importRefRe.FindAllStringSubmatch(s, -1) {
		add(m[1])
	}
	return
}

func HasOpener(data []byte, openers [][]byte) bool {
	for _, op := range openers {
		if bytes.Contains(data, op) {
			return true
		}
	}
	return false
}

func HasUnclosedOpener(data, code []byte, openers [][]byte) bool {
	for _, op := range openers {
		for off := 0; ; {
			idx := bytes.Index(data[off:], op)
			if idx < 0 {
				break
			}
			pos := off + idx
			for i := pos; i < min(pos+len(op), len(code)); i++ {
				if code[i] != ' ' {
					return true
				}
			}
			off = pos + 1
		}
	}
	return false
}
func StartsInCode(src, code []byte, from, to int) bool {
	for i := from; i < min(to, len(src)); i++ {
		if c := src[i]; c != ' ' && c != '\t' && c != '\r' && c != '\n' && c != '\v' && c != '\f' {
			return i < len(code) && code[i] != ' '
		}
	}
	return false
}
func LineBounds(src []byte, pos int) (int, int) {
	pos = min(max(pos, 0), len(src))
	start := bytes.LastIndexByte(src[:pos], '\n') + 1
	if end := bytes.IndexByte(src[pos:], '\n'); end >= 0 {
		return start, pos + end + 1
	}
	return start, len(src)
}
func HeaderScanLimit(src []byte, re *regexp.Regexp) int {
	if re != nil {
		if loc := re.FindIndex(src); loc != nil && loc[0] > 0 && !bytes.Contains(src[:loc[0]], []byte("/*")) {
			return loc[0]
		}
	}
	return len(src)
}
