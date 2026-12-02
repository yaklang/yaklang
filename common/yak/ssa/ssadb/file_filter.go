package ssadb

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/chanx"
)

// FileFilterMode selects how path sets are applied.
type FileFilterMode int

const (
	FileFilterNone FileFilterMode = iota
	FileFilterExclude
	FileFilterInclude
)

// BuildFilePathSet builds a lookup set for include/exclude matching.
// programName (optional) also indexes program-prefix-stripped forms.
func BuildFilePathSet(files []string, programName string) map[string]struct{} {
	if len(files) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(files)*4)
	add := func(path string) {
		if path == "" {
			return
		}
		n := NormalizeFilePath(path)
		set[n] = struct{}{}
		set[strings.TrimPrefix(n, "/")] = struct{}{}
	}
	for _, filePath := range files {
		add(filePath)
		if programName != "" {
			add(utils.StripProgramNamePrefix(filePath, programName))
		}
	}
	return set
}

// PathInFileSet reports whether filePath matches any key in set.
func PathInFileSet(filePath string, set map[string]struct{}, programName string) bool {
	if len(set) == 0 || filePath == "" {
		return false
	}
	normalized := NormalizeFilePath(filePath)
	if _, ok := set[normalized]; ok {
		return true
	}
	if _, ok := set[strings.TrimPrefix(normalized, "/")]; ok {
		return true
	}
	if programName != "" {
		stripped := NormalizeFilePath(utils.StripProgramNamePrefix(filePath, programName))
		if _, ok := set[stripped]; ok {
			return true
		}
		if _, ok := set[strings.TrimPrefix(stripped, "/")]; ok {
			return true
		}
	}
	return false
}

// FilePathMatcher answers include/exclude file questions and memoizes one
// decision per distinct path. Callers walk instructions in file order, so an
// unchanged path set paired with thousands of instructions from the same file
// paid NormalizeFilePath and StripProgramNamePrefix two times per instruction.
// The matcher computes both checks once per path instead.
type FilePathMatcher struct {
	mode        FileFilterMode
	programName string
	set         map[string]struct{}
	decisions   map[string]bool
	evaluated   int
}

// NewFilePathMatcher builds a matcher for one include/exclude list.
// An empty list or a disabled mode yields an inactive matcher that accepts
// every path, so callers never need to branch on the filter being unused.
func NewFilePathMatcher(files []string, mode FileFilterMode, programName string) *FilePathMatcher {
	set := BuildFilePathSet(files, programName)
	if mode == FileFilterNone || len(set) == 0 {
		return &FilePathMatcher{}
	}
	return &FilePathMatcher{
		mode:        mode,
		programName: programName,
		set:         set,
		decisions:   make(map[string]bool, 64),
	}
}

// Allow reports whether filePath passes the filter. Repeated paths reuse the
// first decision; a nil matcher accepts everything.
func (m *FilePathMatcher) Allow(filePath string) bool {
	if m == nil {
		return true
	}
	if m.mode == FileFilterNone || len(m.set) == 0 {
		return true
	}
	if filePath == "" {
		return true
	}
	if decision, ok := m.decisions[filePath]; ok {
		return decision
	}
	decision := PathPassesFileFilter(filePath, m.set, m.mode, m.programName)
	m.decisions[filePath] = decision
	m.evaluated++
	return decision
}

// Evaluated reports how many distinct paths went through the full filter.
// It is the number of cache misses; production code ignores it.
func (m *FilePathMatcher) Evaluated() int {
	if m == nil {
		return 0
	}
	return m.evaluated
}

// Active reports whether this matcher can reject any path.
func (m *FilePathMatcher) Active() bool {
	if m == nil {
		return false
	}
	return m.mode != FileFilterNone && len(m.set) > 0
}

// PathPassesFileFilter keeps empty paths (extern/lib) under both include and exclude.
// Empty include set → reject; empty exclude set → keep.
func PathPassesFileFilter(filePath string, pathSet map[string]struct{}, mode FileFilterMode, programName string) bool {
	if mode == FileFilterNone || len(pathSet) == 0 {
		return mode != FileFilterInclude
	}
	if filePath == "" {
		return true
	}
	inSet := PathInFileSet(filePath, pathSet, programName)
	switch mode {
	case FileFilterInclude:
		return inSet
	case FileFilterExclude:
		return !inSet
	default:
		return true
	}
}

// NormalizeFilePath ensures a leading "/".
func NormalizeFilePath(filePath string) string {
	if filePath == "" {
		return ""
	}
	if !strings.HasPrefix(filePath, "/") {
		return "/" + filePath
	}
	return filePath
}

// FilePathCacheMemo is a concurrent SourceCodeHash → path memo shared by all
// file filters of one program. Without it every rule rebuilt the same table:
// one scan runs hundreds of rules and each filter call resolved every hash of
// its result set again. Lookup records hits and misses so a test (or a profile)
// can prove that a second rule resolves nothing new.
type FilePathCacheMemo struct {
	mu     sync.RWMutex
	paths  map[string]string
	hits   atomic.Int64
	misses atomic.Int64
}

// NewFilePathCacheMemo creates an empty memo.
func NewFilePathCacheMemo() *FilePathCacheMemo {
	return &FilePathCacheMemo{paths: make(map[string]string)}
}

// Lookup returns the cached path for hash, including a cached miss ("").
func (c *FilePathCacheMemo) Lookup(hash string) (string, bool) {
	if c == nil {
		return "", false
	}
	c.mu.RLock()
	path, ok := c.paths[hash]
	c.mu.RUnlock()
	if ok {
		c.hits.Add(1)
		return path, true
	}
	c.misses.Add(1)
	return "", false
}

// Store records hash → path. An empty path caches a failed editor load.
func (c *FilePathCacheMemo) Store(hash, path string) {
	if c == nil || hash == "" {
		return
	}
	c.mu.Lock()
	if c.paths == nil {
		c.paths = make(map[string]string)
	}
	c.paths[hash] = path
	c.mu.Unlock()
}

// Forget drops one entry. New source files invalidate their hash: a miss
// cached while a source was not yet persisted must not outlive the write.
func (c *FilePathCacheMemo) Forget(hash string) {
	if c == nil || hash == "" {
		return
	}
	c.mu.Lock()
	delete(c.paths, hash)
	c.mu.Unlock()
}

// Len reports how many hashes are memoized.
func (c *FilePathCacheMemo) Len() int {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.paths)
}

// Stats reports Lookup hits and misses.
func (c *FilePathCacheMemo) Stats() (hits, misses int64) {
	if c == nil {
		return 0, 0
	}
	return c.hits.Load(), c.misses.Load()
}

// NewFilePathCacheMemoFromMap copies a plain hash→path cache into a memo. The
// copy is not shared with the caller's map; it exists for the deprecated
// map-typed entry points below.
func NewFilePathCacheMemoFromMap(paths map[string]string) *FilePathCacheMemo {
	copied := make(map[string]string, len(paths))
	for hash, path := range paths {
		copied[hash] = path
	}
	return &FilePathCacheMemo{paths: copied}
}

// ResolveIrCodeFilePath returns the normalized source path for ir.
//
// Deprecated: use ResolveIrCodeFilePathWithMemo so the hash→path cache is
// shared instead of copied once per call.
func ResolveIrCodeFilePath(ir *IrCode, pathCache map[string]string) string {
	return ResolveIrCodeFilePathWithMemo(ir, NewFilePathCacheMemoFromMap(pathCache))
}

// IrCodePassesFileFilter is PathPassesFileFilter for IrCode with a plain
// hash→path cache.
//
// Deprecated: use IrCodePassesFileFilterWithMemo.
func IrCodePassesFileFilter(ir *IrCode, pathSet map[string]struct{}, mode FileFilterMode, programName string, pathCache map[string]string) bool {
	return IrCodePassesFileFilterWithMemo(ir, pathSet, mode, programName, NewFilePathCacheMemoFromMap(pathCache))
}

// ResolveIrCodeFilePathWithMemo returns the normalized source path for ir.
// cache memoizes SourceCodeHash → path across filter runs.
func ResolveIrCodeFilePathWithMemo(ir *IrCode, cache *FilePathCacheMemo) string {
	if ir == nil || ir.IsEmptySourceCodeHash() {
		return ""
	}
	hash := ir.SourceCodeHash
	if path, ok := cache.Lookup(hash); ok {
		return path
	}
	editor, err := GetEditorByHash(hash)
	if err != nil || editor == nil {
		cache.Store(hash, "")
		return ""
	}
	path := editor.GetFilePath()
	if path == "" {
		path = editor.GetUrl()
	}
	path = NormalizeFilePath(path)
	cache.Store(hash, path)
	return path
}

// IrCodePassesFileFilter is PathPassesFileFilter for IrCode with hash→path cache.
func IrCodePassesFileFilterWithMemo(ir *IrCode, pathSet map[string]struct{}, mode FileFilterMode, programName string, pathCache *FilePathCacheMemo) bool {
	if mode == FileFilterNone || len(pathSet) == 0 {
		return mode != FileFilterInclude
	}
	return PathPassesFileFilter(ResolveIrCodeFilePathWithMemo(ir, pathCache), pathSet, mode, programName)
}

// FilterIrCodeChan applies include/exclude file filtering to an IrCode stream.
// The cache lives for this filter run only; callers that run several filters
// for one program share theirs through FilterIrCodeChanWithCache.
func FilterIrCodeChan(ctx context.Context, in <-chan *IrCode, files []string, mode FileFilterMode, programName string) <-chan *IrCode {
	return FilterIrCodeChanWithCache(ctx, in, files, mode, programName, NewFilePathCacheMemo())
}

// FilterIrCodeChanWithCache is FilterIrCodeChan with a caller-owned path cache.
func FilterIrCodeChanWithCache(ctx context.Context, in <-chan *IrCode, files []string, mode FileFilterMode, programName string, pathCache *FilePathCacheMemo) <-chan *IrCode {
	pathSet := BuildFilePathSet(files, programName)
	if mode == FileFilterInclude && len(pathSet) == 0 {
		return emptyIrCodeChan()
	}
	if mode == FileFilterNone || (mode == FileFilterExclude && len(pathSet) == 0) {
		return in
	}
	outC := chanx.NewUnlimitedChan[*IrCode](ctx, 100)
	go func() {
		defer outC.Close()
		for ir := range in {
			if !IrCodePassesFileFilterWithMemo(ir, pathSet, mode, programName, pathCache) {
				continue
			}
			outC.SafeFeed(ir)
		}
	}()
	return outC.OutputChannel()
}
