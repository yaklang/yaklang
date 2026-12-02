package dbcatalog

import "database/sql"

// DM intentionally uses only dictionary fields already read by the pinned
// engine/GORM and Legion's native IR adapters. It does not assume that Oracle
// dictionary fields or PostgreSQL index semantics exist in a DM build.
func (c *capture) dm() error {
	observed := false
	if err := c.rows("dm.namespace", `SELECT SYS_CONTEXT('USERENV','CURRENT_SCHEMA'),CURRENT_SCHID() FROM DUAL`, nil, func(rows *sql.Rows) error {
		var name, id string
		if err := rows.Scan(&name, &id); err != nil {
			return err
		}
		if observed || id == "" || id == "0" {
			return failure(InvalidCatalog, "dm.namespace")
		}
		if name != c.snapshot.Namespace.Name {
			return failure(NamespaceMismatch, "dm.namespace")
		}
		if err := c.metadata("dm.namespace", name, id); err != nil {
			return err
		}
		observed, c.snapshot.Namespace.ID = true, id
		return nil
	}); err != nil {
		return err
	}
	if !observed {
		return failure(NamespaceNotObserved, "dm.namespace")
	}
	magicObserved := false
	if err := c.rows("dm.store", `SELECT DB_MAGIC,CURRENT_SCHID() FROM V$DATABASE`, nil, func(rows *sql.Rows) error {
		var magic, id string
		if err := rows.Scan(&magic, &id); err != nil {
			return err
		}
		if magicObserved || magic == "" || magic == "0" || id != c.snapshot.Namespace.ID {
			return failure(InvalidCatalog, "dm.store")
		}
		if err := c.metadata("dm.store", magic, id); err != nil {
			return err
		}
		magicObserved, c.snapshot.Store.DMMagic = true, pointer(magic)
		return nil
	}); err != nil {
		return err
	}
	if !magicObserved {
		return failure(InvalidCatalog, "dm.store")
	}
	c.snapshot.Unsupported = append(c.snapshot.Unsupported,
		"namespace.owner", "store.database_name", "store.database_id", "store.server_version", "store.physical_instance_identity",
		"tables.kind", "columns.type_modifiers", "columns.nullable", "columns.default", "columns.identity", "columns.generated", "columns.collation",
		"indexes.primary", "indexes.method", "indexes.valid", "indexes.ready", "indexes.definition", "indexes.predicate", "indexes.expressions", "indexes.parts.sql", "indexes.parts.key",
		"constraints.definition", "constraints.validated", "constraints.deferrable", "constraints.initially_deferred", "constraints.columns", "sequences.options_and_ownership")
	in, args := c.scope(false)
	if err := c.rows("dm.tables", `SELECT TABLE_NAME FROM ALL_TABLES WHERE OWNER=? AND TABLE_NAME IN `+in, args, func(rows *sql.Rows) error {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		table, err := c.table(name, "dm.tables")
		if err != nil {
			return err
		}
		if table.Observed {
			return failure(InvalidCatalog, "dm.tables")
		}
		if err := c.metadata("dm.tables", name); err != nil {
			return err
		}
		table.Observed = true
		return nil
	}); err != nil {
		return err
	}
	if err := c.rows("dm.columns", `SELECT TABLE_NAME,COLUMN_NAME,COLUMN_ID,DATA_TYPE
FROM ALL_TAB_COLUMNS WHERE OWNER=? AND TABLE_NAME IN `+in, args, func(rows *sql.Rows) error {
		var name string
		var column Column
		if err := rows.Scan(&name, &column.Name, &column.Position, &column.Type); err != nil {
			return err
		}
		table, err := c.observedTable(name, "dm.columns")
		if err != nil {
			return err
		}
		if err := c.metadata("dm.columns", name, column.Name, column.Type); err != nil {
			return err
		}
		table.Columns = append(table.Columns, column)
		return nil
	}); err != nil {
		return err
	}
	if err := c.rows("dm.indexes", `SELECT I.TABLE_NAME,I.INDEX_NAME,I.UNIQUENESS,C.COLUMN_POSITION,C.COLUMN_NAME
FROM ALL_INDEXES I LEFT JOIN ALL_IND_COLUMNS C ON C.INDEX_OWNER=I.OWNER AND C.INDEX_NAME=I.INDEX_NAME
WHERE I.OWNER=? AND I.TABLE_NAME IN `+in, args, func(rows *sql.Rows) error {
		var tableName, uniqueness string
		var index Index
		var position sql.NullInt64
		var column sql.NullString
		if err := rows.Scan(&tableName, &index.Name, &uniqueness, &position, &column); err != nil {
			return err
		}
		if uniqueness != "UNIQUE" && uniqueness != "NONUNIQUE" {
			return failure(InvalidCatalog, "dm.indexes")
		}
		if err := c.metadata("dm.indexes", tableName, index.Name, uniqueness, column.String); err != nil {
			return err
		}
		index.Unique = uniqueness == "UNIQUE"
		var part *IndexPart
		if position.Valid {
			if position.Int64 < 1 || position.Int64 > maxRowsPerQuery {
				return failure(InvalidCatalog, "dm.indexes")
			}
			part = &IndexPart{Position: int(position.Int64), Column: nullableText(column)}
		} else if column.Valid {
			return failure(InvalidCatalog, "dm.indexes")
		}
		return c.index(tableName, index, part, "dm.indexes")
	}); err != nil {
		return err
	}
	return c.rows("dm.constraints", `SELECT TABLE_NAME,CONSTRAINT_NAME,CONSTRAINT_TYPE
FROM ALL_CONSTRAINTS WHERE OWNER=? AND TABLE_NAME IN `+in, args, func(rows *sql.Rows) error {
		var tableName string
		var constraint Constraint
		if err := rows.Scan(&tableName, &constraint.Name, &constraint.Type); err != nil {
			return err
		}
		if err := c.metadata("dm.constraints", tableName, constraint.Name, constraint.Type); err != nil {
			return err
		}
		return c.constraint(tableName, constraint, nil, "dm.constraints")
	})
}
