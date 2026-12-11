// Package project stores one binary as one SQLite project database.
//
// Import writes base metadata only: identity, sections, symbols, function
// boundaries, and relocations. Assembly and LowIR materialise on the first
// access to a function and are cached until the analyzer or loader version
// changes. A rendered source view is optional and cached on demand.
//
// The on-disk schema, lazy-loading boundaries, invalidation rules, and measured
// costs are documented in common/yak/reify/docs/binary-project-store.md.
package project
