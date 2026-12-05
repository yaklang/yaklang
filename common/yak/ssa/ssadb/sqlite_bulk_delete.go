package ssadb

import (
	"fmt"

	"github.com/yaklang/gorm"
)

// BeginSQLiteBulkDelete relaxes SQLite durability for a large DELETE and
// returns a function that restores the compile write profile.
//
// Deleting a multi-million-row program with journaling FULL writes every row
// image through the WAL before the compile can start. The delete is a
// destructive pre-step of a full recompile: the old rows are gone either way,
// and a crash leaves the program to be deleted again on the next attempt.
// Non-SQLite databases keep their defaults.
func BeginSQLiteBulkDelete(db *gorm.DB) func() {
	if !isSQLiteDB(db) || db.DB() == nil {
		return func() {}
	}
	pragmas := []struct {
		name      string
		temporary int
		previous  int
	}{
		{name: "synchronous", temporary: 0},
		{name: "wal_autocheckpoint", temporary: 0},
		{name: "cache_size", temporary: -1048576},
	}
	for i := range pragmas {
		p := &pragmas[i]
		if err := db.Raw("PRAGMA " + p.name).Row().Scan(&p.previous); err != nil {
			log.Warnf("read SQLite bulk delete setting %s: %v", p.name, err)
			return func() {}
		}
	}
	set := func(name string, value int) {
		if err := db.Exec(fmt.Sprintf("PRAGMA %s = %d", name, value)).Error; err != nil {
			log.Warnf("set SQLite bulk delete setting %s: %v", name, err)
		}
	}
	for _, p := range pragmas {
		set(p.name, p.temporary)
	}
	return func() {
		// Restoring FULL on a NORMAL SSA connection makes every later
		// instruction transaction wait for a WAL fsync.
		for _, p := range pragmas {
			set(p.name, p.previous)
		}
	}
}

// BeginSQLiteSingleConn pins the pool to one connection so PRAGMAs and the
// bulk DELETE run on the same connection. SQLite PRAGMAs are per-connection;
// the SSA pool otherwise has eight connections and the delete could land on
// one that still has FULL synchronous and WAL autocheckpoint enabled.
func BeginSQLiteSingleConn(db *gorm.DB) func() {
	if !isSQLiteDB(db) || db.DB() == nil {
		return func() {}
	}
	sqlDB := db.DB()
	original := sqlDB.Stats().MaxOpenConnections
	if original <= 1 {
		return func() {}
	}
	sqlDB.SetMaxOpenConns(1)
	return func() {
		sqlDB.SetMaxOpenConns(original)
	}
}
