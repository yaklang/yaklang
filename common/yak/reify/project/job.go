package project

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// JobHandle is the opaque handle returned by an asynchronous lift. A caller
// persists JobID and polls Status; the project database is the source of
// truth, so the handle survives the process that created it.
type JobHandle struct {
	JobID         string      `json:"job_id"`
	ProjectID     string      `json:"project_id"`
	TargetID      string      `json:"target_id"`
	UnitID        string      `json:"unit_id"`
	Mode          string      `json:"mode"`
	OptionsKey    string      `json:"options_key,omitempty"`
	State         string      `json:"state"`
	Phase         string      `json:"phase"`
	Progress      JobProgress `json:"progress"`
	Attempt       int         `json:"attempt"`
	CacheHit      bool        `json:"cache_hit"`
	ResultDigest  string      `json:"result_digest,omitempty"`
	ResultSize    int64       `json:"result_size,omitempty"`
	ParseMillis   int64       `json:"parse_millis,omitempty"`
	PersistMillis int64       `json:"persist_millis,omitempty"`
	Error         *JobError   `json:"error,omitempty"`
	Worker        *WorkerInfo `json:"worker,omitempty"`
	CreatedAt     int64       `json:"created_at"`
	StartedAt     int64       `json:"started_at,omitempty"`
	FinishedAt    int64       `json:"finished_at,omitempty"`
	DeadlineAt    int64       `json:"deadline_at,omitempty"`

	functionID int64
}

// JobProgress is updated at phase boundaries and, for long parses, every N
// instructions. Total=0 with Indeterminate=true means the worker cannot
// estimate a percentage.
type JobProgress struct {
	Phase         string `json:"phase"`
	Done          int64  `json:"done"`
	Total         int64  `json:"total"`
	Indeterminate bool   `json:"indeterminate"`
	Percent       *int   `json:"percent"`
	Message       string `json:"message,omitempty"`
	UpdatedAt     int64  `json:"updated_at,omitempty"`
}

// JobError maps backend failures to the entry-layer error codes.
type JobError struct {
	Code        string   `json:"code"`
	Message     string   `json:"message"`
	Retryable   bool     `json:"retryable"`
	Diagnostics []string `json:"diagnostics,omitempty"`
}

// WorkerInfo identifies the process that owns a running job.
type WorkerInfo struct {
	PID         int    `json:"pid,omitempty"`
	Host        string `json:"host,omitempty"`
	HeartbeatAt int64  `json:"heartbeat_at,omitempty"`
	Stale       bool   `json:"stale,omitempty"`
}

const jobColumns = `job_id, project_id, function_id, unit_id, mode, options_key, state, phase,
	progress_done, progress_total, indeterminate, message, attempt, cache_hit,
	result_digest, result_size, parse_millis, persist_millis,
	error_code, error_message, retryable, worker_pid, worker_host, heartbeat_at,
	deadline_at, created_at, started_at, finished_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanJobHandle(scanner rowScanner, projectID string) (*JobHandle, error) {
	var (
		job         JobHandle
		progress    JobProgress
		cacheHit    int
		errorCode   string
		errorText   string
		retryable   int
		workerPID   int
		workerHost  string
		heartbeatAt int64
	)
	err := scanner.Scan(&job.JobID, &job.ProjectID, &job.functionID, &job.UnitID, &job.Mode, &job.OptionsKey, &job.State, &job.Phase,
		&progress.Done, &progress.Total, &progress.Indeterminate, &progress.Message, &job.Attempt, &cacheHit,
		&job.ResultDigest, &job.ResultSize, &job.ParseMillis, &job.PersistMillis,
		&errorCode, &errorText, &retryable, &workerPID, &workerHost, &heartbeatAt,
		&job.DeadlineAt, &job.CreatedAt, &job.StartedAt, &job.FinishedAt)
	if err != nil {
		return nil, err
	}
	job.TargetID = TargetID(projectID)
	if job.ResultDigest != "" && !strings.HasPrefix(job.ResultDigest, "sha256:") {
		job.ResultDigest = "sha256:" + job.ResultDigest
	}
	job.CacheHit = cacheHit != 0
	job.Progress = progress
	job.Progress.Phase = job.Phase
	if job.Progress.Phase == "" {
		job.Progress.Phase = "queue"
	}
	job.Progress.UpdatedAt = heartbeatAt
	if job.Progress.Total > 0 {
		percent := int(job.Progress.Done * 100 / job.Progress.Total)
		job.Progress.Percent = &percent
	}
	if errorCode != "" {
		job.Error = &JobError{Code: errorCode, Message: errorText, Retryable: retryable != 0}
	}
	if workerPID != 0 || workerHost != "" {
		job.Worker = &WorkerInfo{PID: workerPID, Host: workerHost, HeartbeatAt: heartbeatAt}
		job.Worker.Stale = heartbeatAt > 0 && nowMillis()-heartbeatAt > 30_000
	}
	return &job, nil
}

func jobNotFound(jobID string) error { return fmt.Errorf("%w: %s", ErrJobNotFound, jobID) }

func cryptoRandRead(buf []byte) (int, error) { return rand.Read(buf) }

func newJobID() (string, error) {
	buf := make([]byte, 12)
	if _, err := cryptoRandRead(buf); err != nil {
		return "", fmt.Errorf("reify project: generate job id: %w", err)
	}
	return "job:" + hex.EncodeToString(buf), nil
}

// Job returns one handle by id. It is a read-only query.
func (p *Project) Job(ctx context.Context, jobID string) (*JobHandle, error) {
	row := p.read.QueryRowContext(ctx, `SELECT `+jobColumns+` FROM parse_jobs WHERE job_id = ?`, jobID)
	handle, err := scanJobHandle(row, p.projectID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, jobNotFound(jobID)
	}
	if err != nil {
		return nil, fmt.Errorf("reify project: read job: %w", err)
	}
	return handle, nil
}

func (p *Project) latestJob(ctx context.Context, functionID int64) (*JobHandle, error) {
	row := p.read.QueryRowContext(ctx, `SELECT `+jobColumns+` FROM parse_jobs WHERE function_id = ? ORDER BY id DESC LIMIT 1`, functionID)
	handle, err := scanJobHandle(row, p.projectID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return handle, nil
}

// ListJobs returns recent jobs, optionally only active ones.
func (p *Project) ListJobs(ctx context.Context, activeOnly bool) ([]*JobHandle, error) {
	query := `SELECT ` + jobColumns + ` FROM parse_jobs`
	args := []any{}
	if activeOnly {
		query += ` WHERE state IN ('queued', 'running', 'cancelling')`
	}
	query += ` ORDER BY id DESC LIMIT 100`
	rows, err := p.read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("reify project: list jobs: %w", err)
	}
	defer rows.Close()
	var handles []*JobHandle
	for rows.Next() {
		handle, err := scanJobHandle(rows, p.projectID)
		if err != nil {
			return nil, fmt.Errorf("reify project: scan job: %w", err)
		}
		handles = append(handles, handle)
	}
	return handles, rows.Err()
}

// CancelJob requests cancellation. A queued job is cancelled immediately; a
// running job is marked cancelling and the worker stops at the next phase.
func (p *Project) CancelJob(ctx context.Context, jobID string) (*JobHandle, error) {
	if p.readOnly {
		return nil, ErrReadOnly
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	tx, err := p.write.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("reify project: begin cancel: %w", err)
	}
	defer tx.Rollback()
	var state string
	if err := tx.QueryRowContext(ctx, `SELECT state FROM parse_jobs WHERE job_id = ?`, jobID).Scan(&state); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, jobNotFound(jobID)
		}
		return nil, fmt.Errorf("reify project: read job state: %w", err)
	}
	switch state {
	case "queued":
		if _, err := tx.ExecContext(ctx, `UPDATE parse_jobs SET state = 'cancelled', phase = 'done', error_code = 'cancelled',
			error_message = 'cancelled before start', finished_at = ? WHERE job_id = ?`, nowMillis(), jobID); err != nil {
			return nil, fmt.Errorf("reify project: cancel queued job: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM parse_claims WHERE job_id = ?`, jobID); err != nil {
			return nil, fmt.Errorf("reify project: release cancelled claim: %w", err)
		}
	case "running":
		if _, err := tx.ExecContext(ctx, `UPDATE parse_jobs SET state = 'cancelling', cancel_requested = 1 WHERE job_id = ?`, jobID); err != nil {
			return nil, fmt.Errorf("reify project: request cancel: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("reify project: commit cancel: %w", err)
	}
	return p.Job(ctx, jobID)
}

// RecoverJobs marks jobs whose worker lease expired as failed worker_lost and
// releases their claims. It never reruns automatically.
func (p *Project) RecoverJobs(ctx context.Context) (int, error) {
	if p.readOnly {
		return 0, ErrReadOnly
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	tx, err := p.write.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("reify project: begin recovery: %w", err)
	}
	defer tx.Rollback()
	now := nowMillis()
	result, err := tx.ExecContext(ctx, `UPDATE parse_jobs SET state = 'failed', phase = 'done',
		error_code = 'worker_lost', error_message = 'worker lease expired', retryable = 1, finished_at = ?
		WHERE state = 'running' AND heartbeat_at > 0 AND heartbeat_at < ?`, now, now-30_000)
	if err != nil {
		return 0, fmt.Errorf("reify project: recover jobs: %w", err)
	}
	count, _ := result.RowsAffected()
	if _, err := tx.ExecContext(ctx, `DELETE FROM parse_claims WHERE lease_expires_at < ?`, now); err != nil {
		return 0, fmt.Errorf("reify project: release expired claims: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("reify project: commit recovery: %w", err)
	}
	return int(count), nil
}

func (p *Project) claimJob(ctx context.Context, jobID string) (bool, error) {
	host, _ := os.Hostname()
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	result, err := p.write.ExecContext(ctx, `UPDATE parse_jobs
		SET state = 'running', phase = 'open_binary', worker_pid = ?, worker_host = ?,
			heartbeat_at = ?, started_at = CASE WHEN started_at = 0 THEN ? ELSE started_at END
		WHERE job_id = ? AND state = 'queued'`,
		os.Getpid(), host, nowMillis(), nowMillis(), jobID)
	if err != nil {
		return false, fmt.Errorf("reify project: claim job: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if affected == 0 {
		return false, ErrJobConflict
	}
	return true, nil
}

// RunJob executes one queued job in the current process. It returns
// ErrJobConflict when another worker already claimed it.
func (p *Project) RunJob(ctx context.Context, jobID string) error {
	if p.readOnly {
		return ErrReadOnly
	}
	return p.runJob(ctx, jobID)
}

func (p *Project) runJob(ctx context.Context, jobID string) error {
	claimed, err := p.claimJob(ctx, jobID)
	if err != nil {
		return err
	}
	if !claimed {
		return ErrJobConflict
	}
	handle, err := p.Job(ctx, jobID)
	if err != nil {
		return err
	}
	deadline := time.UnixMilli(handle.DeadlineAt)
	jobCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()

	stopHeartbeat := make(chan struct{})
	heartbeatDone := make(chan struct{})
	go func() {
		defer close(heartbeatDone)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopHeartbeat:
				return
			case <-jobCtx.Done():
				return
			case <-ticker.C:
				var cancelRequested int
				p.renewJobLease(jobID)
				_ = p.read.QueryRow(`SELECT cancel_requested FROM parse_jobs WHERE job_id = ?`, jobID).Scan(&cancelRequested)
				if cancelRequested != 0 {
					cancel()
				}
			}
		}
	}()
	defer func() {
		close(stopHeartbeat)
		<-heartbeatDone
	}()

	outcome, runErr := p.executeJob(jobCtx, handle, func(phase string, done, total int64, message string) {
		p.updateJobProgress(jobCtx, jobID, phase, done, total, message)
	})
	// The job context may already be canceled at the deadline; the terminal
	// state must still be recorded, so do not reuse that context.
	stateCtx, stateCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer stateCancel()
	if runErr == nil {
		runErr = p.finishJob(stateCtx, jobID, outcome)
	} else {
		p.failJob(stateCtx, jobID, runErr)
	}
	return runErr
}

// renewJobLease updates both lease rows through the single writer connection.
// The heartbeat goroutine must take writeMu; p.write has MaxOpenConns(1), so a
// bare Exec can otherwise race a transaction and block the worker.
func (p *Project) renewJobLease(jobID string) {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	now := nowMillis()
	_, _ = p.write.Exec(`UPDATE parse_jobs SET heartbeat_at = ? WHERE job_id = ?`, now, jobID)
	_, _ = p.write.Exec(`UPDATE parse_claims SET lease_expires_at = ? WHERE job_id = ?`, now+30_000, jobID)
}

type jobOutcome struct {
	cacheHit      bool
	resultDigest  string
	resultSize    int64
	parseMillis   int64
	persistMillis int64
	stats         LiftStats
	diagnostics   []string
}

func (p *Project) executeJob(ctx context.Context, handle *JobHandle, progress func(string, int64, int64, string)) (jobOutcome, error) {
	fn, err := p.functionByID(ctx, handle.functionID)
	if err != nil {
		return jobOutcome{}, err
	}
	mode, err := normalizeLiftMode(handle.Mode)
	if err != nil {
		return jobOutcome{}, err
	}
	if handle.CacheHit {
		return jobOutcome{cacheHit: true, resultDigest: handle.ResultDigest, resultSize: handle.ResultSize, parseMillis: handle.ParseMillis}, nil
	}
	progress("open_binary", 0, 0, "opening "+p.binary.Filename)
	outcome := jobOutcome{}
	switch mode {
	case LiftASM:
		if err := p.analyzeFunction(ctx, fn, LayerAssembly, progress, &outcome); err != nil {
			return outcome, err
		}
		outcome.resultDigest, outcome.resultSize, _ = p.asmDigest(ctx, fn.ID)
	case LiftLowIR:
		if err := p.analyzeFunction(ctx, fn, LayerLowIR, progress, &outcome); err != nil {
			return outcome, err
		}
		outcome.resultDigest, outcome.resultSize, _ = p.lowirDigest(ctx, fn.ID)
	case LiftSource:
		if err := p.analyzeFunction(ctx, fn, LayerSource, progress, &outcome); err != nil {
			return outcome, err
		}
		outcome.resultDigest, outcome.resultSize, _ = p.sourceDigest(ctx, fn.ID, handle.optionsKey())
	case LiftAll:
		if err := p.analyzeFunction(ctx, fn, LayerLowIR, progress, &outcome); err != nil {
			return outcome, err
		}
		if err := p.analyzeFunction(ctx, fn, LayerSource, progress, &outcome); err != nil {
			return outcome, err
		}
		asmDigest, asmSize, _ := p.asmDigest(ctx, fn.ID)
		loDigest, loSize, _ := p.lowirDigest(ctx, fn.ID)
		srcDigest, srcSize, _ := p.sourceDigest(ctx, fn.ID, handle.optionsKey())
		outcome.resultDigest = digestText("asm:" + asmDigest + "\nlowir:" + loDigest + "\nsource:" + srcDigest)
		outcome.resultSize = asmSize + loSize + srcSize
	case LiftSSAIR:
		progress("render", 0, 0, "rendering SSAIR")
		view, err := p.SSAIR(ctx, fmt.Sprintf("0x%x", fn.Address))
		if err != nil {
			return outcome, err
		}
		digest, size, err := p.writeJobPayload(ctx, handle.JobID, view.Text)
		if err != nil {
			return outcome, err
		}
		outcome.resultDigest, outcome.resultSize = digest, size
		outcome.stats.TextSize = int(size)
	}
	outcome.stats.ParseMillis = outcome.parseMillis
	outcome.stats.PersistMillis = outcome.persistMillis
	return outcome, nil
}

func (p *Project) updateJobProgress(ctx context.Context, jobID, phase string, done, total int64, message string) {
	if p.write == nil || ctx.Err() != nil {
		return
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	indeterminate := total == 0
	now := nowMillis()
	_, err := p.write.ExecContext(ctx, `UPDATE parse_jobs SET phase = ?, progress_done = ?, progress_total = ?,
		indeterminate = ?, message = ?, heartbeat_at = ? WHERE job_id = ?`,
		phase, done, total, indeterminate, message, now, jobID)
	if err != nil {
		return
	}
	_, _ = p.write.ExecContext(ctx, `UPDATE parse_claims SET lease_expires_at = ? WHERE job_id = ?`, now+30_000, jobID)
}

func (p *Project) finishJob(ctx context.Context, jobID string, outcome jobOutcome) error {
	payload, _ := json.Marshal(map[string]any{
		"cache_hit":      outcome.cacheHit,
		"parse_millis":   outcome.parseMillis,
		"persist_millis": outcome.persistMillis,
		"stats":          outcome.stats,
	})
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	tx, err := p.write.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("reify project: begin job finish: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE parse_jobs SET state = 'succeeded', phase = 'done',
		cache_hit = ?, result_digest = ?, result_size = ?, parse_millis = ?, persist_millis = ?,
		result_json = ?, finished_at = ?, heartbeat_at = ? WHERE job_id = ?`,
		boolInt(outcome.cacheHit), outcome.resultDigest, outcome.resultSize, outcome.parseMillis,
		outcome.persistMillis, string(payload), nowMillis(), nowMillis(), jobID); err != nil {
		return fmt.Errorf("reify project: finish job: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM parse_claims WHERE job_id = ?`, jobID); err != nil {
		return fmt.Errorf("reify project: release job claim: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("reify project: commit job finish: %w", err)
	}
	return nil
}

func (p *Project) failJob(ctx context.Context, jobID string, runErr error) {
	code, retryable := jobErrorCode(runErr)
	state := "failed"
	switch {
	case errors.Is(runErr, context.DeadlineExceeded):
		state = "timeout"
	case errors.Is(runErr, context.Canceled):
		state = "cancelled"
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	tx, err := p.write.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	_, _ = tx.ExecContext(ctx, `UPDATE parse_jobs SET state = ?, phase = 'done', error_code = ?, error_message = ?,
		retryable = ?, finished_at = ?, heartbeat_at = ? WHERE job_id = ?`,
		state, code, runErr.Error(), boolInt(retryable), nowMillis(), nowMillis(), jobID)
	_, _ = tx.ExecContext(ctx, `DELETE FROM parse_claims WHERE job_id = ?`, jobID)
	_ = tx.Commit()
}

func jobErrorCode(err error) (string, bool) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout", true
	case errors.Is(err, context.Canceled):
		return "cancelled", false
	case errors.Is(err, ErrNoFunction):
		return "unit_not_found", false
	case errors.Is(err, ErrSourceUnavailable):
		return "input_not_found", true
	case errors.Is(err, ErrUnsupportedSchema):
		return "backend_failed", false
	}
	var queryErr *QueryError
	if errors.As(err, &queryErr) {
		return "usage_error", false
	}
	return "backend_failed", true
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

// RunWorker consumes queued jobs until ctx ends, or until the queue is empty
// when once is true.
func (p *Project) RunWorker(ctx context.Context, once bool) error {
	if p.readOnly {
		return ErrReadOnly
	}
	if _, err := p.RecoverJobs(ctx); err != nil {
		return err
	}
	timer := time.NewTimer(200 * time.Millisecond)
	defer timer.Stop()
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	sleepBackoff := func(d time.Duration) bool {
		timer.Reset(d)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return false
		case <-timer.C:
			return true
		}
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		jobID, err := p.nextQueuedJob(ctx)
		if err != nil {
			return err
		}
		if jobID == "" {
			if once {
				return nil
			}
			if !sleepBackoff(200 * time.Millisecond) {
				return nil
			}
			continue
		}
		if err := p.runJob(ctx, jobID); err != nil {
			if errors.Is(err, ErrJobConflict) {
				// Avoid spinning CPU at 100% when another worker holds the claim.
				if !sleepBackoff(50 * time.Millisecond) {
					return nil
				}
			}
			// A failed job is recorded; keep serving the queue.
			continue
		}
	}
}

func (p *Project) nextQueuedJob(ctx context.Context) (string, error) {
	var jobID string
	err := p.read.QueryRowContext(ctx, `SELECT job_id FROM parse_jobs WHERE state = 'queued' ORDER BY id LIMIT 1`).Scan(&jobID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reify project: read queued job: %w", err)
	}
	return jobID, nil
}

func (h *JobHandle) optionsKey() string {
	if h != nil && h.OptionsKey != "" {
		return h.OptionsKey
	}
	return "default"
}

func (p *Project) analyzeFunction(ctx context.Context, fn *Function, layer Layer, progress func(string, int64, int64, string), outcome *jobOutcome) error {
	if progress != nil {
		progress("parse", 0, 0, "parsing "+fn.Name)
	}
	started := time.Now()
	request := AnalyzeRequest{
		BinaryPath:   p.binary.SourcePath,
		SourceSize:   p.binary.SourceSize,
		SourceSample: p.binary.SourceSample,
		Function:     *fn,
		Layer:        layer,
	}
	_, isDefaultAnalyzer := p.options.analyzer.(defaultAnalyzer)
	var result *AnalyzeResult
	var err error
	if ProjectShareViewsEnabled && isDefaultAnalyzer && (layer == LayerLowIR || layer == LayerSource) {
		artifact, release, acqErr := p.acquireArtifact(ctx)
		if acqErr != nil {
			return acqErr
		}
		defer release()
		parsed, parseErr := p.getOrParseFunction(ctx, artifact, *fn)
		if parseErr != nil {
			return parseErr
		}
		if layer == LayerLowIR {
			result = &AnalyzeResult{
				Layer:            LayerLowIR,
				AssemblyText:     parsed.Assembly,
				InstructionCount: disassemblyInstructionCount(parsed),
				ByteCount:        int(fn.Size),
				LowIR:            parsed.IR,
				Diagnostics:      parsed.Diagnostics,
			}
		} else {
			result, err = p.renderSourceFromParsed(ctx, artifact, *fn, parsed)
		}
	} else {
		// Every layer decodes from the one shared image. A source render that
		// opens the binary itself re-parses 100MB+ of image once per function.
		artifact, release, acqErr := p.acquireArtifact(ctx)
		if acqErr != nil {
			return acqErr
		}
		defer release()
		request.Artifact = artifact
		result, err = p.options.analyzer.Analyze(ctx, request)
	}
	if err != nil {
		return err
	}
	outcome.parseMillis += time.Since(started).Milliseconds()
	if progress != nil {
		progress("persist", 0, 0, "storing "+string(layerName(layer)))
	}
	persistStarted := time.Now()
	if err := p.persistAnalysis(ctx, fn, result, time.Since(started).Milliseconds()); err != nil {
		return err
	}
	outcome.persistMillis += time.Since(persistStarted).Milliseconds()
	return nil
}

func layerName(layer Layer) string {
	switch layer {
	case LayerAssembly:
		return "assembly"
	case LayerLowIR:
		return "lowir"
	case LayerSource:
		return "source"
	default:
		return "layer"
	}
}
