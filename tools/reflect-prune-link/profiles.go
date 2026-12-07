package main

import (
	"fmt"
	"strings"
)

// DefaultProfiles maps built-in profile names to receiver symbol substring
// patterns whose unused reflect-only exported methods may be pruned by the
// patched Go linker.
//
// Rules:
//   - A plain entry (e.g. "/parser.") excludes matching receiver types from
//     reflectSeen-forced retention. Direct calls and interface-satisfying
//     methods are NEVER pruned.
//   - An entry prefixed with "!" is an explicit allowlist override that always
//     keeps matching receiver types reflectable. Allowlist entries match both
//     the owning package (ldr.SymPkg) and the symbol name with generic type
//     arguments stripped, so an allowlisted package can never be pruned.
//
// Safety invariants:
//   - NEVER include Yak script runtime / stdlib packages (yaklib, ssaapi,
//     schema, ypb, goja.Runtime, net/http, etc.) in default profiles.
//   - Only generated ANTLR/AST parser packages are pruned. Every runtime type
//     the script engine (yak2ssa extern type inspection, yakvm native
//     method/field access, documentation helper) reflects over is protected.
var DefaultProfiles = map[string][]string{
	// tier1: generated ANTLR / AST parser packages. Their exported methods are
	// only used by the generated grammars themselves.
	"tier1": {
		"/parser.",
		"common/syntaxflow/sf.",
		"common/yak/typescript/frontend/ast.",
	},

	// tier2: tier1 + the generated suricata rule ANTLR parser.
	//
	// Every other heavy internal package (SSA IR, suricata runtime, omap,
	// dbcache, bin-parser, go-rod, antlr runtime, ...) is script-reachable:
	// the anchors in common/yak/reflect_prune_anchor_test.go panic on
	// reflect.Type.Method(i) when they are pruned, so they are explicitly
	// allowlisted below (both as documentation and as a guardrail against a
	// future broad pattern re-introducing the regression).
	"tier2": {
		// tier1
		"/parser.",
		"common/syntaxflow/sf.",
		"common/yak/typescript/frontend/ast.",
		// generated suricata rule grammar (the suricata runtime packages are
		// script-reachable via the `suricata` yaklib and are guarded below)
		"common/suricata/parser.",
		// explicit safety guards (script-reflected types)
		"!common/yak/ssa.",
		"!common/yak/ssaapi.",
		"!github.com/yaklang/goja",
		"!common/pcapx",
		"!github.com/gopacket/gopacket",
		"!common/lowtun/netstack/gvisor",
		"!github.com/yaklang/javajive",
		"!common/suricata/config.",
		"!common/suricata/engine.",
		"!common/suricata/match.",
		"!common/suricata/pcre.",
		"!common/utils/omap.",
		"!common/utils/dbcache",
		"!common/bin-parser",
		"!github.com/go-rod/rod",
		"!github.com/yaklang/antlr/v4.",
	},
}

// ResolveProfilePatterns returns the comma-separated pattern string for a
// named profile. "off" or "" returns empty string (no pruning).
//
// The "allowlist" profile is not pattern based: it prunes ALL reflect-only
// exported methods except those registered in keep_allowlist.txt.
// `reflect-prune-link exec --profile allowlist` and the `allowlist` subcommand
// handle it directly.
func ResolveProfilePatterns(profile string) (string, error) {
	p := strings.TrimSpace(strings.ToLower(profile))
	if p == "" || p == "off" || p == "none" {
		return "", nil
	}
	if p == "allowlist" {
		return "", fmt.Errorf("profile %q is allowlist-based, not pattern-based; use `exec --profile allowlist` or the `allowlist` subcommand", profile)
	}
	patterns, ok := DefaultProfiles[p]
	if !ok {
		return "", fmt.Errorf("unknown reflect-prune profile %q (supported: off, tier1, tier2, allowlist)", profile)
	}
	return strings.Join(patterns, ","), nil
}
