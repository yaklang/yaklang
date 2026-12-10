// Package php generates PHP serialized byte streams for exploiting
// unauthenticated unserialize() sinks via Property-Oriented Programming
// (POP) gadget chains.
//
// Two layers: low-level emitters in serialize.go that wrap each PHP
// serialize token (Str, Int, Bool, Null, ArrayOf, Object, Custom, Ref), and a
// generic declarative assembler that renders the plans stored in the
// XOR-encoded static archive (plan.go, assemble.go). Chain names, aliases,
// class names, property names, templates and fixed payload literals live in
// static metadata, never in Go switch statements or per-chain functions.
//
//	// Generate a published chain by name (canonical name or alias).
//	p := php.NewProvider()
//	payload, err := p.Generate(name, &gadget.Request{Func: "system", Param: "id"})
//	---
//	// Or compose a chain by hand from the primitives:
//	payload := php.Object("My\\Class",
//		php.Prop{Name: php.Protected("cmd"), Value: php.Str(cmd)},
//	)
//
// All payloads return []byte that can be embedded directly in a cookie / POST
// body / JSON field that lands in the target's unserialize() sink. The output
// is identical, byte-for-byte, to phpggc's CLI output for the same chain id
// and parameters; tests freeze the expected hashes after a one-time
// cross-check against the upstream tool so the suite stays self-contained and
// runnable without PHP installed.
//
// Every chain's version range and gadget vector is described by the metadata
// in static/chains.json; each chain resolves to an opaque plan ID and then to
// a declarative plan tree in static/plans.json.
//
// Attribution. The gadget chains in this package are Go re-implementations
// of the chains documented in phpggc (https://github.com/ambionics/phpggc),
// authored by Charles Fol and contributors, distributed under Apache-2.0.
// Each chain identifier maps to the upstream directory layout (for example a
// family name, a vector class and an index). No phpggc source code is bundled
// or redistributed; only the gadget structure (class names, property layout,
// vector) is mirrored, as a necessary consequence of reproducing the
// vulnerable shape on the wire.
//
// Never call unserialize() on the output of this package on your own
// host; the gadgets are RCE primitives.
package php
