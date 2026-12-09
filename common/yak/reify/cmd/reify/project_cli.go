package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify/project"
)

func withProjectReadOnly(common *commonFlags, args []string) (*project.Project, []string, error) {
	if len(args) == 0 {
		return nil, nil, errors.New("a project id is required")
	}
	store, err := openStore(common.store)
	if err != nil {
		return nil, nil, err
	}
	handle, err := store.OpenID(context.Background(), args[0], project.WithReadOnly())
	if err != nil {
		return nil, nil, err
	}
	return handle, args[1:], nil
}

func runIndex(args []string) error {
	flags := flag.NewFlagSet("index", flag.ContinueOnError)
	common := &commonFlags{store: project.DefaultStoreDir()}
	flags.StringVar(&common.store, "store", common.store, "project store directory")
	flags.BoolVar(&common.json, "json", false, "emit JSON")
	name := flags.String("name", "", "exact function name")
	contains := flags.String("contains", "", "substring of the function name")
	limit := flags.Int("limit", 50, "page size (max 500)")
	offset := flags.Int("offset", 0, "zero-based row offset")
	cursor := flags.String("cursor", "", "keyset cursor from a previous page")
	if err := parseInterspersed(flags, args); err != nil {
		return err
	}
	handle, rest, err := withProjectReadOnly(common, flags.Args())
	if err != nil {
		return err
	}
	defer handle.Close()
	if len(rest) != 0 {
		return errors.New("index takes only a project id")
	}
	page, err := handle.Units(context.Background(), project.UnitQuery{
		Name: *name, NameContains: *contains, Limit: *limit, Offset: *offset, Cursor: *cursor,
	})
	if err != nil {
		return err
	}
	if common.json {
		return printJSON(page)
	}
	fmt.Printf("%-58s  %-10s  %-8s  %-5s  %-5s  %s\n", "UNIT", "ADDRESS", "SIZE", "ASM", "LOWIR", "NAME")
	for _, unit := range page.Units {
		fmt.Printf("%-58s  %-10s  %-8d  %-5v  %-5v  %s\n", unit.UnitID, unit.Address, unit.Size,
			unit.Parsed.Assembly, unit.Parsed.LowIR, unit.Name)
	}
	fmt.Printf("page: offset=%d limit=%d returned=%d has_more=%v\n", page.Page.Offset, page.Page.Limit,
		page.Page.Returned, page.Page.HasMore)
	if page.Page.NextCursor != "" {
		fmt.Println("next_cursor:", page.Page.NextCursor)
	}
	return nil
}

func runShow(args []string) error {
	flags := flag.NewFlagSet("show", flag.ContinueOnError)
	common := &commonFlags{store: project.DefaultStoreDir()}
	flags.StringVar(&common.store, "store", common.store, "project store directory")
	flags.BoolVar(&common.json, "json", false, "emit JSON")
	meta := flags.Bool("meta", false, "show unit metadata without parsing")
	include := flags.String("include", "layout,xrefs", "layout,xrefs,fields,strings (unsupported fields are explicit)")
	if err := parseInterspersed(flags, args); err != nil {
		return err
	}
	if flags.NArg() == 0 {
		return errors.New("show needs a project id")
	}
	projectID := flags.Arg(0)
	if flags.NArg() == 1 {
		handle, _, err := withProjectReadOnly(common, []string{projectID})
		if err != nil {
			return err
		}
		defer handle.Close()
		page, err := handle.Overview(context.Background())
		if err != nil {
			return err
		}
		if common.json {
			return printJSON(page)
		}
		printOverview(page)
		return nil
	}
	if flags.NArg() != 2 {
		return errors.New("show takes a project id and an optional unit id, name, or address")
	}
	ref := flags.Arg(1)
	if *meta {
		handle, _, err := withProjectReadOnly(common, []string{projectID})
		if err != nil {
			return err
		}
		defer handle.Close()
		detail, err := handle.ShowUnit(context.Background(), ref)
		if err != nil {
			return err
		}
		if common.json {
			return printJSON(detail)
		}
		printUnitDetail(detail, *include)
		return nil
	}
	handle, _, err := withProject(common, []string{projectID}, true)
	if err != nil {
		return err
	}
	defer handle.Close()
	content, err := handle.FunctionContent(context.Background(), ref)
	if err != nil {
		return err
	}
	if common.json {
		return printJSON(content)
	}
	printFunctionContent(content)
	return nil
}

func printOverview(page *project.UnitPage) {
	fmt.Printf("target:     %s\n", page.TargetID)
	fmt.Printf("binary:     %s\n", page.Binary.Filename)
	fmt.Printf("path:       %s\n", page.Binary.SourcePath)
	fmt.Printf("hash:       %s (%d bytes)\n", page.Binary.SHA256, page.Binary.SourceSize)
	fmt.Printf("format:     %s %s/%s, %d bit, %s\n", page.Binary.Format, page.Binary.OS,
		page.Binary.Architecture, page.Binary.Bits, page.Binary.ByteOrder)
	fmt.Printf("sections:   %d\n", len(page.Sections))
	for _, section := range page.Sections {
		fmt.Printf("  0x%-10x  %-10d  %-10d  %s\n", section.VirtualAddress, section.FileSize,
			section.MemorySize, section.Name)
	}
	fmt.Println()
	fmt.Printf("%-58s  %-10s  %-8s  %s\n", "UNIT", "ADDRESS", "SIZE", "NAME")
	for _, unit := range page.Units {
		fmt.Printf("%-58s  %-10s  %-8d  %s\n", unit.UnitID, unit.Address, unit.Size, unit.Name)
	}
	fmt.Printf("page: offset=%d limit=%d returned=%d has_more=%v total=%v\n", page.Page.Offset,
		page.Page.Limit, page.Page.Returned, page.Page.HasMore, page.Page.Total)
	if page.Page.NextCursor != "" {
		fmt.Println("next_cursor:", page.Page.NextCursor)
	}
}

func printUnitDetail(detail *project.UnitDetail, include string) {
	unit := detail.Unit
	fmt.Printf("unit:        %s\n", unit.UnitID)
	fmt.Printf("target:      %s\n", unit.TargetID)
	fmt.Printf("function:    %s @ %s (size %d)\n", unit.Name, unit.Address, unit.Size)
	fmt.Printf("range:       %s\n", unit.Range.Kind)
	if detail.Layout != nil {
		fmt.Printf("layout:      %s file+0x%x (%d bytes, exec=%v)\n", detail.Layout.Section,
			detail.Layout.FileOffset, detail.Layout.BytesAvailable, detail.Layout.Executable)
	}
	fmt.Printf("cache:       asm=%s lowir=%s source=%s\n", unit.Cache.Assembly.State,
		unit.Cache.LowIR.State, unit.Cache.Source.State)
	fmt.Printf("xrefs:       %s (%s)\n", detail.XRefs.Status, detail.XRefs.Reason)
	if detail.LatestJob != nil {
		fmt.Printf("latest job:  %s %s %s\n", detail.LatestJob.JobID, detail.LatestJob.State, detail.LatestJob.Phase)
	}
	if include != "" {
		fmt.Println("include:    ", include)
	}
}

func printFunctionContent(view *project.FunctionView) {
	fmt.Printf("unit:        %s\n", project.FunctionUnitID(view.Function))
	fmt.Printf("function:    %s @ 0x%x (size %d)\n", view.Function.Name, view.Function.Address, view.Function.Size)
	if view.Assembly != nil {
		fmt.Printf("assembly:    %d instructions, %d bytes\n", view.Assembly.InstructionCount, view.Assembly.ByteCount)
	}
	if view.LowIR != nil {
		fmt.Printf("lowir:       %d blocks, %d instructions, %d values\n", view.LowIR.BlockCount,
			view.LowIR.InstructionCount, view.LowIR.ValueCount)
	}
	fmt.Printf("cache_hit:   %v\n", view.CacheHit)
	if view.Assembly != nil && view.Assembly.Text != "" {
		fmt.Println("\n--- assembly ---")
		fmt.Print(view.Assembly.Text)
	}
}

func runLift(args []string) error {
	flags := flag.NewFlagSet("lift", flag.ContinueOnError)
	common := &commonFlags{store: project.DefaultStoreDir()}
	flags.StringVar(&common.store, "store", common.store, "project store directory")
	flags.BoolVar(&common.json, "json", false, "emit JSON")
	mode := flags.String("mode", "lowir", "asm|lowir|source|ssair|all")
	wait := flags.Bool("wait", false, "run the job locally and wait")
	timeout := flags.Duration("timeout", 30*time.Second, "wait timeout (the job keeps running)")
	jobTimeout := flags.Duration("job-timeout", 0, "hard job deadline (0 = mode default)")
	jobID := flags.String("job", "", "fetch an existing job instead of creating one")
	force := flags.Bool("force", false, "parse even when the cache is valid")
	maxBytes := flags.Int64("max-bytes", 0, "truncate returned text and report page")
	if err := parseInterspersed(flags, args); err != nil {
		return err
	}

	if *jobID != "" {
		handle, rest, err := withProjectReadOnly(common, flags.Args())
		if err != nil {
			return err
		}
		defer handle.Close()
		if len(rest) != 0 {
			return errors.New("lift --job takes only a project id")
		}
		return printLiftJob(context.Background(), handle, *jobID, *wait, *timeout, *maxBytes, common.json)
	}

	// Try the read-only handle first: a cache hit must not open a writer or
	// write a job row. A miss returns ErrReadOnly and is retried with a writer.
	handle, rest, err := withProjectReadOnly(common, flags.Args())
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		handle.Close()
		return errors.New("lift needs a project id and a unit id, name, or address")
	}
	normalized, err := normalizeCLIMode(*mode)
	if err != nil {
		handle.Close()
		return err
	}
	var options []project.LiftOption
	if *force {
		options = append(options, project.WithLiftForce())
	}
	if *jobTimeout > 0 {
		options = append(options, project.WithLiftTimeout(*jobTimeout))
	}
	started := time.Now()
	job, err := handle.StartLift(context.Background(), rest[0], normalized, options...)
	if errors.Is(err, project.ErrReadOnly) {
		handle.Close()
		handle, rest, err = withProject(common, flags.Args(), true)
		if err != nil {
			return err
		}
		if len(rest) != 1 {
			handle.Close()
			return errors.New("lift needs a project id and a unit id, name, or address")
		}
		job, err = handle.StartLift(context.Background(), rest[0], normalized, options...)
	}
	if err != nil {
		handle.Close()
		return err
	}
	defer handle.Close()
	if job.State == "succeeded" {
		return printJobOrResult(context.Background(), handle, job, *maxBytes, common.json, time.Since(started))
	}
	if *wait {
		ctx, cancel := context.WithTimeout(context.Background(), *timeout)
		defer cancel()
		if err := handle.RunJob(ctx, job.JobID); err != nil && !errors.Is(err, project.ErrJobConflict) &&
			!errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
			return err
		}
		waited, err := handle.WaitJob(ctx, job.JobID, 0)
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		if waited != nil {
			job = waited
		}
		return printJobOrResult(ctx, handle, job, *maxBytes, common.json, time.Since(started))
	}
	// Async path: make sure a worker exists, then return the handle immediately.
	if err := ensureWorker(common.store, handle.ID()); err != nil {
		fmt.Fprintln(os.Stderr, "warning: worker not started:", err)
	}
	return printJobOrResult(context.Background(), handle, job, *maxBytes, common.json, time.Since(started))
}

func normalizeCLIMode(value string) (project.LiftMode, error) {
	switch project.LiftMode(strings.ToLower(strings.TrimSpace(value))) {
	case project.LiftASM:
		return project.LiftASM, nil
	case project.LiftLowIR:
		return project.LiftLowIR, nil
	case project.LiftSource:
		return project.LiftSource, nil
	case project.LiftSSAIR:
		return project.LiftSSAIR, nil
	case project.LiftAll:
		return project.LiftAll, nil
	default:
		return "", fmt.Errorf("unknown mode %q (want asm|lowir|source|ssair|all)", value)
	}
}

func printLiftJob(ctx context.Context, handle *project.Project, jobID string, wait bool, timeout time.Duration, maxBytes int64, asJSON bool) error {
	if wait {
		waitCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		job, err := handle.WaitJob(waitCtx, jobID, 0)
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		if job != nil {
			return printJobOrResult(waitCtx, handle, job, maxBytes, asJSON, 0)
		}
	}
	job, err := handle.Job(ctx, jobID)
	if err != nil {
		return err
	}
	return printJobOrResult(ctx, handle, job, maxBytes, asJSON, 0)
}

func printJobOrResult(ctx context.Context, handle *project.Project, job *project.JobHandle, maxBytes int64, asJSON bool, elapsed time.Duration) error {
	if job.State == "succeeded" {
		result, err := handle.JobResultFor(ctx, job)
		if err == nil {
			if maxBytes > 0 {
				truncateLiftResult(result, maxBytes)
			}
			if asJSON {
				return printJSON(map[string]any{"result": result, "job": job, "elapsed_ms": elapsed.Milliseconds()})
			}
			printLiftResult(result)
			return nil
		}
	}
	if asJSON {
		return printJSON(map[string]any{"job": job, "elapsed_ms": elapsed.Milliseconds()})
	}
	fmt.Printf("job:      %s\n", job.JobID)
	fmt.Printf("state:    %s (%s)\n", job.State, job.Phase)
	fmt.Printf("target:   %s\n", job.TargetID)
	fmt.Printf("unit:     %s\n", job.UnitID)
	fmt.Printf("progress: %s\n", formatProgress(job.Progress))
	if job.Error != nil {
		fmt.Printf("error:    %s: %s (retryable=%v)\n", job.Error.Code, job.Error.Message, job.Error.Retryable)
	}
	fmt.Printf("poll:     reify-project job status %s %s --store %s\n", job.ProjectID, job.JobID, handle.DatabasePath())
	return nil
}

func formatProgress(progress project.JobProgress) string {
	if progress.Percent != nil {
		return fmt.Sprintf("%s %d%% (%d/%d) %s", progress.Phase, *progress.Percent, progress.Done, progress.Total, progress.Message)
	}
	return fmt.Sprintf("%s %s", progress.Phase, progress.Message)
}

func printLiftResult(result *project.LiftResult) {
	_ = writeLiftResult(os.Stdout, result)
}

func writeLiftResult(w io.Writer, result *project.LiftResult) error {
	if _, err := fmt.Fprintf(w, "unit:      %s\nmode:      %s\njob:       %s\n", result.UnitID, result.Mode, result.JobID); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "cache:     %v (parse %d ms, persist %d ms)\ndigest:    %s (%d bytes)\n",
		result.CacheHit, result.Stats.ParseMillis, result.Stats.PersistMillis, result.ResultDigest, result.ResultSize); err != nil {
		return err
	}
	if result.Page != nil && result.Page.Truncated {
		if _, err := fmt.Fprintf(w, "page:      %d/%d bytes (truncated)\n", result.Page.Returned, result.Page.Total); err != nil {
			return err
		}
	}
	if result.Text != "" {
		if _, err := fmt.Fprintln(w, "\n--- text ---"); err != nil {
			return err
		}
		if _, err := fmt.Fprint(w, result.Text); err != nil {
			return err
		}
		if !strings.HasSuffix(result.Text, "\n") {
			if _, err := fmt.Fprintln(w); err != nil {
				return err
			}
		}
	}
	if result.LowIR != nil {
		if _, err := fmt.Fprintf(w, "\n--- lowir ---\n%d blocks, %d instructions, %d values\n", result.LowIR.BlockCount,
			result.LowIR.InstructionCount, result.LowIR.ValueCount); err != nil {
			return err
		}
	}
	return nil
}

func truncateLiftResult(result *project.LiftResult, limit int64) {
	if limit <= 0 || result == nil {
		return
	}
	text := result.Text
	total := int64(len(text))
	if total <= limit {
		return
	}
	result.Text = text[:limit]
	result.Page = &project.TextPage{Limit: limit, Returned: limit, Total: total, Truncated: true}
}

func runJobCommand(args []string) error {
	if len(args) == 0 {
		return errors.New("job needs status|wait|result|cancel|list")
	}
	sub := args[0]
	flags := flag.NewFlagSet("job "+sub, flag.ContinueOnError)
	common := &commonFlags{store: project.DefaultStoreDir()}
	flags.StringVar(&common.store, "store", common.store, "project store directory")
	flags.BoolVar(&common.json, "json", false, "emit JSON")
	timeout := flags.Duration("timeout", 30*time.Second, "wait timeout")
	active := flags.Bool("active", false, "only active jobs")
	maxBytes := flags.Int64("max-bytes", 0, "truncate returned text")
	if err := parseInterspersed(flags, args[1:]); err != nil {
		return err
	}
	positional := flags.Args()
	if len(positional) == 0 {
		return errors.New("a project id is required")
	}
	store, err := openStore(common.store)
	if err != nil {
		return err
	}
	readOnly := sub == "status" || sub == "wait" || sub == "result" || sub == "list"
	var handle *project.Project
	if readOnly {
		handle, err = store.OpenID(context.Background(), positional[0], project.WithReadOnly())
	} else {
		handle, err = store.OpenID(context.Background(), positional[0])
	}
	if err != nil {
		return err
	}
	defer handle.Close()
	switch sub {
	case "list":
		jobs, err := handle.ListJobs(context.Background(), *active)
		if err != nil {
			return err
		}
		if common.json {
			return printJSON(jobs)
		}
		for _, job := range jobs {
			fmt.Printf("%-32s  %-10s  %-10s  %s\n", job.JobID, job.State, job.Phase, job.UnitID)
		}
		return nil
	case "status", "wait", "result", "cancel":
		if len(positional) < 2 {
			return errors.New("a job id is required")
		}
		jobID := positional[1]
		switch sub {
		case "cancel":
			job, err := handle.CancelJob(context.Background(), jobID)
			if err != nil {
				return err
			}
			if common.json {
				return printJSON(job)
			}
			fmt.Printf("cancel: %s %s\n", job.JobID, job.State)
			return nil
		case "wait":
			ctx, cancel := context.WithTimeout(context.Background(), *timeout)
			defer cancel()
			job, err := handle.WaitJob(ctx, jobID, 0)
			if err != nil && !errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			if job == nil {
				return errors.New("no job state")
			}
			if common.json {
				return printJSON(job)
			}
			fmt.Printf("%s %s %s\n", job.JobID, job.State, job.Phase)
			return nil
		case "result":
			return printLiftJob(context.Background(), handle, jobID, false, *timeout, *maxBytes, common.json)
		default: // status
			job, err := handle.Job(context.Background(), jobID)
			if err != nil {
				return err
			}
			if common.json {
				return printJSON(job)
			}
			fmt.Printf("job:      %s\nstate:    %s (%s)\nprogress: %s\n", job.JobID, job.State, job.Phase, formatProgress(job.Progress))
			if job.Error != nil {
				fmt.Printf("error:    %s: %s\n", job.Error.Code, job.Error.Message)
			}
			return nil
		}
	default:
		return fmt.Errorf("unknown job subcommand %q", sub)
	}
}

func runWorkerCommand(args []string) error {
	if len(args) == 0 {
		return errors.New("worker needs run|start|status|stop")
	}
	sub := args[0]
	flags := flag.NewFlagSet("worker "+sub, flag.ContinueOnError)
	storeDir := flags.String("store", project.DefaultStoreDir(), "project store directory")
	projectID := flags.String("project", "", "project id (default: any project in the store)")
	once := flags.Bool("once", false, "process the current queue and exit")
	poll := flags.Duration("poll", 200*time.Millisecond, "idle poll interval")
	if err := parseInterspersed(flags, args[1:]); err != nil {
		return err
	}
	switch sub {
	case "run":
		return runWorkerLoop(*storeDir, *projectID, *once, *poll)
	case "start":
		if *projectID == "" {
			return errors.New("worker start needs --project")
		}
		return ensureWorker(*storeDir, *projectID)
	case "status":
		running, pid := workerRunning(*storeDir)
		fmt.Printf("running: %v\n", running)
		if pid != 0 {
			fmt.Printf("pid:     %d\n", pid)
		}
		return nil
	case "stop":
		return stopWorker(*storeDir)
	default:
		return fmt.Errorf("unknown worker subcommand %q", sub)
	}
}

func runWorkerLoop(storeDir, projectID string, once bool, poll time.Duration) error {
	store, err := openStore(storeDir)
	if err != nil {
		return err
	}
	lock, err := acquireWorkerLock(storeDir)
	if err != nil {
		// Another worker owns the store; this is not an error.
		fmt.Fprintln(os.Stderr, "worker already running:", err)
		return nil
	}
	defer releaseWorkerLock(lock)
	writeWorkerPID(storeDir, os.Getpid())
	defer removeWorkerPID(storeDir)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	runner := func(id string) error {
		handle, err := store.OpenID(ctx, id)
		if err != nil {
			return err
		}
		defer handle.Close()
		return handle.RunWorker(ctx, once)
	}
	if projectID != "" {
		return runner(projectID)
	}
	// Serve every project in the store. The queue is per project database.
	for {
		if ctx.Err() != nil {
			return nil
		}
		summaries, err := store.List(ctx)
		if err != nil {
			return err
		}
		found := false
		for _, summary := range summaries {
			handle, err := store.OpenID(ctx, summary.ProjectID)
			if err != nil {
				continue
			}
			queued, _ := handle.ListJobs(ctx, true)
			if len(queued) == 0 {
				handle.Close()
				continue
			}
			found = true
			err = handle.RunWorker(ctx, once)
			handle.Close()
			if err != nil {
				return err
			}
			if once {
				continue
			}
		}
		if once && !found {
			return nil
		}
		if once {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(poll):
		}
	}
}

const workerLockName = "worker.lock"
const workerPIDName = "worker.pid"

func acquireWorkerLock(storeDir string) (*os.File, error) {
	if err := os.MkdirAll(storeDir, 0o700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(storeDir, workerLockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

func releaseWorkerLock(file *os.File) {
	if file == nil {
		return
	}
	_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	_ = file.Close()
}

func writeWorkerPID(storeDir string, pid int) {
	_ = os.WriteFile(filepath.Join(storeDir, workerPIDName), []byte(strconv.Itoa(pid)), 0o600)
}

func removeWorkerPID(storeDir string) {
	_ = os.Remove(filepath.Join(storeDir, workerPIDName))
}

func workerRunning(storeDir string) (bool, int) {
	file, err := os.OpenFile(filepath.Join(storeDir, workerLockName), os.O_RDWR, 0o600)
	if err != nil {
		return false, 0
	}
	defer file.Close()
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
		_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		return false, 0
	}
	pid := 0
	if data, err := os.ReadFile(filepath.Join(storeDir, workerPIDName)); err == nil {
		pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
	}
	return true, pid
}

func ensureWorker(storeDir, projectID string) error {
	if running, _ := workerRunning(storeDir); running {
		return nil
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	logPath := filepath.Join(storeDir, "worker.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer logFile.Close()
	cmd := exec.Command(executable, "worker", "run", "--store", storeDir, "--project", projectID)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func stopWorker(storeDir string) error {
	_, pid := workerRunning(storeDir)
	if pid == 0 {
		return errors.New("worker is not running or has no pid file")
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	if err := process.Signal(syscall.SIGTERM); err != nil {
		return err
	}
	fmt.Printf("stop: sent SIGTERM to %d\n", pid)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if running, _ := workerRunning(storeDir); !running {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("worker did not exit within 5s")
}

var _ = json.Marshal
