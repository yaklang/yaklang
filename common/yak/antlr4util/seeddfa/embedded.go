//go:build !irify_exclude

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
	compressed *string
	once       sync.Once
	raw        []byte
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

var (
	C      = Snapshot{compressed: &c}
	CPP    = Snapshot{compressed: &cpp}
	CSharp = Snapshot{compressed: &csharp}
	Go     = Snapshot{compressed: &golang}
	Java   = Snapshot{compressed: &java}
	Kotlin = Snapshot{compressed: &kotlin}
	Rust   = Snapshot{compressed: &rust}
)
