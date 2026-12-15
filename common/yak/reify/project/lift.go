package project

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// LiftMode is the requested derived view. asm and lowir share one decode; all
// means asm+lowir+source. ssair is rendered on demand and is not a persistent
// layer.
type LiftMode string

const (
	LiftASM    LiftMode = "asm"
	LiftLowIR  LiftMode = "lowir"
	LiftSource LiftMode = "source"
	LiftSSAIR  LiftMode = "ssair"
	LiftAll    LiftMode = "all"
)

// LiftResult is the read side of one lift. It is also what a job result
// resolves to; the job handle remains the progress/failure carrier.
type LiftResult struct {
	TargetID     string     `json:"target_id"`
	UnitID       string     `json:"unit_id"`
	Mode         string     `json:"mode"`
	JobID        string     `json:"job_id,omitempty"`
	CacheHit     bool       `json:"cache_hit"`
	Assembly     *ASMView   `json:"assembly,omitempty"`
	LowIR        *LowIRView `json:"lowir,omitempty"`
	Source       *TextView  `json:"source,omitempty"`
	Text         string     `json:"text,omitempty"`
	Stats        LiftStats  `json:"stats"`
	ResultDigest string     `json:"result_digest,omitempty"`
	ResultSize   int64      `json:"result_size,omitempty"`
	Coverage     string     `json:"coverage"`
	Diagnostics  []string   `json:"diagnostics,omitempty"`
	Page         *TextPage  `json:"page,omitempty"`
	Job          *JobHandle `json:"job,omitempty"`
}

// LiftStats is the per-request cost report. It is intentionally smaller than
// Stats: the entry layer uses it in evidence boundaries.
type LiftStats struct {
	ParseMillis      int64 `json:"parse_millis"`
	PersistMillis    int64 `json:"persist_millis"`
	InstructionCount int   `json:"instruction_count,omitempty"`
	ByteCount        int   `json:"byte_count,omitempty"`
	TextSize         int   `json:"text_size,omitempty"`
	BlockCount       int   `json:"block_count,omitempty"`
}

// TextPage reports output truncation. It is set only when a caller asks for a
// bounded text view.
type TextPage struct {
	Limit     int64 `json:"limit"`
	Returned  int64 `json:"returned"`
	Total     int64 `json:"total"`
	Truncated bool  `json:"truncated"`
}

// LiftOption tunes one lift request.
type LiftOption func(*liftConfig)

type liftConfig struct {
	force      bool
	jobTimeout time.Duration
	maxBytes   int64
	optionsKey string
}

// WithLiftForce bypasses a valid cache row.
func WithLiftForce() LiftOption { return func(c *liftConfig) { c.force = true } }

// WithLiftTimeout bounds one lift job. The CLI --wait timeout is separate: it
// only stops polling and leaves the handle alive.
func WithLiftTimeout(timeout time.Duration) LiftOption {
	return func(c *liftConfig) { c.jobTimeout = timeout }
}

// WithLiftMaxBytes bounds returned text. The backend reports the truncation in
// Page instead of silently cutting the result.
func WithLiftMaxBytes(limit int64) LiftOption {
	return func(c *liftConfig) { c.maxBytes = limit }
}

// WithLiftOptionsKey separates cache rows for options that change rendering.
func WithLiftOptionsKey(key string) LiftOption {
	return func(c *liftConfig) { c.optionsKey = key }
}

func normalizeLiftMode(mode string) (LiftMode, error) {
	switch LiftMode(strings.ToLower(strings.TrimSpace(string(mode)))) {
	case LiftASM:
		return LiftASM, nil
	case LiftLowIR:
		return LiftLowIR, nil
	case LiftSource:
		return LiftSource, nil
	case LiftSSAIR:
		return LiftSSAIR, nil
	case LiftAll:
		return LiftAll, nil
	default:
		return "", queryError("mode", "unknown lift mode %q (want asm|lowir|source|ssair|all)", mode)
	}
}

func modeGroup(mode LiftMode) string {
	switch mode {
	case LiftASM, LiftLowIR:
		return "code"
	case LiftAll:
		return "all"
	case LiftSource:
		return "source"
	case LiftSSAIR:
		return "ssair"
	default:
		return string(mode)
	}
}

// DefaultJobTimeout is the default hard deadline for a background parse. It is
// intentionally larger than a first-screen wait: the handle exists so a slow
// function cannot block a caller.
func DefaultJobTimeout(mode LiftMode) time.Duration {
	switch mode {
	case LiftSource, LiftSSAIR:
		return 10 * time.Minute
	default:
		return 2 * time.Minute
	}
}

func newLiftConfig(p *Project, opts ...LiftOption) liftConfig {
	cfg := liftConfig{force: p.options.force, jobTimeout: p.options.jobTimeout, optionsKey: "default"}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.jobTimeout <= 0 {
		cfg.jobTimeout = DefaultJobTimeout(LiftLowIR)
	}
	if cfg.optionsKey == "" {
		cfg.optionsKey = "default"
	}
	return cfg
}

// cachedMode reports whether every layer needed by mode is valid for the
// current analyzer/loader versions.
func (p *Project) cachedMode(ctx context.Context, fn *Function, mode LiftMode) (bool, error) {
	switch mode {
	case LiftASM:
		return p.hasLayer(ctx, fn.ID, LayerAssembly)
	case LiftLowIR, LiftAll:
		ok, err := p.hasLayer(ctx, fn.ID, LayerLowIR)
		if err != nil || !ok || mode != LiftAll {
			return ok, err
		}
		return p.hasLayer(ctx, fn.ID, LayerSource)
	case LiftSource:
		return p.hasLayer(ctx, fn.ID, LayerSource)
	case LiftSSAIR:
		return false, nil
	default:
		return false, queryError("mode", "unknown lift mode %q", mode)
	}
}

// Lift runs one lift synchronously. It still uses the job table so a concurrent
// process can coalesce with it; the caller's context bounds the wait and the
// job.
func (p *Project) Lift(ctx context.Context, ref string, mode LiftMode, opts ...LiftOption) (*LiftResult, error) {
	handle, err := p.StartLift(ctx, ref, mode, opts...)
	if err != nil {
		return nil, err
	}
	if handle.State != "succeeded" {
		if runErr := p.runJob(ctx, handle.JobID); runErr != nil && !errors.Is(runErr, ErrJobConflict) &&
			!errors.Is(runErr, context.DeadlineExceeded) && !errors.Is(runErr, context.Canceled) {
			return nil, runErr
		}
		handle, err = p.WaitJob(ctx, handle.JobID, 0)
		if err != nil {
			// A wait timeout is not a parse failure: return the handle so the
			// caller can keep polling instead of retrying blind.
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				return &LiftResult{
					TargetID: TargetID(p.projectID),
					UnitID:   handle.UnitID,
					Mode:     string(mode),
					JobID:    handle.JobID,
					Job:      handle,
					Coverage: "unknown",
				}, nil
			}
			return nil, err
		}
	}
	return p.JobResultFor(ctx, handle)
}

// StartLift enqueues a parse job and returns its handle immediately. It does
// not parse in the caller's goroutine; a worker (or Lift) claims the job.
func (p *Project) StartLift(ctx context.Context, ref string, mode LiftMode, opts ...LiftOption) (*JobHandle, error) {
	normalized, err := normalizeLiftMode(string(mode))
	if err != nil {
		return nil, err
	}
	cfg := newLiftConfig(p, opts...)
	function, err := p.resolveUnit(ctx, ref)
	if err != nil {
		return nil, err
	}
	if cfg.force {
		if p.parseCache != nil {
			p.parseCache.invalidate(function.Address, function.Size)
		}
	} else {
		hit, err := p.cachedMode(ctx, function, normalized)
		if err != nil {
			return nil, err
		}
		if hit {
			return p.recordCacheHit(ctx, function, normalized, cfg.optionsKey)
		}
	}
	if p.readOnly {
		return nil, ErrReadOnly
	}
	return p.enqueueJob(ctx, function, normalized, cfg)
}

func (p *Project) enqueueJob(ctx context.Context, fn *Function, mode LiftMode, cfg liftConfig) (*JobHandle, error) {
	jobID, err := newJobID()
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(cfg.jobTimeout).UnixMilli()
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	tx, err := p.write.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("reify project: begin job enqueue: %w", err)
	}
	defer tx.Rollback()

	// Drop expired claims before checking for a live one.
	if _, err := tx.ExecContext(ctx, `DELETE FROM parse_claims WHERE lease_expires_at < ?`, nowMillis()); err != nil {
		return nil, fmt.Errorf("reify project: expire parse claims: %w", err)
	}
	group := modeGroup(mode)
	result, err := tx.ExecContext(ctx, `INSERT INTO parse_claims
		(function_id, mode_group, options_key, analyzer_version, loader_version, job_id, lease_expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		fn.ID, group, cfg.optionsKey, p.options.analyzerVersion, p.options.loaderVersion, jobID, nowMillis()+30_000)
	if err != nil {
		return nil, fmt.Errorf("reify project: claim parse job: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("reify project: claim parse job: %w", err)
	}
	if affected == 0 {
		var existing string
		if err := tx.QueryRowContext(ctx, `SELECT job_id FROM parse_claims
			WHERE function_id = ? AND mode_group = ? AND options_key = ? AND analyzer_version = ? AND loader_version = ?`,
			fn.ID, group, cfg.optionsKey, p.options.analyzerVersion, p.options.loaderVersion).Scan(&existing); err != nil {
			return nil, fmt.Errorf("reify project: read active parse claim: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return nil, fmt.Errorf("reify project: commit job enqueue: %w", err)
		}
		return p.Job(ctx, existing)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO parse_jobs
		(job_id, project_id, function_id, unit_id, mode, mode_group, options_key,
		 analyzer_version, loader_version, state, phase, deadline_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'queued', 'queue', ?, ?)`,
		jobID, p.projectID, fn.ID, FunctionUnitID(*fn), string(mode), group, cfg.optionsKey,
		p.options.analyzerVersion, p.options.loaderVersion, deadline, nowMillis()); err != nil {
		return nil, fmt.Errorf("reify project: insert parse job: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("reify project: commit job enqueue: %w", err)
	}
	return p.Job(ctx, jobID)
}

func (p *Project) recordCacheHit(ctx context.Context, fn *Function, mode LiftMode, optionsKey string) (*JobHandle, error) {
	// A cache hit must not write a WAL transaction: on a slow disk one fsync
	// can cost more than the read itself. The handle is synthetic and can be
	// re-created by any later lift of the same unit.
	handle := &JobHandle{
		JobID:      fmt.Sprintf("cache:%d:%s:%s", fn.ID, mode, optionsKey),
		ProjectID:  p.projectID,
		TargetID:   TargetID(p.projectID),
		UnitID:     FunctionUnitID(*fn),
		Mode:       string(mode),
		OptionsKey: optionsKey,
		State:      "succeeded",
		Phase:      "done",
		CacheHit:   true,
		functionID: fn.ID,
	}
	switch mode {
	case LiftASM:
		handle.ResultDigest, handle.ResultSize, handle.ParseMillis = p.asmDigest(ctx, fn.ID)
	case LiftLowIR:
		handle.ResultDigest, handle.ResultSize, handle.ParseMillis = p.lowirDigest(ctx, fn.ID)
	case LiftSource:
		handle.ResultDigest, handle.ResultSize, handle.ParseMillis = p.sourceDigest(ctx, fn.ID, optionsKey)
	case LiftAll:
		asmDigest, asmSize, _ := p.asmDigest(ctx, fn.ID)
		loDigest, loSize, loMillis := p.lowirDigest(ctx, fn.ID)
		srcDigest, srcSize, _ := p.sourceDigest(ctx, fn.ID, optionsKey)
		handle.ResultDigest = digestText("asm:" + asmDigest + "\nlowir:" + loDigest + "\nsource:" + srcDigest)
		handle.ResultSize = asmSize + loSize + srcSize
		handle.ParseMillis = loMillis
	}
	return handle, nil
}

func (p *Project) asmDigest(ctx context.Context, functionID int64) (string, int64, int64) {
	var digest string
	var size, millis int64
	_ = p.read.QueryRowContext(ctx, `SELECT text_sha256, text_size, parse_millis FROM asm_artifacts
		WHERE function_id = ? AND analyzer_version = ? AND loader_version = ?`,
		functionID, p.options.analyzerVersion, p.options.loaderVersion).Scan(&digest, &size, &millis)
	if digest != "" {
		digest = "sha256:" + digest
	}
	return digest, size, millis
}

func (p *Project) lowirDigest(ctx context.Context, functionID int64) (string, int64, int64) {
	var millis int64
	var payloadDigest string
	var payloadSize int64
	_ = p.read.QueryRowContext(ctx, `SELECT parse_millis, payload_sha256, payload_size FROM lowir_artifacts
		WHERE function_id = ? AND analyzer_version = ? AND loader_version = ?`,
		functionID, p.options.analyzerVersion, p.options.loaderVersion).Scan(&millis, &payloadDigest, &payloadSize)
	if payloadDigest != "" {
		return "sha256:" + payloadDigest, payloadSize, millis
	}
	// Legacy v2 artifact: keep the old canonical JSON digest for compatibility.
	view, err := readLowIR(ctx, p.read, Function{ID: functionID}, p.options.analyzerVersion, p.options.loaderVersion)
	if err != nil {
		return "", 0, millis
	}
	view.Function = Function{}
	view.CacheHit = false
	data, err := json.Marshal(view)
	if err != nil {
		return "", 0, millis
	}
	return digestBytes(data), int64(len(data)), millis
}

func (p *Project) sourceDigest(ctx context.Context, functionID int64, optionsKey string) (string, int64, int64) {
	var digest string
	var size, millis int64
	_ = p.read.QueryRowContext(ctx, `SELECT content_sha256, content_size, parse_millis FROM derived_views
		WHERE function_id = ? AND view = 'source' AND options_key = ? AND analyzer_version = ? AND loader_version = ?`,
		functionID, optionsKey, p.options.analyzerVersion, p.options.loaderVersion).Scan(&digest, &size, &millis)
	if digest != "" {
		digest = "sha256:" + digest
	}
	return digest, size, millis
}

func digestText(text string) string { return digestBytes([]byte(text)) }

func digestBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func viewDigest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// JobResult resolves a succeeded job into its cached view. It never parses.
func (p *Project) JobResult(ctx context.Context, jobID string) (*LiftResult, error) {
	handle, err := p.Job(ctx, jobID)
	if err != nil {
		return nil, err
	}
	return p.JobResultFor(ctx, handle)
}

// JobResultFor resolves a handle, including the synthetic cache-hit handle that
// StartLift returns without a database write.
func (p *Project) JobResultFor(ctx context.Context, handle *JobHandle) (*LiftResult, error) {
	if handle == nil {
		return nil, errors.New("reify project: nil job handle")
	}
	if handle.State != "succeeded" {
		return nil, &JobStateError{Handle: handle}
	}
	fn, err := p.functionByID(ctx, handle.functionID)
	if err != nil {
		return nil, err
	}
	mode, err := normalizeLiftMode(handle.Mode)
	if err != nil {
		return nil, err
	}
	result := &LiftResult{
		TargetID:     handle.TargetID,
		UnitID:       handle.UnitID,
		Mode:         handle.Mode,
		JobID:        handle.JobID,
		CacheHit:     handle.CacheHit,
		ResultDigest: handle.ResultDigest,
		ResultSize:   handle.ResultSize,
		Coverage:     "complete",
		Job:          handle,
	}
	result.Stats.ParseMillis = handle.ParseMillis
	result.Stats.PersistMillis = handle.PersistMillis
	switch mode {
	case LiftASM:
		view, err := readASM(ctx, p.read, *fn, p.options.analyzerVersion, p.options.loaderVersion)
		if err != nil {
			return nil, err
		}
		view.CacheHit = handle.CacheHit
		result.Assembly = view
		result.Text = view.Text
		result.Stats.ParseMillis = view.ParseMillis
		result.Stats.InstructionCount = view.InstructionCount
		result.Stats.ByteCount = view.ByteCount
		result.Stats.TextSize = view.TextSize
		if result.ResultDigest == "" {
			result.ResultDigest = "sha256:" + viewDigest(view.Text)
			result.ResultSize = int64(len(view.Text))
		}
	case LiftLowIR, LiftAll:
		assembly, err := readASM(ctx, p.read, *fn, p.options.analyzerVersion, p.options.loaderVersion)
		if err != nil {
			return nil, err
		}
		assembly.CacheHit = handle.CacheHit
		lowIR, err := readLowIR(ctx, p.read, *fn, p.options.analyzerVersion, p.options.loaderVersion)
		if err != nil {
			return nil, err
		}
		lowIR.CacheHit = handle.CacheHit
		result.Assembly = assembly
		result.LowIR = lowIR
		result.Stats.ParseMillis = lowIR.ParseMillis
		result.Stats.InstructionCount = lowIR.InstructionCount
		result.Stats.BlockCount = lowIR.BlockCount
		result.Stats.ByteCount = assembly.ByteCount
		result.Stats.TextSize = assembly.TextSize
		if result.ResultDigest == "" && mode != LiftAll {
			canonical := *lowIR
			canonical.Function = Function{}
			canonical.CacheHit = false
			data, _ := json.Marshal(canonical)
			result.ResultDigest = digestBytes(data)
			result.ResultSize = int64(len(data))
		}
		if mode == LiftAll {
			source, sourceSize, _, err := readDerivedView(ctx, p.read, fn.ID, p.options.analyzerVersion, p.options.loaderVersion, "source", handle.optionsKey())
			if err != nil {
				result.Coverage = "partial"
				result.Diagnostics = append(result.Diagnostics, "source view is not cached")
			} else {
				sourceMap, _ := readSourceMap(ctx, p.read, fn.ID, p.options.analyzerVersion, p.options.loaderVersion, "source", handle.optionsKey())
				result.Source = &TextView{Function: *fn, View: "source", Text: source, CacheHit: handle.CacheHit, SourceMap: sourceMap}
				result.ResultSize += sourceSize
			}
			if result.ResultDigest == "" {
				asmDigest, asmSize, _ := p.asmDigest(ctx, fn.ID)
				loDigest, loSize, _ := p.lowirDigest(ctx, fn.ID)
				srcDigest, srcSize, _ := p.sourceDigest(ctx, fn.ID, handle.optionsKey())
				result.ResultDigest = digestText("asm:" + asmDigest + "\nlowir:" + loDigest + "\nsource:" + srcDigest)
				result.ResultSize = asmSize + loSize + srcSize
			}
		}
	case LiftSource:
		text, size, millis, err := readDerivedView(ctx, p.read, fn.ID, p.options.analyzerVersion, p.options.loaderVersion, "source", handle.optionsKey())
		if err != nil {
			return nil, err
		}
		sourceMap, _ := readSourceMap(ctx, p.read, fn.ID, p.options.analyzerVersion, p.options.loaderVersion, "source", handle.optionsKey())
		result.Source = &TextView{Function: *fn, View: "source", Text: text, ParseMillis: millis, CacheHit: handle.CacheHit, SourceMap: sourceMap}
		result.Text = text
		result.ResultSize = size
		result.Stats.TextSize = int(size)
		result.Stats.ParseMillis = millis
	case LiftSSAIR:
		text, size, err := p.readJobPayload(ctx, handle.JobID)
		if err != nil {
			return nil, err
		}
		result.Text = text
		result.ResultSize = size
		result.Stats.TextSize = int(size)
		if result.ResultDigest != "" && !strings.HasPrefix(result.ResultDigest, "sha256:") {
			result.ResultDigest = "sha256:" + result.ResultDigest
		}
	}
	if result.ResultDigest == "" {
		result.ResultDigest = digestText(result.Text)
		result.ResultSize = int64(len(result.Text))
	}
	return result, nil
}

// JobStateError tells a caller that a handle exists but its result is not
// available yet (or will never be). Handle carries the state and error code.
type JobStateError struct {
	Handle *JobHandle
}

func (e *JobStateError) Error() string {
	if e.Handle == nil {
		return "reify project: job is not ready"
	}
	if e.Handle.Error != nil {
		return "reify project: job " + e.Handle.JobID + " " + e.Handle.State + ": " + e.Handle.Error.Message
	}
	return "reify project: job " + e.Handle.JobID + " is " + e.Handle.State
}

// WaitJob polls until the job reaches a terminal state or ctx expires. A zero
// interval starts at 50ms and backs off to 500ms.
func (p *Project) WaitJob(ctx context.Context, jobID string, interval time.Duration) (*JobHandle, error) {
	if interval <= 0 {
		interval = 50 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		handle, err := p.Job(ctx, jobID)
		if err != nil {
			return nil, err
		}
		if terminalJobState(handle.State) {
			return handle, nil
		}
		next := interval * 3 / 2
		if next > 500*time.Millisecond {
			next = 500 * time.Millisecond
		}
		if next != interval {
			interval = next
			ticker.Reset(interval)
		}
		select {
		case <-ctx.Done():
			return handle, ctx.Err()
		case <-ticker.C:
		}
	}
}

func terminalJobState(state string) bool {
	switch state {
	case "succeeded", "failed", "timeout", "cancelled":
		return true
	default:
		return false
	}
}

// readJobPayload reads an ssair/async job output stored in the content store.
func (p *Project) readJobPayload(ctx context.Context, jobID string) (string, int64, error) {
	var digest string
	var size int64
	err := p.read.QueryRowContext(ctx, `SELECT result_digest, result_size FROM parse_jobs WHERE job_id = ?`, jobID).Scan(&digest, &size)
	if err != nil {
		return "", 0, fmt.Errorf("reify project: read job payload header: %w", err)
	}
	if digest == "" || size == 0 {
		return "", 0, nil
	}
	text, err := readPayload(ctx, p.read, digest, size)
	if err != nil {
		return "", 0, err
	}
	return text, size, nil
}

func (p *Project) writeJobPayload(ctx context.Context, jobID, content string) (string, int64, error) {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	tx, err := p.write.BeginTx(ctx, nil)
	if err != nil {
		return "", 0, fmt.Errorf("reify project: begin job payload: %w", err)
	}
	defer tx.Rollback()
	digest, err := putPayload(ctx, tx, []byte(content))
	if err != nil {
		return "", 0, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE parse_jobs SET result_digest = ?, result_size = ? WHERE job_id = ?`,
		digest, len(content), jobID); err != nil {
		return "", 0, fmt.Errorf("reify project: record job payload: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", 0, fmt.Errorf("reify project: commit job payload: %w", err)
	}
	return digest, int64(len(content)), nil
}
