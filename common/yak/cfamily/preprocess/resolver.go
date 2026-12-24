package preprocess

import (
	"io"
	"path"
	"strings"

	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
)

// ResolvedHeader is a project or external header ready for macro collection.
type ResolvedHeader struct {
	Path    string
	Content []byte
	// External marks a header resolved from an external include root (the
	// c-std-headers pack) rather than from the project tree.
	External bool
}

// IncludeResolver resolves #include paths against the header registry.
type IncludeResolver struct {
	registry   *HeaderRegistry
	config     PreprocessConfig
	externalFS []fi.FileSystem
}

func NewIncludeResolver(registry *HeaderRegistry, config PreprocessConfig) *IncludeResolver {
	var roots []fi.FileSystem
	roots = append(roots, config.ExternalIncludeFS...)
	roots = append(roots, openExternalIncludeFS(config.ExternalIncludeDirs)...)
	return &IncludeResolver{
		registry:   registry,
		config:     config,
		externalFS: roots,
	}
}

// Resolve finds a project header for an #include directive.
func (r *IncludeResolver) Resolve(includePath string, system bool, includingFile string) (storedPath string, ok bool) {
	h, ok := r.ResolveHeader(includePath, system, includingFile)
	if !ok {
		return "", false
	}
	return h.Path, true
}

// ResolveHeader finds a project or external header and returns its contents.
func (r *IncludeResolver) ResolveHeader(includePath string, system bool, includingFile string) (ResolvedHeader, bool) {
	includePath = normalizeSlash(includePath)
	if e := r.resolveProject(includePath, system, includingFile); e != nil {
		return ResolvedHeader{Path: e.Path, Content: e.Content}, true
	}
	if stored, content, ok := readExternalHeader(r.externalFS, includePath); ok {
		return ResolvedHeader{Path: stored, Content: content, External: true}, true
	}
	// Public headers are often installed together under a new prefix.
	// In a source-only checkout, <sdk/common.h> in api/public.h may refer
	// to api/common.h. Only infer this after all exact roots failed, for
	// a registered header with a unique sibling, never an unrelated file.
	if system && strings.Contains(includePath, "/") {
		from := r.registry.byPath[projectPath(includingFile)]
		e := r.registry.byBase[path.Base(includePath)]
		if from != nil && e != nil && path.Dir(from.Path) == path.Dir(e.Path) {
			return ResolvedHeader{Path: e.Path, Content: e.Content}, true
		}
	}
	return ResolvedHeader{}, false
}

func (r *IncludeResolver) resolveProject(includePath string, system bool, includingFile string) *HeaderEntry {
	// Search exact paths first. Resolving an alias at each step can hide
	// a file in a later -I directory or the quoted file's own directory.
	files := r.registry.byPath
	dir := path.Dir(projectPath(includingFile))
	if !system {
		if e := files[path.Join(dir, includePath)]; e != nil {
			return e
		}
	}
	for _, root := range r.config.IncludeDirs {
		if e := files[path.Join(projectPath(root), includePath)]; e != nil {
			return e
		}
	}
	if system && r.config.SkipSystemIncludes && len(r.externalFS) == 0 &&
		!r.config.ResolveProjectAngleIncludes && !strings.Contains(includePath, "/") {
		return nil
	}

	// Without a compile database, also try conventional project roots.
	key := projectPath(includePath)
	if system {
		if e := files["include/"+key]; e != nil {
			return e
		}
	}
	if e := files[key]; e != nil {
		return e
	}
	if !system {
		if e := files["include/"+key]; e != nil {
			return e
		}
	}
	if r.config.ResolveProjectAngleIncludes {
		// Vendored C++ headers may be rooted above the current header.
		for dir != "." && dir != "/" && dir != ".." {
			if e := files[path.Join(dir, includePath)]; e != nil {
				return e
			}
			dir = path.Dir(dir)
		}
	}
	if strings.Contains(key, "/") {
		return r.registry.bySuffix[key]
	}
	return r.registry.byBase[key]
}

// Close releases zip archives opened as external include roots.
func (r *IncludeResolver) Close() error {
	if r == nil {
		return nil
	}
	var first error
	for _, root := range r.externalFS {
		c, ok := root.(io.Closer)
		if !ok {
			continue
		}
		if err := c.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}
