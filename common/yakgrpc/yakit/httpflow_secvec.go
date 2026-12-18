package yakit

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/yaklang/gorm"
	"github.com/yaklang/secvec"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/secvectag"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// SecvecAutoTagEnvName is the process-level compatibility switch that turns
// automatic secvec tagging of persisted HTTP flows on for a whole process:
//
//	YAK_SECVEC_HTTPFLOW_AUTOTAG=1 yak grpc
//
// The primary control is gRPC GlobalNetworkConfig.SecvecAutoTagConfig, which is
// persisted and applied through ConfigureNetWork. This env switch remains for
// deployments that only set environment variables.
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

// DefaultSecvecAutoTagProtoConfig returns the gRPC representation of
// secvectag.DefaultConfig() for the fields exposed by GlobalNetworkConfig.
// Non-exposed tuning knobs (long-document scan, edge guard, caps, ...) always
// come from secvectag.DefaultConfig() when the tagger is built.
func DefaultSecvecAutoTagProtoConfig() *ypb.SecvecAutoTagConfig {
	return &ypb.SecvecAutoTagConfig{
		Enabled:          false,
		Mode:             secvectag.ModeBalanced.String(),
		MinAttackTier:    secvec.TierReview,
		IncludeColorTags: false,
	}
}

// NormalizeSecvecAutoTagProtoConfig validates a gRPC auto-tag config and
// returns a normalized copy. A nil config maps to the disabled defaults, so
// older persisted configs keep the feature off after an upgrade.
func NormalizeSecvecAutoTagProtoConfig(cfg *ypb.SecvecAutoTagConfig) (*ypb.SecvecAutoTagConfig, error) {
	if cfg == nil {
		return DefaultSecvecAutoTagProtoConfig(), nil
	}

	mode := strings.ToLower(strings.TrimSpace(cfg.GetMode()))
	if mode == "" {
		mode = secvectag.ModeBalanced.String()
	}
	switch mode {
	case secvectag.ModeFast.String(), secvectag.ModeBalanced.String(), secvectag.ModeFull.String():
	default:
		return nil, fmt.Errorf("secvec auto tag: invalid mode %q (want fast|balanced|full)", cfg.GetMode())
	}

	minTier := strings.TrimSpace(cfg.GetMinAttackTier())
	if minTier == "" {
		minTier = secvec.TierReview
	}
	switch minTier {
	case secvec.TierBenign, secvec.TierLowNoise, secvec.TierReview, secvec.TierHigh, secvec.TierCritical:
	default:
		return nil, fmt.Errorf("secvec auto tag: invalid min attack tier %q (want T0_Benign|T1_LowNoise|T2_Review|T3_High|T4_Critical)", cfg.GetMinAttackTier())
	}

	return &ypb.SecvecAutoTagConfig{
		Enabled:          cfg.GetEnabled(),
		Mode:             mode,
		MinAttackTier:    minTier,
		IncludeColorTags: cfg.GetIncludeColorTags(),
	}, nil
}

// secvecAutoTagConfigForProfile maps the user-facing GlobalNetworkConfig
// auto-tag profile (fast / balanced / full) to concrete secvectag matching
// scopes and emitted tag sets:
//
//   - fast:     payload attacks only (no long-doc scans, no whole-flow models, no role tags)
//   - balanced: payload attacks + long request body scan + response leak & traffic posture tags
//   - full:     balanced + long response body scan + high-value attack-surface role tags
//
// All three profiles set SkipExplain=true because HTTPFlow persistence only
// writes flow.Tags and never stores ExplainCN or SQ8Vec.
func secvecAutoTagConfigForProfile(mode secvectag.TagMode, minTier string, includeColor bool) secvectag.Config {
	cfg := secvectag.DefaultConfig()
	cfg.Mode = mode
	cfg.MinAttackTier = minTier
	cfg.IncludeColorTags = includeColor
	cfg.SkipExplain = true

	switch mode {
	case secvectag.ModeFast:
		cfg.EnableLongDocScan = false
		cfg.EnableRespLongDocScan = false
		cfg.SkipFlowClassModels = true
		cfg.IncludeRoleTags = false
	case secvectag.ModeFull:
		cfg.EnableLongDocScan = true
		cfg.EnableRespLongDocScan = true
		cfg.SkipFlowClassModels = false
		cfg.IncludeRoleTags = true
	default: // ModeBalanced
		cfg.EnableLongDocScan = true
		cfg.EnableRespLongDocScan = false
		cfg.SkipFlowClassModels = false
		cfg.IncludeRoleTags = false
	}
	return cfg
}

// ApplySecvecAutoTagProtoConfig validates cfg and applies it to the process-wide
// auto-tag runtime. Invalid input leaves the current runtime untouched.
func ApplySecvecAutoTagProtoConfig(cfg *ypb.SecvecAutoTagConfig) error {
	norm, err := NormalizeSecvecAutoTagProtoConfig(cfg)
	if err != nil {
		return err
	}
	if !norm.GetEnabled() {
		DisableHTTPFlowSecvecAutoTag()
		return nil
	}

	targetCfg := secvecAutoTagConfigForProfile(
		secvecTagModeFromString(norm.GetMode()),
		norm.GetMinAttackTier(),
		norm.GetIncludeColorTags(),
	)

	if HTTPFlowSecvecAutoTagEnabled() {
		if tagger, ok := CurrentSecvecTagger(); ok && tagger != nil && tagger.Config() == targetCfg {
			return nil
		}
	}
	return EnableHTTPFlowSecvecAutoTagWithConfig(targetCfg)
}

// secvecTagModeFromString maps a normalized mode string to a secvectag.TagMode.
// Callers must normalize/validate the string first.
func secvecTagModeFromString(mode string) secvectag.TagMode {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case secvectag.ModeFast.String():
		return secvectag.ModeFast
	case secvectag.ModeFull.String():
		return secvectag.ModeFull
	default:
		return secvectag.ModeBalanced
	}
}

// EnableHTTPFlowSecvecAutoTag turns on automatic secvec tagging of every
// HTTPFlow persisted through this package using the default balanced auto-tag
// profile (payload attacks + long request body scan + response leak & traffic
// posture tags, without wasted ExplainCN/SQ8Vec computation).
func EnableHTTPFlowSecvecAutoTag() error {
	return EnableHTTPFlowSecvecAutoTagWithConfig(
		secvecAutoTagConfigForProfile(secvectag.ModeBalanced, secvec.TierReview, false),
	)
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
	c := tagger.Config()
	log.Infof("secvec auto tag: enabled (mode=%s min_tier=%s long_req=%v long_resp=%v flow_models=%v roles=%v skip_explain=%v max_req=%d max_resp=%d)",
		c.Mode, c.MinAttackTier, c.EnableLongDocScan, c.EnableRespLongDocScan, !c.SkipFlowClassModels, c.IncludeRoleTags, c.SkipExplain, c.MaxReqBytes, c.MaxRespBytes)
	return nil
}

// DisableHTTPFlowSecvecAutoTag stops automatic tagging. It does not remove tags
// that were already written to the database.
func DisableHTTPFlowSecvecAutoTag() {
	secvecAutoTagExplicit.Store(true)
	if secvecAutoTagEnabled.Swap(false) {
		log.Infof("secvec auto tag: disabled")
	}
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
