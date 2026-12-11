package secvectag

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/secvec"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

// fastScalarGate is the stateless zero-allocation secvec scalar gate. Pure
// numeric scalars and standard hashes/UUIDs short-circuit in < 0.1 µs, which is
// exactly what a paging/cursor/ids-heavy HTTP API spends most parameters on.
var fastScalarGate secvec.FastScalarGate

// ParamHitSummary summarizes a single attack hit bound to a parameter (or to a
// localized document segment).
type ParamHitSummary struct {
	Location   string  `json:"location"` // path / query / body / header / cookie
	Name       string  `json:"name"`
	Label      string  `json:"label"`   // e.g. "AtkSQLi"
	CNName     string  `json:"cn_name"` // e.g. "SQL 注入"
	CWE        string  `json:"cwe"`     // e.g. "CWE-89"
	Tier       string  `json:"tier"`    // e.g. "T4_Critical"
	Confidence float32 `json:"confidence"`
}

// TagResult is the stable, JSON-friendly outcome of tagging one HTTP flow.
type TagResult struct {
	Tags          []string          `json:"tags"` // deduplicated, deterministic order
	IsAttack      bool              `json:"is_attack"`
	MaxTier       string            `json:"max_tier"` // T0_Benign .. T4_Critical
	Severity      uint8             `json:"severity"` // 0..4
	PrimaryLabel  string            `json:"primary_label,omitempty"`
	PrimaryCN     string            `json:"primary_cn,omitempty"`
	PrimaryCWE    string            `json:"primary_cwe,omitempty"`
	Confidence    float32           `json:"confidence,omitempty"`
	RequestClass  string            `json:"request_class,omitempty"`
	ResponseClass string            `json:"response_class,omitempty"`
	TrafficClass  string            `json:"traffic_class,omitempty"`
	ParamHits     []ParamHitSummary `json:"param_hits,omitempty"`
	ExplainCN     string            `json:"explain_cn,omitempty"`
	EdgeShortCut  bool              `json:"edge_short_cut,omitempty"`
	// Skipped marks a fast-path decision (static asset / empty flow / EdgeGuard
	// short circuit). It does not mean "no tagging happened": an EdgeGuard
	// short-circuit can still carry attack tags.
	Skipped bool       `json:"skipped,omitempty"`
	SQ8Vec  *[128]int8 `json:"-"` // only filled in ModeFull
}

// tagHit is the internal accumulator for one attack verdict.
type tagHit struct {
	location  string
	name      string
	tag       string
	tier      string
	vec       secvec.PVec2x
	model     *secvec.Model
	pred      secvec.Prediction
	inParams  bool
	enriched  bool
	synthetic bool
}

// taggerSnapshot is an immutable set of models. It is swapped atomically so the
// read path never takes a lock.
type taggerSnapshot struct {
	generation uint64
	payload    *secvec.Model
	request    *secvec.Model
	response   *secvec.Model
	traffic    *secvec.Model
	edge       *secvec.EdgeGuard
}

// Tagger is a concurrency-safe HTTP traffic tagger.
type Tagger struct {
	cfg      Config
	snapshot atomic.Pointer[taggerSnapshot]

	mu               sync.Mutex
	generation       uint64
	allowlistEntries int
}

var (
	defaultTaggerOnce sync.Once
	defaultTagger     *Tagger
	defaultTaggerErr  error
)

// NewTagger builds a Tagger from cfg. Model loading is one-shot and cheap
// (embedded prebuilt models), but callers on a hot path should prefer
// DefaultTagger so that only one copy of the models is kept in memory.
func NewTagger(cfg Config) (*Tagger, error) {
	norm, err := cfg.normalize()
	if err != nil {
		return nil, err
	}
	snap, err := newTaggerSnapshot(norm, 1)
	if err != nil {
		return nil, err
	}
	t := &Tagger{cfg: norm, generation: 1}
	t.snapshot.Store(snap)
	return t, nil
}

// DefaultTagger returns the lazily-initialized process wide Tagger using
// DefaultConfig(). It is safe for concurrent use.
func DefaultTagger() (*Tagger, error) {
	defaultTaggerOnce.Do(func() {
		defaultTagger, defaultTaggerErr = NewTagger(DefaultConfig())
	})
	return defaultTagger, defaultTaggerErr
}

func newTaggerSnapshot(cfg Config, generation uint64) (*taggerSnapshot, error) {
	payload, err := secvec.DefaultPayloadModel()
	if err != nil {
		return nil, fmt.Errorf("secvectag: load payload model: %w", err)
	}
	request, err := secvec.DefaultRequestModel()
	if err != nil {
		return nil, fmt.Errorf("secvectag: load request model: %w", err)
	}
	response, err := secvec.DefaultResponseModel()
	if err != nil {
		return nil, fmt.Errorf("secvectag: load response model: %w", err)
	}
	traffic, err := secvec.DefaultTrafficModel()
	if err != nil {
		return nil, fmt.Errorf("secvectag: load traffic model: %w", err)
	}
	snap := &taggerSnapshot{
		generation: generation,
		payload:    payload,
		request:    request,
		response:   response,
		traffic:    traffic,
	}
	if cfg.EnableEdgeGuard {
		snap.edge = secvec.NewEdgeGuardWithModel(payload, secvec.DefaultEdgeGuardConfig())
	}
	return snap, nil
}

// Config returns the normalized configuration of this tagger.
func (t *Tagger) Config() Config {
	if t == nil {
		return DefaultConfig()
	}
	return t.cfg
}

// Generation reports the snapshot generation (incremented on every allowlist update).
func (t *Tagger) Generation() uint64 {
	if t == nil {
		return 0
	}
	return t.snapshot.Load().generation
}

// AllowlistCount reports how many verified benign prototypes are active.
func (t *Tagger) AllowlistCount() int {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.allowlistEntries
}

// TagRawHTTP tags a raw HTTP request/response pair. It never modifies its inputs
// and never blocks on network or database I/O.
func (t *Tagger) TagRawHTTP(rawReq, rawResp []byte, clientIP string, latencyMs float64) TagResult {
	res := TagResult{MaxTier: secvec.TierBenign}
	if t == nil {
		res.Skipped = true
		return res
	}
	snap := t.snapshot.Load()
	if snap == nil {
		res.Skipped = true
		return res
	}
	if len(rawReq) == 0 && len(rawResp) == 0 {
		res.Skipped = true
		return res
	}
	cfg := t.cfg

	req, _ := truncateForScan(rawReq, cfg.MaxReqBytes)
	resp, _ := truncateForScan(rawResp, cfg.MaxRespBytes)
	reqHead, reqBody := splitHeadBody(req)
	respHead, respBody := splitHeadBody(resp)
	target := requestTarget(reqHead)
	status := responseStatus(respHead)

	// ---- Static asset / minified bundle fast path -------------------------
	if cfg.SkipStaticAssets && (status == 0 || (status >= 200 && status < 400)) &&
		(isStaticAssetPath(target) || isMinifiedAssetPath(target)) {
		res.Skipped = true
		return res
	}

	var hits []tagHit

	// ---- EdgeGuard anti-DDoS short circuit --------------------------------
	edgeCovered := false
	if snap.edge != nil && clientIP != "" && len(req) > 0 {
		dec := snap.edge.InspectPayload(clientIP, req)
		edgeCovered = true
		if dec.FastShortCircuit || dec.Flagged {
			res.EdgeShortCut = true
			res.Skipped = true // the deep scan is bypassed for quarantined clients
			if dec.Verdict.IsAttack && !dec.Verdict.IsOOD && !dec.Verdict.AllowlistVetoed {
				hits = appendHit(hits, dec.Verdict, secvec.PVec2x{}, nil, payloadTag(dec.Verdict.Label), LocationBody, "edge-guard", false, cfg, cfg.MinAttackTier)
			}
			if len(hits) == 0 {
				// Quarantined without an attack verdict means a volumetric flood
				// / high frequency sweep from this IP: surface it as recon-scan.
				extra := "监控：该客户端 IP 已被 secvec EdgeGuard 隔离（高密/洪泛/跨 CWE 扫网）"
				if dec.ReasonCN != "" {
					extra = dec.ReasonCN
				}
				hits = append(hits, tagHit{
					location: LocationBody,
					name:     "edge-guard",
					tag:      TagPrefix + "tfc:recon-scan",
					tier:     secvec.TierReview,
					pred: secvec.Prediction{
						Label:           secvec.TfcReconScan,
						CNName:          "自动化扫描/洪泛探测",
						CWE:             "CWE-200",
						IsAttack:        true,
						Confidence:      0.6,
						Credibility:     0.6,
						AttackProb:      0.6,
						ProtoSimilarity: 0.6,
						Tier:            secvec.TierReview,
						ExplanationCN:   extra,
					},
					synthetic: true,
				})
			}
			t.finish(&res, hits, nil, cfg)
			return res
		}
		if dec.Verdict.IsAttack && !dec.Verdict.IsOOD && !dec.Verdict.AllowlistVetoed {
			hits = appendHit(hits, dec.Verdict, secvec.PVec2x{}, nil, payloadTag(dec.Verdict.Label), LocationBody, "edge-guard", false, cfg, cfg.MinAttackTier)
		}
	}

	// ---- Single pass HTTP dissection --------------------------------------
	fd := secvec.DissectHTTP(req, resp, secvec.FlowMeta{LatencyMs: latencyMs})

	for i := range fd.Params {
		p := &fd.Params[i]
		if p.Location == secvec.LocHeader && p.Name == "user-agent" && !strings.ContainsAny(p.Value, "'\"${}<>;|`%\\") {
			continue
		}
		// Scalar fast pass-through: the gate only ever short-circuits strictly
		// benign numeric scalars / UUIDs (pred.IsAttack is always false when it
		// fires), so skipping the model call cannot hide an attack. Dimension
		// prefix identity guarantees EvaluateSliceFast is bit-identical on the
		// 128d PVec2x layout.
		if gate, shortCircuit := fastScalarGate.EvaluateSliceFast(p.Vec2x[:]); shortCircuit && !gate.IsAttack {
			continue
		}
		pred := snap.payload.PredictFast2x(p.Vec2x)
		if pred.IsAttack && allowlistVetoedContextFree(snap, p.Vec) {
			continue
		}
		hits = appendHit(hits, pred, p.Vec2x, snap.payload, payloadTag(pred.Label), string(p.Location), p.Name, true, cfg, cfg.MinAttackTier)
	}

	// ---- Localized long document scan (head/middle/tail) ------------------
	// Request bodies are attacker-controlled, so they are scanned by default.
	// Response bodies are only scanned when cfg.EnableRespLongDocScan is set:
	// the response side is covered by DissectHTTP + snap.response and the scan
	// is the single most expensive thing this tagger can do.
	if cfg.EnableLongDocScan && !edgeCovered {
		reqCT, _ := headerValue(reqHead, "content-type")
		if shouldScanDocument(reqBody) && !skipDocumentScanContentType(reqCT) && !hasContentEncoding(reqHead) {
			hits = t.scanDocument(snap, reqBody, "request", cfg, hits)
		}
	}
	if cfg.EnableRespLongDocScan {
		respCT, _ := headerValue(respHead, "content-type")
		if shouldScanDocument(respBody) && !skipDocumentScanContentType(respCT) && !hasContentEncoding(respHead) {
			hits = t.scanDocument(snap, respBody, "response", cfg, hits)
		}
	}

	// ---- Whole-flow Request / Response / Traffic verdicts -----------------
	if len(rawReq) > 0 && snap.request != nil {
		v := snap.request.PredictFast2x(fd.Vec2x)
		res.RequestClass = v.Label
		if tag, ok := flowTag(v.Label, requestClassTag); ok {
			hits = appendHit(hits, v, fd.Vec2x, snap.request, tag, "", "", false, cfg, flowClassMinTier(cfg))
		}
	}
	if len(rawResp) > 0 && snap.response != nil {
		v := snap.response.PredictFast2x(fd.Vec2x)
		res.ResponseClass = v.Label
		if tag, ok := flowTag(v.Label, responseClassTag); ok {
			hits = appendHit(hits, v, fd.Vec2x, snap.response, tag, "", "", false, cfg, flowClassMinTier(cfg))
		}
	}
	if snap.traffic != nil && (len(rawReq) > 0 || len(rawResp) > 0) {
		v := snap.traffic.PredictFast2x(fd.Vec2x)
		res.TrafficClass = v.Label
		if tag, ok := flowTag(v.Label, trafficClassTag); ok {
			hits = appendHit(hits, v, fd.Vec2x, snap.traffic, tag, "", "", false, cfg, flowClassMinTier(cfg))
		}
	}

	var extraTags []string
	if cfg.IncludeRoleTags && res.RequestClass != "" {
		if tag, ok := flowTag(res.RequestClass, requestClassTag); ok {
			extraTags = append(extraTags, tag)
		}
	}

	if cfg.Mode == ModeFull {
		q := [128]int8(fd.Vec2x.QuantizeSQ8())
		res.SQ8Vec = &q
	}

	t.finish(&res, hits, extraTags, cfg)
	return res
}

// scanDocument runs the localized Top-N document analysis on a body.
func (t *Tagger) scanDocument(snap *taggerSnapshot, body []byte, source string, cfg Config, hits []tagHit) []tagHit {
	window := bodyScanWindow(body)
	rep := secvec.AnalyzeDocumentTopN(window, secvec.SensitivityBalanced, DefaultDocumentTopN)
	if rep.HighDensityBomb {
		pred := snap.payload.PredictFast2x(rep.AggregatedVec)
		if !pred.IsAttack || pred.IsOOD || pred.AllowlistVetoed {
			pred = secvec.Prediction{
				Label:           secvec.ClassSuspiciousObfusc,
				CNName:          "高密度攻击载荷洪泛",
				CWE:             "CWE-693",
				IsAttack:        true,
				Confidence:      0.62,
				Credibility:     0.62,
				AttackProb:      0.62,
				ProtoSimilarity: 0.62,
				Tier:            secvec.TierReview,
				ExplanationCN:   "文档分析检测到超高密度运算符攻击载荷洪泛（HighDensityBomb），疑似自动化注入/绕过探测",
			}
		}
		hits = appendHit(hits, pred, rep.AggregatedVec, snap.payload,
			payloadTag(pred.Label), LocationBody, source+"[bomb]", true, cfg, cfg.MinAttackTier)
	}
	for _, finding := range rep.Findings {
		if finding.AttackScore < 0.5 && rep.DominantGenre != "attack" {
			continue
		}
		pred := snap.payload.PredictFast2x(finding.Vec)
		if pred.IsAttack && allowlistVetoedContextFree(snap, finding.Vec.ToPVec()) {
			continue
		}
		name := fmt.Sprintf("%s[%d:%d]", source, finding.ByteStart, finding.ByteEnd)
		hits = appendHit(hits, pred, finding.Vec, snap.payload, payloadTag(pred.Label), LocationBody, name, true, cfg, cfg.MinAttackTier)
	}
	return hits
}

// appendHit keeps a verdict when it is a genuine attack at or above the
// configured minimum tier.
func appendHit(hits []tagHit, pred secvec.Prediction, vec secvec.PVec2x, model *secvec.Model, tag, location, name string, inParams bool, cfg Config, minTier string) []tagHit {
	if !pred.IsAttack || pred.IsOOD || pred.AllowlistVetoed {
		return hits
	}
	tier := pred.TriageTier()
	if !tierAtLeast(tier, minTier, cfg) {
		return hits
	}
	if pred.Tier == "" {
		pred.Tier = tier
	}
	return append(hits, tagHit{
		location: location,
		name:     name,
		tag:      tag,
		tier:     tier,
		vec:      vec,
		model:    model,
		pred:     pred,
		inParams: inParams,
	})
}

// enrich fills the white-box explanation for a hit (Balanced / Full modes only).
func (h *tagHit) enrich(cfg Config) {
	if h.enriched || h.synthetic || h.model == nil || cfg.Mode == ModeFast {
		return
	}
	h.enriched = true
	full := h.model.Predict2x(h.vec)
	if !full.IsAttack || full.IsOOD {
		return
	}
	if full.ExplanationCN != "" {
		h.pred.ExplanationCN = full.ExplanationCN
	}
	if h.pred.TopDrivers == nil && len(full.TopDrivers) > 0 {
		h.pred.TopDrivers = full.TopDrivers
	}
}

// finish builds the deterministic TagResult out of accumulated hits.
func (t *Tagger) finish(res *TagResult, hits []tagHit, extraTags []string, cfg Config) {
	if len(hits) == 0 && len(extraTags) == 0 {
		res.Tags = nil
		res.MaxTier = secvec.TierBenign
		res.Severity = 0
		return
	}

	bestIdx := -1
	bestRank := -1
	bestScore := float32(-1)
	for i := range hits {
		hits[i].enrich(cfg)
		rank := tierRank[hits[i].tier]
		score := hits[i].pred.Credibility
		if score <= 0 {
			score = hits[i].pred.Confidence
		}
		if rank > bestRank || (rank == bestRank && score > bestScore) {
			bestIdx, bestRank, bestScore = i, rank, score
		}
	}

	tagSet := make(map[string]struct{}, 8)
	if bestIdx >= 0 {
		best := &hits[bestIdx]
		res.IsAttack = true
		res.MaxTier = best.tier
		res.Severity = tierSeverity[best.tier]
		res.PrimaryLabel = best.pred.Label
		res.PrimaryCN = best.pred.CNName
		res.PrimaryCWE = best.pred.CWE
		res.Confidence = best.pred.Confidence
		if best.pred.ExplanationCN != "" {
			res.ExplainCN = best.pred.ExplanationCN
		} else if cfg.Mode != ModeFast {
			res.ExplainCN = best.pred.BriefCN()
		}
		if cfg.Mode == ModeFull {
			// Full mode pays for the MITRE ATT&CK attribution of the primary hit
			// and folds it into the human-readable explanation.
			attackPred := best.pred
			if report := attackPred.EnrichATTACK(); report != nil && report.TechniqueID != "" {
				line := "MITRE ATT&CK " + report.TechniqueID
				if report.TechniqueCN != "" {
					line += " " + report.TechniqueCN
				}
				if report.TacticID != "" {
					line += " (" + report.TacticID
					if report.TacticCN != "" {
						line += " " + report.TacticCN
					}
					line += ")"
				}
				if res.ExplainCN == "" {
					res.ExplainCN = line
				} else {
					res.ExplainCN = strings.TrimSpace(res.ExplainCN) + "\n" + line
				}
			}
		}

		for i := range hits {
			h := &hits[i]
			if h.tag != "" {
				tagSet[h.tag] = struct{}{}
			}
			if cwe := cweTag(h.pred.CWE); cwe != "" {
				tagSet[cwe] = struct{}{}
			}
			if h.inParams {
				res.ParamHits = append(res.ParamHits, ParamHitSummary{
					Location:   h.location,
					Name:       h.name,
					Label:      h.pred.Label,
					CNName:     h.pred.CNName,
					CWE:        h.pred.CWE,
					Tier:       h.tier,
					Confidence: h.pred.Confidence,
				})
			}
		}
		if short := tierShortTag(res.MaxTier); short != "" {
			tagSet[TagPrefix+short] = struct{}{}
		}
		if cfg.IncludeColorTags && res.MaxTier == secvec.TierCritical {
			tagSet[schema.FLOW_COLOR_RED] = struct{}{}
		}
	}
	for _, tag := range extraTags {
		if tag != "" {
			tagSet[tag] = struct{}{}
		}
	}
	if len(tagSet) == 0 {
		return
	}
	tags := make([]string, 0, len(tagSet))
	for tag := range tagSet {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	res.Tags = tags
}

// TagHTTPFlow tags an existing schema.HTTPFlow without modifying it.
func (t *Tagger) TagHTTPFlow(flow *schema.HTTPFlow) TagResult {
	if flow == nil {
		return TagResult{MaxTier: secvec.TierBenign, Skipped: true}
	}
	req := utils.UnsafeStringToBytes(flow.GetRequest())
	resp := utils.UnsafeStringToBytes(flow.GetResponse())
	clientIP := strings.TrimSpace(flow.IPAddress)
	if clientIP == "" {
		clientIP = splitRemoteAddr(flow.RemoteAddr)
	}
	latencyMs := float64(flow.Duration) / float64(time.Millisecond)
	return t.TagRawHTTP(req, resp, clientIP, latencyMs)
}

// ApplyToHTTPFlow tags a schema.HTTPFlow and appends the resulting tags via
// flow.AddTag, returning the full result. Callers that must not change
// HTTPFlow.Hash should use TagHTTPFlow instead and persist tags afterwards.
func (t *Tagger) ApplyToHTTPFlow(flow *schema.HTTPFlow) TagResult {
	res := t.TagHTTPFlow(flow)
	if flow != nil && len(res.Tags) > 0 {
		flow.AddTag(res.Tags...)
	}
	return res
}

// AddVerifiedAllowlist registers an analyst-verified benign payload ("this is a
// false positive of my business parameter") so that matching traffic is vetoed.
//
// payload must be the parameter value exactly as it appears on the wire: secvec
// embeds the raw bytes it inspects, so a percent-encoded query value has to be
// registered in its percent-encoded form to be recognised again.
// The current model is cloned, the prototype is learned into the secvec
// anti-smuggling allowlist and the snapshot is swapped atomically, so concurrent
// readers keep a lock-free fast path. Vectors that smuggle any additional
// exploit primitive on top of the verified payload are NOT vetoed.
func (t *Tagger) AddVerifiedAllowlist(label string, payload []byte) error {
	if t == nil {
		return fmt.Errorf("secvectag: nil tagger")
	}
	if len(payload) == 0 {
		return fmt.Errorf("secvectag: empty payload")
	}
	vec := secvec.EmbedPayload2x(payload)
	vecs := [][]float32{append([]float32(nil), vec[:]...)}

	t.mu.Lock()
	defer t.mu.Unlock()

	old := t.snapshot.Load()
	if old == nil {
		return fmt.Errorf("secvectag: tagger snapshot is not initialized")
	}
	next, err := cloneSnapshot(old)
	if err != nil {
		return err
	}
	if err := next.payload.LearnVerifiedAllowlistSlice(classMetaForAllowlist(label), vecs, DefaultAllowlistMaxEntries); err != nil {
		return fmt.Errorf("secvectag: learn verified allowlist: %w", err)
	}
	t.generation++
	next.generation = t.generation
	if t.cfg.EnableEdgeGuard {
		next.edge = secvec.NewEdgeGuardWithModel(next.payload, secvec.DefaultEdgeGuardConfig())
	}
	t.allowlistEntries = next.payload.VerifiedAllowlistCount()
	t.snapshot.Store(next)
	return nil
}

// ClearVerifiedAllowlist drops all learned verified benign prototypes.
func (t *Tagger) ClearVerifiedAllowlist() error {
	if t == nil {
		return fmt.Errorf("secvectag: nil tagger")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	old := t.snapshot.Load()
	if old == nil {
		return fmt.Errorf("secvectag: tagger snapshot is not initialized")
	}
	next, err := cloneSnapshot(old)
	if err != nil {
		return err
	}
	next.payload.ClearVerifiedAllowlist()
	t.generation++
	next.generation = t.generation
	if t.cfg.EnableEdgeGuard {
		next.edge = secvec.NewEdgeGuardWithModel(next.payload, secvec.DefaultEdgeGuardConfig())
	}
	t.allowlistEntries = 0
	t.snapshot.Store(next)
	return nil
}

func cloneSnapshot(old *taggerSnapshot) (*taggerSnapshot, error) {
	payload := old.payload.Clone()
	if payload == nil {
		return nil, fmt.Errorf("secvectag: clone payload model failed")
	}
	return &taggerSnapshot{
		generation: old.generation,
		payload:    payload,
		request:    old.request,
		response:   old.response,
		traffic:    old.traffic,
		edge:       nil,
	}, nil
}

// classMetaForAllowlist resolves the benign class used to anchor a verified
// allowlist prototype; unknown / empty labels fall back to the structured anchor.
func classMetaForAllowlist(label string) secvec.ClassMeta {
	label = strings.TrimSpace(label)
	if label == "" {
		return secvec.LookupClassMeta(secvec.ClassBenignStructured)
	}
	meta := secvec.LookupClassMeta(label)
	if meta.Category == "custom" || meta.Name == "" {
		// Allow callers to pass an arbitrary benign business label.
		return secvec.ClassMeta{Name: label, CNName: label, Category: "custom"}
	}
	return meta
}

// allowlistVetoedContextFree reports whether a payload verdict is covered by a
// verified-benign allowlist prototype. secvec enriches parameter vectors with
// HTTP context dimensions ([88..127]), while AddVerifiedAllowlist learns the
// bare payload vector, so the veto verdict has to be re-checked on the
// context-free 64d projection. This is only executed when an allowlist exists
// and an attack was detected, so the clean fast path stays untouched.
func allowlistVetoedContextFree(snap *taggerSnapshot, v64 secvec.PVec) bool {
	if snap == nil || snap.payload == nil {
		return false
	}
	if snap.payload.VerifiedAllowlistCount() == 0 {
		return false
	}
	veto := snap.payload.PredictFast(v64)
	return veto.AllowlistVetoed && !veto.IsAttack
}

// hasContentEncoding reports whether the message has a non-identity content-encoding.
func hasContentEncoding(head []byte) bool {
	enc, ok := headerValue(head, "content-encoding")
	if !ok {
		return false
	}
	enc = strings.ToLower(strings.TrimSpace(enc))
	return enc != "" && enc != "identity"
}
