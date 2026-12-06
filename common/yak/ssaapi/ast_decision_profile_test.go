//go:build !irify_exclude

package ssaapi_test

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

var astDecisionLanguages = []ssaconfig.Language{
	ssaconfig.RUST, ssaconfig.KOTLIN, ssaconfig.CSHARP, ssaconfig.C, ssaconfig.CPP, ssaconfig.GO, ssaconfig.SCALA,
	ssaconfig.PHP, ssaconfig.JAVA, ssaconfig.PYTHON, ssaconfig.LUA,
}

type astDecisionReport struct {
	BenchRoot   string                               `json:"bench_root"`
	SampleLimit int                                  `json:"sample_limit"`
	GoVersion   string                               `json:"go"`
	GOOS        string                               `json:"os"`
	GOARCH      string                               `json:"arch"`
	GOMAXPROCS  int                                  `json:"gomaxprocs"`
	Languages   map[string]astDecisionLanguageReport `json:"languages"`
}

type astDecisionLanguageReport struct {
	Corpus                 string                        `json:"corpus"`
	SHA256                 string                        `json:"sha256"`
	Mode                   string                        `json:"mode"`
	Files                  []astDecisionFile             `json:"files"`
	ParseErrors            int                           `json:"parse_errors"`
	LLOnlyFiles            uint64                        `json:"ll_only_files"`
	SLLAttempts            uint64                        `json:"sll_attempts"`
	PureSLLSuccesses       int                           `json:"pure_sll_successes"`
	SLLSuccessesWithLLMode int                           `json:"sll_successes_with_ll_mode"`
	Fallbacks              uint64                        `json:"fallbacks"`
	FallbackCancelled      uint64                        `json:"fallback_cancelled"`
	FallbackError          uint64                        `json:"fallback_error"`
	FallbackRate           float64                       `json:"fallback_rate"`
	TreesCompared          int                           `json:"trees_compared"`
	TreeMismatches         int                           `json:"tree_mismatches"`
	Decisions              int                           `json:"decisions"`
	Totals                 antlr.DecisionProfileCounters `json:"totals"`
	TopDecisions           []antlr.DecisionProfileStat   `json:"top_decisions"`
}

type astDecisionTree struct {
	TreeSHA256 string `json:"tree_sha256,omitempty"`
	ParseError string `json:"parse_error,omitempty"`
}

type astDecisionFile struct {
	Path string `json:"path"`
	astDecisionTree
	SLL    *astDecisionSLL  `json:"sll,omitempty"`
	LLOnly *astDecisionTree `json:"ll_only,omitempty"`
}

type astDecisionSLL struct {
	TreeSHA256        string `json:"tree_sha256,omitempty"`
	Error             string `json:"error,omitempty"`
	FallbackReason    string `json:"fallback_reason,omitempty"`
	Cancellation      string `json:"cancellation,omitempty"`
	LLModeInvocations uint64 `json:"ll_mode_invocations"`
	FullContextCalls  uint64 `json:"full_context_calls"`
	TreeMatchesLL     *bool  `json:"tree_matches_ll,omitempty"`
}

type astDecisionReference struct {
	SHA256 string            `json:"sha256"`
	Files  []astDecisionFile `json:"files"`
}

// TestFrontendParseASTDecisionProfile runs the production frontend on the corpus
// report's sample. Run it in isolation with YAK_AST_DECISION_PROFILE set. Set
// YAK_AST_DECISION_PROFILE_OUTPUT to write JSON to a file instead of the test log.
func TestFrontendParseASTDecisionProfile(t *testing.T) {
	if os.Getenv("YAK_AST_DECISION_PROFILE") == "" {
		t.Skip("set YAK_AST_DECISION_PROFILE to enable decision profiling")
	}
	root := os.Getenv("YAK_AST_BENCH_ROOT")
	require.NotEmpty(t, root, "set YAK_AST_BENCH_ROOT to the benchmarks directory")
	t.Setenv("YAK_ANTLR_DIAGNOSTIC", "0")
	languages := astDecisionLanguages
	if filter := strings.Fields(os.Getenv("YAK_AST_DECISION_LANGUAGES")); len(filter) > 0 {
		languages = nil
		for _, language := range astDecisionLanguages {
			if slices.Contains(filter, language.String()) {
				languages = append(languages, language)
			}
		}
		require.Len(t, languages, len(filter), "unknown or repeated language in YAK_AST_DECISION_LANGUAGES")
	}

	// SLLFirstEnabled caches its environment setting per process.
	const referenceEnv = "YAK_AST_DECISION_PROFILE_LL_REFERENCE"
	if path := os.Getenv(referenceEnv); path != "" {
		require.False(t, antlr4util.SLLFirstEnabled())
		reference := make(map[string]astDecisionReference)
		for _, language := range languages {
			fixture := astDecisionFixture(t, language)
			sample := readASTCorpusSample(t, root, fixture)
			parse, _ := warmASTDecisionParser(t, fixture)
			files := make([]astDecisionFile, len(sample.sources))
			for i, source := range sample.sources {
				tree, err := parse(source)
				files[i] = astDecisionFile{Path: sample.paths[i], astDecisionTree: astDecisionTreeResult(tree, err)}
			}
			reference[language.String()] = astDecisionReference{SHA256: hex.EncodeToString(sample.digest[:]), Files: files}
		}
		writeASTDecisionJSON(t, path, reference)
		return
	}

	referencePath := filepath.Join(t.TempDir(), "ll-reference.json")
	executable, err := os.Executable()
	require.NoError(t, err)
	cmd := exec.Command(executable, "-test.run=^TestFrontendParseASTDecisionProfile$")
	cmd.Env = append(os.Environ(), referenceEnv+"="+referencePath, "YAK_ANTLR_SLL_FIRST=0", "YAK_ANTLR_SLL_FIRST_STATS=0")
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "collect LL-only references:\n%s", output)
	data, err := os.ReadFile(referencePath)
	require.NoError(t, err)
	var references map[string]astDecisionReference
	require.NoError(t, json.Unmarshal(data, &references))

	t.Setenv("YAK_ANTLR_SLL_FIRST_STATS", "1")
	require.True(t, antlr4util.SLLFirstStatsEnabled(), "run the diagnostic in isolation")
	report := astDecisionReport{
		BenchRoot: root, SampleLimit: astCorpusSampleSize, GoVersion: runtime.Version(),
		GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, GOMAXPROCS: runtime.GOMAXPROCS(0),
		Languages: make(map[string]astDecisionLanguageReport),
	}
	for _, language := range languages {
		t.Run(language.String(), func(t *testing.T) {
			fixture := astDecisionFixture(t, language)
			sample := readASTCorpusSample(t, root, fixture)
			reference := references[language.String()]
			t.Setenv("YAK_ANTLR_SLL_FIRST", "1")
			profile := profileASTDecisionSample(t, fixture, sample)
			require.Equal(t, profile.SHA256, reference.SHA256, "LL and SLL corpus digests differ")
			require.Len(t, reference.Files, len(profile.Files))
			for i := range profile.Files {
				file := &profile.Files[i]
				require.Equal(t, file.Path, reference.Files[i].Path)
				ll := reference.Files[i].astDecisionTree
				file.LLOnly = &ll
				if file.SLL.FallbackReason == "" && file.SLL.TreeSHA256 != "" && ll.TreeSHA256 != "" {
					match := file.SLL.TreeSHA256 == ll.TreeSHA256
					file.SLL.TreeMatchesLL = &match
				}
				if file.TreeSHA256 != "" && ll.TreeSHA256 != "" {
					profile.TreesCompared++
					if file.TreeSHA256 != ll.TreeSHA256 {
						profile.TreeMismatches++
					}
				}
				require.Equal(t, ll.ParseError, file.ParseError, "%s", file.Path)
			}
			report.Languages[language.String()] = profile
		})
	}
	if !t.Failed() {
		writeASTDecisionJSON(t, os.Getenv("YAK_AST_DECISION_PROFILE_OUTPUT"), report)
	}
	for _, language := range languages {
		for _, file := range report.Languages[language.String()].Files {
			if file.TreeSHA256 != file.LLOnly.TreeSHA256 {
				t.Errorf("%s/%s differs from full LL", language, file.Path)
			}
		}
	}
}

func astDecisionFixture(t *testing.T, language ssaconfig.Language) astParseFixture {
	t.Helper()
	for _, fixture := range astParseFixtures {
		if fixture.language == language {
			return fixture
		}
	}
	t.Fatalf("no AST fixture for %s", language)
	return astParseFixture{}
}

func warmASTDecisionParser(t *testing.T, fixture astParseFixture) (func(string) (any, error), []string) {
	t.Helper()
	builder := astParseBuilder(t, fixture.language)
	cache := builder.GetAntlrCache()
	parse := func(source string) (any, error) { return builder.ParseAST(source, cache) }
	warm, err := parse(fixture.source)
	require.NoError(t, err)
	tree, ok := warm.(interface{ GetParser() antlr.Parser })
	require.True(t, ok, "expected ANTLR tree, got %T", warm)
	return parse, tree.GetParser().GetRuleNames()
}

func profileASTDecisionSample(t *testing.T, fixture astParseFixture, sample astCorpusSample) astDecisionLanguageReport {
	t.Helper()
	parse, ruleNames := warmASTDecisionParser(t, fixture)
	result := astDecisionLanguageReport{Corpus: sample.corpus, SHA256: hex.EncodeToString(sample.digest[:]), Mode: "sll_first"}
	result.Files = make([]astDecisionFile, 0, len(sample.paths))
	antlr4util.ResetSLLFirstCounters()
	antlr.ResetDecisionProfile()
	antlr.SetDecisionProfileEnabled(true)
	defer antlr.SetDecisionProfileEnabled(false)
	defer antlr.ResetDecisionProfile()

	var attempt antlr4util.SLLFirstAttempt
	var attemptStats, previous astDecisionSLL
	antlr4util.SetSLLFirstAttemptObserver(func(event antlr4util.SLLFirstAttempt) {
		attempt = event
		attemptStats = astDecisionStageTotals()
		if event.Cancelled {
			token := event.Parser.GetCurrentToken()
			attemptStats.Cancellation = fmt.Sprintf("parse cancelled at line %d:%d near %q", token.GetLine(), token.GetColumn(), token.GetText())
		}
	})
	defer antlr4util.SetSLLFirstAttemptObserver(nil)
	for i, source := range sample.sources {
		attempt = antlr4util.SLLFirstAttempt{}
		tree, err := parse(source)
		file := astDecisionFile{Path: sample.paths[i], astDecisionTree: astDecisionTreeResult(tree, err)}
		if file.ParseError != "" || file.TreeSHA256 == "" {
			result.ParseErrors++
		}
		require.NotNil(t, attempt.Parser, "missing SLL attempt for %s", file.Path)
		stage := attemptStats
		stage.LLModeInvocations -= previous.LLModeInvocations
		stage.FullContextCalls -= previous.FullContextCalls
		if attempt.Error != nil {
			stage.Error = attempt.Error.Error()
		}
		switch {
		case attempt.Cancelled:
			stage.FallbackReason = "cancelled"
		case attempt.Error != nil:
			stage.FallbackReason = "listener_error"
			stage.TreeSHA256 = astDecisionTreeDigest(attempt.Tree)
		default:
			stage.TreeSHA256 = file.TreeSHA256
			if stage.TreeSHA256 == "" {
				stage.TreeSHA256 = astDecisionTreeDigest(attempt.Tree)
			}
			if file.ParseError == "" && file.TreeSHA256 != "" {
				if stage.LLModeInvocations == 0 {
					result.PureSLLSuccesses++
				} else {
					result.SLLSuccessesWithLLMode++
				}
			}
		}
		previous = attemptStats
		if stage.FallbackReason != "" {
			previous = astDecisionStageTotals()
		}
		file.SLL = &stage
		result.Files = append(result.Files, file)
	}
	counters := antlr4util.SLLFirstCountersSnapshot()
	result.LLOnlyFiles, result.SLLAttempts, result.Fallbacks = counters.LLOnly, counters.SLLAttempts, counters.Fallbacks
	result.FallbackCancelled, result.FallbackError = counters.FallbackCancelled, counters.FallbackError
	require.Equal(t, uint64(len(result.Files)), counters.SLLAttempts)
	result.FallbackRate = float64(counters.Fallbacks) / float64(counters.SLLAttempts)

	stats := antlr.SnapshotDecisionProfile()
	for i := range stats {
		stat := &stats[i]
		require.GreaterOrEqual(t, stat.RuleIndex, 0)
		require.Less(t, stat.RuleIndex, len(ruleNames))
		stat.RuleName = ruleNames[stat.RuleIndex]
		result.Totals.Add(stat.DecisionProfileCounters)
	}
	require.NotEmpty(t, stats, "no adaptive predictions recorded for %s", fixture.language)
	slices.SortFunc(stats, func(a, b antlr.DecisionProfileStat) int {
		if byTime := cmp.Compare(b.WallNanos, a.WallNanos); byTime != 0 {
			return byTime
		}
		return cmp.Compare(a.Decision, b.Decision)
	})
	result.Decisions = len(stats)
	result.TopDecisions = stats[:min(15, len(stats))]
	return result
}

func astDecisionStageTotals() (totals astDecisionSLL) {
	for _, stat := range antlr.SnapshotDecisionProfile() {
		totals.LLModeInvocations += stat.LLModeInvocations
		totals.FullContextCalls += stat.FullContextCalls
	}
	return totals
}

func astDecisionTreeResult(node any, parseErr error) astDecisionTree {
	result := astDecisionTree{TreeSHA256: astDecisionTreeDigest(node)}
	if parseErr != nil {
		result.ParseError = parseErr.Error()
	}
	return result
}

// Include concrete context types to distinguish labeled alternatives and use
// token details so identical rule-name strings alone cannot pass the comparison.
func astDecisionTreeDigest(node any) string {
	tree, ok := node.(antlr.ParseTree)
	if !ok || utils.IsNil(tree) {
		return ""
	}
	digest := sha256.New()
	var walk func(antlr.Tree)
	walk = func(node antlr.Tree) {
		fmt.Fprintf(digest, "%T %d ", node, node.GetChildCount())
		switch n := node.(type) {
		case antlr.ParserRuleContext:
			interval := n.GetSourceInterval()
			fmt.Fprintf(digest, "%d %d\n", interval.Start, interval.Stop)
		case antlr.TerminalNode:
			token := n.GetSymbol()
			fmt.Fprintf(digest, "%d %d %q\n", token.GetTokenIndex(), token.GetTokenType(), token.GetText())
		}
		for _, child := range node.GetChildren() {
			walk(child)
		}
	}
	walk(tree)
	return hex.EncodeToString(digest.Sum(nil))
}

func writeASTDecisionJSON(t *testing.T, path string, report any) {
	t.Helper()
	data, err := json.MarshalIndent(report, "", "  ")
	require.NoError(t, err)
	if path == "" {
		t.Logf("\n%s", data)
		return
	}
	require.NoError(t, os.WriteFile(path, append(data, '\n'), 0o644))
	t.Logf("wrote decision profile report to %s", path)
}
