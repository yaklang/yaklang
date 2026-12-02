package ssa

import (
	"path"
	"sort"
	"sync"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func (p *Program) CreateEditor(raw []byte, filepath string, save ...bool) *memedit.MemEditor {
	edit := memedit.NewMemEditorByBytes(raw)
	folder, file := path.Split(filepath)

	edit.SetFolderPath(folder)
	edit.SetFileName(file)
	edit.SetProgramName(p.GetProgramName())
	if len(save) == 0 || save[0] {
		p.SaveEditor(edit)
	}
	return edit
}

func (p *Program) SaveEditor(e *memedit.MemEditor) {
	if p.Cache == nil {
		return
	}
	if p.Cache.sources == nil {
		return
	}
	// A source registered while the program is open can already have a cached
	// path from before it existed: DBWrite scans read opcode and variable
	// results from the database, so a miss cached during compile would keep
	// hiding the file after this write.
	if e != nil {
		p.invalidateFilePathCache(e.GetIrSourceHash())
	}
	p.Cache.sources.RegisterEditor(e)
}

// FilePathCache returns the program-scoped SourceCodeHash → path memo used by
// file filters. Concurrent rules share it; it is created on first use.
func (p *Program) FilePathCache() *ssadb.FilePathCacheMemo {
	if p == nil {
		return nil
	}
	p.filePathCacheOnce.Do(func() {
		p.filePathCache = ssadb.NewFilePathCacheMemo()
	})
	return p.filePathCache
}

// invalidateFilePathCache drops memoized paths for hashes whose source rows
// changed. It does not create the cache: a program that never filtered by file
// pays nothing.
func (p *Program) invalidateFilePathCache(hashes ...string) {
	cache := p.filePathCache
	if cache == nil {
		return
	}
	for _, hash := range hashes {
		cache.Forget(hash)
	}
}

func (p *Program) SaveFolder(folderPath []string) {
	if p.DatabaseKind == ProgramCacheMemory || p.Cache == nil {
		return
	}
	if p.Cache.sources == nil {
		return
	}
	p.Cache.sources.RegisterFolder(folderPath)
}

// sourceStore keeps source payloads until persistence completes. Afterwards
// only URL/hash and visited-file metadata are needed for cross-unit lookups.
type sourceStore struct {
	mode        ProgramCacheKind
	programName string
	db          *gorm.DB

	mu           sync.Mutex
	payloads     map[string]*ssadb.IrSource
	persisted    map[string]struct{}
	editors      map[string]*memedit.MemEditor
	editorsByURL map[string]*memedit.MemEditor
	visitedURLs  map[string]*memedit.MemEditor
	urlHashes    map[string]string

	flushMu        sync.Mutex
	asyncMu        sync.Mutex
	asyncDone      chan struct{}
	asyncRequested bool
	closing        bool

	// onPersisted invalidates program-level caches keyed by source hash once
	// the rows reach the database.
	onPersisted func(hashes ...string)
}

func newSourceStore(prog *Program, mode ProgramCacheKind, db *gorm.DB) *sourceStore {
	programName := ""
	if prog != nil {
		programName = prog.GetProgramName()
	}
	store := &sourceStore{
		mode:         mode,
		programName:  programName,
		db:           db,
		payloads:     make(map[string]*ssadb.IrSource),
		persisted:    make(map[string]struct{}),
		editors:      make(map[string]*memedit.MemEditor),
		editorsByURL: make(map[string]*memedit.MemEditor),
		visitedURLs:  make(map[string]*memedit.MemEditor),
		urlHashes:    make(map[string]string),
	}
	if prog != nil {
		store.onPersisted = prog.invalidateFilePathCache
	}
	return store
}

func (s *sourceStore) RegisterEditor(editor *memedit.MemEditor) {
	if s == nil || editor == nil {
		return
	}
	hash := editor.GetIrSourceHash()
	if hash == "" {
		return
	}

	log.Debugf("SaveEditor: program=%s, path=%s, hash=%s", editor.GetProgramName(), editor.GetFolderPath()+editor.GetFilename(), hash)
	s.rememberEditor(editor.GetUrl(), editor)
	s.registerSource(hash, ssadb.MarshalFile(editor, hash))
}

func (s *sourceStore) rememberEditor(url string, editor *memedit.MemEditor) {
	if s == nil || editor == nil {
		return
	}
	hash := editor.GetIrSourceHash()
	if hash == "" {
		return
	}
	if url == "" {
		url = editor.GetUrl()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.rememberEditorLocked(url, hash, editor)
}

func (s *sourceStore) rememberEditorLocked(url, hash string, editor *memedit.MemEditor) {
	s.editors[hash] = editor
	if url != "" {
		s.editorsByURL[url] = editor
		s.urlHashes[url] = hash
	}
}

func (s *sourceStore) markVisitedEditor(url string, editor *memedit.MemEditor) {
	if s == nil || editor == nil {
		return
	}
	if url == "" {
		url = editor.GetUrl()
	}
	hash := editor.GetIrSourceHash()
	s.mu.Lock()
	defer s.mu.Unlock()
	if hash != "" {
		s.rememberEditorLocked(url, hash, editor)
	}
	if url != "" {
		s.visitedURLs[url] = editor
	}
}

func (s *sourceStore) RegisterFolder(folderPath []string) {
	if s == nil {
		return
	}
	ir := ssadb.MarshalFolder(folderPath)
	if ir == nil {
		return
	}
	s.registerSource(ir.SourceCodeHash, ir)
}

func (s *sourceStore) registerSource(hash string, source *ssadb.IrSource) {
	if s == nil || s.mode != ProgramCacheDBWrite || s.db == nil || hash == "" || source == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.persisted[hash]; ok {
		return
	}
	if _, ok := s.payloads[hash]; ok {
		return
	}
	s.payloads[hash] = source
}

func (s *sourceStore) markPersisted(hashes ...string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, hash := range hashes {
		if hash == "" {
			continue
		}
		delete(s.payloads, hash)
		s.persisted[hash] = struct{}{}
	}
	if s.onPersisted != nil && len(hashes) > 0 {
		s.onPersisted(hashes...)
	}
}

func (s *sourceStore) Close() error {
	if s == nil || s.mode != ProgramCacheDBWrite || s.db == nil {
		return nil
	}
	// Join the single source saver before the final flush. Requests arriving
	// during a previous flush are coalesced, never abandoned by replacing done.
	s.asyncMu.Lock()
	s.closing = true
	done := s.asyncDone
	s.asyncMu.Unlock()
	if done != nil {
		<-done
	}
	if err := s.Flush(); err != nil {
		return err // retain payloads/editors so a failed write can be retried
	}
	s.releaseEditors()
	return nil
}

// FlushAsync hands immutable source rows to one background saver. Compilation
// can continue while SQLite I/O runs; Close is the final completion barrier.
func (s *sourceStore) FlushAsync() {
	if s == nil || s.mode != ProgramCacheDBWrite || s.db == nil {
		return
	}
	s.asyncMu.Lock()
	defer s.asyncMu.Unlock()
	if s.closing {
		return
	}
	s.asyncRequested = true
	if s.asyncDone != nil {
		return
	}
	s.asyncDone = make(chan struct{})
	go s.runAsyncFlush()
}

func (s *sourceStore) runAsyncFlush() {
	for {
		s.asyncMu.Lock()
		if !s.asyncRequested {
			close(s.asyncDone)
			s.asyncDone = nil
			s.asyncMu.Unlock()
			return
		}
		s.asyncRequested = false
		s.asyncMu.Unlock()

		if err := s.Flush(); err != nil {
			log.Errorf("async source flush failed: %v", err)
			continue // retry on the next request or final Close, not a busy loop
		}
		s.ReleasePersistedEditors()
	}
}

func (s *sourceStore) Flush() error {
	if s == nil || s.mode != ProgramCacheDBWrite || s.db == nil {
		return nil
	}
	s.flushMu.Lock()
	defer s.flushMu.Unlock()

	sources, hashes := s.collectRegisteredSources()
	if len(sources) == 0 {
		return nil
	}

	existing, err := s.lookupPersistedHashes(hashes)
	if err != nil {
		log.Errorf("DATABASE: lookup ir source in database error: %v", err)
		return err
	}
	if len(existing) > 0 {
		s.markPersisted(existing...)
	}

	existingSet := make(map[string]struct{}, len(existing))
	for _, hash := range existing {
		existingSet[hash] = struct{}{}
	}

	toSave := make([]*ssadb.IrSource, 0, len(sources))
	savedHashes := make([]string, 0, len(sources))
	for idx, source := range sources {
		if source == nil {
			continue
		}
		hash := hashes[idx]
		if _, ok := existingSet[hash]; ok {
			continue
		}
		toSave = append(toSave, source)
		savedHashes = append(savedHashes, hash)
	}
	if len(toSave) == 0 {
		return nil
	}

	saveErr := utils.GormTransaction(s.db, func(tx *gorm.DB) error {
		if err := tx.CreateInBatches(toSave).Error; err != nil {
			return err
		}
		return nil
	})
	if saveErr != nil {
		log.Errorf("DATABASE: save ir source to database error: %v", saveErr)
		return saveErr
	}
	s.markPersisted(savedHashes...)
	return nil
}

func (s *sourceStore) ReleasePersistedEditors() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	released := 0
	for hash := range s.persisted {
		editor, ok := s.editors[hash]
		if !ok || editor == nil {
			continue
		}
		delete(s.editors, hash)
		released++
	}
	// Use the registered URL/hash pair rather than editor.GetUrl(): one
	// editor can have aliases. This also protects newer text registered at
	// the same URL while an older source write was in flight.
	for url := range s.editorsByURL {
		if _, saved := s.persisted[s.urlHashes[url]]; !saved {
			continue
		}
		delete(s.editorsByURL, url)
		if _, visited := s.visitedURLs[url]; visited {
			s.visitedURLs[url] = nil
		}
	}
	return released
}

func (s *sourceStore) collectRegisteredSources() ([]*ssadb.IrSource, []string) {
	if s == nil {
		return nil, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	sources := make([]*ssadb.IrSource, 0, len(s.payloads))
	hashes := make([]string, 0, len(s.payloads))
	for hash, source := range s.payloads {
		if hash == "" || source == nil {
			continue
		}
		if _, ok := s.persisted[hash]; ok {
			continue
		}
		sources = append(sources, source)
		hashes = append(hashes, hash)
	}
	return sources, hashes
}

func (s *sourceStore) lookupPersistedHashes(hashes []string) ([]string, error) {
	if s == nil || s.db == nil || len(hashes) == 0 {
		return nil, nil
	}

	var existing []string
	query := s.db.Model(&ssadb.IrSource{}).
		Where("program_name = ?", s.programName).
		Where("source_code_hash IN (?)", hashes)
	if err := query.Pluck("source_code_hash", &existing).Error; err != nil {
		return nil, err
	}
	return existing, nil
}

func (s *sourceStore) releaseEditors() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.editors)
	clear(s.editorsByURL)
	clear(s.visitedURLs)
	clear(s.urlHashes)
}

func (s *sourceStore) PersistedCount() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.persisted)
}

func (s *sourceStore) PayloadCount() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.payloads)
}

func (s *sourceStore) EditorCount() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.editors)
}

// residentEditor never falls through to SQLite: the offset reader owns the
// single database fallback for files outside the current compile batch.
func (s *sourceStore) residentEditor(hash string) *memedit.MemEditor {
	if s == nil || hash == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.editors[hash]
}

func (s *sourceStore) GetEditorByHash(hash string) (*memedit.MemEditor, bool) {
	if s == nil || hash == "" {
		return nil, false
	}
	s.mu.Lock()
	editor, ok := s.editors[hash]
	_, persisted := s.persisted[hash]
	s.mu.Unlock()
	if ok && editor != nil {
		return editor, true
	}
	if !persisted {
		return nil, false
	}
	// ssadb owns a bounded source LRU. Do not repopulate this store's
	// unbounded editor maps when a later unit reloads a persisted source.
	editor, err := ssadb.GetEditorByHashInDB(s.db, hash)
	return editor, err == nil && editor != nil
}

func (s *sourceStore) GetEditorByURL(url string) (*memedit.MemEditor, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.Lock()
	editor, ok := s.editorsByURL[url]
	hash := s.urlHashes[url]
	s.mu.Unlock()
	if ok && editor != nil {
		return editor, true
	}
	return s.GetEditorByHash(hash)
}

func (s *sourceStore) GetVisitedEditorByURL(url string) (*memedit.MemEditor, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.Lock()
	editor, ok := s.visitedURLs[url]
	s.mu.Unlock()
	if !ok {
		return nil, false
	}
	if editor != nil {
		return editor, true
	}
	return s.GetEditorByURL(url)
}

func (s *sourceStore) HasEditorURL(url string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.urlHashes[url]
	return ok
}

func (s *sourceStore) HasVisitedURL(url string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.visitedURLs[url]
	return ok
}

func (s *sourceStore) EditorURLs() []string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ret := make([]string, 0, len(s.visitedURLs))
	for url := range s.visitedURLs {
		ret = append(ret, url)
	}
	sort.Strings(ret)
	return ret
}
