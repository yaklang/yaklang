package preprocess

import (
	"io/fs"
	"path"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/utils/filesys"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
)

// HeaderEntry is a registered header file.
type HeaderEntry struct {
	Path    string
	Content []byte
}

// HeaderRegistry indexes project .h headers for include resolution.
type HeaderRegistry struct {
	byPath   map[string]*HeaderEntry
	byBase   map[string]*HeaderEntry // nil marks an ambiguous basename
	bySuffix map[string]*HeaderEntry // unique multi-segment path suffix
}

// BuildHeaderRegistry walks fs and indexes .h files.
// .h.in templates are build inputs only and are intentionally excluded.
func BuildHeaderRegistry(filesystem fi.FileSystem) *HeaderRegistry {
	return BuildHeaderRegistryWithExtensions(filesystem, nil)
}

// BuildHeaderRegistryWithExtensions indexes the given header extensions. An
// empty list means only ".h", which is the C profile.
func BuildHeaderRegistryWithExtensions(filesystem fi.FileSystem, extensions []string) *HeaderRegistry {
	if len(extensions) == 0 {
		extensions = []string{".h"}
	}
	accepted := make(map[string]bool, len(extensions))
	for _, extension := range extensions {
		accepted[strings.ToLower(extension)] = true
	}
	reg := &HeaderRegistry{
		byPath:   make(map[string]*HeaderEntry),
		byBase:   make(map[string]*HeaderEntry),
		bySuffix: make(map[string]*HeaderEntry),
	}
	_ = filesys.Recursive(".", filesys.WithFileSystem(filesystem), filesys.WithFileStat(func(filePath string, info fs.FileInfo) error {
		if info.IsDir() {
			return nil
		}
		reg.indexPath(filesystem, filePath, accepted)
		return nil
	}))
	return reg
}

func (r *HeaderRegistry) indexPath(filesystem fi.FileSystem, filePath string, accepted map[string]bool) {
	name := path.Base(filePath)
	if strings.HasSuffix(name, ".h.in") {
		return
	}
	if !accepted[strings.ToLower(filesystem.Ext(name))] {
		return
	}
	rel := projectPath(filePath)
	data, err := filesystem.ReadFile(filePath)
	if err != nil {
		return
	}
	entry := &HeaderEntry{Path: rel, Content: data}
	r.byPath[rel] = entry
	// A basename or path suffix is only a last resort for projects without
	// build flags. Never let traversal order choose between different files.
	base := path.Base(rel)
	if old, ok := r.byBase[base]; ok && (old == nil || old.Path != rel) {
		r.byBase[base] = nil
	} else {
		r.byBase[base] = entry
	}
	for rest := rel; ; {
		i := strings.IndexByte(rest, '/')
		if i < 0 {
			break
		}
		rest = rest[i+1:]
		if !strings.Contains(rest, "/") {
			continue
		}
		if old, ok := r.bySuffix[rest]; ok && (old == nil || old.Path != rel) {
			r.bySuffix[rest] = nil
		} else {
			r.bySuffix[rest] = entry
		}
	}
}

func projectPath(p string) string {
	return trimDot(path.Clean(normalizeSlash(p)))
}

// Lookup checks the canonical path before the conventional include root
// and unambiguous short names. Never discard an explicit directory.
func (r *HeaderRegistry) Lookup(requested string) (*HeaderEntry, bool) {
	key := projectPath(requested)
	if e := r.byPath[key]; e != nil {
		return e, true
	}
	if e := r.byPath["include/"+key]; e != nil {
		return e, true
	}
	if strings.Contains(key, "/") {
		e := r.bySuffix[key]
		return e, e != nil
	}
	e := r.byBase[key]
	return e, e != nil
}

// ResolveStoredPath maps a requested include path to the registry key.
func (r *HeaderRegistry) ResolveStoredPath(requested string) (string, bool) {
	if e, ok := r.Lookup(requested); ok {
		return e.Path, true
	}
	return "", false
}

// UniqueEntries returns each indexed header once in a stable merge order.
func (r *HeaderRegistry) UniqueEntries() []*HeaderEntry {
	if r == nil {
		return nil
	}
	out := make([]*HeaderEntry, 0, len(r.byPath))
	for _, e := range r.byPath {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func trimDot(p string) string {
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, ".\\")
	p = strings.TrimPrefix(p, "/")
	p = strings.TrimPrefix(p, "\\")
	return p
}
