package secvectag

import (
	"fmt"

	"github.com/yaklang/secvec"
)

// TagMode selects the cost / fidelity trade-off of a Tagger.
type TagMode uint8

const (
	// ModeFast only ever calls the zero-allocation secvec fast prediction path.
	// It is the highest throughput mode and is meant for realtime MITM mirrors.
	ModeFast TagMode = iota
	// ModeBalanced runs the fast path for clean traffic, enriches hits at or
	// above Config.MinAttackTier with TopDrivers / ExplanationCN, and scans
	// long text bodies with AnalyzeDocumentTopN. This is the default.
	ModeBalanced
	// ModeFull additionally runs the white-box attribution pass for every
	// classified flow and fills TagResult.SQ8Vec for offline clustering/search.
	ModeFull
)

func (m TagMode) String() string {
	switch m {
	case ModeFast:
		return "fast"
	case ModeBalanced:
		return "balanced"
	case ModeFull:
		return "full"
	default:
		return fmt.Sprintf("unknown(%d)", uint8(m))
	}
}

const (
	// TagPrefix is prepended to every tag produced by this package so that
	// Yakit / Yak scripts can filter with `tags contains "secvec:"` without
	// colliding with user tags, plugin tags or colour tags.
	TagPrefix = "secvec:"

	// DefaultMaxPayloadBytes bounds how many bytes of the request and of the
	// response are ever inspected.
	DefaultMaxPayloadBytes = 64 * 1024

	// MinLongDocBytes / MaxLongDocBytes bound the "long body" window that is
	// localized with secvec.AnalyzeDocumentTopN instead of being truncated.
	MinLongDocBytes = 4 * 1024
	MaxLongDocBytes = 64 * 1024

	// DefaultDocumentTopN is the number of localized segments inspected in a
	// long body (head / middle / tail of the document).
	DefaultDocumentTopN = 3

	// DefaultAllowlistMaxEntries bounds the online verified-benign allowlist.
	DefaultAllowlistMaxEntries = 128

	// LocationBody is used for document-level findings that are not bound to a
	// single query/body/header/cookie parameter.
	LocationBody = "body"
)

// Config controls a Tagger. The zero value is not valid; use DefaultConfig()
// and override the fields you care about.
type Config struct {
	// Mode selects the cost / fidelity trade-off, see TagMode.
	Mode TagMode
	// EnableEdgeGuard short circuits clients that secvec.EdgeGuard already
	// quarantined (high density bombs, volumetric floods, multi-CWE sweeps).
	EnableEdgeGuard bool
	// EnableLongDocScan enables secvec.AnalyzeDocumentTopN for 4KB..64KB text
	// *request* bodies so injections hidden in the middle/tail of a document are
	// still located instead of being cut off by the truncation window.
	// Response-side risk is covered by DissectHTTP + the ResponseModel, so the
	// (much more expensive) response document scan is opt-in, see
	// EnableRespLongDocScan.
	EnableLongDocScan bool
	// EnableRespLongDocScan additionally enables secvec.AnalyzeDocumentTopN for
	// 4KB..64KB text *response* bodies. It is off by default: response bodies are
	// attacker-controlled only indirectly, they are much larger in practice, and
	// the whole-flow ResponseModel already flags stack traces / secret leaks /
	// command echo. Turn it on for offline audits where recall beats throughput.
	EnableRespLongDocScan bool
	// IncludeRoleTags additionally emits non-attack high-value request surface
	// tags such as secvec:req:login / admin / upload / export / rpc.
	IncludeRoleTags bool
	// IncludeColorTags appends the Yakit colour tag for T4_Critical hits. It is
	// off by default so automatic tagging never fights user colour choices.
	IncludeColorTags bool
	// SkipFlowClassModels disables whole-flow Request / Response / Traffic
	// classifiers (secvec:resp:*, secvec:tfc:*, secvec:req:*) so that only
	// payload-level attack detection runs.
	SkipFlowClassModels bool
	// SkipExplain skips white-box Predict2x explanations, MITRE ATT&CK
	// attribution and SQ8Vec quantization even in ModeBalanced / ModeFull.
	// Callers that only persist TagResult.Tags (such as HTTPFlow auto-tagging)
	// set this to avoid paying for discarded explanation work.
	SkipExplain bool
	// MinAttackTier is the lowest triage tier that is allowed to produce an
	// attack tag. Defaults to secvec.TierReview ("T2_Review").
	MinAttackTier string
	// MaxReqBytes / MaxRespBytes bound the inspected request / response bytes.
	MaxReqBytes  int
	MaxRespBytes int
	// SkipStaticAssets short circuits static assets (.png/.css/.min.js/...)
	// served with a 2xx/3xx status.
	SkipStaticAssets bool
}

// DefaultConfig returns the recommended production configuration.
func DefaultConfig() Config {
	return Config{
		Mode:                  ModeBalanced,
		EnableEdgeGuard:       false,
		EnableLongDocScan:     true,
		EnableRespLongDocScan: false,
		IncludeRoleTags:       false,
		IncludeColorTags:      false,
		MinAttackTier:         secvec.TierReview,
		MaxReqBytes:           DefaultMaxPayloadBytes,
		MaxRespBytes:          DefaultMaxPayloadBytes,
		SkipStaticAssets:      true,
	}
}

// normalize fills defaults and validates the configuration.
func (c Config) normalize() (Config, error) {
	def := DefaultConfig()
	if c.MinAttackTier == "" {
		c.MinAttackTier = def.MinAttackTier
	}
	if _, ok := tierSeverity[c.MinAttackTier]; !ok {
		return c, fmt.Errorf("secvectag: invalid MinAttackTier %q (want one of T0_Benign..T4_Critical)", c.MinAttackTier)
	}
	if c.MaxReqBytes <= 0 {
		c.MaxReqBytes = def.MaxReqBytes
	}
	if c.MaxRespBytes <= 0 {
		c.MaxRespBytes = def.MaxRespBytes
	}
	if c.Mode > ModeFull {
		return c, fmt.Errorf("secvectag: invalid mode %d", uint8(c.Mode))
	}
	return c, nil
}

// allowsTier reports whether the configured minimum tier allows an attack tag.
func (c Config) allowsTier(tier string) bool {
	minRank, ok := tierRank[c.MinAttackTier]
	if !ok {
		minRank = tierRank[secvec.TierReview]
	}
	rank, ok := tierRank[tier]
	if !ok {
		return false
	}
	return rank >= minRank
}

// tierRank orders the calibrated secvec triage tiers.
var tierRank = map[string]int{
	secvec.TierBenign:   0,
	secvec.TierLowNoise: 1,
	secvec.TierReview:   2,
	secvec.TierHigh:     3,
	secvec.TierCritical: 4,
}

// tierSeverity maps a triage tier to the 0..4 severity exposed by TagResult.
var tierSeverity = map[string]uint8{
	secvec.TierBenign:   0,
	secvec.TierLowNoise: 1,
	secvec.TierReview:   2,
	secvec.TierHigh:     3,
	secvec.TierCritical: 4,
}

// flowClassMinTier is the minimum tier required for whole-flow (Request /
// Response / Traffic) class tags. Those verdicts are flow-context heuristics and
// much noisier than parameter-level payload verdicts, so they are only surfaced
// when secvec is at least "high confidence".
func flowClassMinTier(cfg Config) string {
	if tierRank[cfg.MinAttackTier] > tierRank[secvec.TierHigh] {
		return cfg.MinAttackTier
	}
	return secvec.TierHigh
}

// tierAtLeast reports whether tier is at or above both the configured minimum
// attack tier and minTier.
func tierAtLeast(tier, minTier string, cfg Config) bool {
	if !cfg.allowsTier(tier) {
		return false
	}
	if minTier == "" {
		return true
	}
	return tierRank[tier] >= tierRank[minTier]
}
