package ssa

import (
	"os"
	"strings"
	"sync"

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
		decisionToDFA := make([]*antlr.DFA, len(a.ParserATN.DecisionToState))
		for i, state := range a.ParserATN.DecisionToState {
			decisionToDFA[i] = antlr.NewDFA(state, i)
		}
		a.ParserDfaCache = decisionToDFA
		a.ParserPredictionContextCache = antlr.NewPredictionContextCache()
	}

	if a.LexerATN != nil {
		decisionToDFA := make([]*antlr.DFA, len(a.LexerATN.DecisionToState))
		for i, state := range a.LexerATN.DecisionToState {
			decisionToDFA[i] = antlr.NewDFA(state, i)
		}
		a.LexerDfaCache = decisionToDFA
		a.LexerPredictionContextCache = antlr.NewPredictionContextCache()
	}
}

func (a *AntlrCache) Clear() {
	if a == nil {
		return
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

// createAntlrCache creates new DFA cache and prediction context cache for the given ATN
func createAntlrCache(lexer, parser []int32) *AntlrCache {
	if !WorkerAntlrCacheEnabled() {
		return nil
	}
	CreateCacheFromATN := func(serializedATN []int32) (*antlr.ATN, []*antlr.DFA, *antlr.PredictionContextCache) {
		atn := antlr.NewATNDeserializer(nil).Deserialize(serializedATN)
		decisionToDFA := make([]*antlr.DFA, len(atn.DecisionToState))
		for i, state := range atn.DecisionToState {
			decisionToDFA[i] = antlr.NewDFA(state, i)
		}
		predictionContextCache := antlr.NewPredictionContextCache()
		return atn, decisionToDFA, predictionContextCache
	}

	cache := &AntlrCache{}
	if parser != nil {
		atn, decisionToDFA, predictionContextCache := CreateCacheFromATN(parser)
		cache.ParserATN = atn
		cache.ParserDfaCache = decisionToDFA
		cache.ParserPredictionContextCache = predictionContextCache
	}

	if lexer != nil {
		atn, decisionToDFA, predictionContextCache := CreateCacheFromATN(lexer)
		cache.LexerATN = atn
		cache.LexerDfaCache = decisionToDFA
		cache.LexerPredictionContextCache = predictionContextCache
	}
	return cache
}

func (b *PreHandlerBase) CreateAntlrCache(lexer []int32, parser []int32) *AntlrCache {
	cache := createAntlrCache(lexer, parser)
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
	if cache.Empty() {
		return
	}
	parser.SetInterpreter(cache.ParserATN, cache.ParserDfaCache, cache.ParserPredictionContextCache)
	lexer.SetInterpreter(cache.LexerATN, cache.LexerDfaCache, cache.LexerPredictionContextCache)
}
