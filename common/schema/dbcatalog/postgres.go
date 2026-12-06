package dbcatalog

import (
	"database/sql"
	"strconv"
)

func (c *capture) postgres() error {
	const namespaceQuery = `SELECT d.datname,d.oid::text,n.nspname,n.oid::text,
pg_catalog.pg_get_userbyid(n.nspowner),pg_catalog.current_setting('server_version_num')
FROM pg_catalog.pg_namespace n CROSS JOIN pg_catalog.pg_database d
WHERE n.nspname=$1 AND d.datname=pg_catalog.current_database()`
	observed := false
	if err := c.rows("postgres.namespace", namespaceQuery, []any{c.snapshot.Namespace.Name}, func(rows *sql.Rows) error {
		var database, databaseID, name, namespaceID, owner, version string
		if err := rows.Scan(&database, &databaseID, &name, &namespaceID, &owner, &version); err != nil {
			return err
		}
		if observed || name != c.snapshot.Namespace.Name || namespaceID == "" || databaseID == "" {
			return failure(InvalidCatalog, "postgres.namespace")
		}
		if err := c.metadata("postgres.namespace", database, databaseID, name, namespaceID, owner, version); err != nil {
			return err
		}
		number, err := strconv.Atoi(version)
		if err != nil {
			return failure(InvalidCatalog, "postgres.version")
		}
		// attgenerated (12+) and indnkeyatts (11+) are used below. No query
		// fallback may silently omit those catalog semantics on older servers.
		if number < 120000 {
			return failure(UnsupportedVersion, "postgres.version")
		}
		observed = true
		c.snapshot.Namespace = Namespace{Name: name, ID: namespaceID, Owner: pointer(owner)}
		c.snapshot.Store = Store{DatabaseName: pointer(database), DatabaseID: pointer(databaseID), ServerVersion: pointer(version)}
		return nil
	}); err != nil {
		return err
	}
	if !observed {
		return failure(NamespaceNotObserved, "postgres.namespace")
	}
	c.snapshot.Unsupported = append(c.snapshot.Unsupported, "store.physical_instance_identity", "sequences.options_and_ownership", "columns.collation")
	in, args := c.scope(true)
	if err := c.rows("postgres.tables", `SELECT t.relname,t.relkind::text
FROM pg_catalog.pg_class t JOIN pg_catalog.pg_namespace n ON n.oid=t.relnamespace
WHERE n.nspname=$1 AND t.relname IN `+in+` AND t.relkind IN ('r','p','v','m','f')`, args, func(rows *sql.Rows) error {
		var name, kind string
		if err := rows.Scan(&name, &kind); err != nil {
			return err
		}
		table, err := c.table(name, "postgres.tables")
		if err != nil {
			return err
		}
		if table.Observed {
			return failure(InvalidCatalog, "postgres.tables")
		}
		if err := c.metadata("postgres.tables", name, kind); err != nil {
			return err
		}
		table.Observed, table.Kind = true, pointer(kind)
		return nil
	}); err != nil {
		return err
	}
	if err := c.rows("postgres.columns", `SELECT t.relname,a.attname,a.attnum,
pg_catalog.format_type(a.atttypid,a.atttypmod),NOT a.attnotnull,
pg_catalog.pg_get_expr(d.adbin,d.adrelid),a.attidentity::text,a.attgenerated::text
FROM pg_catalog.pg_attribute a JOIN pg_catalog.pg_class t ON t.oid=a.attrelid
JOIN pg_catalog.pg_namespace n ON n.oid=t.relnamespace
LEFT JOIN pg_catalog.pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
WHERE n.nspname=$1 AND t.relname IN `+in+` AND a.attnum>0 AND NOT a.attisdropped`, args, func(rows *sql.Rows) error {
		var tableName, identity, generated string
		var column Column
		var nullable bool
		var defaultValue sql.NullString
		if err := rows.Scan(&tableName, &column.Name, &column.Position, &column.Type, &nullable, &defaultValue, &identity, &generated); err != nil {
			return err
		}
		table, err := c.observedTable(tableName, "postgres.columns")
		if err != nil {
			return err
		}
		if err := c.metadata("postgres.columns", tableName, column.Name, column.Type, defaultValue.String, identity, generated); err != nil {
			return err
		}
		column.Nullable, column.Default = pointer(nullable), nullableText(defaultValue)
		column.Identity, column.Generated = pointer(identity), pointer(generated)
		table.Columns = append(table.Columns, column)
		return nil
	}); err != nil {
		return err
	}
	if err := c.rows("postgres.indexes", `SELECT t.relname,x.relname,i.indisunique,i.indisprimary,
am.amname,i.indisvalid,i.indisready,pg_catalog.pg_get_indexdef(i.indexrelid),
pg_catalog.pg_get_expr(i.indpred,i.indrelid),pg_catalog.pg_get_expr(i.indexprs,i.indrelid),
p.position,a.attname,pg_catalog.pg_get_indexdef(i.indexrelid,p.position,true),p.position<=i.indnkeyatts
FROM pg_catalog.pg_index i JOIN pg_catalog.pg_class t ON t.oid=i.indrelid
JOIN pg_catalog.pg_namespace n ON n.oid=t.relnamespace
JOIN pg_catalog.pg_class x ON x.oid=i.indexrelid
JOIN pg_catalog.pg_am am ON am.oid=x.relam
CROSS JOIN LATERAL pg_catalog.generate_series(1,i.indnatts) p(position)
LEFT JOIN pg_catalog.pg_attribute a ON a.attrelid=t.oid AND a.attnum=i.indkey[p.position-1]
WHERE n.nspname=$1 AND t.relname IN `+in, args, func(rows *sql.Rows) error {
		var tableName, method, definition, partSQL string
		var index Index
		var primary, valid, ready, key bool
		var predicate, expressions, column sql.NullString
		var part IndexPart
		if err := rows.Scan(&tableName, &index.Name, &index.Unique, &primary, &method, &valid, &ready, &definition,
			&predicate, &expressions, &part.Position, &column, &partSQL, &key); err != nil {
			return err
		}
		if err := c.metadata("postgres.indexes", tableName, index.Name, method, definition, predicate.String, expressions.String, column.String, partSQL); err != nil {
			return err
		}
		index.Primary, index.Method, index.Valid, index.Ready = pointer(primary), pointer(method), pointer(valid), pointer(ready)
		index.Definition, index.Predicate, index.Expressions = pointer(definition), nullableText(predicate), nullableText(expressions)
		part.Column, part.SQL, part.Key = nullableText(column), pointer(partSQL), pointer(key)
		return c.index(tableName, index, &part, "postgres.indexes")
	}); err != nil {
		return err
	}
	return c.rows("postgres.constraints", `SELECT t.relname,k.conname,k.contype::text,
pg_catalog.pg_get_constraintdef(k.oid,true),k.convalidated,k.condeferrable,k.condeferred,
p.position,a.attname,p.attnum
FROM pg_catalog.pg_constraint k JOIN pg_catalog.pg_class t ON t.oid=k.conrelid
JOIN pg_catalog.pg_namespace n ON n.oid=t.relnamespace
LEFT JOIN LATERAL pg_catalog.unnest(k.conkey) WITH ORDINALITY p(attnum,position) ON true
LEFT JOIN pg_catalog.pg_attribute a ON a.attrelid=t.oid AND a.attnum=p.attnum
WHERE n.nspname=$1 AND t.relname IN `+in, args, func(rows *sql.Rows) error {
		var tableName, definition string
		var constraint Constraint
		var validated, deferrable, deferred bool
		var position, attribute sql.NullInt64
		var column sql.NullString
		if err := rows.Scan(&tableName, &constraint.Name, &constraint.Type, &definition, &validated, &deferrable, &deferred, &position, &column, &attribute); err != nil {
			return err
		}
		if err := c.metadata("postgres.constraints", tableName, constraint.Name, constraint.Type, definition, column.String); err != nil {
			return err
		}
		constraint.Definition, constraint.Validated = pointer(definition), pointer(validated)
		constraint.Deferrable, constraint.InitiallyDeferred = pointer(deferrable), pointer(deferred)
		var key *KeyColumn
		if position.Valid != attribute.Valid || (!position.Valid && column.Valid) {
			return failure(InvalidCatalog, "postgres.constraints")
		}
		if position.Valid {
			// PostgreSQL records expression EXCLUDE elements as conkey=0.
			// A missing name for an ordinary attribute still indicates a broken
			// catalog reference, rather than an expression observation.
			if position.Int64 < 1 || position.Int64 > maxRowsPerQuery || attribute.Int64 < 0 ||
				(attribute.Int64 == 0 && (constraint.Type != "x" || column.Valid)) ||
				(attribute.Int64 > 0 && (!column.Valid || column.String == "")) {
				return failure(InvalidCatalog, "postgres.constraints")
			}
			key = &KeyColumn{Position: int(position.Int64), Name: nullableText(column)}
		}
		return c.constraint(tableName, constraint, key, "postgres.constraints")
	})
}

func (c *capture) observedTable(name, operation string) (*Table, error) {
	table, err := c.table(name, operation)
	if err != nil {
		return nil, err
	}
	if !table.Observed {
		return nil, failure(InvalidCatalog, operation)
	}
	return table, nil
}

func equalPointer[T comparable](a, b *T) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func (c *capture) index(tableName string, value Index, part *IndexPart, operation string) error {
	table, err := c.observedTable(tableName, operation)
	if err != nil {
		return err
	}
	if value.Name == "" {
		return failure(InvalidCatalog, operation)
	}
	for i := range table.Indexes {
		current := &table.Indexes[i]
		if current.Name != value.Name {
			continue
		}
		if current.Unique != value.Unique || !equalPointer(current.Primary, value.Primary) ||
			!equalPointer(current.Method, value.Method) || !equalPointer(current.Valid, value.Valid) ||
			!equalPointer(current.Ready, value.Ready) || !equalPointer(current.Definition, value.Definition) ||
			!equalPointer(current.Predicate, value.Predicate) || !equalPointer(current.Expressions, value.Expressions) {
			return failure(InvalidCatalog, operation)
		}
		if part != nil {
			current.Parts = append(current.Parts, *part)
		}
		return nil
	}
	value.Parts = []IndexPart{}
	if part != nil {
		value.Parts = append(value.Parts, *part)
	}
	table.Indexes = append(table.Indexes, value)
	return nil
}

func (c *capture) constraint(tableName string, value Constraint, key *KeyColumn, operation string) error {
	table, err := c.observedTable(tableName, operation)
	if err != nil {
		return err
	}
	if value.Name == "" || value.Type == "" {
		return failure(InvalidCatalog, operation)
	}
	for i := range table.Constraints {
		current := &table.Constraints[i]
		if current.Name != value.Name {
			continue
		}
		if current.Type != value.Type || !equalPointer(current.Definition, value.Definition) ||
			!equalPointer(current.Validated, value.Validated) || !equalPointer(current.Deferrable, value.Deferrable) ||
			!equalPointer(current.InitiallyDeferred, value.InitiallyDeferred) {
			return failure(InvalidCatalog, operation)
		}
		if key != nil {
			current.Columns = append(current.Columns, *key)
		}
		return nil
	}
	value.Columns = []KeyColumn{}
	if key != nil {
		value.Columns = append(value.Columns, *key)
	}
	table.Constraints = append(table.Constraints, value)
	return nil
}
