package project

import "time"

// options are the version keys and the analyzer used by one open project.
type options struct {
	analyzerVersion string
	loaderVersion   string
	analyzer        Analyzer
	sourcePath      string
	readOnly        bool
	jobTimeout      time.Duration
	force           bool
	syncFull        bool
}

// Option configures import and open. The defaults are the package version
// constants and the built-in reify analyzer.
type Option func(*options)

// WithAnalyzerVersion overrides the derived-layer cache key. Tests use it to
// simulate an analyzer upgrade; production callers normally keep the default.
func WithAnalyzerVersion(version string) Option {
	return func(o *options) { o.analyzerVersion = version }
}

// WithLoaderVersion overrides the base-layer cache key.
func WithLoaderVersion(version string) Option {
	return func(o *options) { o.loaderVersion = version }
}

// WithAnalyzer replaces the parser that materialises lazy layers.
func WithAnalyzer(analyzer Analyzer) Option {
	return func(o *options) { o.analyzer = analyzer }
}

// WithSourcePath overrides the binary path used by Reimport.
func WithSourcePath(path string) Option {
	return func(o *options) { o.sourcePath = path }
}

// WithReadOnly opens the project without a writer. Metadata queries, show, and
// job status use this path so a first screen never opens a write transaction,
// takes the WAL writer lock, or migrates a database as a side effect.
func WithReadOnly() Option {
	return func(o *options) { o.readOnly = true }
}

// WithJobTimeout bounds one background parse job. A zero value uses the
// per-mode default in DefaultJobTimeout.
func WithJobTimeout(timeout time.Duration) Option {
	return func(o *options) { o.jobTimeout = timeout }
}

// WithForce parses even when a cached artifact is valid. It is the Go-level
// equivalent of the CLI --force flag.
func WithForce() Option {
	return func(o *options) { o.force = true }
}

// WithSyncFull makes the persistent writer use synchronous=FULL. The default is
// NORMAL: a committed project survives a process crash without an fsync per
// page; FULL is for callers that need power-loss durability.
func WithSyncFull() Option {
	return func(o *options) { o.syncFull = true }
}

func newOptions(opts ...Option) options {
	cfg := options{
		analyzerVersion: AnalyzerVersion,
		loaderVersion:   LoaderVersion,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.analyzerVersion == "" {
		cfg.analyzerVersion = AnalyzerVersion
	}
	if cfg.loaderVersion == "" {
		cfg.loaderVersion = LoaderVersion
	}
	if cfg.analyzer == nil {
		cfg.analyzer = defaultAnalyzer{}
	}
	return cfg
}
