//go:build !irify_exclude

package ssaapi_test

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/antlr/v4"
	cparser "github.com/yaklang/yaklang/common/yak/antlr4c/parser"
	goparser "github.com/yaklang/yaklang/common/yak/antlr4go/parser"
	cppparser "github.com/yaklang/yaklang/common/yak/cpp/parser"
	csharpparser "github.com/yaklang/yaklang/common/yak/csharp/parser"
	javaparser "github.com/yaklang/yaklang/common/yak/java/parser"
	kotlinparser "github.com/yaklang/yaklang/common/yak/kotlin/parser"
	rustparser "github.com/yaklang/yaklang/common/yak/rust/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type seedDFAReport struct {
	Language     ssaconfig.Language `json:"language"`
	CorpusSHA256 string             `json:"corpus_sha256"`
	FilesTrained int                `json:"files_trained"`
	ParseErrors  int                `json:"training_parse_errors"`
	RawBytes     int                `json:"raw_bytes"`
	GzipBytes    int                `json:"gzip_bytes"`
	ZstdBytes    int                `json:"zstd_bytes"`
	GzipDecodeUS float64            `json:"gzip_decode_us"`
	ZstdDecodeUS float64            `json:"zstd_decode_us"`
	ImportUS     float64            `json:"cache_create_and_import_us"`
	Decisions    int                `json:"decisions_seeded"`
	States       int                `json:"states_seeded"`
}

type seedGrammar struct {
	lexer, parser    func() *antlr.ATN
	serializedParser func() []int32
	fixtures         string
}

// Keep each grammar's compressed seed compact while covering heavy SLL closure
// decisions in complex grammars like Rust and Kotlin.
const seedDFACompressedBudget = 220 * 1024

var (
	seedDFARegenFlag = flag.Bool("seeddfa.regen", false, "write zstd seed DFA assets into common/yak/antlr4util/seeddfa/assets")
	seedDFALangFlag  = flag.String("seeddfa.lang", "", "optional comma/space-separated subset of seed languages to regenerate")
)

var seedGrammars = map[ssaconfig.Language]seedGrammar{
	ssaconfig.C:      {cparser.GetLexerATN, cparser.GetParserATN, cparser.GetParserSerializedATN, "c2ssa/test/code"},
	ssaconfig.CPP:    {cppparser.GetCPPLexerATN, cppparser.GetCPPParserATN, cppparser.GetCPPParserSerializedATN, "cpp/cpp2ssa/test/code"},
	ssaconfig.CSHARP: {csharpparser.GetCSharpLexerATN, csharpparser.GetCSharpParserATN, csharpparser.GetCSharpParserSerializedATN, "csharp/tests/code"},
	ssaconfig.GO:     {goparser.GetGoLexerATN, goparser.GetGoParserATN, goparser.GetGoParserSerializedATN, "go2ssa/test/code"},
	ssaconfig.JAVA:   {javaparser.GetJavaLexerATN, javaparser.GetJavaParserATN, javaparser.GetJavaParserSerializedATN, "java/tests/code"},
	ssaconfig.KOTLIN: {kotlinparser.GetKotlinLexerATN, kotlinparser.GetKotlinParserATN, kotlinparser.GetKotlinParserSerializedATN, "kotlin/kotlin2ssa/test/code"},
	ssaconfig.RUST:   {rustparser.GetRustLexerATN, rustparser.GetRustParserATN, rustparser.GetRustParserSerializedATN, "rust/rust2ssa/test/code"},
}

func TestEmbeddedSeedDFA(t *testing.T) {
	for _, fixture := range astParseFixtures {
		grammar, ok := seedGrammars[fixture.language]
		if !ok {
			continue
		}
		t.Run(fixture.language.String(), func(t *testing.T) {
			builder := astParseBuilder(t, fixture.language)
			cold := ssa.NewAntlrCacheFromATN(grammar.lexer(), grammar.parser())
			baseline, err := builder.ParseAST(fixture.source, cold)
			require.NoError(t, err)
			want := astDecisionTreeResult(baseline, err)
			require.NotEmpty(t, want.TreeSHA256)

			if provider, ok := builder.(interface {
				GetAntlrCacheForProject(int64) *ssa.AntlrCache
			}); ok {
				small := provider.GetAntlrCacheForProject(int64(len(fixture.source)))
				require.NotNil(t, small)
				require.False(t, slices.ContainsFunc(small.ParserDfaCache, func(dfa *antlr.DFA) bool { return dfa.Len() > 0 }))
				tree, err := builder.ParseAST(fixture.source, small)
				require.Equal(t, want, astDecisionTreeResult(tree, err))
			}

			shared := builder.GetAntlrCache()
			fresh := builder.GetAntlrCache()
			require.Same(t, grammar.lexer(), shared.LexerATN)
			require.Same(t, grammar.parser(), shared.ParserATN)
			require.Same(t, shared.ParserATN, fresh.ParserATN)
			require.NotSame(t, shared, fresh)
			require.NotSame(t, shared.ParserPredictionContextCache, fresh.ParserPredictionContextCache)
			require.NotSame(t, shared.ParserDfaCache[0], fresh.ParserDfaCache[0])
			require.Truef(t, slices.ContainsFunc(shared.ParserDfaCache, func(dfa *antlr.DFA) bool { return dfa.Len() > 0 }),
				"embedded seed DFA for %s did not populate any parser DFA (stale after a .g4 / serializedATN update; runtime safely fell back to dynamic ATN, please refresh common/yak/antlr4util/seeddfa/assets/%s.dfa.zst via: go generate ./common/yak/antlr4util/seeddfa)",
				fixture.language, fixture.language)

			var group sync.WaitGroup
			for i := 0; i < 8; i++ {
				group.Add(1)
				go func() {
					defer group.Done()
					tree, err := builder.ParseAST(fixture.source, shared)
					if got := astDecisionTreeResult(tree, err); got != want {
						t.Errorf("seeded parse = %+v, cold parse = %+v", got, want)
					}
					shared.ApproxBytes()
				}()
			}
			group.Wait()
		})
	}
}

// TestGenerateSeedDFA writes reproducible snapshots into common/yak/antlr4util/seeddfa/assets
// (via `go generate ./common/yak/antlr4util/seeddfa` or `-args -seeddfa.regen`) or into
// YAK_ANTLR_SEED_OUT. When YAK_AST_BENCH_ROOT is present it includes benchmark corpora;
// otherwise it trains self-contained on in-repo source/test fixtures.
func TestGenerateSeedDFA(t *testing.T) {
	out := os.Getenv("YAK_ANTLR_SEED_OUT")
	if out == "" && *seedDFARegenFlag {
		out = repoRootPath(t, "common/yak/antlr4util/seeddfa/assets")
	}
	if out == "" {
		t.Skip("pass -args -seeddfa.regen (or go generate ./common/yak/antlr4util/seeddfa) or set YAK_ANTLR_SEED_OUT to generate parser seeds")
	}
	langFilterRaw := strings.TrimSpace(*seedDFALangFlag)
	if langFilterRaw == "" {
		langFilterRaw = strings.TrimSpace(os.Getenv("YAK_ANTLR_SEED_LANG"))
	}
	var langFilter []string
	if langFilterRaw != "" {
		langFilter = strings.FieldsFunc(langFilterRaw, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
		for _, name := range langFilter {
			require.Containsf(t, seedGrammars, ssaconfig.Language(name), "unknown seeddfa language %q", name)
		}
	}
	generateSeedDFAAssets(t, out, os.Getenv("YAK_AST_BENCH_ROOT"), os.Getenv("YAK_ANTLR_SEED_REPORT"), langFilter)
}

func TestSeedDFAInRepoFallbackGeneration(t *testing.T) {
	out := t.TempDir()
	generateSeedDFAAssets(t, out, "", "", []string{ssaconfig.CPP.String()})
	data, err := os.ReadFile(filepath.Join(out, "cpp.dfa.zst"))
	require.NoError(t, err)
	require.NotEmpty(t, data)
}

func generateSeedDFAAssets(t *testing.T, out, benchRoot, reportPath string, langFilter []string) {
	t.Helper()
	hasBenchRoot := false
	if benchRoot != "" {
		if info, err := os.Stat(benchRoot); err == nil && info.IsDir() {
			hasBenchRoot = true
		}
	}
	require.NoError(t, os.MkdirAll(out, 0o755))
	var reports []seedDFAReport
	expectedCount := len(seedGrammars)
	if len(langFilter) > 0 {
		expectedCount = len(langFilter)
	}
	for _, fixture := range astParseFixtures {
		grammar, ok := seedGrammars[fixture.language]
		if !ok {
			continue
		}
		if len(langFilter) > 0 && !slices.Contains(langFilter, fixture.language.String()) {
			continue
		}
		t.Run(fixture.language.String(), func(t *testing.T) {
			lexerATN, parserATN := grammar.lexer(), grammar.parser()
			serialized := grammar.serializedParser()
			cache := ssa.NewAntlrCacheFromATN(lexerATN, parserATN)
			require.NotNil(t, cache, "enable the ANTLR worker cache to train seeds")
			builder := astParseBuilder(t, fixture.language)
			antlr.ResetDecisionProfile()
			antlr.SetDecisionProfileEnabled(true)
			defer antlr.SetDecisionProfileEnabled(false)
			defer antlr.ResetDecisionProfile()
			_, err := builder.ParseAST(fixture.source, cache)
			require.NoError(t, err)
			training := fixture
			if fixture.language == ssaconfig.CPP {
				// The C++ grammar also covers C syntax. Include the C sources
				// shipped with ITC and headers for its small C++ corpus.
				training.suffixes += " .c .h .hpp"
			}
			digest := sha256.New()
			fmt.Fprintf(digest, "%x\n", sha256.Sum256([]byte(fixture.source)))
			var sources []string
			if hasBenchRoot {
				sample := readASTCorpusSampleSize(t, benchRoot, training, 24)
				fixtures := training
				fixtures.corpus = grammar.fixtures
				local := readASTCorpusSampleSize(t, repoRootPath(t, "common/yak"), fixtures, 16)
				sources = append(sample.sources, local.sources...)
				fmt.Fprintf(digest, "%x\n%x\n", sample.digest, local.digest)
			} else {
				fixtures := training
				fixtures.corpus = grammar.fixtures
				local := readASTCorpusSampleSize(t, repoRootPath(t, "common/yak"), fixtures, 64)
				sources = append(sources, local.sources...)
				fmt.Fprintf(digest, "%x\n", local.digest)
				if fixture.language == ssaconfig.GO {
					goExtra := training
					goExtra.corpus = "antlr4util"
					extra := readASTCorpusSampleSize(t, repoRootPath(t, "common/yak"), goExtra, 16)
					sources = append(sources, extra.sources...)
					fmt.Fprintf(digest, "%x\n", extra.digest)
				}
			}
			parseErrors := 0
			for _, source := range sources {
				if _, err := builder.ParseAST(source, cache); err != nil {
					parseErrors++
				}
			}
			antlr.SetDecisionProfileEnabled(false)
			budget := seedDFACompressedBudget
			if fixture.language == ssaconfig.CSHARP {
				// C# pattern alternatives share large prediction-context tables.
				// Importing the long tail into each worker costs more than
				// computing those decisions on demand in small projects.
				budget = 16 * 1024
			}
			raw := selectSeedDecisions(t, serialized, cache, antlr.SnapshotDecisionProfile(), budget)
			var gzipData, zstdData []byte
			var gzipUS, zstdUS, importUS float64
			if reportPath != "" {
				gzipData, zstdData, gzipUS, zstdUS = compareSeedCompression(t, raw)
			} else {
				zstdEncoder, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBestCompression), zstd.WithEncoderConcurrency(1))
				require.NoError(t, err)
				zstdData = zstdEncoder.EncodeAll(raw, nil)
				require.NoError(t, zstdEncoder.Close())
			}
			require.LessOrEqual(t, len(zstdData), budget)
			fresh := ssa.NewAntlrCacheFromATN(lexerATN, parserATN)
			installed, err := antlr.ImportSeedDFA(serialized, fresh.ParserDfaCache, fresh.ParserPredictionContextCache, raw)
			require.NoError(t, err)
			require.True(t, installed)
			decisions, states := 0, 0
			for _, dfa := range fresh.ParserDfaCache {
				if n := dfa.Len(); n != 0 {
					decisions++
					states += n
				}
			}
			if reportPath != "" {
				importTime := testing.Benchmark(func(b *testing.B) {
					for i := 0; i < b.N; i++ {
						fresh := ssa.NewAntlrCacheFromATN(lexerATN, parserATN)
						if ok, err := antlr.ImportSeedDFA(serialized, fresh.ParserDfaCache, fresh.ParserPredictionContextCache, raw); !ok || err != nil {
							b.Fatalf("seed import failed: %v", err)
						}
					}
				})
				importUS = float64(importTime.NsPerOp()) / 1000
			}
			require.NoError(t, os.WriteFile(filepath.Join(out, fixture.language.String()+".dfa.zst"), zstdData, 0o644))
			reports = append(reports, seedDFAReport{
				Language: fixture.language, CorpusSHA256: fmt.Sprintf("%x", digest.Sum(nil)),
				FilesTrained: len(sources) + 1, ParseErrors: parseErrors,
				RawBytes: len(raw), GzipBytes: len(gzipData), ZstdBytes: len(zstdData),
				GzipDecodeUS: gzipUS, ZstdDecodeUS: zstdUS, ImportUS: importUS,
				Decisions: decisions, States: states,
			})
		})
	}
	require.Len(t, reports, expectedCount)
	if reportPath != "" {
		data, err := json.MarshalIndent(reports, "", "  ")
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(reportPath, append(data, '\n'), 0o644))
	}
}

func selectSeedDecisions(t *testing.T, serialized []int32, cache *ssa.AntlrCache, profile []antlr.DecisionProfileStat, budget int) []byte {
	t.Helper()
	encoder, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBestCompression), zstd.WithEncoderConcurrency(1))
	require.NoError(t, err)
	defer encoder.Close()
	selected := make([]*antlr.DFA, len(cache.ParserDfaCache))
	export := func(dfas []*antlr.DFA) []byte {
		raw, err := antlr.ExportSeedDFA(serialized, dfas, cache.ParserPredictionContextCache)
		require.NoError(t, err)
		return raw
	}
	if raw := export(cache.ParserDfaCache); len(encoder.EncodeAll(raw, nil)) <= budget {
		return raw
	}

	type candidate struct {
		index, size int
		work        uint64
	}
	var candidates []candidate
	for _, stat := range profile {
		work := stat.TotalConfigsAdded + stat.SLLClosureCalls*8
		if stat.ATN != cache.ParserATN || work == 0 {
			continue
		}
		index := stat.Decision
		selected[index] = cache.ParserDfaCache[index]
		size := len(encoder.EncodeAll(export(selected), nil))
		selected[index] = nil
		if size <= budget {
			candidates = append(candidates, candidate{index, size, work})
		}
	}
	// Favor decisions that eliminate the most total ATN closure config work per
	// compressed byte. Tie-break by decision index for deterministic output.
	slices.SortFunc(candidates, func(a, b candidate) int {
		if order := cmp.Compare(b.work*uint64(a.size), a.work*uint64(b.size)); order != 0 {
			return order
		}
		return cmp.Compare(a.index, b.index)
	})
	var accepted []int
	var remaining []candidate
	estimate := 0
	for _, decision := range candidates {
		// Standalone decision sizes duplicate shared PredictionContext tables and
		// zstd headers; allow 2x pre-pack headroom and trim exact combined size below.
		if estimate+decision.size > 2*budget {
			remaining = append(remaining, decision)
			continue
		}
		estimate += decision.size
		selected[decision.index] = cache.ParserDfaCache[decision.index]
		accepted = append(accepted, decision.index)
	}
	raw := export(selected)
	size := len(encoder.EncodeAll(raw, nil))
	for size > budget {
		last := len(accepted) - 1
		selected[accepted[last]] = nil
		accepted = accepted[:last]
		raw = export(selected)
		size = len(encoder.EncodeAll(raw, nil))
	}
	// The decisions share tables and compress together. Use the remaining space
	// for additional decisions when the combined seed fits.
	for _, decision := range remaining {
		if decision.size > 2*(budget-size) {
			continue
		}
		selected[decision.index] = cache.ParserDfaCache[decision.index]
		next := export(selected)
		if nextSize := len(encoder.EncodeAll(next, nil)); nextSize <= budget {
			raw, size = next, nextSize
		} else {
			selected[decision.index] = nil
		}
	}
	return raw
}

func compareSeedCompression(t *testing.T, raw []byte) ([]byte, []byte, float64, float64) {
	t.Helper()
	var compressed bytes.Buffer
	gzipEncoder, err := gzip.NewWriterLevel(&compressed, gzip.BestCompression)
	require.NoError(t, err)
	_, err = gzipEncoder.Write(raw)
	require.NoError(t, err)
	require.NoError(t, gzipEncoder.Close())
	gzipData := compressed.Bytes()
	zstdEncoder, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBestCompression), zstd.WithEncoderConcurrency(1))
	require.NoError(t, err)
	defer zstdEncoder.Close()
	zstdData := zstdEncoder.EncodeAll(raw, nil)
	gzipDecode := func() ([]byte, error) {
		reader, err := gzip.NewReader(bytes.NewReader(gzipData))
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		return io.ReadAll(reader)
	}
	zstdDecode := func() ([]byte, error) {
		decoder, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1))
		if err != nil {
			return nil, err
		}
		defer decoder.Close()
		return decoder.DecodeAll(zstdData, nil)
	}
	measure := func(decode func() ([]byte, error)) float64 {
		decoded, err := decode()
		require.NoError(t, err)
		require.Equal(t, raw, decoded)
		result := testing.Benchmark(func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				if _, err := decode(); err != nil {
					b.Fatal(err)
				}
			}
		})
		return float64(result.NsPerOp()) / 1000
	}
	return gzipData, zstdData, measure(gzipDecode), measure(zstdDecode)
}
