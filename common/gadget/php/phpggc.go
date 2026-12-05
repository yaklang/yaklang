// Package phpggc generates PHP serialized byte streams for exploiting
// unauthenticated unserialize() sinks via Property-Oriented Programming
// (POP) gadget chains.
//
// Two layers: low-level emitters in serialize.go that wrap each PHP
// serialize token (Str, Int, Bool, Null, ArrayOf, Object, Custom, Ref),
// and high-level chain helpers (per-family files, e.g. monolog.go) that
// build the byte-for-byte gadget tree of a published phpggc chain.
//
//	cookie := phpggc.MonologRCE6("system", cmd)
//	---
//	// Or compose a chain by hand from the primitives:
//	payload := phpggc.Object("My\\Class",
//		phpggc.Prop{Name: phpggc.Protected("cmd"), Value: phpggc.Str(cmd)},
//	)
//
// All chain functions return a []byte that can be embedded directly in a
// cookie / POST body / JSON field that lands in the target's unserialize()
// sink. The output is identical, byte-for-byte, to phpggc's CLI output for
// the same chain id and parameters; tests in phpggc_test.go freeze the
// expected bytes after a one-time cross-check against the upstream tool so
// the suite stays self-contained and runnable without PHP installed.
//
// Chain catalog and supported version ranges live in README.md next to
// this file. Every chain function carries an inline comment with the
// upstream phpggc chain id, the gadget vector (__destruct / __wakeup /
// __toString / ...), and the affected version range as published by the
// chain author.
//
// Attribution. The gadget chains in this package are Go re-implementations
// of the chains documented in phpggc (https://github.com/ambionics/phpggc),
// authored by Charles Fol and contributors, distributed under Apache-2.0.
// Each chain identifier here (e.g. MonologRCE6) maps to the upstream
// directory layout (Monolog/RCE/6). No phpggc source code is bundled or
// redistributed; only the gadget structure (class names, property layout,
// vector) is mirrored, as a necessary consequence of reproducing the
// vulnerable shape on the wire.
//
// Never call unserialize() on the output of this package on your own
// host; the gadgets are RCE primitives.
package php
