package ssa

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"unsafe"

	"github.com/yaklang/antlr/v4"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type PreHandlerAnalyzer interface {
	// WrapWithPreprocessedFS gives the compile the filesystem it reads. The bool
	// is the caller's decision to allow archive expansion at all; a frontend
	// without archives ignores it.
	WrapWithPreprocessedFS(fi.FileSystem, bool) fi.FileSystem

	InitHandler(builder *FunctionBuilder)
	FilterPreHandlerFile(string) bool

	FilterParseAST(string) bool
	ParseAST(string, *AntlrCache) (FrontAST, error)
	GetAntlrCache() *AntlrCache

	PreHandlerProject(fi.FileSystem, FrontAST, *FunctionBuilder, *memedit.MemEditor) error
	PreHandlerFile(FrontAST, *memedit.MemEditor, *FunctionBuilder)

	AfterPreHandlerProject(builder *FunctionBuilder)

	UsesDeferredFileBuild() bool

	Clearup()
}

// ParseSourceFile supplies the path to languages that use different
// grammars for scripts and compilation units. Builders remain stateless
// across concurrent parses. An anonymous buffer uses the default grammar.
func ParseSourceFile(lang PreHandlerAnalyzer, path, src string, cache *AntlrCache) (FrontAST, error) {
	if parser, ok := lang.(interface {
		ParseFileAST(string, string, *AntlrCache) (FrontAST, error)
	}); ok && path != "" {
		return parser.ParseFileAST(path, src, cache)
	}
	return lang.ParseAST(src, cache)
}

type FrontAST interface {
}

type AntlrCache struct {
	LexerATN                    *antlr.ATN
	LexerDfaCache               []*antlr.DFA
	LexerPredictionContextCache *antlr.PredictionContextCache

	ParserATN                    *antlr.ATN
	ParserDfaCache               []*antlr.DFA
	ParserPredictionContextCache *antlr.PredictionContextCache
}

const envAntlrWorkerCache = "YAK_ANTLR_WORKER_CACHE"

var (
	antlrWorkerCacheOnce   sync.Once
	antlrWorkerCacheCached bool
)

func WorkerAntlrCacheEnabled() bool {
	antlrWorkerCacheOnce.Do(func() {
		raw := strings.TrimSpace(os.Getenv(envAntlrWorkerCache))
		if raw == "" {
			antlrWorkerCacheCached = true
			return
		}
		switch strings.ToLower(raw) {
		case "0", "false", "no", "off", "disable", "disabled":
			antlrWorkerCacheCached = false
		default:
			antlrWorkerCacheCached = true
		}
	})
	return antlrWorkerCacheCached
}

func (a *AntlrCache) ResetRuntimeCaches() {
	if a == nil || a.Empty() {
		return
	}

	if a.ParserATN != nil {
		if a.ParserPredictionContextCache != nil {
			a.ParserPredictionContextCache.Clear()
		}
		decisionToDFA := make([]*antlr.DFA, len(a.ParserATN.DecisionToState))
		for i, state := range a.ParserATN.DecisionToState {
			decisionToDFA[i] = antlr.NewDFA(state, i)
		}
		a.ParserDfaCache = decisionToDFA
		a.ParserPredictionContextCache = antlr.NewPredictionContextCache()
	}

	if a.LexerATN != nil {
		if a.LexerPredictionContextCache != nil {
			a.LexerPredictionContextCache.Clear()
		}
		decisionToDFA := make([]*antlr.DFA, len(a.LexerATN.DecisionToState))
		for i, state := range a.LexerATN.DecisionToState {
			decisionToDFA[i] = antlr.NewDFA(state, i)
		}
		a.LexerDfaCache = decisionToDFA
		a.LexerPredictionContextCache = antlr.NewPredictionContextCache()
	}
}

// ApproxBytes estimates the runtime tables owned by this cache. The ATNs are
// shared across workers and are excluded.
func (a *AntlrCache) ApproxBytes() int64 {
	if a == nil {
		return 0
	}
	bytes := int64(cap(a.ParserDfaCache)+cap(a.LexerDfaCache)) * int64(unsafe.Sizeof((*antlr.DFA)(nil)))
	for _, dfa := range a.ParserDfaCache {
		bytes += dfa.ApproxBytes()
	}
	for _, dfa := range a.LexerDfaCache {
		bytes += dfa.ApproxBytes()
	}
	return bytes + a.ParserPredictionContextCache.ApproxBytes() + a.LexerPredictionContextCache.ApproxBytes()
}

// TrimOversizedCaches evicts the largest runtime tables first on an idle
// cache. It preserves lexer tables while parser evictions can meet the budget.
func (a *AntlrCache) TrimOversizedCaches(maxBytes int64) {
	bytes := a.ApproxBytes()
	if a == nil || bytes <= maxBytes {
		return
	}

	trim := func(dfas []*antlr.DFA, contexts *antlr.PredictionContextCache) {
		type table struct {
			dfa   *antlr.DFA
			bytes int64
		}
		tables := make([]table, 0, len(dfas)+1)
		tables = append(tables, table{bytes: contexts.ApproxBytes()})
		for _, dfa := range dfas {
			if dfa != nil && dfa.Len() > 0 {
				tables = append(tables, table{dfa: dfa, bytes: dfa.ApproxBytes()})
			}
		}
		slices.SortFunc(tables, func(a, b table) int {
			if a.bytes > b.bytes {
				return -1
			}
			if a.bytes < b.bytes {
				return 1
			}
			return 0
		})
		for _, entry := range tables {
			if bytes <= maxBytes {
				return
			}
			if entry.dfa != nil {
				entry.dfa.Clear()
				bytes -= entry.bytes - entry.dfa.ApproxBytes()
			} else if contexts != nil {
				contexts.Clear()
				bytes -= entry.bytes - contexts.ApproxBytes()
			}
		}
	}
	trim(a.ParserDfaCache, a.ParserPredictionContextCache)
	if bytes > maxBytes {
		trim(a.LexerDfaCache, a.LexerPredictionContextCache)
	}
}

func (a *AntlrCache) Clear() {
	if a == nil {
		return
	}
	if a.LexerPredictionContextCache != nil {
		a.LexerPredictionContextCache.Clear()
	}
	if a.ParserPredictionContextCache != nil {
		a.ParserPredictionContextCache.Clear()
	}
	a.LexerDfaCache = nil
	a.LexerPredictionContextCache = nil
	a.ParserDfaCache = nil
	a.ParserPredictionContextCache = nil
}

type CreateBuilder func() Builder

type Builder interface {
	// create a new builder
	BuildFromAST(FrontAST, *FunctionBuilder) error
	FilterFile(string) bool
	GetLanguage() ssaconfig.Language
	// GetRuleLanguages names the languages whose SyntaxFlow rules also apply to
	// programs this frontend compiles. A frontend that is a superset of another
	// language declares it: C++ returns C, so a C++ project runs the C rule set
	// as well. nil means only GetLanguage's rules run.
	GetRuleLanguages() []ssaconfig.Language
	PreHandlerAnalyzer
	UnitPartitioner
}

type initHanlderFunc func(*FunctionBuilder)

type PreHandlerBase struct {
	InitHandlerOnce       sync.Once
	initHandlerFunc       []initHanlderFunc
	beforeInitHandlerFunc []initHanlderFunc
	languageConfigOpts    []LanguageConfigOpt

	// antlr cache
	antlrMutex sync.RWMutex
	Caches     []*AntlrCache
	// antlrBuild bool

}

func (d *PreHandlerBase) AfterPreHandlerProject(builder *FunctionBuilder) {
	d.InitHandler(builder)
}

func (*PreHandlerBase) UsesDeferredFileBuild() bool {
	return false
}

// GetRuleLanguages defaults to no extra language: a frontend runs only the
// rules written for the language its GetLanguage reports.
func (*PreHandlerBase) GetRuleLanguages() []ssaconfig.Language {
	return nil
}

// PartitionCompileUnits is the default directory-based partition. Language
// builders override this when they have a stronger translation-unit notion
// (e.g. Java package, Go module). The Language field is filled by the engine
// (ssaapi) after partitioning, so implementations need not set it.
func (d *PreHandlerBase) PartitionCompileUnits(fs fi.FileSystem, files []string) []*CompileUnit {
	return defaultPartitionCompileUnits(ssaconfig.Yak, fs, files)
}

// CompileUnitDependencies defaults to no edges: the engine then falls back to a
// deterministic directory order. Languages with explicit imports override this.
func (*PreHandlerBase) CompileUnitDependencies(fs fi.FileSystem, units []*CompileUnit) []UnitRef {
	return nil
}

// CompileUnitDependencyGraphComplete defaults to false: frontends without a
// complete static import graph must not have compilation pruned to entry
// reachability. Languages with import scanners override this to true.
func (*PreHandlerBase) CompileUnitDependencyGraphComplete() bool {
	return false
}

func NewPreHandlerBase(fs ...initHanlderFunc) *PreHandlerBase {
	builder := &PreHandlerBase{
		InitHandlerOnce: sync.Once{},
		initHandlerFunc: fs,
	}

	return builder
}

func (d *PreHandlerBase) WithLanguageConfigOpts(opts ...LanguageConfigOpt) *PreHandlerBase {
	d.languageConfigOpts = opts
	return d
}

func (d *PreHandlerBase) WithPreInitHandler(fs ...initHanlderFunc) *PreHandlerBase {
	d.beforeInitHandlerFunc = fs
	return d
}

var ProjectConfigVariable = "__projectConfig__"

func (d *PreHandlerBase) InitHandler(b *FunctionBuilder) {
	d.InitHandlerOnce.Do(func() {
		// build the global dependency scope
		b.SetEmptyRange()
		b.SetLanguageConfig(d.languageConfigOpts...)
		beforeInit := d.beforeInitHandlerFunc
		d.beforeInitHandlerFunc = nil
		for _, handlerFunc := range beforeInit {
			handlerFunc(b)
		}
		variable := b.CreateVariable("__dependency__")
		container := b.EmitEmptyContainer()
		b.AssignVariable(variable, container)

		configVariable := b.CreateVariable(ProjectConfigVariable)
		configContainer := b.EmitEmptyContainer()
		b.AssignVariable(configVariable, configContainer)
		// run the init handler functions
		init := d.initHandlerFunc
		d.initHandlerFunc = nil
		for _, f := range init {
			f(b)
		}
	})
}

func (d *PreHandlerBase) PreHandlerFile(ast FrontAST, editor *memedit.MemEditor, builder *FunctionBuilder) {
}

func (d *PreHandlerBase) FilterPreHandlerFile(string) bool {
	return false
}

func (d *PreHandlerBase) PreHandlerProject(fi.FileSystem, FrontAST, *FunctionBuilder, *memedit.MemEditor) error {
	return nil
}

func (d *PreHandlerBase) Clearup() {
	d.antlrMutex.Lock()
	for _, cache := range d.Caches {
		if cache != nil {
			cache.Clear()
		}
	}
	d.Caches = nil
	d.antlrMutex.Unlock()
}

func (a *AntlrCache) Empty() bool {
	return a == nil || (a.LexerATN == nil && a.ParserATN == nil)
}

type serializedATNKey struct {
	ptr    *int32
	length int
}

var deserializedATNCache sync.Map // serializedATNKey -> func() *antlr.ATN

// DeserializeCachedATN returns a shared immutable *antlr.ATN for a generated
// grammar's static serializedATN slice, avoiding redundant deserialization per worker.
func DeserializeCachedATN(serializedATN []int32) *antlr.ATN {
	if len(serializedATN) == 0 {
		return antlr.NewATNDeserializer(nil).Deserialize(serializedATN)
	}
	key := serializedATNKey{ptr: &serializedATN[0], length: len(serializedATN)}
	if cached, ok := deserializedATNCache.Load(key); ok {
		return cached.(func() *antlr.ATN)()
	}
	load := sync.OnceValue(func() *antlr.ATN {
		return antlr.NewATNDeserializer(nil).Deserialize(serializedATN)
	})
	actual, _ := deserializedATNCache.LoadOrStore(key, load)
	return actual.(func() *antlr.ATN)()
}

// NewAntlrCacheFromSerialized builds an AntlrCache backed by shared immutable ATNs.
func NewAntlrCacheFromSerialized(lexer, parser []int32) *AntlrCache {
	if !WorkerAntlrCacheEnabled() {
		return nil
	}
	var lexerATN, parserATN *antlr.ATN
	if lexer != nil {
		lexerATN = DeserializeCachedATN(lexer)
	}
	if parser != nil {
		parserATN = DeserializeCachedATN(parser)
	}
	return NewAntlrCacheFromATN(lexerATN, parserATN)
}

// NewAntlrCacheFromATN gives a worker independent DFA and prediction-context
// caches while sharing the grammar's initialized lexer and parser ATNs.
func NewAntlrCacheFromATN(lexer, parser *antlr.ATN) *AntlrCache {
	if !WorkerAntlrCacheEnabled() {
		return nil
	}
	newRuntimeCaches := func(atn *antlr.ATN) ([]*antlr.DFA, *antlr.PredictionContextCache) {
		if atn == nil {
			return nil, nil
		}
		decisionToDFA := make([]*antlr.DFA, len(atn.DecisionToState))
		for i, state := range atn.DecisionToState {
			decisionToDFA[i] = antlr.NewDFA(state, i)
		}
		return decisionToDFA, antlr.NewPredictionContextCache()
	}
	cache := &AntlrCache{LexerATN: lexer, ParserATN: parser}
	cache.ParserDfaCache, cache.ParserPredictionContextCache = newRuntimeCaches(parser)
	cache.LexerDfaCache, cache.LexerPredictionContextCache = newRuntimeCaches(lexer)
	return cache
}

const (
	includeAntlrCacheCheckUses  = 32
	includeAntlrCacheCheckBytes = 4 * 1024 * 1024
	includeAntlrCacheMaxBytes   = 16 * 1024 * 1024
)

type includeAntlrPoolKey struct {
	lang        ssaconfig.Language
	builderType reflect.Type
}

type pooledIncludeAntlrCache struct {
	cache *AntlrCache
	uses  int
	bytes int
}

// BorrowIncludeAntlrCache returns a warm per-Program AntlrCache for builder and
// a release callback to return it to the pool. Scoped to Program.AnalysisCache
// so caches are reclaimed when the Program is garbage collected.
func (p *Program) BorrowIncludeAntlrCache(builder PreHandlerAnalyzer) (*AntlrCache, func()) {
	return p.BorrowIncludeAntlrCacheForSource(builder, 0)
}

// BorrowIncludeAntlrCacheForSource returns a warm per-Program AntlrCache for
// builder and checks its runtime tables periodically to bound memory usage.
func (p *Program) BorrowIncludeAntlrCacheForSource(builder PreHandlerAnalyzer, sourceBytes int) (*AntlrCache, func()) {
	if builder == nil || !WorkerAntlrCacheEnabled() {
		return nil, func() {}
	}
	if p == nil {
		return builder.GetAntlrCache(), func() {}
	}
	var lang ssaconfig.Language
	if typed, ok := builder.(interface{ GetLanguage() ssaconfig.Language }); ok {
		lang = typed.GetLanguage()
	}
	key := includeAntlrPoolKey{
		lang:        lang,
		builderType: reflect.TypeOf(builder),
	}
	rawPool, _ := p.AnalysisCache.LoadOrStore(key, &sync.Pool{})
	pool := rawPool.(*sync.Pool)

	var pooled *pooledIncludeAntlrCache
	if v := pool.Get(); v != nil {
		if existing, ok := v.(*pooledIncludeAntlrCache); ok && existing != nil && !existing.cache.Empty() {
			pooled = existing
		}
	}
	if pooled == nil {
		cache := builder.GetAntlrCache()
		if cache.Empty() {
			return nil, func() {}
		}
		pooled = &pooledIncludeAntlrCache{cache: cache}
	}
	return pooled.cache, func() {
		pooled.uses++
		if sourceBytes > 0 {
			pooled.bytes += sourceBytes
		}
		if pooled.uses >= includeAntlrCacheCheckUses || pooled.bytes >= includeAntlrCacheCheckBytes {
			pooled.cache.TrimOversizedCaches(includeAntlrCacheMaxBytes)
			pooled.uses = 0
			pooled.bytes = 0
		}
		pool.Put(pooled)
	}
}

func (b *PreHandlerBase) CreateAntlrCache(lexer []int32, parser []int32) *AntlrCache {
	cache := NewAntlrCacheFromSerialized(lexer, parser)
	if cache.Empty() {
		return nil
	}
	return cache
}

type LexerOrParser interface {
	SetInterpreter(*antlr.ATN, []*antlr.DFA, *antlr.PredictionContextCache)
}

// ParserSetAntlrCache sets up ANTLR cache for the parser to improve performance
// If builder has existing cache, use it; otherwise create new cache and store in builder if available
func ParserSetAntlrCache(parser, lexer LexerOrParser, cache *AntlrCache) {
	cache.BindParser(parser)
	LexerSetAntlrCache(lexer, cache)
}

// BindParser installs the parser's runtime cache when a parser ATN is available.
func (a *AntlrCache) BindParser(parser LexerOrParser) {
	if a != nil && a.ParserATN != nil {
		parser.SetInterpreter(a.ParserATN, a.ParserDfaCache, a.ParserPredictionContextCache)
	}
}

// LexerSetAntlrCache installs the lexer cache before the first token is read.
func LexerSetAntlrCache(lexer LexerOrParser, cache *AntlrCache) {
	if cache != nil && cache.LexerATN != nil {
		lexer.SetInterpreter(cache.LexerATN, cache.LexerDfaCache, cache.LexerPredictionContextCache)
	}
}
