package ssadb

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
)

// driverStatementRecorder captures statements at the database/sql driver
// boundary. GORM loggers cannot see statements sent through native SQL
// helpers (database/sql ExecContext), which is exactly the path the mem-fact
// dedupe uses; a statement assertion there has to sit at the driver.
type driverStatementRecorder struct {
	mu         sync.Mutex
	statements []string
}

func (r *driverStatementRecorder) record(statement string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.statements = append(r.statements, statement)
}

func (r *driverStatementRecorder) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.statements = nil
}

func (r *driverStatementRecorder) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.statements...)
}

type recordingSQLiteDriver struct {
	inner    sqlite3.SQLiteDriver
	recorder *driverStatementRecorder
}

func (d *recordingSQLiteDriver) Open(name string) (driver.Conn, error) {
	conn, err := d.inner.Open(name)
	if err != nil {
		return nil, err
	}
	return &recordingSQLiteConn{Conn: conn, recorder: d.recorder}, nil
}

type recordingSQLiteConn struct {
	driver.Conn
	recorder *driverStatementRecorder
}

func (c *recordingSQLiteConn) Prepare(query string) (driver.Stmt, error) {
	stmt, err := c.Conn.Prepare(query)
	if err != nil {
		return nil, err
	}
	return &recordingSQLiteStmt{Stmt: stmt, recorder: c.recorder, query: query}, nil
}

func (c *recordingSQLiteConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	var (
		stmt driver.Stmt
		err  error
	)
	if preparer, ok := c.Conn.(driver.ConnPrepareContext); ok {
		stmt, err = preparer.PrepareContext(ctx, query)
	} else {
		stmt, err = c.Conn.Prepare(query)
	}
	if err != nil {
		return nil, err
	}
	return &recordingSQLiteStmt{Stmt: stmt, recorder: c.recorder, query: query}, nil
}

func (c *recordingSQLiteConn) Exec(query string, args []driver.Value) (driver.Result, error) {
	execer, ok := c.Conn.(driver.Execer)
	if !ok {
		return nil, driver.ErrSkip
	}
	c.recorder.record(query)
	return execer.Exec(query, args)
}

func (c *recordingSQLiteConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	execer, ok := c.Conn.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	c.recorder.record(query)
	return execer.ExecContext(ctx, query, args)
}

func (c *recordingSQLiteConn) Begin() (driver.Tx, error) {
	return c.Conn.Begin()
}

func (c *recordingSQLiteConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if beginner, ok := c.Conn.(driver.ConnBeginTx); ok {
		return beginner.BeginTx(ctx, opts)
	}
	return c.Conn.Begin()
}

type recordingSQLiteStmt struct {
	driver.Stmt
	recorder *driverStatementRecorder
	query    string
}

func (s *recordingSQLiteStmt) Exec(args []driver.Value) (driver.Result, error) {
	s.recorder.record(s.query)
	return s.Stmt.Exec(args)
}

func (s *recordingSQLiteStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	s.recorder.record(s.query)
	if execer, ok := s.Stmt.(driver.StmtExecContext); ok {
		return execer.ExecContext(ctx, args)
	}
	values := make([]driver.Value, len(args))
	for i, arg := range args {
		values[i] = arg.Value
	}
	return s.Stmt.Exec(values)
}

func (s *recordingSQLiteStmt) Query(args []driver.Value) (driver.Rows, error) {
	return s.Stmt.Query(args)
}

func (s *recordingSQLiteStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	if queryer, ok := s.Stmt.(driver.StmtQueryContext); ok {
		return queryer.QueryContext(ctx, args)
	}
	values := make([]driver.Value, len(args))
	for i, arg := range args {
		values[i] = arg.Value
	}
	return s.Stmt.Query(values)
}

var recordingSQLiteDriverSeq atomic.Uint64

func openDedupeRecordingSQLiteDB(t *testing.T, recorder *driverStatementRecorder) *gorm.DB {
	t.Helper()
	driverName := fmt.Sprintf("ssadb-dedupe-recording-%d", recordingSQLiteDriverSeq.Add(1))
	sql.Register(driverName, &recordingSQLiteDriver{recorder: recorder})
	db, err := gorm.Open("sqlite3", driverName, filepath.Join(t.TempDir(), "dedupe-recording.db"))
	require.NoError(t, err)
	sqlDB := db.DB()
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// Positive control for the driver-layer recorder: when the required key is
// absent the dedupe runs its DELETE through nativeExecContextDB, and the
// driver boundary observes it. The skip regression test uses the same
// boundary, so removing the skip makes that test fail on the observed DELETE
// instead of passing silently through an unintercepted GORM logger.
func TestLegacyMemFactDedupeExecutesCollapseWhenRequiredIndexMissing(t *testing.T) {
	recorder := &driverStatementRecorder{}
	db := openDedupeRecordingSQLiteDB(t, recorder)
	require.NoError(t, db.AutoMigrate(&IrMemObject{}, &IrMemOp{}, &IrAliasEdge{}).Error)
	for i := 0; i < 3; i++ {
		require.NoError(t, db.Create(&IrMemObject{
			ProgramName: "p", ObjectID: 7, FuncID: int64(i),
		}).Error)
	}

	recorder.reset()
	require.NoError(t, dedupeIRMemFacts(db))

	deletes := 0
	for _, statement := range recorder.snapshot() {
		if strings.Contains(strings.ToUpper(statement), "DELETE FROM") {
			deletes++
		}
	}
	require.Positive(t, deletes, "driver layer must observe the collapse DELETE")
	var count int64
	require.NoError(t, db.Model(&IrMemObject{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
}

// A same-named index is not proof of the required key. A non-unique, partial
// or wrong-column index must fail the dedupe and EnsureIndex explicitly
// instead of being accepted as the conflict target.
func TestMemFactDedupeRejectsSameNamedIndexWithDifferentDefinition(t *testing.T) {
	index := `"` + uxIrMemObjectsProgObj + `"`
	table := `"` + TableIrMemObjects + `"`
	tests := []struct {
		name string
		ddl  string
	}{
		{
			name: "non-unique",
			ddl:  `CREATE INDEX ` + index + ` ON ` + table + ` ("program_name", "object_id")`,
		},
		{
			name: "wrong-columns",
			ddl:  `CREATE UNIQUE INDEX ` + index + ` ON ` + table + ` ("object_id", "program_name")`,
		},
		{
			name: "partial-unique",
			ddl: `CREATE UNIQUE INDEX ` + index + ` ON ` + table +
				` ("program_name", "object_id") WHERE "object_id" > 0`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := setupA2LoaderDB(t)
			require.NoError(t, db.AutoMigrate(&IrMemObject{}, &IrMemOp{}, &IrAliasEdge{}).Error)
			require.NoError(t, db.Create(&IrMemObject{ProgramName: "p", ObjectID: 7, FuncID: 1}).Error)
			require.NoError(t, db.Exec(tt.ddl).Error)

			err := dedupeIRMemFacts(db)
			require.Error(t, err)
			require.ErrorContains(t, err, uxIrMemObjectsProgObj)

			err = EnsureIndex(db, IndexSpec{
				Name:     uxIrMemObjectsProgObj,
				Table:    TableIrMemObjects,
				Columns:  []string{"program_name", "object_id"},
				Unique:   true,
				Required: true,
			})
			require.Error(t, err)
			require.ErrorContains(t, err, "different definition")

			var count int64
			require.NoError(t, db.Model(&IrMemObject{}).Count(&count).Error)
			require.EqualValues(t, 1, count, "a rejected definition must not change rows")
		})
	}
}
