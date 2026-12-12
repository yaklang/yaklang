package ssadb

import (
	"database/sql"
	"regexp"
	"strings"
	"sync"

	"github.com/gobwas/glob"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

type NameCache struct {
	db *gorm.DB
	sync.RWMutex
	// Only names without an ID need separate storage. Once assigned, the
	// reverse index owns the canonical string for both Intern and GetName.
	unnumbered map[string]string
	nameToId   map[string]int64
	idToName   map[int64]string
	program    string
	loaded     bool
	// useDB controls whether the cache touches the SSA database. When false
	// (in-memory programs, e.g. ssa2llvm AOT compiles), the cache never calls
	// GetDB and assigns ids from an in-memory counter — so building the SSA
	// program does not open/migrate the YakIT/SSA database. When true
	// (DB-backed programs, e.g. the interpreter's incremental compile), the
	// cache preloads existing name<->id mappings from the DB. New ids are
	// assigned in memory and persisted by Flush, not by a transaction per name.
	useDB   bool
	nextID  int64
	pending []IrNamePool
}

// NewNameCache creates a name cache for program. useDB selects DB-backed mode;
// pass false for in-memory programs so the cache never touches the SSA database.
func NewNameCache(program string, useDB bool) *NameCache {
	var db *gorm.DB
	if useDB {
		db = programIRDB(GetDB(), program)
	}
	return newNameCache(program, db, useDB)
}

func NewNameCacheWithDB(program string, db *gorm.DB) *NameCache {
	return newNameCache(program, db, db != nil)
}

func newNameCache(program string, db *gorm.DB, useDB bool) *NameCache {
	cache := &NameCache{
		db:       db,
		nameToId: make(map[string]int64),
		idToName: make(map[int64]string),
		program:  program,
		useDB:    useDB,
	}
	if useDB {
		cache.Preload()
	}
	return cache
}

func (c *NameCache) getDB() *gorm.DB {
	if c.db != nil {
		return c.db
	}
	return programIRDB(GetDB(), c.program)
}

// Intern owns its strings so substrings cannot pin entire source buffers.
// It must not assign IDs, include type-only strings in pattern matches, or
// access the database. The same lock protects promotion to a numbered name.
func (c *NameCache) Intern(name string) string {
	if c == nil || name == "" {
		return name
	}
	c.RLock()
	owned, ok := c.internedLocked(name)
	c.RUnlock()
	if ok {
		return owned
	}

	c.Lock()
	defer c.Unlock()
	if owned, ok = c.internedLocked(name); ok {
		return owned
	}
	if c.unnumbered == nil {
		c.unnumbered = make(map[string]string)
	}
	owned = strings.Clone(name)
	c.unnumbered[owned] = owned
	return owned
}

func (c *NameCache) internedLocked(name string) (string, bool) {
	if id, ok := c.nameToId[name]; ok {
		return c.idToName[id], true
	}
	owned, ok := c.unnumbered[name]
	return owned, ok
}

// Caller holds the write lock. Reuse storage already handed out by Intern,
// including when an existing name is discovered by a delayed database load.
func (c *NameCache) bindLocked(name string, id int64) string {
	if owned, ok := c.unnumbered[name]; ok {
		delete(c.unnumbered, name)
		name = owned
	} else if existing, ok := c.nameToId[name]; ok {
		name = c.idToName[existing]
	} else {
		name = strings.Clone(name)
	}
	c.nameToId[name] = id
	c.idToName[id] = name
	return name
}

func (c *NameCache) Preload() {
	if !c.useDB {
		return
	}

	c.RLock()
	if c.loaded {
		c.RUnlock()
		return
	}
	c.RUnlock()

	db := c.getDB()
	if db == nil {
		return
	}

	var items []IrNamePool
	if err := db.Where("program_name = ?", c.program).Find(&items).Error; err != nil {
		return
	}

	c.Lock()
	defer c.Unlock()
	if c.loaded {
		return
	}
	for _, item := range items {
		c.bindLocked(item.Name, item.NameID)
	}
	// 约定：name_id=0 表示空字符串 ""
	c.nameToId[""] = 0
	c.idToName[0] = ""
	c.loaded = true
}

func (c *NameCache) GetID(name string) int64 {
	// id=0 约定表示空字符串 ""，数据库 namepool 表中 id=0 对应 name=""
	if name == "" {
		c.Lock()
		c.nameToId[""] = 0
		c.idToName[0] = ""
		c.Unlock()
		return 0
	}
	if id, ok := c.cachedID(name); ok {
		return id
	}

	if !c.useDB {
		// In-memory: assign a fresh local id. 0 is reserved for "".
		c.Lock()
		defer c.Unlock()
		if id, ok := c.nameToId[name]; ok {
			return id
		}
		c.nextID++
		id := c.nextID
		c.bindLocked(name, id)
		return id
	}

	// Allocate outside the cache lock. Holding that lock across SQLite made
	// every new variable name wait on the instruction writer's transaction.
	c.Preload()
	if id, ok := c.cachedID(name); ok {
		return id
	}
	db := c.getDB()
	if db == nil {
		return 0
	}
	id, err := reserveNamePoolID(db)
	if err != nil || id == 0 {
		return 0
	}
	c.Lock()
	defer c.Unlock()
	if existing, ok := c.nameToId[name]; ok {
		return existing
	}
	name = c.bindLocked(name, id)
	c.pending = append(c.pending, IrNamePool{ProgramName: c.program, NameID: id, Name: name})
	return id
}

func (c *NameCache) cachedID(name string) (int64, bool) {
	c.RLock()
	defer c.RUnlock()
	id, ok := c.nameToId[name]
	return id, ok
}

// namePoolSeq hands out name_id values for this process. NameID is the table
// primary key, shared by every program, and a NameCache can hold ids that it
// reserved but has not flushed yet. The counter must therefore never move
// backwards across a database rebind: re-seeding it from MAX(name_id) alone
// would hand out a still-pending id a second time, and the older cache's flush
// would then fail with "UNIQUE constraint failed: ir_name_pool_v1.name_id".
// Rebinding happens whenever the global SSA handle changes, so the sequence is
// tracked per underlying database but always keeps the highest value issued.
var namePoolSeq = struct {
	sync.Mutex
	db     interface{}
	next   int64
	seeded bool
}{}

func reserveNamePoolID(db *gorm.DB) (int64, error) {
	if db == nil || db.DB() == nil {
		return 0, nil
	}
	namePoolSeq.Lock()
	defer namePoolSeq.Unlock()
	sqlDB := db.DB()
	if !namePoolSeq.seeded || namePoolSeq.db != sqlDB {
		var maxID int64
		query := "SELECT COALESCE(MAX(name_id), 0) FROM " + QuoteIdent(db, TableIrNamePool)
		row := nativeQueryRowContext(db, nil, query)
		if row == nil {
			return 0, sql.ErrConnDone
		}
		if err := row.Scan(&maxID); err != nil {
			return 0, err
		}
		// Jump forward for a database that already holds ids, never back:
		// reservations made before the rebind are still unflushed.
		if maxID > namePoolSeq.next {
			namePoolSeq.next = maxID
		}
		namePoolSeq.db = sqlDB
		namePoolSeq.seeded = true
	}
	namePoolSeq.next++
	return namePoolSeq.next, nil
}

// Flush writes names assigned since the previous flush. GetID itself does not
// start a transaction.
func (c *NameCache) Flush() error {
	if c == nil || !c.useDB {
		return nil
	}
	c.Lock()
	pending := c.pending
	c.pending = nil
	c.Unlock()
	if len(pending) == 0 {
		return nil
	}
	db := c.getDB()
	if db == nil {
		c.Lock()
		c.pending = append(pending, c.pending...)
		c.Unlock()
		return nil
	}
	// The index saver flushes names before opening its transaction. Give this
	// separate write the same busy retry policy when an IR batch is committing.
	insert := func(tx *gorm.DB) error {
		return tx.CreateInBatches(pending, 500).Error
	}
	var err error
	if _, inTx := db.CommonDB().(*sql.Tx); !inTx && schema.IsSQLite(db) {
		err = utils.GormTransaction(db, insert)
	} else {
		err = insert(db)
	}
	if err != nil {
		c.Lock()
		c.pending = append(pending, c.pending...)
		c.Unlock()
		return err
	}
	return nil
}

func (c *NameCache) GetName(id int64) string {
	if id == 0 {
		return ""
	}

	c.RLock()
	if name, ok := c.idToName[id]; ok {
		c.RUnlock()
		return name
	}
	c.RUnlock()

	// A concurrent Intern must not wait for a database transaction.
	if !c.useDB {
		// In-memory: an id not in the map was never assigned by this cache.
		return ""
	}

	db := c.getDB()
	if db == nil {
		return ""
	}

	var entry IrNamePool
	if err := db.Where("program_name = ? AND name_id = ?", c.program, id).First(&entry).Error; err != nil {
		return ""
	}

	c.Lock()
	defer c.Unlock()
	if name, ok := c.idToName[id]; ok {
		return name
	}
	return c.bindLocked(entry.Name, entry.NameID)
}

func (c *NameCache) GetIDsByPattern(pattern string, mode CompareMode) []int64 {
	c.Preload()

	c.RLock()
	defer c.RUnlock()

	var result []int64

	switch mode {
	case ExactCompare:
		if id, ok := c.nameToId[pattern]; ok {
			result = append(result, id)
		}
	case GlobCompare:
		g, err := glob.Compile(pattern)
		if err != nil {
			return nil
		}
		for name, id := range c.nameToId {
			if g.Match(name) {
				result = append(result, id)
			}
		}
	case RegexpCompare:
		re, err := regexp.Compile(pattern)
		if err != nil {
			return nil
		}
		for name, id := range c.nameToId {
			if re.MatchString(name) {
				result = append(result, id)
			}
		}
	}
	return result
}
