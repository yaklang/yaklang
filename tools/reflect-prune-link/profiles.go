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
//   - Package entries end with "." (or are exact package paths) so a package
//     NEVER accidentally covers its subpackages: "common/yak/ssa." matches the
//     ssa package (SymPkg ".../ssa") but not ".../ssa/ssadb" or
//     ".../ssaapi".
//
// The experimental "allowlist" profile is the opposite of these blacklists: it
// prunes every reflect-only exported method and keeps only the receiver types /
// packages registered in keep_allowlist.txt (see allowlist.go).
//
// Safety invariants:
//   - NEVER include Yak script runtime / stdlib packages (yaklib, ssaapi,
//     schema, goja.Runtime, net/http, ...) that scripts reflect over.
//   - Only generated parsers and internal/transport packages are pruned. Every
//     runtime type the script engine (yak2ssa extern type inspection, yakvm
//     native method/field access, documentation helper) enumerates through
//     reflect.Type.Method(i) is either pruned only through the panic-free
//     common/utils.SafeReflect* helpers, or guarded below.
var DefaultProfiles = map[string][]string{
	// tier1: generated ANTLR / AST parser packages. Their exported methods are
	// only used by the generated grammars themselves.
	"tier1": {
		"/parser.",
		"common/syntaxflow/sf.",
		"common/yak/typescript/frontend/ast.",
	},

	// tier2 (Tier C): tier1 + generated/transport/internal packages that the
	// Yak script runtime never reflects over, or is guaranteed to reach only
	// through the panic-free SafeReflect* helpers.
	//
	// The full script-engine reflection closure is covered by
	// common/yak/reflect_prune_anchor_test.go under the exact same profile, so
	// every entry here is empirically verified to keep the closure panic-free.
	"tier2": {
		// tier1: generated ANTLR / AST parsers
		"/parser.",
		"common/syntaxflow/sf.",
		"common/yak/typescript/frontend/ast.",
		// generated suricata rule grammar (the suricata runtime packages are
		// script-reachable via the `suricata` yaklib and are guarded below)
		"common/suricata/parser.",

		// gRPC / protobuf transport & internals. yakgrpc/ypb is the generated
		// protobuf model package: its Get*/ProtoReflect/Descriptor methods are
		// never reached through reflect.Type.Method.
		"common/yakgrpc/ypb",
		"common/yakgrpc.",
		"google.golang.org/grpc",
		"google.golang.org/protobuf/internal",

		// Browser CDP generated bindings.
		"github.com/go-rod/rod",

		// Vendored gVisor network stack.
		"common/lowtun/netstack/gvisor",

		// Heavy internal non-script packages.
		"common/yak/ssa.",
		"common/sarif.",
		"common/cybertunnel.",
		"github.com/yaklang/antlr/v4.",

		// Explicit safety guards: script-reflected types that must stay
		// reflectable regardless of any broader pattern above.
		"!common/bin-parser",
		"!common/yak/ssaapi.",
		"!common/yak/ssa/ssadb",
		"!common/cybertunnel/tpb",
		"!github.com/yaklang/goja",
		"!github.com/yaklang/gorm",
		"!github.com/gopacket/gopacket",
		"!common/pcapx",
		"!common/suricata/config.",
		"!common/suricata/engine.",
		"!common/suricata/match.",
		"!common/suricata/pcre.",
		"!common/utils/omap.",
		"!common/utils/dbcache",
		"!github.com/yaklang/javajive",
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
