package yakit

import (
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/secvectag"
)

// SecvecAutoTagEnvName is the single environment switch that turns automatic
// secvec tagging of persisted HTTP flows on for a whole process:
//
//	YAK_SECVEC_HTTPFLOW_AUTOTAG=1 yak grpc
//
// It is intentionally opt-in: tagging appends "secvec:" tags to
// schema.HTTPFlow.Tags *before* the row is inserted, which means the stored
// HTTPFlow.Hash also contains those tags. Hash stays deterministic (identical
// traffic produces identical tags), so de-duplication is preserved, but the
// historical hashes change. Keeping the switch off by default is what protects
// the existing HTTPFlow / MITM regression suites.
const SecvecAutoTagEnvName = "YAK_SECVEC_HTTPFLOW_AUTOTAG"

var (
	secvecAutoTagEnabled  atomic.Bool
	secvecAutoTagExplicit atomic.Bool

	secvecAutoTagEnvOnce sync.Once

	secvecTaggerMu sync.RWMutex
	secvecTagger   *secvectag.Tagger
)

func secvecAutoTagEnvTruthy() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(SecvecAutoTagEnvName))) {
	case "1", "true", "yes", "on", "enable", "enabled":
		return true
	default:
		return false
	}
}

// initSecvecAutoTagFromEnv lazily honours YAK_SECVEC_HTTPFLOW_AUTOTAG on first use.
// An explicit Enable/Disable call always wins over the environment.
func initSecvecAutoTagFromEnv() {
	secvecAutoTagEnvOnce.Do(func() {
		if secvecAutoTagExplicit.Load() {
			return
		}
		if !secvecAutoTagEnvTruthy() {
			return
		}
		if err := EnableHTTPFlowSecvecAutoTag(); err != nil {
			log.Errorf("secvec auto tag: enable from %s failed: %v", SecvecAutoTagEnvName, err)
		}
	})
}

// EnableHTTPFlowSecvecAutoTag turns on automatic secvec tagging of every
// HTTPFlow persisted through this package using secvectag.DefaultConfig()
// (balanced mode: zero-alloc fast path for clean traffic, localized long-body
// scan, no role/colour tags).
func EnableHTTPFlowSecvecAutoTag() error {
	return EnableHTTPFlowSecvecAutoTagWithConfig(secvectag.DefaultConfig())
}

// EnableHTTPFlowSecvecAutoTagWithConfig turns automatic tagging on with an
// explicit configuration. The tagger is built eagerly so that model loading
// happens on the caller's goroutine instead of the first persisted flow.
func EnableHTTPFlowSecvecAutoTagWithConfig(cfg secvectag.Config) error {
	tagger, err := secvectag.NewTagger(cfg)
	if err != nil {
		return err
	}
	secvecAutoTagExplicit.Store(true)
	secvecTaggerMu.Lock()
	secvecTagger = tagger
	secvecTaggerMu.Unlock()
	secvecAutoTagEnabled.Store(true)
	log.Infof("secvec auto tag: enabled (mode=%s min_tier=%s max_req=%d max_resp=%d)",
		tagger.Config().Mode, tagger.Config().MinAttackTier, tagger.Config().MaxReqBytes, tagger.Config().MaxRespBytes)
	return nil
}

// DisableHTTPFlowSecvecAutoTag stops automatic tagging. It does not remove tags
// that were already written to the database.
func DisableHTTPFlowSecvecAutoTag() {
	secvecAutoTagExplicit.Store(true)
	secvecAutoTagEnabled.Store(false)
}

// HTTPFlowSecvecAutoTagEnabled reports whether automatic tagging is active.
func HTTPFlowSecvecAutoTagEnabled() bool {
	initSecvecAutoTagFromEnv()
	return secvecAutoTagEnabled.Load()
}

// CurrentSecvecTagger returns the tagger backing the automatic hook, if any.
func CurrentSecvecTagger() (*secvectag.Tagger, bool) {
	initSecvecAutoTagFromEnv()
	secvecTaggerMu.RLock()
	defer secvecTaggerMu.RUnlock()
	if secvecTagger == nil {
		return nil, false
	}
	return secvecTagger, true
}

// ApplySecvecTagsToHTTPFlow tags one flow in memory (no database write) using
// the shared tagger, enabling callers such as Yak scripts, MITM hooks or
// analysis jobs to obtain secvec tags on demand regardless of the global switch.
func ApplySecvecTagsToHTTPFlow(flow *schema.HTTPFlow) (secvectag.TagResult, error) {
	if flow == nil {
		return secvectag.TagResult{Skipped: true, MaxTier: "T0_Benign"}, nil
	}
	tagger, err := secvectag.DefaultTagger()
	if err != nil {
		return secvectag.TagResult{Skipped: true, MaxTier: "T0_Benign"}, err
	}
	return tagger.ApplyToHTTPFlow(flow), nil
}

// UpdateHTTPFlowTagsWithSecvec is the asynchronous-friendly alternative to the
// pre-persist hook: it tags the flow and persists only the tags column (plus the
// recomputed hash) through UpdateHTTPFlowTagsEx. It is meant for callers that
// want zero extra work inside the insert path, e.g.
//
//	go func() { _, _ = yakit.UpdateHTTPFlowTagsWithSecvec(flow) }()
func UpdateHTTPFlowTagsWithSecvec(flow *schema.HTTPFlow) (secvectag.TagResult, error) {
	return updateHTTPFlowTagsWithSecvec(nil, flow)
}

// updateHTTPFlowTagsWithSecvec is the DB-injectable variant of
// UpdateHTTPFlowTagsWithSecvec (db == nil means "use the project database via
// UpdateHTTPFlowTagsEx"), which keeps it unit testable.
func updateHTTPFlowTagsWithSecvec(db *gorm.DB, flow *schema.HTTPFlow) (secvectag.TagResult, error) {
	res := secvectag.TagResult{MaxTier: "T0_Benign", Skipped: true}
	if flow == nil {
		return res, nil
	}
	tagger, ok := CurrentSecvecTagger()
	if !ok {
		shared, err := secvectag.DefaultTagger()
		if err != nil {
			return res, err
		}
		tagger = shared
	}
	res = tagger.TagHTTPFlow(flow)
	if len(res.Tags) == 0 {
		return res, nil
	}
	flow.AddTag(res.Tags...)
	if db != nil {
		return res, UpdateHTTPFlowTags(db, flow)
	}
	return res, UpdateHTTPFlowTagsEx(flow)
}

// applySecvecAutoTagsBeforePersist is the persistence hook invoked by the
// HTTPFlow write path (insert / save / create-or-update). It is a no-op unless
// automatic tagging has been explicitly enabled, and it never panics into the
// persistence path.
func applySecvecAutoTagsBeforePersist(flow *schema.HTTPFlow) {
	if flow == nil || !HTTPFlowSecvecAutoTagEnabled() {
		return
	}
	tagger, ok := CurrentSecvecTagger()
	if !ok || tagger == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			log.Errorf("secvec auto tag: panic recovered (fail-open): %v", r)
		}
	}()
	res := tagger.ApplyToHTTPFlow(flow)
	if res.IsAttack {
		log.Debugf("secvec auto tag: url=%s tier=%s label=%s cwe=%s tags=%v",
			flow.Url, res.MaxTier, res.PrimaryLabel, res.PrimaryCWE, res.Tags)
	}
}
