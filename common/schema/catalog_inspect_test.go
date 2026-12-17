package schema

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	_ "github.com/yaklang/gorm/dialects/postgres"
	_ "github.com/yaklang/gorm/dialects/sqlite"
	"github.com/yaklang/yaklang/common/schema/dbcatalog"
)

type schemaRecordingStep struct {
	match   string
	columns int
	values  [][]driver.Value
}

type schemaRecordedQuery struct {
	query string
	args  []driver.NamedValue
}

type schemaRecording struct {
	sync.Mutex
	steps       []schemaRecordingStep
	queries     []schemaRecordedQuery
	connections int
}

type schemaRecordingConnector struct{ state *schemaRecording }

func (c schemaRecordingConnector) Connect(context.Context) (driver.Conn, error) {
	c.state.Lock()
	defer c.state.Unlock()
	c.state.connections++
	return &schemaRecordingConn{state: c.state}, nil
}

func (c schemaRecordingConnector) Driver() driver.Driver { return schemaRecordingDriver{} }

type schemaRecordingDriver struct{}

func (schemaRecordingDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("unexpected implicit driver open")
}

type schemaRecordingConn struct{ state *schemaRecording }

func (*schemaRecordingConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (*schemaRecordingConn) Begin() (driver.Tx, error) {
	return nil, errors.New("unexpected begin")
}
func (*schemaRecordingConn) Close() error { return nil }
func (c *schemaRecordingConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.state.Lock()
	defer c.state.Unlock()
	c.state.queries = append(c.state.queries, schemaRecordedQuery{
		query: query,
		args:  append([]driver.NamedValue(nil), args...),
	})
	if len(c.state.steps) == 0 {
		return nil, errors.New("unexpected query")
	}
	step := c.state.steps[0]
	c.state.steps = c.state.steps[1:]
	if !strings.Contains(query, step.match) {
		return nil, fmt.Errorf("query mismatch: got %q, want substring %q", query, step.match)
	}
	return &schemaRecordingRows{step: step}, nil
}

type schemaRecordingRows struct {
	step schemaRecordingStep
	next int
}

func (r *schemaRecordingRows) Columns() []string {
	names := make([]string, r.step.columns)
	for i := range names {
		names[i] = fmt.Sprintf("col_%d", i)
	}
	return names
}

func (r *schemaRecordingRows) Next(dest []driver.Value) error {
	if r.next >= len(r.step.values) {
		return io.EOF
	}
	copy(dest, r.step.values[r.next])
	r.next++
	return nil
}

func (r *schemaRecordingRows) Close() error { return nil }

func TestRegisteredTableNamesMatchesLiveGormScope(t *testing.T) {
	db, err := gorm.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	defer db.Close()

	for _, key := range []uint8{KEY_SCHEMA_YAKIT_DATABASE, KEY_SCHEMA_PROFILE_DATABASE} {
		models := databaseSchemas[key]
		require.NotEmpty(t, models)

		expectedSet := make(map[string]struct{}, len(models))
		for _, model := range models {
			expectedSet[db.NewScope(model).TableName()] = struct{}{}
		}
		expected := make([]string, 0, len(expectedSet))
		for name := range expectedSet {
			expected = append(expected, name)
		}
		sort.Strings(expected)

		actual, err := RegisteredTableNames(key)
		require.NoError(t, err)
		require.Equal(t, expected, actual)
	}
}

func TestRegisteredTableNamesRejectsUnknownOrEmptySchema(t *testing.T) {
	_, err := RegisteredTableNames(255)
	require.Error(t, err)

	_, err = RegisteredTableNames(KEY_SCHEMA_CVE_DATABASE)
	require.Error(t, err)
}

func TestInspectDatabaseSchemaDispatchesRegisteredAndOptionalTables(t *testing.T) {
	registered, err := RegisteredTableNames(KEY_SCHEMA_PROFILE_DATABASE)
	require.NoError(t, err)
	require.NotEmpty(t, registered)

	state := &schemaRecording{
		steps: []schemaRecordingStep{
			{
				match:   "pg_catalog.pg_namespace n CROSS JOIN",
				columns: 6,
				values:  [][]driver.Value{{"fixture", "12", "public", "34", "owner", "180000"}},
			},
			{
				match:   "SELECT t.relname,t.relkind",
				columns: 2,
				values:  [][]driver.Value{{"projects", "r"}, {"legacy_profile_v0", "r"}},
			},
			{
				match:   "SELECT t.relname,a.attname",
				columns: 8,
				values:  [][]driver.Value{{"projects", "id", int64(1), "bigint", false, nil, "", ""}},
			},
			{match: "SELECT t.relname,x.relname", columns: 14},
			{match: "SELECT t.relname,k.conname", columns: 10},
		},
	}
	db := sql.OpenDB(schemaRecordingConnector{state: state})
	defer db.Close()

	snapshot, err := InspectDatabaseSchema(
		context.Background(),
		db,
		dbcatalog.Postgres,
		"public",
		KEY_SCHEMA_PROFILE_DATABASE,
		"legacy_profile_v0",
	)
	require.NoError(t, err)
	require.Equal(t, 1, state.connections)
	require.Empty(t, state.steps)
	require.Len(t, snapshot.Tables, len(registered)+1)

	expectedArgCount := 1 + len(registered) + 1
	for i := 1; i < len(state.queries); i++ {
		require.Len(t, state.queries[i].args, expectedArgCount)
		require.Equal(t, "public", state.queries[i].args[0].Value)
	}

	byName := make(map[string]dbcatalog.Table, len(snapshot.Tables))
	for _, tbl := range snapshot.Tables {
		byName[tbl.Name] = tbl
	}
	require.True(t, byName["projects"].Registered)
	require.True(t, byName["projects"].Observed)
	require.False(t, byName["legacy_profile_v0"].Registered)
	require.True(t, byName["legacy_profile_v0"].Observed)
}

func TestInspectDatabaseSchemaRejectsInvalidKeyAndDuplicateOptionalBeforeDial(t *testing.T) {
	state := &schemaRecording{}
	db := sql.OpenDB(schemaRecordingConnector{state: state})
	defer db.Close()

	_, err := InspectDatabaseSchema(context.Background(), db, dbcatalog.Postgres, "public", 255)
	require.Error(t, err)
	require.Equal(t, 0, state.connections)

	_, err = InspectDatabaseSchema(
		context.Background(),
		db,
		dbcatalog.Postgres,
		"public",
		KEY_SCHEMA_PROFILE_DATABASE,
		"projects",
	)
	var typed *dbcatalog.Error
	require.ErrorAs(t, err, &typed)
	require.Equal(t, dbcatalog.InvalidInput, typed.Code)
	require.Equal(t, 0, state.connections)
}
