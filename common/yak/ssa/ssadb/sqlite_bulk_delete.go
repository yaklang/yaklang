package ssadb

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
)

// Deprecated: use WithSQLiteBulkDelete to configure the connection running the delete.
func BeginSQLiteBulkDelete(db *gorm.DB) func() { return func() {} }

// Deprecated: pool sizing is independent of bulk delete operations.
func BeginSQLiteSingleConn(db *gorm.DB) func() { return func() {} }

// WithSQLiteBulkDelete runs cleanup in one transaction on a private connection.
// Restoration uses a fresh context even when the compile was cancelled.
func WithSQLiteBulkDelete(ctx context.Context, db *gorm.DB, run func(*gorm.DB) error) (err error) {
	if !schema.IsSQLite(db) {
		return run(db)
	}
	pool, ok := db.CommonDB().(*sql.DB)
	if !ok {
		return run(db)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	conn, err := pool.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	settings := []struct {
		name  string
		value int
	}{{"synchronous", 0}, {"wal_autocheckpoint", 0}, {"cache_size", -32768}}
	for _, setting := range settings {
		var old int
		if err = conn.QueryRowContext(ctx, "PRAGMA "+setting.name).Scan(&old); err != nil {
			return err
		}
		if _, err = conn.ExecContext(ctx, fmt.Sprintf("PRAGMA %s=%d", setting.name, setting.value)); err != nil {
			return err
		}
		defer func(name string, previous int) {
			if _, restoreErr := conn.ExecContext(context.Background(), fmt.Sprintf("PRAGMA %s=%d", name, previous)); restoreErr != nil {
				err = errors.Join(err, restoreErr)
				// Never return a connection with unknown settings to the pool.
				_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			}
		}(setting.name, old)
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	scoped, err := gorm.Open(db.Dialect().GetName(), tx)
	if err != nil {
		return err
	}
	if err = run(scoped); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteProgramIrCodeForCompile tunes only legacy row deletes. Shard file
// retirement must run after its own catalog transaction commits.
func DeleteProgramIrCodeForCompile(ctx context.Context, db *gorm.DB, program string) error {
	if err := validateProgramDeletion(db, program); err != nil {
		return err
	}
	if handled, err := deleteShardedProgram(db, program, false); handled || err != nil {
		return err
	}
	return WithSQLiteBulkDelete(ctx, db, func(tx *gorm.DB) error {
		return errors.Join(deleteProgramCodeOnly(tx, program), deleteProgramAuditResult(tx, program))
	})
}
