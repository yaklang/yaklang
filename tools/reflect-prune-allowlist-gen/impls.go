package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/importer"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
)

// maxImporterPackages bounds how many reverse dependencies are inspected per
// interface. Implementations almost always live in a direct importer; the cap
// keeps generation deterministic and fast for ubiquitous packages.
const maxImporterPackages = 250

// typeResolver discovers concrete in-repo implementations of an interface using
// the compiler's export data. Candidate packages are the interface's own
// package plus its in-repo reverse dependencies (packages that can reference
// the interface type). It is deliberately deterministic: packages are imported
// once, candidate type names come from the repository AST scan, and output is
// sorted.
type typeResolver struct {
	repo   string
	module string
	scan   *ScanResult
	fset   *token.FileSet

	packages     map[string]*resolvedPackage
	exports      map[string]string
	imported     map[string]*types.Package
	listed       map[string]bool
	listFailures map[string]error
}

type resolvedPackage struct {
	pkg *types.Package
	err error
}

// NewTypeResolver builds the interface implementation resolver. It only
// resolves interfaces that live inside this module; stdlib/third-party
// interfaces are left to the runtime closure.
func NewTypeResolver(repo, module string, scan *ScanResult) InterfaceResolver {
	return &typeResolver{
		repo:         repo,
		module:       module,
		scan:         scan,
		fset:         token.NewFileSet(),
		packages:     make(map[string]*resolvedPackage),
		exports:      make(map[string]string),
		imported:     make(map[string]*types.Package),
		listed:       make(map[string]bool),
		listFailures: make(map[string]error),
	}
}

// Implementations returns the canonical `type:` rule keys of every concrete
// in-repo type that implements the named interface.
func (r *typeResolver) Implementations(ifacePackage, ifaceName string) []string {
	if r == nil || r.scan == nil || ifacePackage == "" || ifaceName == "" {
		return nil
	}
	if !r.inModule(ifacePackage) {
		return nil
	}

	scopes := []string{ifacePackage}
	for _, importer := range r.scan.Importers[ifacePackage] {
		if !r.inModule(importer) {
			continue
		}
		scopes = append(scopes, importer)
		if len(scopes) > maxImporterPackages {
			break
		}
	}
	scopes = dedupeStrings(scopes)
	if err := r.ensureExportData(scopes); err != nil {
		return nil
	}

	ifacePkg := r.importPackage(ifacePackage)
	if ifacePkg == nil {
		return nil
	}
	obj := ifacePkg.Scope().Lookup(ifaceName)
	if obj == nil {
		return nil
	}
	iface, ok := types.Unalias(obj.Type()).Underlying().(*types.Interface)
	if !ok || iface.NumMethods() == 0 {
		return nil
	}

	var out []string
	for _, scopePath := range scopes {
		pkg := r.importPackage(scopePath)
		if pkg == nil {
			continue
		}
		for _, candidate := range r.scan.TypeNamesByPackage[scopePath] {
			if scopePath == ifacePackage && candidate == ifaceName {
				continue
			}
			candObj := pkg.Scope().Lookup(candidate)
			if candObj == nil {
				// Unexported types are not present in gc export data; they are
				// covered by the runtime closure when a script can reach them.
				continue
			}
			named, ok := types.Unalias(candObj.Type()).(*types.Named)
			if !ok || named.TypeParams() != nil && named.TypeParams().Len() > 0 {
				continue
			}
			if _, isInterface := named.Underlying().(*types.Interface); isInterface {
				continue
			}
			if types.Implements(named, iface) || types.Implements(types.NewPointer(named), iface) {
				out = append(out, typeRuleKey(scopePath, candidate))
			}
		}
	}
	sort.Strings(out)
	return out
}

func (r *typeResolver) inModule(pkgPath string) bool {
	return pkgPath == r.module || strings.HasPrefix(pkgPath, r.module+"/")
}

func (r *typeResolver) importPackage(pkgPath string) *types.Package {
	if pkg, ok := r.imported[pkgPath]; ok {
		return pkg
	}
	if cached, ok := r.packages[pkgPath]; ok {
		return cached.pkg
	}
	if err := r.ensureExportData([]string{pkgPath}); err != nil {
		r.packages[pkgPath] = &resolvedPackage{err: err}
		return nil
	}
	imp := importer.ForCompiler(r.fset, "gc", func(path string) (io.ReadCloser, error) {
		file, ok := r.exports[path]
		if !ok {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(file)
	})
	pkg, err := imp.Import(pkgPath)
	if err != nil {
		r.packages[pkgPath] = &resolvedPackage{err: err}
		return nil
	}
	r.imported[pkgPath] = pkg
	r.packages[pkgPath] = &resolvedPackage{pkg: pkg}
	return pkg
}

// ensureExportData runs `go list -export -deps -json` for packages that have
// not been listed yet and caches the import path -> export file mapping.
// `go list` uses the build cache, so this is fast once the toolchain has
// compiled the package tree.
func (r *typeResolver) ensureExportData(pkgPaths []string) error {
	var patterns []string
	for _, pkgPath := range pkgPaths {
		if r.listed[pkgPath] {
			continue
		}
		if err, ok := r.listFailures[pkgPath]; ok {
			_ = err
			continue
		}
		patterns = append(patterns, "./"+strings.TrimPrefix(strings.TrimPrefix(pkgPath, r.module), "/"))
		if pkgPath == r.module {
			patterns[len(patterns)-1] = "."
		}
		r.listed[pkgPath] = true
	}
	if len(patterns) == 0 {
		return nil
	}

	args := append([]string{"list", "-export", "-deps", "-json"}, patterns...)
	cmd := exec.Command("go", args...)
	cmd.Dir = r.repo
	cmd.Env = append(os.Environ(), "GO111MODULE=on")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		err = fmt.Errorf("go list %d packages: %w: %s", len(patterns), err, strings.TrimSpace(stderr.String()))
		for _, pkgPath := range pkgPaths {
			r.listFailures[pkgPath] = err
		}
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(stdout.Bytes()))
	for {
		var pkg struct {
			ImportPath string
			Export     string
		}
		if err := dec.Decode(&pkg); err != nil {
			if err == io.EOF {
				break
			}
			return fmt.Errorf("decode go list output: %w", err)
		}
		if pkg.ImportPath != "" && pkg.Export != "" {
			r.exports[pkg.ImportPath] = pkg.Export
		}
	}
	return nil
}

func dedupeStrings(values []string) []string {
	if len(values) < 2 {
		return values
	}
	sort.Strings(values)
	out := values[:0]
	for i, value := range values {
		if i > 0 && values[i-1] == value {
			continue
		}
		out = append(out, value)
	}
	return out
}
