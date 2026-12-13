//go:build !irify_exclude

// Package seeddfa embeds zstd-compressed pre-warmed SLL parser DFA snapshots
// (assets/*.dfa.zst) for heavy ANTLR frontends (C, C++, C#, Go, Java, Kotlin, Rust).
//
// Grammar (.g4) Update & Maintenance Guide:
//  1. Runtime Safety (Stale Assets Never Break Parsing):
//     Every .dfa.zst header contains SHA256(serializedATN). If a .g4 grammar is
//     modified and regenerated before refreshing its .dfa.zst asset, ImportSeedDFA
//     detects the fingerprint mismatch in <1µs, ignores the stale seed without
//     error, and transparently falls back to dynamic ATN construction.
//  2. Automatic Refresh via Codegen Wrapper:
//     Running ./common/yak/antlr4util/antlr4 (or antlr4.bat) on any seeded
//     *Parser.g4 automatically refreshes assets/<lang>.dfa.zst (set
//     YAK_SKIP_SEED_DFA=1 to skip during intermediate edits).
//  3. One-Command Cross-Platform Regeneration (No External Repo Required):
//       go generate ./common/yak/antlr4util/seeddfa
//     Or refresh a single language (c, cpp, csharp, golang, java, kotlin, rust):
//       go test -count=1 -run ^TestGenerateSeedDFA$ ./common/yak/ssaapi -args -seeddfa.regen -seeddfa.lang=golang
//     If YAK_AST_BENCH_ROOT is set on the machine, extended benchmark corpora are
//     included automatically; otherwise in-repo test corpora are used.
//  4. CI Staleness Gate:
//     TestEmbeddedSeedDFA in ./common/yak/ssaapi verifies all 7 embedded seeds
//     match the current generated parser ATNs and prints the exact regeneration
//     command if a .g4 change forgot to update its .dfa.zst file.
//
//go:generate go test -count=1 -run ^TestGenerateSeedDFA$ github.com/yaklang/yaklang/common/yak/ssaapi -args -seeddfa.regen

package seeddfa

import (
	_ "embed"
	"sync"

	"github.com/klauspost/compress/zstd"
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Snapshot keeps the decompressed seed for future cache generations. Import
// validates the ATN fingerprint before installing any runtime state.
type Snapshot struct {
	compressed        *string
	smallProjectBytes int64
	once              sync.Once
	raw               []byte
}

// ForProject omits the cost of importing a large prediction table when
// the whole source fits in a few KiB. The parser still gets its own ATN-backed
// runtime caches. Unknown sizes, training and direct users keep the seed.
func (s *Snapshot) ForProject(sourceBytes int64) *Snapshot {
	if s != nil && sourceBytes > 0 && sourceBytes <= s.smallProjectBytes {
		return nil
	}
	return s
}

func (s *Snapshot) apply(serializedATN []int32, cache *ssa.AntlrCache) {
	s.once.Do(func() {
		decoder, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1))
		if err != nil {
			return
		}
		defer decoder.Close()
		if raw, err := decoder.DecodeAll([]byte(*s.compressed), nil); err == nil {
			s.raw = raw
		}
	})
	if len(s.raw) != 0 {
		_, _ = antlr.ImportSeedDFA(serializedATN, cache.ParserDfaCache, cache.ParserPredictionContextCache, s.raw)
	}
}

//go:embed assets/c.dfa.zst
var c string

//go:embed assets/cpp.dfa.zst
var cpp string

//go:embed assets/csharp.dfa.zst
var csharp string

//go:embed assets/golang.dfa.zst
var golang string

//go:embed assets/java.dfa.zst
var java string

//go:embed assets/kotlin.dfa.zst
var kotlin string

//go:embed assets/rust.dfa.zst
var rust string

// C and C++ reach expensive decisions on smaller inputs. C# benefits from
// its seed even on small projects. Limits cover whole projects, not files.
var (
	C      = Snapshot{compressed: &c, smallProjectBytes: 2 << 10}
	CPP    = Snapshot{compressed: &cpp, smallProjectBytes: 2 << 10}
	CSharp = Snapshot{compressed: &csharp}
	Go     = Snapshot{compressed: &golang, smallProjectBytes: 8 << 10}
	Java   = Snapshot{compressed: &java, smallProjectBytes: 8 << 10}
	Kotlin = Snapshot{compressed: &kotlin, smallProjectBytes: 8 << 10}
	Rust   = Snapshot{compressed: &rust, smallProjectBytes: 8 << 10}
)
