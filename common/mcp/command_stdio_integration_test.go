package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMUSTPASS_MCPCommandStdioKeepsStdoutJSONRPCOnly(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping process-level MCP stdio test in short mode")
	}
	for _, entry := range []struct {
		name   string
		target string
		args   []string
	}{
		{"yak", "./common/yak/cmd", []string{"mcp"}},
		{"standalone", "./common/mcp/cmd", nil},
	} {
		t.Run(entry.name, func(t *testing.T) {
			binary := buildMCPStdioExecutable(t, entry.target)
			t.Run("headless-workspace", func(t *testing.T) { testMCPStdioWorkspace(t, binary, entry.args) })
			t.Run("headless-execution", func(t *testing.T) { testMCPStdioExecution(t, binary, entry.args) })
			t.Run("tool-output", func(t *testing.T) { testMCPStdioToolOutput(t, binary, entry.args) })
			t.Run("large-request-ids", func(t *testing.T) { testMCPStdioLargeRequestIDs(t, binary, entry.args) })
			t.Run("worker-killed", func(t *testing.T) { testMCPStdioWorkerKilled(t, binary, entry.args, false) })
			t.Run("worker-killed-blocked-stderr", func(t *testing.T) { testMCPStdioWorkerKilled(t, binary, entry.args, true) })
		})
	}
}

// Start with the default catalog, then reopen the same isolated project with
// only the workspace tool set. Drafts use a reserved domain and are never sent.
func testMCPStdioWorkspace(t *testing.T, binary string, entryArgs []string) {
	home := filepath.Join(t.TempDir(), "home")
	type step struct{ tool, args string }
	run := func(flags []string, steps ...step) map[string]map[string]any {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		args := append(append([]string(nil), entryArgs...), flags...)
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Env = appendWithoutEnvKeys(os.Environ(), "YAKIT_HOME", "YAK_MCP_STDIO", "YAK_MCP_WORKER", "YAK_MCP_WORKER_ADDRESS", "YAK_MCP_WORKER_TOKEN", "YAK_DEFAULT_PROJECT_DATABASE_NAME", "YAK_DEFAULT_PROFILE_DATABASE_NAME", "SSA_DATABASE_RAW")
		cmd.Env = append(cmd.Env, "YAKIT_HOME="+home)
		requests := []string{
			`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"workspace","version":"1"}}}`,
			`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
			`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
			`{"jsonrpc":"2.0","id":3,"method":"resources/list"}`,
			`{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"` + webFuzzerGuideURI + `"}}`,
		}
		for i, call := range steps {
			requests = append(requests, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, i+5, call.tool, call.args))
		}
		cmd.Stdin = strings.NewReader(strings.Join(requests, "\n") + "\n")
		output, err := cmd.Output()
		require.NoError(t, err)
		type reply struct {
			ID     int
			Error  *struct{ Message string }
			Result struct {
				Instructions string
				Resources    []struct{ URI string }
				Contents     []struct{ URI, MIMEType, Text string }
				Tools        []struct{ Name, Description string }
				IsError      bool
				Content      []struct{ Text string }
			}
		}
		replies := make(map[int]reply)
		for _, line := range bytes.Split(bytes.TrimSpace(output), []byte("\n")) {
			var r reply
			require.NoError(t, json.Unmarshal(line, &r))
			replies[r.ID] = r
		}
		require.Contains(t, replies[1].Result.Instructions, "resources/read")
		require.NotContains(t, replies[1].Result.Instructions, "Web Fuzzer")
		require.Contains(t, replies[3].Result.Resources, struct{ URI string }{webFuzzerGuideURI})
		require.Nil(t, replies[4].Error)
		require.Len(t, replies[4].Result.Contents, 1)
		doc := replies[4].Result.Contents[0]
		require.Equal(t, webFuzzerGuideURI, doc.URI)
		require.Equal(t, "text/markdown", doc.MIMEType)
		require.Contains(t, doc.Text, "Web Fuzzer (headless)")
		require.Contains(t, doc.Text, "unavailable in headless mode")
		descriptions := make(map[string]string)
		for _, tool := range replies[2].Result.Tools {
			descriptions[tool.Name] = tool.Description
		}
		for _, name := range ToolNamesInSet(webFuzzerToolSetName) {
			require.Contains(t, descriptions[name], "Headless mode.", "missing or incorrect CLI tool %s", name)
		}
		results := make(map[string]map[string]any)
		for i, call := range steps {
			r := replies[i+5]
			if call.tool == "query_web_fuzzer_execution_result" {
				// A fresh project has no tasks. A failed DB binding gives a different error.
				require.NotNil(t, r.Error)
				require.Contains(t, r.Error.Message, "task 42 was not found")
				continue
			}
			require.Nil(t, r.Error, call.tool)
			require.False(t, r.Result.IsError, call.tool)
			require.NotEmpty(t, r.Result.Content, call.tool)
			var data map[string]any
			require.NoError(t, json.Unmarshal([]byte(r.Result.Content[0].Text), &data))
			require.NotEmpty(t, data["workspaceRevision"], call.tool)
			if _, write := data["persisted"]; write {
				require.Equal(t, true, data["persisted"], call.tool)
				require.Equal(t, "not_attached", data["uiSync"], call.tool)
			}
			results[call.tool] = data
		}
		return results
	}

	created := run(nil,
		step{"create_web_fuzzer_tabs", `{"tabs":[{"tabId":"draft-a","request":"GET / HTTP/1.1\r\nHost: example.invalid\r\n\r\n","isHttps":false},{"tabId":"draft-b","request":"GET / HTTP/1.1\r\nHost: example.invalid\r\n\r\n","isHttps":false}]}`},
		step{"update_web_fuzzer_tab", `{"tabId":"draft-a","tabName":"Saved draft"}`},
		step{"create_web_fuzzer_group", `{"groupId":"draft-group","groupName":"Drafts","tabIds":["draft-a"]}`},
		step{"move_web_fuzzer_tabs", `{"tabIds":["draft-b"],"targetGroupId":"draft-group"}`},
		step{"update_web_fuzzer_group", `{"groupId":"draft-group","groupName":"Review"}`},
		step{"set_web_fuzzer_group_tabs", `{"groupId":"draft-group","tabIds":["draft-b","draft-a"]}`},
		step{"edit_web_fuzzer_sequence_draft", `{"groupId":"draft-group","action":"add","name":"Review"}`},
		step{"edit_web_fuzzer_sequence_draft", `{"groupId":"draft-group","action":"add","name":"Notes"}`},
		step{"get_web_fuzzer_sequence", `{"groupId":"draft-group"}`},
	)
	require.Equal(t, true, created["set_web_fuzzer_group_tabs"]["persisted"])

	reopened := run([]string{"--transport", "stdio", "--tool", "web_fuzzer"},
		step{"get_web_fuzzer_tab", `{"tabId":"draft-a"}`},
		step{"get_web_fuzzer_group", `{"groupId":"draft-group"}`},
		step{"list_web_fuzzer_tabs", `{"scope":"group","groupId":"draft-group"}`},
		step{"list_web_fuzzer_groups", `{}`},
		step{"list_web_fuzzer_sequences", `{}`},
		step{"get_web_fuzzer_sequence", `{"groupId":"draft-group"}`},
		step{"query_web_fuzzer_execution_result", `{"taskId":42}`},
		step{"delete_web_fuzzer_group", `{"groupId":"draft-group","tabDisposition":"ungroup"}`},
		step{"close_web_fuzzer_tabs", `{"tabIds":["draft-a","draft-b"]}`},
		step{"get_web_fuzzer_workspace", `{}`},
	)
	require.Equal(t, "Saved draft", reopened["get_web_fuzzer_tab"]["node"].(map[string]any)["name"])
	require.Equal(t, "Review", reopened["get_web_fuzzer_group"]["node"].(map[string]any)["name"])
	require.EqualValues(t, 1, reopened["list_web_fuzzer_groups"]["total"])
	require.EqualValues(t, 1, reopened["list_web_fuzzer_sequences"]["total"])
	rows := reopened["get_web_fuzzer_sequence"]["steps"].([]any)
	require.Len(t, rows, 2)
	require.Equal(t, created["get_web_fuzzer_sequence"]["steps"], rows)
	for i, name := range []string{"Review", "Notes"} {
		row := rows[i].(map[string]any)
		require.NotEmpty(t, row["stepId"])
		require.Equal(t, name, row["name"])
		require.Equal(t, true, row["draft"])
		require.Empty(t, row["tabId"])
	}
	require.Equal(t, reopened["get_web_fuzzer_group"]["workspaceRevision"], reopened["get_web_fuzzer_sequence"]["workspaceRevision"])
	tabs := reopened["list_web_fuzzer_tabs"]["items"].([]any)
	require.Len(t, tabs, 2)
	require.Equal(t, "draft-b", tabs[0].(map[string]any)["tabId"])
	require.Equal(t, []any{}, reopened["get_web_fuzzer_workspace"]["nodes"])
}

func testMCPStdioLargeRequestIDs(t *testing.T, binary string, entryArgs []string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	args := append(append([]string(nil), entryArgs...), "--transport", "stdio")
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = appendWithoutEnvKeys(os.Environ(), "YAKIT_HOME", "YAK_MCP_STDIO", "YAK_MCP_WORKER", "YAK_MCP_WORKER_ADDRESS", "YAK_MCP_WORKER_TOKEN", "LOG_LEVEL", "YAK_DEFAULT_PROJECT_DATABASE_NAME", "YAK_DEFAULT_PROFILE_DATABASE_NAME", "SSA_DATABASE_RAW")
	cmd.Env = append(cmd.Env, "YAKIT_HOME="+filepath.Join(t.TempDir(), "home"))
	cmd.Stdin = strings.NewReader(strings.Join([]string{
		`{"jsonrpc":"2.0","id":9007199254740993,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"id-regression","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":9007199254740992,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":-9007199254740993,"method":"ping"}`,
	}, "\n") + "\n")
	var output, logs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &logs
	if err := cmd.Run(); err != nil {
		t.Fatalf("stdio ID round trip failed: %v; stdout: %s; stderr: %s", err, &output, &logs)
	}
	want := map[string]bool{"9007199254740993": false, "9007199254740992": false, "-9007199254740993": false}
	scanner := bufio.NewScanner(&output)
	for scanner.Scan() {
		var response struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Error   json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &response); err != nil || response.JSONRPC != "2.0" {
			t.Fatalf("invalid response: %s", scanner.Text())
		}
		id := string(response.ID)
		if id == "" {
			continue
		}
		if seen, exists := want[id]; !exists || seen || len(response.Error) != 0 {
			t.Fatalf("unexpected, duplicate or failed response: %s", scanner.Text())
		}
		want[id] = true
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	for id, seen := range want {
		if !seen {
			t.Fatalf("missing response for %s", id)
		}
	}
}

func buildMCPStdioExecutable(t *testing.T, target string) string {
	t.Helper()
	repositoryRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}

	binaryName := "yak-mcp-stdio-test"
	if runtime.GOOS == "windows" {
		binaryName += ".exe"
	}
	binaryPath := filepath.Join(t.TempDir(), binaryName)

	buildContext, cancelBuild := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancelBuild()
	build := exec.CommandContext(buildContext, "go", "build", "-o", binaryPath, target)
	build.Dir = repositoryRoot
	if output, buildErr := build.CombinedOutput(); buildErr != nil {
		t.Fatalf("build %s: %v\n%s", target, buildErr, output)
	}
	return binaryPath
}

func testMCPStdioToolOutput(t *testing.T, binaryPath string, entryArgs []string) {
	const stdoutSentinel = "MCP_STDOUT_SENTINEL"
	request := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"stdio-regression-test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"exec_yak_script","arguments":{"pluginType":"yak","code":"println(\"` + stdoutSentinel + `\")"}}}`,
	}, "\n") + "\n"
	runContext, cancelRun := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancelRun()
	args := append(append([]string(nil), entryArgs...),
		"--transport",
		"stdio",
		"--enable-aitool-framework",
		"--tool",
		"yak_script",
	)
	run := exec.CommandContext(runContext, binaryPath, args...)
	run.Env = appendWithoutEnvKeys(
		os.Environ(),
		"YAKIT_HOME",
		"YAK_MCP_STDIO",
		"YAK_MCP_WORKER",
		"YAK_MCP_WORKER_ADDRESS",
		"YAK_MCP_WORKER_TOKEN",
		"LOG_LEVEL",
		"YAK_DEFAULT_PROJECT_DATABASE_NAME",
		"YAK_DEFAULT_PROFILE_DATABASE_NAME",
		"SSA_DATABASE_RAW",
	)
	run.Env = append(run.Env, "YAKIT_HOME="+filepath.Join(t.TempDir(), "home"))
	run.Stdin = strings.NewReader(request)

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	run.Stdout = &stdout
	run.Stderr = &stderr
	if runErr := run.Run(); runErr != nil {
		t.Fatalf("run yak mcp stdio: %v\nstderr:\n%s\nstdout:\n%s", runErr, stderr.String(), stdout.String())
	}

	if bytes.ContainsRune(stdout.Bytes(), '\x1b') {
		t.Fatalf("stdout contains ANSI escape bytes: %q", stdout.String())
	}
	if bytes.Contains(stdout.Bytes(), []byte(stdoutSentinel)) {
		t.Fatalf("tool stdout leaked into JSON-RPC stream: %q", stdout.String())
	}
	if !bytes.Contains(stderr.Bytes(), []byte(stdoutSentinel)) {
		t.Fatalf("tool stdout was not redirected to stderr; stderr: %q", stderr.String())
	}

	responseIDs := make(map[int]bool)
	scanner := bufio.NewScanner(bytes.NewReader(stdout.Bytes()))
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		if !json.Valid(line) {
			t.Fatalf("stdout contains a non-JSON-RPC line: %q\nfull stderr:\n%s", line, stderr.String())
		}
		var response struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      int             `json:"id"`
			Error   json.RawMessage `json:"error"`
		}
		if decodeErr := json.Unmarshal(line, &response); decodeErr != nil {
			t.Fatalf("decode stdout response: %v", decodeErr)
		}
		if response.JSONRPC != "2.0" {
			t.Fatalf("stdout JSON is not JSON-RPC 2.0: %s", line)
		}
		if response.ID != 0 {
			if len(response.Error) > 0 || responseIDs[response.ID] {
				t.Fatalf("failed or duplicate response: %s", line)
			}
			responseIDs[response.ID] = true
		}
	}
	if scanErr := scanner.Err(); scanErr != nil {
		t.Fatalf("scan stdout: %v", scanErr)
	}
	if !responseIDs[1] || !responseIDs[2] {
		t.Fatalf("missing initialize or tools/call response; response IDs: %v; stdout: %q", responseIDs, stdout.String())
	}
}

func testMCPStdioWorkerKilled(t *testing.T, binary string, entryArgs []string, blockStderr bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	args := append(append([]string(nil), entryArgs...), "--enable-aitool-framework", "--tool", "yak_script")
	run := exec.CommandContext(ctx, binary, args...)
	run.Env = appendWithoutEnvKeys(os.Environ(), "YAKIT_HOME", "YAK_MCP_STDIO", "YAK_MCP_WORKER", "YAK_MCP_WORKER_ADDRESS", "YAK_MCP_WORKER_TOKEN", "LOG_LEVEL", "YAK_DEFAULT_PROJECT_DATABASE_NAME", "YAK_DEFAULT_PROFILE_DATABASE_NAME", "SSA_DATABASE_RAW")
	run.Env = append(run.Env, "YAKIT_HOME="+filepath.Join(t.TempDir(), "home"))
	pidPath := filepath.Join(t.TempDir(), "worker.pid")
	// Plugin os.Exit is hooked to cancel the script, so kill the reported worker
	// from the test instead. Keep client stdin open until its failure is reported.
	code := fmt.Sprintf("file.Save(%q, sprint(os.Getpid())); sleep(60)", pidPath)
	if blockStderr {
		code = fmt.Sprintf("file.Save(%q, sprint(os.Getpid())); println(str.Repeat(\"MCP_DIAGNOSTIC_FILL\\n\", 1048576)); sleep(60)", pidPath)
	}
	call, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": "worker-killed", "method": "tools/call",
		"params": map[string]any{"name": "exec_yak_script", "arguments": map[string]any{"pluginType": "yak", "code": code}},
	})
	if err != nil {
		t.Fatal(err)
	}
	input, err := run.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	request := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"stdio-crash-test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		string(call),
	}, "\n") + "\n"
	var stdout, stderr bytes.Buffer
	run.Stdout, run.Stderr = &stdout, &stderr
	if blockStderr {
		reader, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		defer writer.Close()
		// No reader drains this pipe, including after worker failure. This also
		// catches CLI fatal logging/panic that would block after Run returns.
		run.Stderr = writer
	}
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	wait := make(chan error, 1)
	go func() { wait <- run.Wait() }()
	if _, err := io.WriteString(input, request); err != nil {
		t.Fatal(err)
	}
	var worker *os.Process
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for worker == nil {
		select {
		case err := <-wait:
			t.Fatalf("server exited before tool started: %v; stdout: %s; stderr: %s", err, &stdout, &stderr)
		case <-ctx.Done():
			<-wait
			t.Fatalf("tool did not report worker PID: %v; stderr: %s", ctx.Err(), &stderr)
		case <-ticker.C:
			data, err := os.ReadFile(pidPath)
			if err != nil {
				continue
			}
			pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
			if err != nil {
				continue
			}
			if pid == run.Process.Pid || pid == os.Getpid() {
				t.Fatalf("tool executed outside the worker: %d", pid)
			}
			worker, err = os.FindProcess(pid)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	defer worker.Release()
	if blockStderr {
		time.Sleep(200 * time.Millisecond)
	}
	if err := worker.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-wait:
		if err == nil {
			t.Fatalf("expected worker failure; stdout: %s; stderr: %s", &stdout, &stderr)
		}
	case <-time.After(10 * time.Second):
		cancel()
		<-wait
		t.Fatalf("supervisor failed to exit after worker death (blocked stderr=%v)", blockStderr)
	}
	if ctx.Err() != nil {
		t.Fatalf("supervisor did not exit: %v; stderr: %s", ctx.Err(), &stderr)
	}
	initialized, failures := 0, 0
	scanner := bufio.NewScanner(&stdout)
	for scanner.Scan() {
		var message struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Error   *struct {
				Code int `json:"code"`
				Data struct {
					ExitCode *int `json:"exitCode"`
				} `json:"data"`
			} `json:"error"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &message); err != nil || message.JSONRPC != "2.0" {
			t.Fatalf("stdout corrupted: %s; stderr: %s", scanner.Text(), &stderr)
		}
		switch string(message.ID) {
		case "1":
			if message.Error != nil {
				t.Fatalf("initialize failed: %s; stderr: %s", scanner.Text(), &stderr)
			}
			initialized++
		case `"worker-killed"`:
			if message.Error == nil || message.Error.Code != -32603 || message.Error.Data.ExitCode == nil || *message.Error.Data.ExitCode == 0 {
				t.Fatalf("missing crash diagnostic: %s; stderr: %s", scanner.Text(), &stderr)
			}
			failures++
		}
	}
	if err := scanner.Err(); err != nil || initialized != 1 || failures != 1 {
		t.Fatalf("expected initialize success and one tool error: initialized=%d failures=%d scan=%v; stderr: %s", initialized, failures, err, &stderr)
	}
}

func appendWithoutEnvKeys(environment []string, keys ...string) []string {
	blocked := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		blocked[strings.ToUpper(key)] = struct{}{}
	}

	filtered := make([]string, 0, len(environment))
	for _, item := range environment {
		key := item
		if index := strings.IndexByte(item, '='); index >= 0 {
			key = item[:index]
		}
		if _, found := blocked[strings.ToUpper(key)]; found {
			continue
		}
		filtered = append(filtered, item)
	}
	return filtered
}
