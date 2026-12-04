# SSA physical catalog inspection

`Inspect(ctx, db, dialect, namespace)` is a thin SSA IR wrapper over
`common/schema/dbcatalog.Inspect`. It preserves the fixed SSA IR capture scope
(all 19 registered `SSAProjectTables` models plus optional historical
`ir_consts_v1`) and keeps zero GORM, registry, `init()`, or global-database
dependencies.

## Layering

- `common/schema/dbcatalog`: generic pure-stdlib physical catalog reader taking
  an explicit `[]dbcatalog.TableSpec`.
- `common/schema.InspectDatabaseSchema`: registry-driven dispatcher analogous to
  `schema.AutoMigrate(db, key)` for registered `KEY_SCHEMA_*` schemas.
- `common/yak/ssa/ssadb/irschema` (this package): zero-GORM SSA IR wrapper
  supplying the 19 registered SSA tables + optional `ir_consts_v1` to
  `dbcatalog.Inspect`.

## Scope and guarantees

This package is **not** a schema admission decision, managed readiness check,
migration, or schema-use guard. The caller supplies and keeps ownership of an
already configured `*sql.DB` and its driver. Collection bounds, error
sanitization, PostgreSQL 12+ semantics (including expression `EXCLUDE`
`conkey=0` preservation), and explicit DM `Unsupported` handling are defined
by `common/schema/dbcatalog`.
