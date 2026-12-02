package dbcatalog

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

type queryStep struct {
	match    string
	columns  int
	values   [][]driver.Value
	err      error
	rowErr   error
	closeErr error
	onQuery  func(context.Context)
}

type recordedQuery struct {
	connection int
	query      string
	args       []driver.NamedValue
}

type recording struct {
	sync.Mutex
	steps          []queryStep
	queries        []recordedQuery
	connections    int
	poolReuses     int
	physicalCloses int
	rowCloses      int
	unexpected     []string
}

type recordingConnector struct{ state *recording }

func (c recordingConnector) Connect(ctx context.Context) (driver.Conn, error) {
	c.state.Lock()
	defer c.state.Unlock()
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > inspectionTimeout+time.Second {
		c.state.unexpected = append(c.state.unexpected, "unbounded connection")
	}
	c.state.connections++
	return &recordingConn{state: c.state, id: c.state.connections}, nil
}
func (c recordingConnector) Driver() driver.Driver { return recordingDriver{} }

type recordingDriver struct{}

func (recordingDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("unexpected implicit driver open")
}

type recordingConn struct {
	state *recording
	id    int
}

func (c *recordingConn) Prepare(string) (driver.Stmt, error) {
	c.state.Lock()
	c.state.unexpected = append(c.state.unexpected, "prepare")
	c.state.Unlock()
	return nil, errors.New("unexpected prepare")
}
func (c *recordingConn) Begin() (driver.Tx, error) {
	c.state.Lock()
	c.state.unexpected = append(c.state.unexpected, "begin")
	c.state.Unlock()
	return nil, errors.New("unexpected transaction")
}
func (c *recordingConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	c.state.Lock()
	c.state.unexpected = append(c.state.unexpected, "exec")
	c.state.Unlock()
	return nil, errors.New("unexpected mutation/exec")
}
func (c *recordingConn) Ping(context.Context) error { return nil }
func (c *recordingConn) ResetSession(context.Context) error {
	c.state.Lock()
	c.state.poolReuses++
	c.state.Unlock()
	return nil
}
func (c *recordingConn) Close() error {
	c.state.Lock()
	c.state.physicalCloses++
	c.state.Unlock()
	return nil
}
func (c *recordingConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.state.Lock()
	c.state.queries = append(c.state.queries, recordedQuery{connection: c.id, query: query, args: append([]driver.NamedValue(nil), args...)})
	if !strings.HasPrefix(strings.TrimSpace(query), "SELECT ") {
		c.state.unexpected = append(c.state.unexpected, "non-select query")
	}
	if _, ok := ctx.Deadline(); !ok {
		c.state.unexpected = append(c.state.unexpected, "unbounded query")
	}
	if len(c.state.steps) == 0 {
		c.state.unexpected = append(c.state.unexpected, "unexpected query")
		c.state.Unlock()
		return nil, errors.New("unexpected query")
	}
	step := c.state.steps[0]
	c.state.steps = c.state.steps[1:]
	if !strings.Contains(query, step.match) {
		c.state.unexpected = append(c.state.unexpected, "wrong catalog operation")
	}
	c.state.Unlock()
	if step.onQuery != nil {
		step.onQuery(ctx)
	}
	if step.err != nil {
		return nil, step.err
	}
	return &recordingRows{state: c.state, step: step}, nil
}

type recordingRows struct {
	state  *recording
	step   queryStep
	next   int
	closed bool
}

func (r *recordingRows) Columns() []string {
	names := make([]string, r.step.columns)
	for i := range names {
		names[i] = fmt.Sprintf("column_%d", i)
	}
	return names
}
func (r *recordingRows) Next(values []driver.Value) error {
	if r.next == len(r.step.values) {
		if r.step.rowErr != nil {
			return r.step.rowErr
		}
		return io.EOF
	}
	copy(values, r.step.values[r.next])
	r.next++
	return nil
}
func (r *recordingRows) Close() error {
	if !r.closed {
		r.state.Lock()
		r.state.rowCloses++
		r.state.Unlock()
		r.closed = true
	}
	return r.step.closeErr
}

func recordDB(t *testing.T, steps []queryStep) (*sql.DB, *recording) {
	t.Helper()
	state := &recording{steps: append([]queryStep(nil), steps...)}
	db := sql.OpenDB(recordingConnector{state: state})
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })
	return db, state
}

func checkRecording(t *testing.T, state *recording) {
	t.Helper()
	state.Lock()
	defer state.Unlock()
	if len(state.steps) != 0 || len(state.unexpected) != 0 {
		t.Fatalf("catalog script not satisfied: remaining=%d unexpected=%v", len(state.steps), state.unexpected)
	}
	if state.connections != 1 {
		t.Fatalf("inspection used %d physical connections", state.connections)
	}
	if state.poolReuses != 0 {
		t.Fatalf("inspection returned/reacquired a pool connection between catalog queries: %d", state.poolReuses)
	}
	for _, query := range state.queries {
		if query.connection != 1 {
			t.Fatalf("catalog query escaped pinned connection: %d", query.connection)
		}
	}
}

func sampleTables() []TableSpec {
	return []TableSpec{
		{Name: "custom_orders", Registered: true},
		{Name: "custom_events", Registered: true},
		{Name: "legacy_events", Registered: false},
	}
}

func pgNamespaceStep(namespace string) queryStep {
	return queryStep{match: "pg_catalog.pg_namespace n CROSS JOIN", columns: 6,
		values: [][]driver.Value{{"fixture", "12", namespace, "34", "owner", "180000"}}}
}

func pgSteps(namespace string) []queryStep {
	return []queryStep{
		pgNamespaceStep(namespace),
		{match: "SELECT t.relname,t.relkind", columns: 2, values: [][]driver.Value{{"custom_events", "r"}, {"custom_orders", "r"}}},
		{match: "SELECT t.relname,a.attname", columns: 8, values: [][]driver.Value{
			{"custom_orders", "name", int64(2), "character varying(255)", true, nil, "", ""},
			{"custom_orders", "id", int64(1), "bigint", false, "nextval('ids'::regclass)", "", ""},
		}},
		{match: "SELECT t.relname,x.relname", columns: 14, values: [][]driver.Value{
			{"custom_orders", "by_expression", true, false, "btree", true, true, "CREATE UNIQUE INDEX expression", "id > 0", "lower(name)", int64(2), nil, "lower(name)", true},
			{"custom_orders", "by_expression", true, false, "btree", true, true, "CREATE UNIQUE INDEX expression", "id > 0", "lower(name)", int64(1), "id", "id DESC", true},
		}},
		{match: "SELECT t.relname,k.conname", columns: 10, values: [][]driver.Value{
			{"custom_orders", "pk", "p", "PRIMARY KEY (id, name)", true, false, false, int64(2), "name", int64(2)},
			{"custom_orders", "pk", "p", "PRIMARY KEY (id, name)", true, false, false, int64(1), "id", int64(1)},
		}},
	}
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

func requireCode(t *testing.T, err error, code ErrorCode) {
	t.Helper()
	var typed *Error
	if !errors.As(err, &typed) || typed.Code != code {
		t.Fatalf("error=%v, want code %s", err, code)
	}
}

func TestInspectPostgresPhysicalCatalogAndCanonicalOrder(t *testing.T) {
	tables := sampleTables()
	steps := pgSteps("MixedCase")
	db, state := recordDB(t, steps)
	snapshot, err := Inspect(context.Background(), db, Postgres, "MixedCase", tables)
	if err != nil {
		t.Fatal(err)
	}
	checkRecording(t, state)
	if state.rowCloses != len(steps) || state.physicalCloses != 0 {
		t.Fatalf("rows/pool ownership: rows=%d physical=%d", state.rowCloses, state.physicalCloses)
	}
	if err := db.PingContext(context.Background()); err != nil {
		t.Fatalf("inspector closed caller pool: %v", err)
	}
	if len(snapshot.Tables) != 3 || snapshot.Namespace.Name != "MixedCase" || snapshot.Namespace.ID != "34" {
		t.Fatalf("incomplete explicit scope: %+v", snapshot.Namespace)
	}
	registered := 0
	for _, table := range snapshot.Tables {
		if table.Registered {
			registered++
		}
	}
	if registered != 2 || findTable(t, snapshot, "legacy_events").Registered {
		t.Fatal("registered closure/optional table flag lost")
	}
	for i, query := range state.queries {
		if query.args[0].Value != "MixedCase" || strings.Contains(query.query, "MixedCase") {
			t.Fatal("explicit case-sensitive namespace must remain a bound value")
		}
		if i > 0 && len(query.args) != 4 {
			t.Fatal("table closure must be bound, not queried across the whole namespace")
		}
	}
	table := findTable(t, snapshot, "custom_orders")
	if !table.Observed || len(table.Columns) != 2 || table.Columns[0].Name != "id" || *table.Columns[0].Nullable || table.Columns[0].Default == nil {
		t.Fatal("physical column order/default/nullability lost")
	}
	index := table.Indexes[0]
	if !index.Unique || !*index.Valid || !*index.Ready || index.Parts[0].Position != 1 || index.Parts[1].Column != nil || *index.Parts[1].SQL != "lower(name)" || *index.Predicate != "id > 0" {
		t.Fatal("index semantics lost")
	}
	if table.Constraints[0].Columns[0].Name == nil || *table.Constraints[0].Columns[0].Name != "id" || *table.Constraints[0].Deferrable {
		t.Fatal("ordered constraint semantics lost")
	}
	if snapshot.Consistency != "unguarded_multi_statement_observation" || snapshot.Visibility != "catalog_visibility_not_qualified" {
		t.Fatal("diagnostic incorrectly implies a schema lease or complete visibility")
	}
	// Changing catalog row order must not change the serialized observation.
	for i := 1; i < len(steps); i++ {
		for a, b := 0, len(steps[i].values)-1; a < b; a, b = a+1, b-1 {
			steps[i].values[a], steps[i].values[b] = steps[i].values[b], steps[i].values[a]
		}
	}
	db2, state2 := recordDB(t, steps)
	snapshot2, err := Inspect(context.Background(), db2, Postgres, "MixedCase", tables)
	if err != nil {
		t.Fatal(err)
	}
	checkRecording(t, state2)
	a, _ := json.Marshal(snapshot)
	b, _ := json.Marshal(snapshot2)
	if string(a) != string(b) {
		t.Fatal("equivalent catalog facts did not serialize canonically")
	}
}

func TestInspectPostgresExclusionExpressionsPreserveOrder(t *testing.T) {
	steps := pgSteps("public")
	definition := "EXCLUDE USING gist (id WITH =, (id + 1) WITH =)"
	steps[4].values = [][]driver.Value{
		{"custom_orders", "exclude_expression", "x", definition, true, false, false, int64(2), nil, int64(0)},
		{"custom_orders", "exclude_expression", "x", definition, true, false, false, int64(1), "id", int64(1)},
	}
	db, state := recordDB(t, steps)
	snapshot, err := Inspect(context.Background(), db, Postgres, "public", sampleTables())
	if err != nil {
		t.Fatal(err)
	}
	checkRecording(t, state)
	constraint := findTable(t, snapshot, "custom_orders").Constraints[0]
	if constraint.Definition == nil || *constraint.Definition != definition || len(constraint.Columns) != 2 ||
		constraint.Columns[0].Position != 1 || constraint.Columns[0].Name == nil || *constraint.Columns[0].Name != "id" ||
		constraint.Columns[1].Position != 2 || constraint.Columns[1].Name != nil {
		t.Fatalf("exclusion expression or key order lost: %+v", constraint)
	}
}

func TestInspectPostgresRejectsBrokenConstraintReferences(t *testing.T) {
	for _, tc := range []struct {
		name      string
		kind      string
		attribute driver.Value
		column    driver.Value
	}{
		{"ordinary_missing_column", "p", int64(1), nil},
		{"non_exclusion_expression", "p", int64(0), nil},
		{"expression_with_column", "x", int64(0), "id"},
		{"missing_attribute", "x", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := pgSteps("public")
			steps[4].values = [][]driver.Value{{"custom_orders", "broken", tc.kind, "constraint", true, false, false, int64(1), tc.column, tc.attribute}}
			db, state := recordDB(t, steps)
			snapshot, err := Inspect(context.Background(), db, Postgres, "public", sampleTables())
			requireCode(t, err, InvalidCatalog)
			if snapshot != nil || db.Stats().InUse != 0 {
				t.Fatal("broken reference retained partial facts or pinned connection")
			}
			checkRecording(t, state)
		})
	}
}

func TestInspectDMUnsupportedSemanticsAndTableNormalization(t *testing.T) {
	callerTables := []TableSpec{
		{Name: "custom_orders", Registered: true},
		{Name: "CUSTOM_EVENTS", Registered: true},
		{Name: "legacy_events", Registered: false},
	}
	steps := []queryStep{
		{match: "SELECT SYS_CONTEXT", columns: 2, values: [][]driver.Value{{"APP_FIXTURE", "7"}}},
		{match: "SELECT DB_MAGIC", columns: 2, values: [][]driver.Value{{"42", "7"}}},
		{match: "SELECT TABLE_NAME FROM ALL_TABLES", columns: 1, values: [][]driver.Value{{"CUSTOM_ORDERS"}}},
		{match: "SELECT TABLE_NAME,COLUMN_NAME", columns: 4, values: [][]driver.Value{{"CUSTOM_ORDERS", "ID", int64(1), "BIGINT"}}},
		{match: "SELECT I.TABLE_NAME,I.INDEX_NAME", columns: 5, values: [][]driver.Value{{"CUSTOM_ORDERS", "PK", "UNIQUE", int64(1), "ID"}}},
		{match: "SELECT TABLE_NAME,CONSTRAINT_NAME", columns: 3, values: [][]driver.Value{{"CUSTOM_ORDERS", "PK", "P"}}},
	}
	db, state := recordDB(t, steps)
	snapshot, err := Inspect(context.Background(), db, DM, "APP_FIXTURE", callerTables)
	if err != nil {
		t.Fatal(err)
	}
	checkRecording(t, state)
	if callerTables[0].Name != "custom_orders" || callerTables[2].Name != "legacy_events" {
		t.Fatal("caller TableSpec slice was mutated")
	}
	table := findTable(t, snapshot, "CUSTOM_ORDERS")
	if !table.Registered || *snapshot.Store.DMMagic != "42" || table.Columns[0].Nullable != nil || table.Columns[0].Default != nil || table.Indexes[0].Valid != nil || table.Constraints[0].Definition != nil {
		t.Fatal("unverified DM semantics or normalization failed")
	}
	if findTable(t, snapshot, "LEGACY_EVENTS").Registered {
		t.Fatal("optional DM table was marked registered")
	}
	for _, feature := range []string{"columns.default", "columns.identity", "indexes.expressions", "indexes.predicate", "indexes.valid", "constraints.columns"} {
		found := false
		for _, unsupported := range snapshot.Unsupported {
			found = found || unsupported == feature
		}
		if !found {
			t.Fatalf("missing explicit unsupported field %s", feature)
		}
	}
	for i, query := range state.queries {
		if i > 1 && (len(query.args) != 4 || query.args[0].Value != "APP_FIXTURE" || query.args[1].Value != "CUSTOM_ORDERS") {
			t.Fatal("DM owner/normalized table scope was not bound")
		}
	}
	if findTable(t, snapshot, "CUSTOM_EVENTS").Observed {
		t.Fatal("a non-observed table must not be invented")
	}
}

func TestInspectRejectsInputsAndTablesBeforeOpeningConnection(t *testing.T) {
	tooMany := make([]TableSpec, maxTablesPerInspect+1)
	for i := range tooMany {
		tooMany[i] = TableSpec{Name: fmt.Sprintf("t_%d", i), Registered: true}
	}
	for _, tc := range []struct {
		name      string
		dialect   Dialect
		namespace string
		tables    []TableSpec
		code      ErrorCode
	}{
		{"empty_namespace", Postgres, "", sampleTables(), InvalidInput},
		{"pg_injection_namespace", Postgres, "schema';DROP TABLE x", sampleTables(), InvalidInput},
		{"pg_dotted_namespace", Postgres, "a.b", sampleTables(), InvalidInput},
		{"dm_lowercase_namespace", DM, "lowercase", sampleTables(), InvalidInput},
		{"unsupported_dialect", Dialect("sqlite"), "scope", sampleTables(), UnsupportedDialect},
		{"nil_tables", Postgres, "public", nil, InvalidInput},
		{"empty_tables", Postgres, "public", []TableSpec{}, InvalidInput},
		{"too_many_tables", Postgres, "public", tooMany, InvalidInput},
		{"empty_table_name", Postgres, "public", []TableSpec{{Name: ""}}, InvalidInput},
		{"invalid_pg_table_name", Postgres, "public", []TableSpec{{Name: "a;DROP TABLE x"}}, InvalidInput},
		{"dotted_table_name", Postgres, "public", []TableSpec{{Name: "public.orders"}}, InvalidInput},
		{"leading_digit_table_name", Postgres, "public", []TableSpec{{Name: "1orders"}}, InvalidInput},
		{"oversized_pg_table_name", Postgres, "public", []TableSpec{{Name: strings.Repeat("a", 64)}}, InvalidInput},
		{"oversized_dm_table_name", DM, "APP", []TableSpec{{Name: strings.Repeat("A", 129)}}, InvalidInput},
		{"duplicate_pg_tables", Postgres, "public", []TableSpec{{Name: "orders"}, {Name: "orders"}}, InvalidInput},
		{"case_colliding_dm_tables", DM, "APP", []TableSpec{{Name: "orders"}, {Name: "ORDERS"}}, InvalidInput},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, state := recordDB(t, nil)
			result, err := Inspect(context.Background(), db, tc.dialect, tc.namespace, tc.tables)
			requireCode(t, err, tc.code)
			if result != nil || state.connections != 0 || len(state.queries) != 0 {
				t.Fatal("invalid input caused an implicit connection/query")
			}
		})
	}
	_, err := Inspect(context.Background(), nil, Postgres, "public", sampleTables())
	requireCode(t, err, InvalidInput)
}

type permissionError struct{}

func (permissionError) Error() string    { return "postgres://private:secret@host denied SELECT" }
func (permissionError) SQLState() string { return "42501" }

func TestInspectPermissionFailureNeverBecomesEmptySnapshot(t *testing.T) {
	denied := permissionError{}
	db, state := recordDB(t, []queryStep{pgNamespaceStep("public"), {match: "SELECT t.relname,t.relkind", err: denied}})
	snapshot, err := Inspect(context.Background(), db, Postgres, "public", sampleTables())
	requireCode(t, err, PermissionDenied)
	if snapshot != nil || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "secret") || !errors.Is(err, denied) {
		t.Fatal("catalog denial was hidden or driver details leaked")
	}
	checkRecording(t, state)
	if state.rowCloses != 1 {
		t.Fatal("earlier catalog rows were not closed")
	}
}

func TestInspectDMNativePermissionFailureIsNotEmpty(t *testing.T) {
	cause := errors.New("native permission denied: private-credential")
	db, state := recordDB(t, []queryStep{
		{match: "SELECT SYS_CONTEXT", columns: 2, values: [][]driver.Value{{"APP_FIXTURE", "7"}}},
		{match: "SELECT DB_MAGIC", columns: 2, values: [][]driver.Value{{"42", "7"}}},
		{match: "SELECT TABLE_NAME FROM ALL_TABLES", err: cause},
	})
	result, err := Inspect(context.Background(), db, DM, "APP_FIXTURE", sampleTables())
	requireCode(t, err, DatabaseError)
	if result != nil || !errors.Is(err, cause) || strings.Contains(err.Error(), "private-credential") {
		t.Fatal("unknown native permission failure was treated as empty or leaked")
	}
	checkRecording(t, state)
}

func TestInspectDMFilteredCatalogOnlyReportsNotObserved(t *testing.T) {
	db, state := recordDB(t, []queryStep{
		{match: "SELECT SYS_CONTEXT", columns: 2, values: [][]driver.Value{{"APP_FIXTURE", "7"}}},
		{match: "SELECT DB_MAGIC", columns: 2, values: [][]driver.Value{{"42", "7"}}},
		{match: "SELECT TABLE_NAME FROM ALL_TABLES", columns: 1},
		{match: "SELECT TABLE_NAME,COLUMN_NAME", columns: 4},
		{match: "SELECT I.TABLE_NAME,I.INDEX_NAME", columns: 5},
		{match: "SELECT TABLE_NAME,CONSTRAINT_NAME", columns: 3},
	})
	result, err := Inspect(context.Background(), db, DM, "APP_FIXTURE", sampleTables())
	if err != nil {
		t.Fatal(err)
	}
	if result.Visibility != "catalog_visibility_not_qualified" {
		t.Fatal("filtered ALL_* catalogs incorrectly imply complete visibility")
	}
	for _, table := range result.Tables {
		if table.Observed {
			t.Fatal("unseen table was invented")
		}
	}
	checkRecording(t, state)
}

func TestInspectRowLimitClosesRowsAndReleasesPinnedConnection(t *testing.T) {
	columns := make([][]driver.Value, maxRowsPerQuery+1)
	for i := range columns {
		columns[i] = []driver.Value{"custom_orders", fmt.Sprintf("column_%d", i), int64(i + 1), "text", true, nil, "", ""}
	}
	db, state := recordDB(t, []queryStep{pgNamespaceStep("public"),
		{match: "SELECT t.relname,t.relkind", columns: 2, values: [][]driver.Value{{"custom_orders", "r"}}},
		{match: "SELECT t.relname,a.attname", columns: 8, values: columns}})
	snapshot, err := Inspect(context.Background(), db, Postgres, "public", sampleTables())
	requireCode(t, err, LimitExceeded)
	if snapshot != nil || state.rowCloses != 3 || db.Stats().InUse != 0 {
		t.Fatal("overflow retained partial facts, rows, or pinned connection")
	}
	checkRecording(t, state)
}

func TestInspectPropagatesRowsAndCloseFailures(t *testing.T) {
	for _, surface := range []string{"next", "close"} {
		t.Run(surface, func(t *testing.T) {
			cause := errors.New("private driver detail")
			step := pgNamespaceStep("public")
			if surface == "next" {
				step.rowErr = cause
			} else {
				step.closeErr = cause
			}
			db, state := recordDB(t, []queryStep{step})
			snapshot, err := Inspect(context.Background(), db, Postgres, "public", sampleTables())
			requireCode(t, err, DatabaseError)
			if snapshot != nil || !errors.Is(err, cause) || strings.Contains(err.Error(), "private") || state.rowCloses != 1 || db.Stats().InUse != 0 {
				t.Fatal("row/close failure or cleanup was lost")
			}
			checkRecording(t, state)
		})
	}
}

func TestInspectCallerCancellationIsBoundedAndPropagated(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	db, state := recordDB(t, []queryStep{{match: "pg_catalog.pg_namespace", err: context.Canceled,
		onQuery: func(ctx context.Context) { cancel(); <-ctx.Done() }}})
	snapshot, err := Inspect(ctx, db, Postgres, "public", sampleTables())
	requireCode(t, err, Canceled)
	if snapshot != nil || !errors.Is(err, context.Canceled) || db.Stats().InUse != 0 {
		t.Fatal("cancellation or pinned-connection release lost")
	}
	checkRecording(t, state)
}

func TestInspectMissingNamespaceAndDMNamespaceMismatch(t *testing.T) {
	for _, tc := range []struct {
		name    string
		dialect Dialect
		step    queryStep
		code    ErrorCode
	}{{"public", Postgres, queryStep{match: "pg_catalog.pg_namespace", columns: 6}, NamespaceNotObserved},
		{"APP_FIXTURE", DM, queryStep{match: "SELECT SYS_CONTEXT", columns: 2, values: [][]driver.Value{{"OTHER", "7"}}}, NamespaceMismatch}} {
		db, state := recordDB(t, []queryStep{tc.step})
		result, err := Inspect(context.Background(), db, tc.dialect, tc.name, sampleTables())
		requireCode(t, err, tc.code)
		if result != nil {
			t.Fatal("namespace failure returned partial observation")
		}
		checkRecording(t, state)
	}
}

func TestInspectInvalidAndOversizedCatalogFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		column []driver.Value
		code   ErrorCode
	}{
		{"scan", []driver.Value{"custom_orders", "id", "not an ordinal", "text", true, nil, "", ""}, DatabaseError},
		{"size", []driver.Value{"custom_orders", "id", int64(1), "text", true, strings.Repeat("x", maxMetadataBytes+1), "", ""}, LimitExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, state := recordDB(t, []queryStep{pgNamespaceStep("public"),
				{match: "SELECT t.relname,t.relkind", columns: 2, values: [][]driver.Value{{"custom_orders", "r"}}},
				{match: "SELECT t.relname,a.attname", columns: 8, values: [][]driver.Value{tc.column}}})
			result, err := Inspect(context.Background(), db, Postgres, "public", sampleTables())
			requireCode(t, err, tc.code)
			if result != nil || state.rowCloses != 3 || db.Stats().InUse != 0 {
				t.Fatal("invalid catalog retained partial state/resources")
			}
			checkRecording(t, state)
		})
	}
}

func TestInspectDoesNotShareSnapshotsAcrossCalls(t *testing.T) {
	tables := sampleTables()
	db1, _ := recordDB(t, pgSteps("One"))
	db2, _ := recordDB(t, pgSteps("Two"))
	a, err := Inspect(context.Background(), db1, Postgres, "One", tables)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Inspect(context.Background(), db2, Postgres, "Two", tables)
	if err != nil {
		t.Fatal(err)
	}
	if a.Namespace.Name != "One" || b.Namespace.Name != "Two" || a == b {
		t.Fatal("global snapshot/database binding leaked")
	}
	a.Tables[0].Name = "changed"
	if b.Tables[0].Name == "changed" {
		t.Fatal("snapshots share mutable storage")
	}
}
