package incidentcollectortools

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
)

const (
	maxCollectorBundle = 64 << 20
)

var jobIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

var savedBundles = struct {
	sync.Mutex
	paths map[string]struct{}
}{paths: make(map[string]struct{})}

type collectorJobResponse struct {
	JobID  string `json:"job_id"`
	Status string `json:"status"`
}

type collectorStatusResponse struct {
	JobID             string    `json:"job_id"`
	Status            string    `json:"status"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
	Error             string    `json:"error,omitempty"`
	EvidenceDirectory string    `json:"evidence_directory,omitempty"`
	ArchivePath       string    `json:"archive_path,omitempty"`
	ArchiveSHA256     string    `json:"archive_sha256,omitempty"`
}

// CreateIncidentCollectorTools exposes only the fixed read-only collection API.
// The endpoint secret is read from the Yak server environment, never from model
// arguments or conversation text.
func CreateIncidentCollectorTools() []*aitool.Tool {
	tool, err := aitool.New(
		"incident_collector",
		aitool.WithDescription("Connect to an authenticated HTTP endpoint agent on a private network and collect read-only Windows/Linux host evidence for incident tracing. The endpoint generates a fresh temporary bearer token at startup and prints it in its console; the user provides that token for the current run. HTTP traffic, including the bearer token and evidence bundle, is unencrypted. The endpoint retains the original archive and checksum; the tool can check connectivity, start a bounded collection, check status, fetch its analysis bundle, and remove the Yak-side temporary copy. It cannot run arbitrary commands or perform vulnerability scans. 中文别名：终端取证采集、主机取证采集器、溯源取证端点（采集器）；默认监听 8765 端口，健康检查为 GET /v1/health。涉及主机取证/溯源取证时优先使用本工具，不要用 do_http_request 手工探测采集器接口。"),
		aitool.WithVerboseName("Incident Evidence Collector"),
		aitool.WithVerboseNameZh("终端取证采集"),
		aitool.WithKeywords([]string{
			"采集器", "取证", "终端取证", "主机取证", "溯源", "取证采集",
			"incident_collector", "incident collector", "collector", "endpoint agent",
			"evidence collection", "8765", "read_only_host",
			"check_connection", "start_collection", "fetch_bundle", "cleanup_bundle",
		}),
		aitool.WithUsage("Use only for endpoint incident evidence collection, never for vulnerability scanning. The endpoint agent must have been started by the user. The user may provide the temporary token printed by that process; pass it only in the token tool argument and never repeat it in user-facing text or results. First call operation=check_connection. Before start_collection, explain that the agent will collect host/process/network/persistence state and recent system logs for since_hours, then obtain explicit user approval and set confirmed=true. After starting, poll get_status until completed; report the retained endpoint archive path and SHA-256 when present, then fetch_bundle and read the returned bundle_path with read_file. After analysis, call cleanup_bundle to remove the Yak-side temporary copy; this does not delete the endpoint archive. The endpoint URL must be HTTP with an IP address in a private, loopback, or link-local range. HTTP sends the token and evidence without encryption, so use only on a trusted isolated network and restrict the endpoint allowlist/firewall to the Yak server IP."),
		aitool.WithStringParam("operation",
			aitool.WithParam_Required(true),
			aitool.WithParam_Description("Fixed operation: check_connection, start_collection, get_status, fetch_bundle, or cleanup_bundle."),
			aitool.WithParam_Enum("check_connection", "start_collection", "get_status", "fetch_bundle", "cleanup_bundle"),
		),
		aitool.WithStringParam("base_url",
			aitool.WithParam_Required(false),
			aitool.WithParam_Description("Required except for cleanup_bundle. HTTP base URL of the user-started endpoint agent, for example http://192.168.1.20:8765. IP literal required; no path, query, or fragment."),
		),
		aitool.WithStringParam("token",
			aitool.WithParam_Required(false),
			aitool.WithParam_Description("Required for every collector API operation except cleanup_bundle. Paste the 64-character temporary token printed by the running endpoint agent. Keep it only in this tool argument; do not repeat it in the response."),
		),
		aitool.WithStringParam("since_hours",
			aitool.WithParam_Required(false),
			aitool.WithParam_Description("Collection window in hours, 1–168. Required for start_collection; default 24."),
			aitool.WithParam_Default("24"),
		),
		aitool.WithStringParam("job_id",
			aitool.WithParam_Required(false),
			aitool.WithParam_Description("Job ID returned by start_collection; required for get_status and fetch_bundle."),
		),
		aitool.WithStringParam("bundle_path",
			aitool.WithParam_Required(false),
			aitool.WithParam_Description("Temporary local bundle_path returned by fetch_bundle; required for cleanup_bundle."),
		),
		aitool.WithBoolParam("confirmed",
			aitool.WithParam_Required(false),
			aitool.WithParam_Description("Must be true for start_collection only after the user explicitly approves this read-only collection."),
		),
		aitool.WithSimpleCallback(invoke),
	)
	if err != nil {
		return nil
	}
	return []*aitool.Tool{tool}
}

func invoke(params aitool.InvokeParams, stdout, stderr io.Writer) (any, error) {
	operation := strings.TrimSpace(params.GetString("operation"))
	if operation == "cleanup_bundle" {
		if err := removeBundle(strings.TrimSpace(params.GetString("bundle_path"))); err != nil {
			return nil, writeFailure(stderr, err)
		}
		return writeSuccess(stdout, map[string]any{"ok": true, "operation": operation, "removed": true})
	}
	switch operation {
	case "check_connection", "start_collection", "get_status", "fetch_bundle":
	default:
		return nil, writeFailure(stderr, fmt.Errorf("unsupported operation"))
	}
	baseURL, err := validateBaseURL(params.GetString("base_url"))
	if err != nil {
		return nil, writeFailure(stderr, err)
	}
	token := strings.TrimSpace(params.GetString("token"))
	if len(token) != 64 {
		return nil, writeFailure(stderr, errors.New("请提供采集端当前运行时打印的 64 位临时 token"))
	}
	if _, err := hex.DecodeString(token); err != nil {
		return nil, writeFailure(stderr, errors.New("采集端临时 token 格式无效；请原样粘贴终端打印的 token"))
	}
	client := &http.Client{
		Timeout: 2 * time.Minute,
		Transport: &http.Transport{
			Proxy: nil,
		},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	request := func(method, path string, body io.Reader, responseLimit int64) (*http.Response, []byte, error) {
		req, reqErr := http.NewRequest(method, strings.TrimRight(baseURL, "/")+path, body)
		if reqErr != nil {
			return nil, nil, reqErr
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json, text/markdown")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, requestErr := client.Do(req)
		if requestErr != nil {
			return nil, nil, requestErr
		}
		defer resp.Body.Close()
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, responseLimit+1))
		if readErr != nil {
			return resp, nil, readErr
		}
		if int64(len(data)) > responseLimit {
			return resp, nil, fmt.Errorf("response exceeds configured size limit")
		}
		return resp, data, nil
	}

	var result any
	switch operation {
	case "check_connection":
		resp, data, requestErr := request(http.MethodGet, "/v1/health", nil, 64<<10)
		if requestErr != nil {
			return nil, writeFailure(stderr, fmt.Errorf("连接采集端失败：%w", requestErr))
		}
		if resp.StatusCode != http.StatusOK {
			return nil, writeFailure(stderr, responseError(resp.StatusCode, data))
		}
		var health map[string]any
		if err := json.Unmarshal(data, &health); err != nil {
			return nil, writeFailure(stderr, fmt.Errorf("采集端返回的健康检查数据不是有效 JSON"))
		}
		result = map[string]any{"ok": true, "operation": operation, "agent": health}

	case "start_collection":
		if !params.GetBool("confirmed") {
			return nil, writeFailure(stderr, fmt.Errorf("开始读取终端证据前，需要先向用户说明采集范围并取得明确确认"))
		}
		hours := 24
		if raw := strings.TrimSpace(params.GetString("since_hours")); raw != "" {
			hours, err = strconv.Atoi(raw)
			if err != nil || hours < 1 || hours > 168 {
				return nil, writeFailure(stderr, fmt.Errorf("since_hours 必须是 1 到 168 之间的整数"))
			}
		}
		requestBody, _ := json.Marshal(map[string]int{"since_hours": hours})
		resp, data, requestErr := request(http.MethodPost, "/v1/jobs", strings.NewReader(string(requestBody)), 64<<10)
		if requestErr != nil {
			return nil, writeFailure(stderr, fmt.Errorf("提交采集任务失败：%w", requestErr))
		}
		if resp.StatusCode != http.StatusAccepted {
			return nil, writeFailure(stderr, responseError(resp.StatusCode, data))
		}
		var jobResp collectorJobResponse
		if err := json.Unmarshal(data, &jobResp); err != nil || !jobIDPattern.MatchString(jobResp.JobID) {
			return nil, writeFailure(stderr, fmt.Errorf("采集端返回无效的任务编号"))
		}
		result = map[string]any{"ok": true, "operation": operation, "job_id": jobResp.JobID, "status": jobResp.Status, "since_hours": hours}

	case "get_status":
		jobID := strings.TrimSpace(params.GetString("job_id"))
		if !jobIDPattern.MatchString(jobID) {
			return nil, writeFailure(stderr, fmt.Errorf("job_id 格式无效；请使用 start_collection 返回的任务编号"))
		}
		resp, data, requestErr := request(http.MethodGet, "/v1/jobs/"+jobID, nil, 64<<10)
		if requestErr != nil {
			return nil, writeFailure(stderr, fmt.Errorf("查询采集任务失败：%w", requestErr))
		}
		if resp.StatusCode != http.StatusOK {
			return nil, writeFailure(stderr, responseError(resp.StatusCode, data))
		}
		var status collectorStatusResponse
		if err := json.Unmarshal(data, &status); err != nil {
			return nil, writeFailure(stderr, fmt.Errorf("采集端返回无效的任务状态"))
		}
		result = map[string]any{
			"ok":                 status.Status != "failed",
			"operation":          operation,
			"job_id":             status.JobID,
			"status":             status.Status,
			"created_at":         status.CreatedAt,
			"updated_at":         status.UpdatedAt,
			"error":              status.Error,
			"evidence_directory": status.EvidenceDirectory,
			"archive_path":       status.ArchivePath,
			"archive_sha256":     status.ArchiveSHA256,
		}

	case "fetch_bundle":
		jobID := strings.TrimSpace(params.GetString("job_id"))
		if !jobIDPattern.MatchString(jobID) {
			return nil, writeFailure(stderr, fmt.Errorf("job_id 格式无效；请使用 start_collection 返回的任务编号"))
		}
		resp, data, requestErr := request(http.MethodGet, "/v1/jobs/"+jobID+"/bundle", nil, maxCollectorBundle)
		if requestErr != nil {
			return nil, writeFailure(stderr, fmt.Errorf("下载取证 bundle 失败：%w", requestErr))
		}
		if resp.StatusCode != http.StatusOK {
			return nil, writeFailure(stderr, responseError(resp.StatusCode, data))
		}
		if !strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/markdown") {
			return nil, writeFailure(stderr, fmt.Errorf("采集端返回的文件类型不是 Markdown"))
		}
		if len(data) == 0 || !strings.Contains(string(data[:min(len(data), 4096)]), "# Incident analysis bundle") {
			return nil, writeFailure(stderr, fmt.Errorf("返回文件不是预期的 analysis_bundle.md"))
		}
		path, digest, saveErr := saveBundle(data)
		if saveErr != nil {
			return nil, writeFailure(stderr, fmt.Errorf("保存取证 bundle 失败：%w", saveErr))
		}
		result = map[string]any{"ok": true, "operation": operation, "job_id": jobID, "bundle_path": path, "size_bytes": len(data), "sha256": digest, "next_step": "使用 read_file 读取 bundle_path，再根据证据生成溯源报告"}

	default:
		return nil, writeFailure(stderr, fmt.Errorf("unsupported operation"))
	}
	return writeSuccess(stdout, result)
}

func validateBaseURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("base_url 格式无效")
	}
	if u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", fmt.Errorf("base_url 必须是 HTTP IP:端口地址，不能包含认证信息、路径、查询或片段")
	}
	if u.Port() == "" {
		return "", fmt.Errorf("base_url 必须显式填写端口")
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil || !isPrivateOrLocalIP(ip) {
		return "", fmt.Errorf("base_url 必须使用内网、回环或链路本地 IP 地址")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func isPrivateOrLocalIP(ip net.IP) bool {
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()
}

func responseError(status int, body []byte) error {
	var response struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &response) == nil && response.Message != "" {
		return fmt.Errorf("采集端返回 HTTP %d：%s (%s)", status, response.Message, response.Error)
	}
	return fmt.Errorf("采集端返回 HTTP %d", status)
}

func saveBundle(data []byte) (string, string, error) {
	file, err := os.CreateTemp("", "incident-analysis-bundle-*.md")
	if err != nil {
		return "", "", err
	}
	defer file.Close()
	if err := file.Chmod(0o600); err != nil {
		_ = os.Remove(file.Name())
		return "", "", err
	}
	if _, err := file.Write(data); err != nil {
		_ = os.Remove(file.Name())
		return "", "", err
	}
	digest := sha256.Sum256(data)
	savedBundles.Lock()
	savedBundles.paths[file.Name()] = struct{}{}
	savedBundles.Unlock()
	return file.Name(), hex.EncodeToString(digest[:]), nil
}

func removeBundle(rawPath string) error {
	path, err := filepath.Abs(filepath.Clean(strings.TrimSpace(rawPath)))
	if err != nil {
		return fmt.Errorf("bundle_path 无效")
	}
	tempDir, err := filepath.Abs(os.TempDir())
	if err != nil || !strings.EqualFold(filepath.Dir(path), tempDir) {
		return fmt.Errorf("只允许删除本工具在系统临时目录创建的 bundle 文件")
	}
	savedBundles.Lock()
	if _, ok := savedBundles.paths[path]; !ok {
		savedBundles.Unlock()
		return fmt.Errorf("bundle_path 不是本工具当前进程创建的临时文件")
	}
	savedBundles.Unlock()
	base := filepath.Base(path)
	if !strings.HasPrefix(base, "incident-analysis-bundle-") || !strings.HasSuffix(base, ".md") {
		return fmt.Errorf("bundle_path 不是本工具生成的临时文件")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("bundle_path 不是普通文件")
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	savedBundles.Lock()
	delete(savedBundles.paths, path)
	savedBundles.Unlock()
	return nil
}

func writeSuccess(stdout io.Writer, result any) (any, error) {
	encoded, _ := json.Marshal(result)
	_, _ = fmt.Fprintln(stdout, string(encoded))
	return string(encoded), nil
}

func writeFailure(stderr io.Writer, err error) error {
	if stderr != nil {
		_, _ = fmt.Fprintln(stderr, err.Error())
	}
	return err
}
