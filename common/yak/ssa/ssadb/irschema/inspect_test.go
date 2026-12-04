package irschema

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
)

type queryStep struct {
	match   string
	columns int
	values  [][]driver.Value
	err     error
}

type recordedQuery struct {
	query string
	args  []driver.NamedValue
}

type recording struct {
	sync.Mutex
	steps       []queryStep
	queries     []recordedQuery
	connections int
}

type recordingConnector struct{ state *recording }

func (c recordingConnector) Connect(context.Context) (driver.Conn, error) {
	c.state.Lock()
	defer c.state.Unlock()
	c.state.connections++
	return &recordingConn{state: c.state}, nil
}
func (c recordingConnector) Driver() driver.Driver { return recordingDriver{} }

type recordingDriver struct{}

func (recordingDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("unexpected implicit driver open")
}

type recordingConn struct{ state *recording }

func (*recordingConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unexpected prepare") }
func (*recordingConn) Begin() (driver.Tx, error)           { return nil, errors.New("unexpected begin") }
func (*recordingConn) Close() error                        { return nil }
func (c *recordingConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.state.Lock()
	defer c.state.Unlock()
	c.state.queries = append(c.state.queries, recordedQuery{query: query, args: append([]driver.NamedValue(nil), args...)})
	if len(c.state.steps) == 0 {
		return nil, errors.New("unexpected query")
	}
	step := c.state.steps[0]
	c.state.steps = c.state.steps[1:]
	if !strings.Contains(query, step.match) {
		return nil, fmt.Errorf("wrong catalog operation: %s", query)
	}
	if step.err != nil {
		return nil, step.err
	}
	return &recordingRows{step: step}, nil
}

type recordingRows struct {
	step queryStep
	next int
}

func (r *recordingRows) Columns() []string {
	names := make([]string, r.step.columns)
	for i := range names {
		names[i] = fmt.Sprintf("column_%d", i)
	}
	return names
}
func (r *recordingRows) Next(values []driver.Value) error {
	if r.next >= len(r.step.values) {
		return io.EOF
	}
	copy(values, r.step.values[r.next])
	r.next++
	return nil
}
func (r *recordingRows) Close() error { return nil }

func recordDB(t *testing.T, steps []queryStep) (*sql.DB, *recording) {
	t.Helper()
	state := &recording{steps: append([]queryStep(nil), steps...)}
	db := sql.OpenDB(recordingConnector{state: state})
	t.Cleanup(func() { _ = db.Close() })
	return db, state
}

func findTable(t *testing.T, snapshot *Snapshot, name string) Table {
	t.Helper()
	for _, table := range snapshot.Tables {
		if table.Name == name {
			return table
		}
	}
	t.Fatalf("table %q not in capture scope", name)
	return Table{}
}

func TestRegisteredTablesReturnsDefensiveCopy(t *testing.T) {
	first := RegisteredTables()
	if len(first) != 19 {
		t.Fatalf("registered count = %d, want 19", len(first))
	}
	first[0] = "mutated"
	second := RegisteredTables()
	if second[0] == "mutated" {
		t.Fatal("RegisteredTables exposed internal backing array")
	}
}

func TestInspectDelegatesIRScopeForPostgres(t *testing.T) {
	definition := "EXCLUDE USING gist (id WITH =, (id + 1) WITH =)"
	db, state := recordDB(t, []queryStep{
		{match: "pg_catalog.pg_namespace n CROSS JOIN", columns: 6, values: [][]driver.Value{{"fixture", "12", "public", "34", "owner", "180000"}}},
		{match: "SELECT t.relname,t.relkind", columns: 2, values: [][]driver.Value{{"ir_codes", "r"}}},
		{match: "SELECT t.relname,a.attname", columns: 8, values: [][]driver.Value{{"ir_codes", "id", int64(1), "bigint", false, nil, "", ""}}},
		{match: "SELECT t.relname,x.relname", columns: 14},
		{match: "SELECT t.relname,k.conname", columns: 10, values: [][]driver.Value{
			{"ir_codes", "exclude_expression", "x", definition, true, false, false, int64(2), nil, int64(0)},
			{"ir_codes", "exclude_expression", "x", definition, true, false, false, int64(1), "id", int64(1)},
		}},
	})

	snapshot, err := Inspect(context.Background(), db, Postgres, "public")
	if err != nil {
		t.Fatal(err)
	}
	if state.connections != 1 || len(state.steps) != 0 {
		t.Fatalf("unexpected query trace: connections=%d remaining=%d", state.connections, len(state.steps))
	}
	if len(snapshot.Tables) != 20 {
		t.Fatalf("table count = %d, want 20", len(snapshot.Tables))
	}
	registered := 0
	for _, tbl := range snapshot.Tables {
		if tbl.Registered {
			registered++
		}
	}
	if registered != 19 || findTable(t, snapshot, "ir_consts_v1").Registered {
		t.Fatal("registered/optional table marking mismatch")
	}
	for i := 1; i < len(state.queries); i++ {
		if len(state.queries[i].args) != 21 || state.queries[i].args[0].Value != "public" {
			t.Fatalf("query %d did not bind 19+1 IR tables + namespace: args=%d", i, len(state.queries[i].args))
		}
	}
	constraint := findTable(t, snapshot, "ir_codes").Constraints[0]
	if len(constraint.Columns) != 2 || constraint.Columns[1].Name != nil {
		t.Fatalf("exclusion expression column order lost: %+v", constraint)
	}
}

func TestInspectDelegatesIRScopeForDMAndPreservesErrorAlias(t *testing.T) {
	db, state := recordDB(t, []queryStep{
		{match: "SELECT SYS_CONTEXT", columns: 2, values: [][]driver.Value{{"SSA_FIXTURE", "7"}}},
		{match: "SELECT DB_MAGIC", columns: 2, values: [][]driver.Value{{"42", "7"}}},
		{match: "SELECT TABLE_NAME FROM ALL_TABLES", columns: 1, values: [][]driver.Value{{"IR_CODES"}}},
		{match: "SELECT TABLE_NAME,COLUMN_NAME", columns: 4, values: [][]driver.Value{{"IR_CODES", "ID", int64(1), "BIGINT"}}},
		{match: "SELECT I.TABLE_NAME,I.INDEX_NAME", columns: 5},
		{match: "SELECT TABLE_NAME,CONSTRAINT_NAME", columns: 3},
	})
	snapshot, err := Inspect(context.Background(), db, DM, "SSA_FIXTURE")
	if err != nil {
		t.Fatal(err)
	}
	if len(state.steps) != 0 || !findTable(t, snapshot, "IR_CODES").Registered || findTable(t, snapshot, "IR_CONSTS_V1").Registered {
		t.Fatal("DM IR scope or optional table marking mismatch")
	}
	if len(snapshot.Unsupported) == 0 {
		t.Fatal("DM explicit unsupported fields missing")
	}

	_, err = Inspect(context.Background(), db, DM, "lowercase")
	var typed *Error
	if !errors.As(err, &typed) || typed.Code != InvalidInput {
		t.Fatalf("re-exported Error alias mismatch: %v", err)
	}
}
