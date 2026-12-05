// Incident collection agent exposes a small authenticated API around the
// read-only Windows/Linux collection scripts. It never accepts shell commands.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed collect_windows.ps1 collect_linux.sh
var collectionScripts embed.FS

const (
	agentVersion      = "0.4.0"
	maxRequestBytes   = 4096
	maxBundleBytes    = 64 << 20
	maxConcurrentJobs = 1
	maxStoredJobs     = 3
	jobRetention      = time.Hour
	collectorTimeout  = 10 * time.Minute
)

type job struct {
	ID                string    `json:"job_id"`
	Status            string    `json:"status"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
	Error             string    `json:"error,omitempty"`
	EvidenceDirectory string    `json:"evidence_directory,omitempty"`
	ArchivePath       string    `json:"archive_path,omitempty"`
	ArchiveSHA256     string    `json:"archive_sha256,omitempty"`
	Bundle            []byte    `json:"-"`
}

type server struct {
	token     []byte
	allowCIDR []*net.IPNet
	outputDir string
	mu        sync.Mutex
	jobs      map[string]*job
	running   int
}

type createJobRequest struct {
	SinceHours int `json:"since_hours"`
}

func main() {
	mode := flag.String("mode", "offline", "run mode: offline or service")
	sinceHours := flag.Int("since-hours", 24, "collection window for offline mode (1-168 hours)")
	outputDir := flag.String("output-dir", "", "evidence output directory; defaults to incident-collections beside the executable")
	listen := flag.String("listen", "127.0.0.1:8765", "HTTP listen address on a private/loopback IP; default is loopback only")
	allowCIDRs := flag.String("allow-cidr", "127.0.0.1/32,::1/128", "comma-separated allowed client IPs as /32 or /128")
	flag.Parse()

	resolvedOutputDir, err := resolveOutputDirectory(*outputDir)
	if err != nil {
		log.Fatalf("resolve output directory: %v", err)
	}
	switch strings.ToLower(strings.TrimSpace(*mode)) {
	case "offline":
		if err := requireSupportedOS(); err != nil {
			log.Fatal(err)
		}
		if err := runOfflineCollection(*sinceHours, resolvedOutputDir); err != nil {
			log.Fatal(err)
		}
	case "service":
		if err := requireSupportedOS(); err != nil {
			log.Fatal(err)
		}
		if err := runService(*listen, *allowCIDRs, resolvedOutputDir); err != nil {
			log.Fatal(err)
		}
	default:
		log.Fatalf("unsupported mode %q; use -mode offline or -mode service", *mode)
	}
}

func requireSupportedOS() error {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		return fmt.Errorf("unsupported operating system %q; supported: Windows and Linux", runtime.GOOS)
	}
	return nil
}

func resolveOutputDirectory(outputDir string) (string, error) {
	if strings.TrimSpace(outputDir) == "" {
		executablePath, err := os.Executable()
		if err != nil {
			return "", err
		}
		outputDir = filepath.Join(filepath.Dir(executablePath), "incident-collections")
	}
	return filepath.Abs(outputDir)
}

func runService(listen, allowCIDRs, outputDir string) error {
	if err := validateListenAddress(listen); err != nil {
		return err
	}
	token, err := generateBearerToken()
	if err != nil {
		return fmt.Errorf("generate service token: %w", err)
	}
	cidrs, err := parseCIDRs(allowCIDRs)
	if err != nil {
		return fmt.Errorf("invalid -allow-cidr: %w", err)
	}
	if len(cidrs) == 0 {
		return errors.New("-allow-cidr must contain at least one client network")
	}
	if err := os.MkdirAll(outputDir, 0o700); err != nil {
		return fmt.Errorf("create evidence output directory: %w", err)
	}

	svc := &server{token: []byte(token), allowCIDR: cidrs, outputDir: outputDir, jobs: make(map[string]*job)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", svc.handleHealth)
	mux.HandleFunc("POST /v1/jobs", svc.handleCreateJob)
	mux.HandleFunc("GET /v1/jobs/{id}", svc.handleJobStatus)
	mux.HandleFunc("GET /v1/jobs/{id}/bundle", svc.handleBundle)

	httpServer := &http.Server{
		Handler:           svc.restrict(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       30 * time.Second,
	}
	listener, err := net.Listen("tcp", listen)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", listen, err)
	}
	log.Printf("incident collector agent %s listening on http://%s (platform=%s/%s)", agentVersion, listen, runtime.GOOS, runtime.GOARCH)
	log.Printf("allowed client CIDRs: %s", allowCIDRs)
	log.Printf("persistent evidence output directory: %s", outputDir)
	fmt.Printf("Temporary collector token for the tracing agent: %s\n", token)
	return httpServer.Serve(listener)
}

func generateBearerToken() (string, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return "", err
	}
	return hex.EncodeToString(secret), nil
}

func validateListenAddress(address string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("-listen must be an IP:port address: %w", err)
	}
	ip := net.ParseIP(host)
	if ip == nil || (!ip.Equal(net.IPv4zero) && !isPrivateOrLocalIP(ip)) {
		return errors.New("plain HTTP service can only listen on 0.0.0.0, a private, loopback, or link-local IP address")
	}
	return nil
}

func isPrivateOrLocalIP(ip net.IP) bool {
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()
}

type collectionArtifacts struct {
	EvidenceDirectory string
	ArchivePath       string
	ArchiveSHA256     string
	BundlePath        string
	Bundle            []byte
}

func runOfflineCollection(sinceHours int, outputDir string) error {
	jobID, err := newJobID()
	if err != nil {
		return fmt.Errorf("create collection ID: %w", err)
	}
	jobOutputDir := filepath.Join(outputDir, "offline-"+time.Now().UTC().Format("20060102T150405Z")+"-"+jobID)
	if err := os.MkdirAll(jobOutputDir, 0o700); err != nil {
		return fmt.Errorf("create evidence output directory: %w", err)
	}
	fmt.Printf("Evidence workspace: %s\n", jobOutputDir)
	ctx, cancel := context.WithTimeout(context.Background(), collectorTimeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	artifacts, err := collectEvidence(ctx, sinceHours, jobOutputDir, &stdout, &stderr)
	if stderr.Len() > 0 {
		_, _ = os.Stderr.Write(stderr.Bytes())
	}
	if err != nil {
		if stdout.Len() > 0 {
			_, _ = os.Stdout.Write(stdout.Bytes())
		}
		return err
	}
	fmt.Printf("Evidence directory: %s\n", artifacts.EvidenceDirectory)
	fmt.Printf("Archive: %s\n", artifacts.ArchivePath)
	fmt.Printf("Archive SHA-256: %s\n", artifacts.ArchiveSHA256)
	fmt.Printf("AI analysis bundle: %s\n", artifacts.BundlePath)
	return nil
}

func collectEvidence(ctx context.Context, sinceHours int, outputDir string, stdout, stderr io.Writer) (*collectionArtifacts, error) {
	if sinceHours < 1 || sinceHours > 168 {
		return nil, errors.New("-since-hours must be between 1 and 168")
	}
	if err := os.MkdirAll(outputDir, 0o700); err != nil {
		return nil, fmt.Errorf("create evidence output directory: %w", err)
	}

	scriptRoot, err := os.MkdirTemp("", "yak-incident-collector-script-*")
	if err != nil {
		return nil, fmt.Errorf("create temporary script directory: %w", err)
	}
	defer os.RemoveAll(scriptRoot)
	if runtime.GOOS != "windows" {
		if err := os.Chmod(scriptRoot, 0o700); err != nil {
			return nil, fmt.Errorf("secure temporary script directory: %w", err)
		}
	}

	scriptName, err := writeCollectorScript(scriptRoot)
	if err != nil {
		return nil, fmt.Errorf("prepare embedded collector script: %w", err)
	}
	var command *exec.Cmd
	if runtime.GOOS == "windows" {
		since := time.Now().Add(-time.Duration(sinceHours) * time.Hour).Format(time.RFC3339)
		command = exec.CommandContext(ctx, "powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", scriptName, "-Since", since, "-OutputDirectory", outputDir)
	} else {
		command = exec.CommandContext(ctx, "bash", scriptName, "--since", fmt.Sprintf("%d hours ago", sinceHours), "--out", outputDir)
	}
	command.Stdout = stdout
	command.Stderr = stderr
	if err := command.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, errors.New("collection exceeded the 10 minute time limit")
		}
		return nil, fmt.Errorf("collector script failed: %w", err)
	}

	return discoverCollectionArtifacts(outputDir)
}

func discoverCollectionArtifacts(outputDir string) (*collectionArtifacts, error) {
	directories, err := filepath.Glob(filepath.Join(outputDir, "incident-collection_*"))
	if err != nil {
		return nil, fmt.Errorf("find evidence directory: %w", err)
	}
	var evidenceDirectories []string
	for _, candidate := range directories {
		info, statErr := os.Stat(candidate)
		if statErr == nil && info.IsDir() {
			evidenceDirectories = append(evidenceDirectories, candidate)
		}
	}
	if len(evidenceDirectories) != 1 {
		return nil, fmt.Errorf("expected one evidence directory under %s, found %d", outputDir, len(evidenceDirectories))
	}

	bundlePath, err := findSingleFile(outputDir, "incident-collection_*.analysis_bundle.md")
	if err != nil {
		return nil, err
	}
	archivePath, err := findSingleFile(outputDir, "incident-collection_*.zip")
	if err != nil {
		archivePath, err = findSingleFile(outputDir, "incident-collection_*.tar.gz")
		if err != nil {
			return nil, fmt.Errorf("find evidence archive: %w", err)
		}
	}
	archiveSHA256, err := verifyArchiveChecksum(archivePath)
	if err != nil {
		return nil, err
	}
	bundle, err := readBoundedFile(bundlePath, maxBundleBytes)
	if err != nil {
		return nil, fmt.Errorf("read analysis bundle: %w", err)
	}
	return &collectionArtifacts{
		EvidenceDirectory: evidenceDirectories[0],
		ArchivePath:       archivePath,
		ArchiveSHA256:     archiveSHA256,
		BundlePath:        bundlePath,
		Bundle:            bundle,
	}, nil
}

func findSingleFile(directory, pattern string) (string, error) {
	matches, err := filepath.Glob(filepath.Join(directory, pattern))
	if err != nil {
		return "", err
	}
	var files []string
	for _, candidate := range matches {
		info, statErr := os.Stat(candidate)
		if statErr == nil && info.Mode().IsRegular() {
			files = append(files, candidate)
		}
	}
	if len(files) != 1 {
		return "", fmt.Errorf("expected one %s under %s, found %d", pattern, directory, len(files))
	}
	return files[0], nil
}

func verifyArchiveChecksum(archivePath string) (string, error) {
	file, err := os.Open(archivePath)
	if err != nil {
		return "", fmt.Errorf("open evidence archive: %w", err)
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", fmt.Errorf("hash evidence archive: %w", err)
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	sidecar, err := os.ReadFile(archivePath + ".sha256")
	if err != nil {
		return "", fmt.Errorf("read archive SHA-256 sidecar: %w", err)
	}
	fields := strings.Fields(string(sidecar))
	if len(fields) == 0 || !strings.EqualFold(fields[0], actual) {
		return "", errors.New("archive SHA-256 does not match its sidecar")
	}
	return actual, nil
}

func parseCIDRs(raw string) ([]*net.IPNet, error) {
	var result []*net.IPNet
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		_, network, err := net.ParseCIDR(item)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", item, err)
		}
		prefix, bits := network.Mask.Size()
		if prefix != bits {
			return nil, fmt.Errorf("%q must identify one client IP (/32 or /128)", item)
		}
		if !isPrivateOrLocalIP(network.IP) {
			return nil, fmt.Errorf("%q must be a private, loopback, or link-local client IP", item)
		}
		result = append(result, network)
	}
	return result, nil
}

func (s *server) restrict(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/health" && r.URL.Path != "/v1/jobs" && !strings.HasPrefix(r.URL.Path, "/v1/jobs/") {
			writeError(w, http.StatusNotFound, "not_found", "resource not found")
			return
		}
		if !s.clientAllowed(r.RemoteAddr) {
			writeError(w, http.StatusForbidden, "client_not_allowed", "client address is not in the configured allowlist")
			return
		}
		if !s.authorized(r) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeError(w, http.StatusUnauthorized, "unauthorized", "valid bearer token required")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

func (s *server) clientAllowed(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	for _, network := range s.allowCIDR {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

func (s *server) authorized(r *http.Request) bool {
	const prefix = "Bearer "
	value := r.Header.Get("Authorization")
	if !strings.HasPrefix(value, prefix) {
		return false
	}
	provided := []byte(strings.TrimSpace(strings.TrimPrefix(value, prefix)))
	return len(provided) == len(s.token) && subtle.ConstantTimeCompare(provided, s.token) == 1
}

func (s *server) handleHealth(w http.ResponseWriter, r *http.Request) {
	supportedTargets := []string{"windows_host"}
	supportedContainerProfiles := []string{}
	if runtime.GOOS == "linux" {
		supportedTargets = []string{"linux_host", "linux_docker_containers"}
		supportedContainerProfiles = []string{"web", "mysql", "postgres", "redis", "mongodb", "other"}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":                       "ready",
		"agent_version":                agentVersion,
		"collector_os":                 runtime.GOOS,
		"collector_arch":               runtime.GOARCH,
		"supported_action":             "read_only_host_and_container_collection",
		"supported_targets":            supportedTargets,
		"supported_container_profiles": supportedContainerProfiles,
	})
}

func (s *server) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	body := http.MaxBytesReader(w, r.Body, maxRequestBytes)
	defer body.Close()
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	var req createJobRequest
	if err := decoder.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "expected JSON with since_hours between 1 and 168")
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid_request", "request body must contain exactly one JSON object")
		return
	}
	if req.SinceHours < 1 || req.SinceHours > 168 {
		writeError(w, http.StatusBadRequest, "invalid_since_hours", "since_hours must be between 1 and 168")
		return
	}

	id, err := newJobID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "id_generation_failed", "could not create collection job")
		return
	}
	now := time.Now().UTC()
	created := &job{
		ID:                id,
		Status:            "queued",
		CreatedAt:         now,
		UpdatedAt:         now,
		EvidenceDirectory: filepath.Join(s.outputDir, "job-"+id),
	}

	s.mu.Lock()
	s.pruneJobsLocked(now)
	if s.running >= maxConcurrentJobs {
		s.mu.Unlock()
		writeError(w, http.StatusConflict, "collector_busy", "another collection job is already running")
		return
	}
	if len(s.jobs) >= maxStoredJobs {
		s.mu.Unlock()
		writeError(w, http.StatusTooManyRequests, "job_history_full", "job history is full; wait for old jobs to expire")
		return
	}
	s.jobs[id] = created
	s.running++
	s.mu.Unlock()

	go s.runCollection(id, req.SinceHours)
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": id, "status": "queued"})
}

func newJobID() (string, error) {
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(idBytes), nil
}

func (s *server) handleJobStatus(w http.ResponseWriter, r *http.Request) {
	jobID := r.PathValue("id")
	s.mu.Lock()
	s.pruneJobsLocked(time.Now().UTC())
	current := s.jobs[jobID]
	if current == nil {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "job_not_found", "job does not exist or has expired")
		return
	}
	copy := *current
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, copy)
}

func (s *server) handleBundle(w http.ResponseWriter, r *http.Request) {
	jobID := r.PathValue("id")
	s.mu.Lock()
	s.pruneJobsLocked(time.Now().UTC())
	current := s.jobs[jobID]
	if current == nil {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "job_not_found", "job does not exist or has expired")
		return
	}
	if current.Status != "completed" {
		status := current.Status
		s.mu.Unlock()
		writeError(w, http.StatusConflict, "job_not_complete", "job status is "+status)
		return
	}
	bundle := append([]byte(nil), current.Bundle...)
	s.mu.Unlock()
	if len(bundle) == 0 {
		writeError(w, http.StatusNotFound, "bundle_missing", "completed job has no analysis bundle")
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Length", fmt.Sprint(len(bundle)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(bundle)
}

func (s *server) runCollection(jobID string, sinceHours int) {
	defer func() {
		s.mu.Lock()
		s.running--
		s.mu.Unlock()
	}()

	s.setJobStatus(jobID, "running", "")
	ctx, cancel := context.WithTimeout(context.Background(), collectorTimeout)
	defer cancel()

	outputDir := filepath.Join(s.outputDir, "job-"+jobID)
	if err := os.MkdirAll(outputDir, 0o700); err != nil {
		s.setJobStatus(jobID, "failed", "could not create persistent evidence directory")
		return
	}

	var stdout, stderr bytes.Buffer
	artifacts, err := collectEvidence(ctx, sinceHours, outputDir, &stdout, &stderr)
	if stderr.Len() > 0 {
		logPath := filepath.Join(outputDir, "collector.stderr.log")
		if writeErr := os.WriteFile(logPath, stderr.Bytes(), 0o600); writeErr != nil {
			log.Printf("incident collector job %s: could not persist stderr log: %v", jobID, writeErr)
		}
	}
	if stdout.Len() > 0 {
		log.Printf("incident collector job %s: %s", jobID, strings.TrimSpace(stdout.String()))
	}
	if err != nil {
		log.Printf("incident collector job %s failed; evidence retained at %s: %v", jobID, outputDir, err)
		s.setJobStatus(jobID, "failed", err.Error())
		return
	}

	s.mu.Lock()
	if current := s.jobs[jobID]; current != nil {
		current.EvidenceDirectory = outputDir
		current.ArchivePath = artifacts.ArchivePath
		current.ArchiveSHA256 = artifacts.ArchiveSHA256
		current.Bundle = artifacts.Bundle
		current.Status = "completed"
		current.UpdatedAt = time.Now().UTC()
	}
	s.mu.Unlock()
	log.Printf("incident collector job %s completed; evidence=%s archive=%s sha256=%s", jobID, outputDir, artifacts.ArchivePath, artifacts.ArchiveSHA256)
}

func writeCollectorScript(tempRoot string) (string, error) {
	var name string
	if runtime.GOOS == "windows" {
		name = "collect_windows.ps1"
	} else {
		name = "collect_linux.sh"
	}
	content, err := collectionScripts.ReadFile(name)
	if err != nil {
		return "", err
	}
	path := filepath.Join(tempRoot, name)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func readBoundedFile(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(content)) > limit {
		return nil, fmt.Errorf("file exceeds limit")
	}
	return content, nil
}

func (s *server) setJobStatus(jobID, status, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if current := s.jobs[jobID]; current != nil {
		current.Status = status
		current.Error = message
		current.UpdatedAt = time.Now().UTC()
	}
}

func (s *server) pruneJobsLocked(now time.Time) {
	for id, current := range s.jobs {
		if current.Status != "queued" && current.Status != "running" && now.Sub(current.UpdatedAt) > jobRetention {
			delete(s.jobs, id)
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"error": code, "message": message})
}
