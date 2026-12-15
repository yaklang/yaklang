package antlr4util

import (
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/log"
)

const envAntlrSLLFirst = "YAK_ANTLR_SLL_FIRST"
const envAntlrSLLFirstStats = "YAK_ANTLR_SLL_FIRST_STATS"

// SLLFirstEnabled controls whether ANTLR parsing should try SLL mode first and
// fallback to LL mode on parse cancellation.
//
// Default: enabled (for performance). Set YAK_ANTLR_SLL_FIRST=0/false/off to disable.
func SLLFirstEnabled() bool {
	sllFirstConfigOnce.Do(func() {
		raw := strings.TrimSpace(os.Getenv(envAntlrSLLFirst))
		if raw == "" {
			sllFirstEnabledCached = true
			return
		}
		switch strings.ToLower(raw) {
		case "0", "false", "no", "off", "disable", "disabled":
			sllFirstEnabledCached = false
		default:
			sllFirstEnabledCached = true
		}
	})
	return sllFirstEnabledCached
}

func SLLFirstStatsEnabled() bool {
	sllFirstStatsOnce.Do(func() {
		raw := strings.TrimSpace(os.Getenv(envAntlrSLLFirstStats))
		if raw == "" {
			sllFirstStatsEnabledCached = false
			return
		}
		switch strings.ToLower(raw) {
		case "1", "true", "yes", "y", "on", "enable", "enabled":
			sllFirstStatsEnabledCached = true
		default:
			sllFirstStatsEnabledCached = false
		}
	})
	return sllFirstStatsEnabledCached
}

type SLLFirstCounters struct {
	LLOnly            uint64
	SLLAttempts       uint64
	Fallbacks         uint64
	FallbackCancelled uint64
	FallbackError     uint64
}

// SLLFirstAttempt describes the first pass of a two-stage parse before any LL
// retry runs. Tree is the value returned by the frontend entry point.
type SLLFirstAttempt struct {
	Parser    antlr.Parser
	Tree      any
	Error     error
	Cancelled bool
}

var sllFirstAttemptObserver atomic.Pointer[func(SLLFirstAttempt)]

// SetSLLFirstAttemptObserver installs a process-wide diagnostic callback. Pass
// nil to clear it. Calls run synchronously on the parsing goroutine, so an
// observer used with concurrent parsers must support concurrent calls. The
// parser and tree are still live when the observer runs.
func SetSLLFirstAttemptObserver(observer func(SLLFirstAttempt)) {
	if observer == nil {
		sllFirstAttemptObserver.Store(nil)
		return
	}
	sllFirstAttemptObserver.Store(&observer)
}

var (
	sllFirstConfigOnce    sync.Once
	sllFirstEnabledCached bool

	sllFirstStatsOnce          sync.Once
	sllFirstStatsEnabledCached bool

	sllFirstLLOnly            uint64
	sllFirstSLLAttempts       uint64
	sllFirstFallbacks         uint64
	sllFirstFallbackCancelled uint64
	sllFirstFallbackError     uint64
)

func ResetSLLFirstCounters() {
	atomic.StoreUint64(&sllFirstLLOnly, 0)
	atomic.StoreUint64(&sllFirstSLLAttempts, 0)
	atomic.StoreUint64(&sllFirstFallbacks, 0)
	atomic.StoreUint64(&sllFirstFallbackCancelled, 0)
	atomic.StoreUint64(&sllFirstFallbackError, 0)
}

func SLLFirstCountersSnapshot() SLLFirstCounters {
	return SLLFirstCounters{
		LLOnly:            atomic.LoadUint64(&sllFirstLLOnly),
		SLLAttempts:       atomic.LoadUint64(&sllFirstSLLAttempts),
		Fallbacks:         atomic.LoadUint64(&sllFirstFallbacks),
		FallbackCancelled: atomic.LoadUint64(&sllFirstFallbackCancelled),
		FallbackError:     atomic.LoadUint64(&sllFirstFallbackError),
	}
}

// ParseASTWithSLLFirst runs a classic two-stage ANTLR parse:
//  1. Try SLL + BailErrorStrategy (fast, low alloc, no recovery)
//  2. If cancelled, retry LL + DefaultErrorStrategy (correctness + recovery)
//
// On SLL→LL fallback the lexed CommonTokenStream is reused (Seek(0) only;
// Reset is avoided because it clears tokens). This skips a second full lex
// of the source while preserving parse results.
//
// It also:
//   - Attaches the yak ErrorListener to both lexer and parser
//   - Detaches lexer tokenSource from tokens after the final parse to reduce retention
//
// setup is optional and can be used to apply per-language settings such as ANTLR caches.
//
// LL fallback is triggered for either ParseCancellationException or a listener
// error collected during the SLL pass. Retrying on listener errors keeps the
// previous behavior of returning the richer LL diagnostics/recovery result.
// A frontend may prefer LL for its grammar when YAK_ANTLR_SLL_FIRST is unset.
func ParseASTWithSLLFirst[L antlr.Lexer, P antlr.Parser, T any](
	src string,
	newLexer func(antlr.CharStream) L,
	newParser func(antlr.TokenStream) P,
	decorateTokenSource func(antlr.TokenSource) antlr.TokenSource,
	setup func(lexer L, parser P),
	entry func(parser P) T,
	preferLL ...bool,
) (T, error) {
	return parseASTWithSLLFirst(src, newLexer, newParser, decorateTokenSource, nil, setup, entry, preferLL...)
}

// ParseASTWithSLLFirstAndLexerSetup runs setupLexer once before creating or
// decorating the token stream, and setupParser for each parser attempt.
func ParseASTWithSLLFirstAndLexerSetup[L antlr.Lexer, P antlr.Parser, T any](
	src string,
	newLexer func(antlr.CharStream) L,
	newParser func(antlr.TokenStream) P,
	decorateTokenSource func(antlr.TokenSource) antlr.TokenSource,
	setupLexer func(L),
	setupParser func(P),
	entry func(P) T,
	preferLL ...bool,
) (T, error) {
	return parseASTWithSLLFirst(src, newLexer, newParser, decorateTokenSource, setupLexer, func(_ L, parser P) {
		if setupParser != nil {
			setupParser(parser)
		}
	}, entry, preferLL...)
}

func parseASTWithSLLFirst[L antlr.Lexer, P antlr.Parser, T any](
	src string,
	newLexer func(antlr.CharStream) L,
	newParser func(antlr.TokenStream) P,
	decorateTokenSource func(antlr.TokenSource) antlr.TokenSource,
	setupLexer func(L),
	setupParser func(L, P),
	entry func(P) T,
	preferLL ...bool,
) (T, error) {
	statsEnabled := SLLFirstStatsEnabled()
	diagnosticEnabled := antlrDiagnosticEnabledNow()
	shouldLogFallback := statsEnabled || diagnosticEnabled

	lexer := newLexer(antlr.NewZeroCopyInputStream(src))
	if tfSetter, ok := any(lexer).(interface{ SetTokenFactory(antlr.TokenFactory) }); ok {
		// Start near one token per six source bytes, in groups of 32. The
		// arena grows geometrically if a source is denser than estimated.
		// Bound the first allocation for comment-heavy and partial inputs.
		slabSize := min(1024, 32*(1+len(src)/192))
		tfSetter.SetTokenFactory(antlr.NewArenaTokenFactory(slabSize))
	}
	// The lexer runs once. Speculative parser diagnostics can be discarded
	// on retry, but the same token stream cannot reproduce lexer errors.
	lexErrors := NewErrorListener()
	lexer.RemoveErrorListeners()
	lexer.AddErrorListener(lexErrors)
	if setupLexer != nil {
		setupLexer(lexer)
	}
	tokenStream := antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel)
	if decorateTokenSource != nil {
		tokenStream.SetTokenSource(decorateTokenSource(lexer))
	}

	run := func(predictionMode int, errHandler antlr.ErrorStrategy, errListener *ErrorListener) (ast T, parseErr error, cancelled bool, elapsed time.Duration, parser P) {
		start := time.Now()
		defer func() {
			elapsed = time.Since(start)
		}()

		parser = newParser(tokenStream)
		if setupParser != nil {
			setupParser(lexer, parser)
		}
		if interpreter := parser.GetInterpreter(); interpreter != nil {
			interpreter.SetPredictionMode(predictionMode)
		}
		parser.RemoveErrorListeners()
		parser.AddErrorListener(errListener)
		if diagnosticEnabled {
			parser.AddErrorListener(newLoggingDiagnosticErrorListener(antlrDiagnosticExactNow(), antlrDiagnosticLimitNow()))
			if predictionMode == antlr.PredictionModeLL && antlrDiagnosticExactNow() && parser.GetInterpreter() != nil {
				parser.GetInterpreter().SetPredictionMode(antlr.PredictionModeLLExactAmbigDetection)
			}
		}
		parser.SetErrorHandler(errHandler)

		func() {
			defer func() {
				if r := recover(); r != nil {
					if _, ok := r.(*antlr.ParseCancellationException); ok {
						cancelled = true
						return
					}
					// ANTLR 4.13.1 ParseCancellationException.GetMessage() panics with
					// "implement me" (upstream bug, see antlr/antlr4#4603). When running
					// under BailErrorStrategy, such panics originate from the
					// bail-out path and should be treated as cancellation, not propagated.
					if s, ok := r.(string); ok && s == "implement me" && isBailStrategy(errHandler) {
						cancelled = true
						return
					}
					panic(r)
				}
			}()
			ast = entry(parser)
		}()

		return ast, errListener.Error(), cancelled, elapsed, parser
	}

	finish := func(parser P) {
		DetachParserATNSimulatorCaches(parser)
		DetachLexerTokenSource(lexer)
	}

	useLL := !SLLFirstEnabled() ||
		(len(preferLL) > 0 && preferLL[0] && strings.TrimSpace(os.Getenv(envAntlrSLLFirst)) == "")
	if useLL {
		if statsEnabled {
			atomic.AddUint64(&sllFirstLLOnly, 1)
		}
		ast, err, _, _, parser := run(antlr.PredictionModeLL, antlr.NewDefaultErrorStrategy(), lexErrors)
		finish(parser)
		return ast, err
	}

	if statsEnabled {
		atomic.AddUint64(&sllFirstSLLAttempts, 1)
	}
	ast, err, cancelled, sllElapsed, sllParser := run(antlr.PredictionModeSLL, NewBailErrorStrategy(), NewErrorListener())
	if observer := sllFirstAttemptObserver.Load(); observer != nil {
		(*observer)(SLLFirstAttempt{Parser: sllParser, Tree: ast, Error: err, Cancelled: cancelled})
	}
	if !cancelled && err == nil {
		finish(sllParser)
		return ast, lexErrors.Error()
	}

	if statsEnabled {
		atomic.AddUint64(&sllFirstFallbacks, 1)
	}
	if cancelled {
		if statsEnabled {
			atomic.AddUint64(&sllFirstFallbackCancelled, 1)
		}
		if shouldLogFallback {
			log.Infof("[antlr-sll-first] fallback to LL: reason=cancelled src_len=%d sll_elapsed=%s sll_err=%v", len(src), sllElapsed, err)
		}
	} else if err != nil {
		if statsEnabled {
			atomic.AddUint64(&sllFirstFallbackError, 1)
		}
		if shouldLogFallback {
			log.Infof("[antlr-sll-first] fallback to LL: reason=listener_error src_len=%d sll_elapsed=%s", len(src), sllElapsed)
		}
	}

	// Drop SLL parser caches; keep lexer + token stream for LL retry.
	DetachParserATNSimulatorCaches(sllParser)

	// Finish lexing once, then rewind. Do NOT call Reset() — it clears tokens.
	tokenStream.Fill()
	tokenStream.Seek(0)

	// An opt-in parser can use full context for the ambiguous decisions
	// and local predictions for the rest. Retry without shortcuts on the
	// first error so recovery and diagnostics always use the full ATN.
	if parser, ok := any(sllParser).(interface{ SupportsFastLL() bool }); ok && parser.SupportsFastLL() && !diagnosticEnabled {
		fastTree, fail, cancel, fastElapsed, fastParser := run(antlr.PredictionModeLL, NewBailErrorStrategy(), NewErrorListener())
		if !cancel && fail == nil {
			finish(fastParser)
			if shouldLogFallback {
				log.Infof("[antlr-sll-first] LL completed: src_len=%d ll_elapsed=%s reused_tokens=1 fast=1", len(src), fastElapsed)
			}
			return fastTree, lexErrors.Error()
		}
		DetachParserATNSimulatorCaches(fastParser)
		tokenStream.Seek(0)
	}
	ast, err, _, llElapsed, llParser := run(antlr.PredictionModeLL, antlr.NewDefaultErrorStrategy(), lexErrors)
	finish(llParser)
	if shouldLogFallback {
		log.Infof("[antlr-sll-first] LL completed: src_len=%d ll_elapsed=%s reused_tokens=1", len(src), llElapsed)
	}
	return ast, err
}

func isBailStrategy(handler antlr.ErrorStrategy) bool {
	s, ok := handler.(interface{ BailsOnSyntaxError() bool })
	return ok && s.BailsOnSyntaxError()
}
