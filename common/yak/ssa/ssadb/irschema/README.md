# SSA physical catalog inspection

`Inspect(ctx, db, dialect, namespace)` is an observational diagnostic foundation
for future engine-owned schema manifests and migrations. It is **not** a schema
admission decision, managed readiness check, migration, or schema-use guard.
No Check/Migrate/OpenManaged placeholder contract is exported.

The caller supplies and keeps ownership of an already configured `*sql.DB` and
its driver. This package has only standard-library dependencies: no GORM,
engine-global database, driver registration, DSN parser, default SQLite open,
AutoMigrate, patch registry, lock allocation, repair or business-row reads.
Inspect borrows one pinned `sql.Conn`, issues only fixed SELECT catalog queries,
closes every result set, and returns the connection to the caller's pool. It
does not construct, replace or close that pool. Obtaining a connection may make
the caller's database/sql pool establish a physical connection in the normal
way; this package never chooses a locator or creates another pool.

Use `Postgres` or `DM` explicitly. PostgreSQL namespace matching preserves exact
case; accepted names are ASCII identifiers up to 63 bytes. DM requires an
explicit uppercase identifier up to 128 bytes and verifies the current schema.
No identifier is interpolated into SQL: namespace and the fixed table scope are
bound values. Exotic quoted names and implicit/search-path namespace selection
are deliberately unsupported in this initial diagnostic API.

Collection has a 30-second overall timeout (an earlier caller deadline wins),
4096 rows per query and an 8 MiB aggregate metadata-text budget. A selected driver
must implement effective context cancellation; a generic database/sql API cannot
force a broken driver's I/O to stop. Any query, scan, iteration, close, limit or
validation error returns no partial snapshot. Public `Error` messages are
sanitized and have stable codes/operation names. `errors.Is/As` can inspect the
underlying driver cause; do not log that cause because drivers may include DSNs
or credentials. Unknown native permission errors remain database errors rather
than successful empty results. SQLSTATE 42501 has a specific permission code.

Snapshots sort tables, columns, indexes/parts and constraints/columns
canonically. They contain no collection timestamp and do not hash themselves or
claim a schema identity. `Observed=false` means no row was observed; it does not
prove absence. `ALL_*` visibility may filter inaccessible DM objects even without
a query error. Every snapshot therefore explicitly reports unqualified catalog
visibility and an unguarded multi-statement observation: concurrent DDL can
change the schema between queries. A consistent lease or adoption/readiness
decision needs the later same-session guard and validation protocol.

The fixed scope is all 19 models in `SSAProjectTables` at engine 87f9:

| Model group | Tables (DM uses uppercase names) |
| --- | --- |
| Core IR | ir_codes, ir_const_pool_v1, ir_indices_v1, ir_name_pool_v1, ir_sources, ir_types_v2, ir_programs, ir_offsets |
| Audit/scan/risk | audit_results, audit_nodes, audit_edges, ssa_risks, ssa_risk_disposals, syntax_flow_scan_tasks |
| Reports/diff/storage | report_records, ssa_report_records, ssa_report_record_files, ssa_diff_results, project_general_storages |

The optional historical `ir_consts_v1` table is captured separately with
`Registered=false`. Absence of this table is normal for a fresh current store.
The inspector does not compare columns against Go models or require every table
to exist; it captures the actual physical catalog for later reference work.

PostgreSQL 12+ collection includes namespace/database OIDs and owner, server
version number, table relkind, column ordinal/formatted type/default/nullability/
identity/generated flags, index method/uniqueness/primary/validity/readiness,
full index definition, predicate/expressions, ordered key/include positions and
constraint definition/validation/deferrability/ordered columns.
An exclusion-constraint expression retains its ordinal with `KeyColumn.Name`
set to nil; its full observed SQL remains in the constraint definition and
associated index. Ordinary missing column references still fail inspection.
The inspector does not read
`pg_control_system`, so database/namespace OIDs are not an immutable physical
instance identity. Column collation and sequence options/ownership are explicitly
unsupported in this first capture. Raw deparsed SQL is not normalized across
server versions or declared equivalent to another dialect.

DM intentionally uses dictionary fields already used by the pinned public
GORM/engine and Legion native IR adapters: ALL_TABLES; ALL_TAB_COLUMNS
TABLE_NAME/COLUMN_NAME/COLUMN_ID/DATA_TYPE; ALL_INDEXES/ALL_IND_COLUMNS name,
uniqueness and ordered column names; and ALL_CONSTRAINTS name/type. It records
the actual CURRENT_SCHEMA/CURRENT_SCHID and DB_MAGIC observations. It requires
permission to read these views, including V$DATABASE; any denial fails inspection.
DB_MAGIC is an observation, not attestation of restore lineage or tenancy.

Every unverified DM semantic field is listed in `Unsupported`, including column
type modifiers/default/nullability/identity/generated/collation, index
definition/expression/predicate/validity/key-versus-include, and constraint
definition/ordered columns/deferrability/validation. Nil values for these fields
must not be interpreted as proven absence or a negative property. This code
does not assume that Oracle dictionary fields exist on DM. Extending support
requires verified DM dictionary semantics and native-backend qualification.

Recording-driver tests cover fixed read-only requests, one physical connection,
bound scope/case, caller pool ownership, canonical facts, explicit DM gaps,
permission/cancellation/scan/row/close failures, resource cleanup and bounds.
These are source-authored tests; no local pass is claimed by this change.
The required real PostgreSQL/DM catalog and privilege checks are **unexecuted**.
They must compare actual owned reference catalogs and driver behavior before
this snapshot can become an input to recognized-legacy adoption. The broader
M3-IR Manifest/Check/Migrate/guard requirement is not completed by this package.
