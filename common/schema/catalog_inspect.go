package schema

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema/dbcatalog"
)

var errNoopSQLCommon = errors.New("schema table resolver does not execute SQL")

// noopSQLCommon satisfies gorm.SQLCommon without opening any driver or pool.
type noopSQLCommon struct{}

func (noopSQLCommon) Exec(string, ...interface{}) (sql.Result, error) {
	return nil, errNoopSQLCommon
}

func (noopSQLCommon) Prepare(string) (*sql.Stmt, error) {
	return nil, errNoopSQLCommon
}

func (noopSQLCommon) Query(string, ...interface{}) (*sql.Rows, error) {
	return nil, errNoopSQLCommon
}

func (noopSQLCommon) QueryRow(string, ...interface{}) *sql.Row {
	return nil
}

// RegisteredTableNames resolves the canonical GORM table names registered under
// key, matching AutoMigrate / AutoMigrateChecked without opening a database
// connection or issuing SQL.
func RegisteredTableNames(key uint8) ([]string, error) {
	models, ok := databaseSchemas[key]
	if !ok || len(models) == 0 {
		return nil, fmt.Errorf("database schema %s (%d) is unavailable", KeySchemaToName(key), key)
	}
	resolver, err := gorm.Open("postgres", noopSQLCommon{})
	if err != nil {
		return nil, fmt.Errorf("create table name resolver: %w", err)
	}
	seen := make(map[string]struct{}, len(models))
	names := make([]string, 0, len(models))
	for _, model := range models {
		if model == nil {
			return nil, fmt.Errorf("database schema %s (%d) contains a nil model", KeySchemaToName(key), key)
		}
		name := strings.TrimSpace(resolver.NewScope(model).TableName())
		if name == "" {
			return nil, fmt.Errorf("database schema %s (%d) model %T resolved empty table name", KeySchemaToName(key), key, model)
		}
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

// InspectDatabaseSchema inspects the physical catalog for all tables registered
// under key (marked Registered=true) plus any optionalTables (marked
// Registered=false), analogous to AutoMigrate / AutoMigrateChecked.
func InspectDatabaseSchema(
	ctx context.Context,
	db *sql.DB,
	dialect dbcatalog.Dialect,
	namespace string,
	key uint8,
	optionalTables ...string,
) (*dbcatalog.Snapshot, error) {
	registered, err := RegisteredTableNames(key)
	if err != nil {
		return nil, err
	}
	specs := make([]dbcatalog.TableSpec, 0, len(registered)+len(optionalTables))
	for _, name := range registered {
		specs = append(specs, dbcatalog.TableSpec{Name: name, Registered: true})
	}
	for _, name := range optionalTables {
		specs = append(specs, dbcatalog.TableSpec{Name: name, Registered: false})
	}
	return dbcatalog.Inspect(ctx, db, dialect, namespace, specs)
}
