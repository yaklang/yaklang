package reifytools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
)

func findTool(t *testing.T, name string) *aitool.Tool {
	t.Helper()
	for _, tool := range CreateReifyTools() {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("tool %q not found", name)
	return nil
}

func invokeTool(ctx context.Context, t *testing.T, name string, params map[string]any) (map[string]any, string, error) {
	t.Helper()
	tool := findTool(t, name)
	var stdout, stderr bytes.Buffer
	result, err := tool.Callback(ctx, aitool.InvokeParams(params), nil, &stdout, &stderr)
	if result == nil {
		return nil, stderr.String(), err
	}
	object, ok := result.(map[string]any)
	if !ok {
		t.Fatalf("%s returned %T, want map[string]any", name, result)
	}
	return object, stderr.String(), err
}

func errorCode(object map[string]any) string {
	raw, _ := object["error"].(map[string]any)
	code, _ := raw["code"].(string)
	return code
}

func objectAt(t *testing.T, object map[string]any, key string) map[string]any {
	t.Helper()
	raw, ok := object[key].(map[string]any)
	require.Truef(t, ok, "%s is not an object: %#v", key, object[key])
	return raw
}

func arrayAt(t *testing.T, object map[string]any, key string) []any {
	t.Helper()
	raw, ok := object[key].([]any)
	require.Truef(t, ok, "%s is not an array: %#v", key, object[key])
	return raw
}

func compileFixture(t *testing.T) string {
	t.Helper()
	gcc, err := exec.LookPath("gcc")
	require.NoError(t, err, "gcc is required to build the reifytools ELF fixture")
	dir := t.TempDir()
	source := filepath.Join(dir, "sample.c")
	require.NoError(t, os.WriteFile(source, []byte(`#include <stdio.h>
int add(int a, int b) { return a + b; }
int main(void) {
    printf("reify-marker-string-12345 %d\n", add(2, 3));
    return 0;
}
`), 0o644))
	binary := filepath.Join(dir, "sample")
	cmd := exec.Command(gcc, "-O0", "-g", "-no-pie", "-o", binary, source)
	out, err := cmd.CombinedOutput()
	require.NoErrorf(t, err, "gcc failed: %s", string(out))
	return binary
}

func compileJavaFixture(t *testing.T) string {
	t.Helper()
	javac, err := exec.LookPath("javac")
	require.NoError(t, err, "javac is required to build the reifytools Java fixture")
	dir := t.TempDir()
	source := filepath.Join(dir, "Hello.java")
	require.NoError(t, os.WriteFile(source, []byte(`public class Hello {
    public int add(int a, int b) { return a + b; }
    public static void main(String[] args) { System.out.println(new Hello().add(2, 3)); }
}
`), 0o644))
	outDir := filepath.Join(dir, "classes")
	require.NoError(t, os.MkdirAll(outDir, 0o755))
	cmd := exec.Command(javac, "-d", outDir, source)
	out, err := cmd.CombinedOutput()
	require.NoErrorf(t, err, "javac failed: %s", string(out))
	return filepath.Join(outDir, "Hello.class")
}

func TestCreateReifyTools(t *testing.T) {
	tools := CreateReifyTools()
	require.Len(t, tools, 4)
	expected := map[string]bool{
		"reify_inspect": false,
		"reify_analyze": false,
		"reify_search":  false,
		"reify_project": false,
	}
	for _, tool := range tools {
		_, ok := expected[tool.Name]
		require.Truef(t, ok, "unexpected tool %q", tool.Name)
		expected[tool.Name] = true
		require.NotNil(t, tool.Callback)
	}
	for name, found := range expected {
		require.Truef(t, found, "missing tool %q", name)
	}
}

func TestReifyToolsSchema2020(t *testing.T) {
	for _, tool := range CreateReifyTools() {
		t.Run(tool.Name, func(t *testing.T) {
			raw, err := json.Marshal(tool.InputSchema)
			require.NoError(t, err)
			var plain any
			require.NoError(t, json.Unmarshal(raw, &plain))
			compiler := jsonschema.NewCompiler()
			compiler.DefaultDraft(jsonschema.Draft2020)
			resource := tool.Name + ".json"
			require.NoError(t, compiler.AddResource(resource, plain))
			_, err = compiler.Compile(resource)
			require.NoErrorf(t, err, "tool %s schema: %s", tool.Name, string(raw))
		})
	}
}

func TestReifyInspectViews(t *testing.T) {
	binary := compileFixture(t)
	ctx := context.Background()
	views := []string{"detect", "entry", "sections", "symbols", "functions", "imports", "relocs", "dynamic", "debuglink"}
	for _, view := range views {
		t.Run(view, func(t *testing.T) {
			params := map[string]any{"path": binary, "view": view, "limit": 50}
			if view == "functions" || view == "symbols" || view == "detect" {
				params["detail"] = "full"
			}
			result, stderr, err := invokeTool(ctx, t, "reify_inspect", params)
			require.NoError(t, err)
			require.Empty(t, stderr)
			require.Truef(t, result["ok"] == true, "view %s failed: %#v", view, result)
		})
	}
	result, _, err := invokeTool(ctx, t, "reify_inspect", map[string]any{"path": binary, "view": "sections", "hex": true})
	require.NoError(t, err)
	require.Equal(t, true, result["ok"])
	sections := arrayAt(t, result, "sections")
	require.NotEmpty(t, sections)
	first := sections[0].(map[string]any)
	address, ok := first["address"].(string)
	require.Truef(t, ok, "hex address is not a string: %#v", first["address"])
	require.Truef(t, strings.HasPrefix(address, "0x"), "hex address %q", address)

	result, _, err = invokeTool(ctx, t, "reify_inspect", map[string]any{"path": binary, "view": "functions", "detail": "summary", "limit": 50})
	require.NoError(t, err)
	require.Equal(t, true, result["ok"])
	require.Empty(t, arrayAt(t, result, "functions"))
	truncated := arrayAt(t, result, "truncated")
	foundTruncated := false
	for _, item := range truncated {
		if item == "functions" {
			foundTruncated = true
		}
	}
	require.True(t, foundTruncated, "summary did not mark functions as truncated")
	stats := objectAt(t, result, "stats")
	require.Equal(t, true, stats["clipped"])
}

func TestReifyAnalyzeActions(t *testing.T) {
	binary := compileFixture(t)
	ctx := context.Background()

	sections, _, err := invokeTool(ctx, t, "reify_inspect", map[string]any{"path": binary, "view": "functions", "detail": "full", "limit": 50, "hex": true})
	require.NoError(t, err)
	require.Equal(t, true, sections["ok"])
	functions := arrayAt(t, sections, "functions")
	require.NotEmpty(t, functions)
	mainFunction := ""
	var mainAddress string
	for _, item := range functions {
		record := item.(map[string]any)
		name, _ := record["name"].(string)
		if name == "main" {
			mainFunction = name
			mainAddress, _ = record["address"].(string)
			break
		}
	}
	if mainFunction == "" {
		first := functions[0].(map[string]any)
		mainFunction, _ = first["name"].(string)
		mainAddress, _ = first["address"].(string)
	}
	require.NotEmpty(t, mainFunction)
	require.NotEmpty(t, mainAddress)

	t.Run("disasm", func(t *testing.T) {
		result, _, err := invokeTool(ctx, t, "reify_analyze", map[string]any{
			"path": binary, "action": "disasm", "function": mainFunction, "limit": 50,
		})
		require.NoError(t, err)
		require.Truef(t, result["ok"] == true, "disasm failed: %#v", result)
	})
	t.Run("source", func(t *testing.T) {
		result, _, err := invokeTool(ctx, t, "reify_analyze", map[string]any{
			"path": binary, "action": "source", "function": mainFunction, "detail": "body",
		})
		require.NoError(t, err)
		require.Truef(t, result["ok"] == true, "source failed: %#v", result)
	})
	t.Run("explain", func(t *testing.T) {
		result, _, err := invokeTool(ctx, t, "reify_analyze", map[string]any{
			"path": binary, "action": "explain", "address": mainAddress,
		})
		require.NoError(t, err)
		require.Truef(t, result["ok"] == true, "explain failed: %#v", result)
	})
	t.Run("calls", func(t *testing.T) {
		result, _, err := invokeTool(ctx, t, "reify_analyze", map[string]any{
			"path": binary, "action": "calls", "function": mainFunction, "depth": 1,
		})
		require.NoError(t, err)
		require.Truef(t, result["ok"] == true, "calls failed: %#v", result)
	})
	t.Run("structs", func(t *testing.T) {
		result, _, err := invokeTool(ctx, t, "reify_analyze", map[string]any{
			"path": binary, "action": "structs", "limit": 10,
		})
		require.NoError(t, err)
		require.Truef(t, result["ok"] == true, "structs failed: %#v", result)
	})
	t.Run("java", func(t *testing.T) {
		classFile := compileJavaFixture(t)
		result, _, err := invokeTool(ctx, t, "reify_analyze", map[string]any{
			"path": classFile, "action": "java", "class_name": "Hello", "decompile": true,
		})
		require.NoError(t, err)
		require.Truef(t, result["ok"] == true, "java failed: %#v", result)
		javaObject := objectAt(t, result, "java")
		classes := arrayAt(t, javaObject, "classes")
		require.NotEmpty(t, classes)
	})
}

func TestReifySearchActions(t *testing.T) {
	binary := compileFixture(t)
	ctx := context.Background()

	functionsResult, _, err := invokeTool(ctx, t, "reify_inspect", map[string]any{
		"path": binary, "view": "functions", "detail": "full", "limit": 50, "hex": true,
	})
	require.NoError(t, err)
	functions := arrayAt(t, functionsResult, "functions")
	require.NotEmpty(t, functions)
	mainAddress, _ := functions[0].(map[string]any)["address"].(string)
	require.NotEmpty(t, mainAddress)

	t.Run("strings", func(t *testing.T) {
		result, _, err := invokeTool(ctx, t, "reify_search", map[string]any{
			"path": binary, "action": "strings", "min_len": 4, "limit": 100,
		})
		require.NoError(t, err)
		require.Truef(t, result["ok"] == true, "strings failed: %#v", result)
		require.NotEmpty(t, arrayAt(t, result, "strings"))
	})
	t.Run("search", func(t *testing.T) {
		result, _, err := invokeTool(ctx, t, "reify_search", map[string]any{
			"path": binary, "action": "search", "value": "reify-marker-string-12345",
			"kind": "string_c", "substring": true, "min_len": 4,
		})
		require.NoError(t, err)
		require.Truef(t, result["ok"] == true, "search failed: %#v", result)
		require.NotEmpty(t, arrayAt(t, result, "constants"))
	})
	t.Run("xref", func(t *testing.T) {
		result, _, err := invokeTool(ctx, t, "reify_search", map[string]any{
			"path": binary, "action": "xref", "address": mainAddress, "sources": "all",
		})
		require.NoError(t, err)
		require.Truef(t, result["ok"] == true, "xref failed: %#v", result)
	})
	t.Run("extract", func(t *testing.T) {
		result, _, err := invokeTool(ctx, t, "reify_search", map[string]any{
			"path": binary, "action": "extract", "address": mainAddress, "kind": "u8", "size": 16,
		})
		require.NoError(t, err)
		require.Truef(t, result["ok"] == true, "extract failed: %#v", result)
	})
	t.Run("dump", func(t *testing.T) {
		result, _, err := invokeTool(ctx, t, "reify_search", map[string]any{
			"path": binary, "action": "dump", "section": ".text", "size": 32,
		})
		require.NoError(t, err)
		require.Truef(t, result["ok"] == true, "dump failed: %#v", result)
		require.NotNil(t, result["dump"])
	})
	t.Run("table", func(t *testing.T) {
		result, _, err := invokeTool(ctx, t, "reify_search", map[string]any{
			"path": binary, "action": "table", "address": mainAddress, "stride": 4, "count": 2,
			"fields": []any{"value:u32@0"}, "allow_zero_rows": true,
		})
		require.NoError(t, err)
		require.Truef(t, result["ok"] == true, "table failed: %#v", result)
	})
}

func TestReifyProjectLifecycle(t *testing.T) {
	binary := compileFixture(t)
	store := t.TempDir()
	ctx := context.Background()

	createResult, stderr, err := invokeTool(ctx, t, "reify_project", map[string]any{
		"op": "create", "path": binary, "store": store,
	})
	require.NoError(t, err)
	require.Empty(t, stderr)
	require.Truef(t, createResult["ok"] == true, "project create failed: %#v", createResult)
	project := objectAt(t, createResult, "project")
	projectID, _ := project["project_id"].(string)
	require.NotEmpty(t, projectID)

	listResult, _, err := invokeTool(ctx, t, "reify_project", map[string]any{
		"op": "list", "store": store,
	})
	require.NoError(t, err)
	require.Truef(t, listResult["ok"] == true, "project list failed: %#v", listResult)

	statsResult, _, err := invokeTool(ctx, t, "reify_project", map[string]any{
		"op": "stats", "store": store, "id": projectID,
	})
	require.NoError(t, err)
	require.Truef(t, statsResult["ok"] == true, "project stats failed: %#v", statsResult)

	analyzeResult, _, err := invokeTool(ctx, t, "reify_project", map[string]any{
		"op": "analyze", "store": store, "id": projectID, "function": "main", "timeout_seconds": 180,
	})
	require.NoError(t, err)
	require.Truef(t, analyzeResult["ok"] == true, "project analyze failed: %#v", analyzeResult)

	readResult, _, err := invokeTool(ctx, t, "reify_project", map[string]any{
		"op": "read", "store": store, "id": projectID, "function": "main", "mode": "source",
	})
	require.NoError(t, err)
	require.Truef(t, readResult["ok"] == true, "project read failed: %#v", readResult)
	project = objectAt(t, readResult, "project")
	require.Contains(t, project, "text")
}

func TestReifyToolsNegativeAndCancellation(t *testing.T) {
	binary := compileFixture(t)
	ctx := context.Background()

	t.Run("input_not_found", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "does-not-exist.bin")
		result, _, err := invokeTool(ctx, t, "reify_inspect", map[string]any{"path": missing})
		require.NoError(t, err)
		require.Equal(t, false, result["ok"])
		require.Equal(t, "input_not_found", errorCode(result))
	})
	t.Run("unsupported_input", func(t *testing.T) {
		text := filepath.Join(t.TempDir(), "note.txt")
		require.NoError(t, os.WriteFile(text, []byte("this is not a binary\n"), 0o644))
		result, _, err := invokeTool(ctx, t, "reify_inspect", map[string]any{"path": text})
		require.NoError(t, err)
		require.Equal(t, false, result["ok"])
		require.Equal(t, "unsupported_input", errorCode(result))
	})
	t.Run("invalid_view", func(t *testing.T) {
		_, _, err := invokeTool(ctx, t, "reify_inspect", map[string]any{"path": binary, "view": "nope"})
		require.Error(t, err)
	})
	t.Run("invalid_action", func(t *testing.T) {
		_, _, err := invokeTool(ctx, t, "reify_analyze", map[string]any{"path": binary, "action": "nope"})
		require.Error(t, err)
	})
	t.Run("invalid_timeout", func(t *testing.T) {
		_, _, err := invokeTool(ctx, t, "reify_inspect", map[string]any{"path": binary, "timeout_seconds": 0})
		require.Error(t, err)
		_, _, err = invokeTool(ctx, t, "reify_inspect", map[string]any{"path": binary, "timeout_seconds": 601})
		require.Error(t, err)
	})
	t.Run("missing_path", func(t *testing.T) {
		_, _, err := invokeTool(ctx, t, "reify_search", map[string]any{"action": "strings"})
		require.Error(t, err)
	})
	t.Run("canceled_context", func(t *testing.T) {
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		started := time.Now()
		_, _, err := invokeTool(canceled, t, "reify_inspect", map[string]any{"path": binary})
		require.Error(t, err)
		require.True(t, errors.Is(err, context.Canceled))
		require.Less(t, time.Since(started), time.Second)
	})
	t.Run("stderr_business_error", func(t *testing.T) {
		classFile := compileJavaFixture(t)
		_, stderr, err := invokeTool(ctx, t, "reify_analyze", map[string]any{
			"path": classFile, "action": "java", "class_name": "MissingClass",
		})
		require.NoError(t, err)
		require.Contains(t, stderr, "[reify:class_not_found]")
	})
}

func TestReifyBoundaryContracts(t *testing.T) {
	binary := compileFixture(t)
	ctx := context.Background()

	t.Run("inspect_sections_address", func(t *testing.T) {
		full, _, err := invokeTool(ctx, t, "reify_inspect", map[string]any{
			"path": binary, "view": "sections", "detail": "full", "hex": true, "limit": 200,
		})
		require.NoError(t, err)
		require.Equal(t, true, full["ok"])
		rows := arrayAt(t, full, "sections")
		require.NotEmpty(t, rows)
		first := rows[0].(map[string]any)
		address, ok := first["address"].(string)
		require.Truef(t, ok && strings.HasPrefix(address, "0x"), "section address = %#v", first["address"])
		filtered, _, err := invokeTool(ctx, t, "reify_inspect", map[string]any{
			"path": binary, "view": "sections", "address": address, "detail": "full", "hex": true, "limit": 200,
		})
		require.NoError(t, err)
		require.Equal(t, true, filtered["ok"])
		filteredRows := arrayAt(t, filtered, "sections")
		require.NotEmpty(t, filteredRows)
		require.LessOrEqual(t, len(filteredRows), len(rows))
		stats := objectAt(t, filtered, "stats")
		require.Equal(t, fmt.Sprint(len(filteredRows)), fmt.Sprint(stats["sections"]))
	})

	t.Run("inspect_sections_invalid_address", func(t *testing.T) {
		_, _, err := invokeTool(ctx, t, "reify_inspect", map[string]any{
			"path": binary, "view": "sections", "address": "not-a-number",
		})
		require.Error(t, err)
	})

	t.Run("disasm_all", func(t *testing.T) {
		result, _, err := invokeTool(ctx, t, "reify_analyze", map[string]any{
			"path": binary, "action": "disasm", "all": true, "limit": 5, "detail": "full",
		})
		require.NoError(t, err)
		require.Truef(t, result["ok"] == true, "disasm all failed: %#v", result)
		instructions := arrayAt(t, result, "instructions")
		require.NotEmpty(t, instructions)
		require.LessOrEqual(t, len(instructions), 5)
	})

	t.Run("disasm_range_mutual_exclusion", func(t *testing.T) {
		for _, params := range []map[string]any{
			{"path": binary, "action": "disasm", "range": "0x1000:0x2000", "address": "0x1000"},
			{"path": binary, "action": "disasm", "range": "0x1000:0x2000", "size": "0x10"},
			{"path": binary, "action": "disasm", "function": "main", "all": true},
			{"path": binary, "action": "disasm", "function": "main", "address": "0x1000"},
		} {
			_, _, err := invokeTool(ctx, t, "reify_analyze", params)
			require.Errorf(t, err, "params %#v should fail validation", params)
		}
	})
}

func TestReifyToolsAcceptRuntimeMetadata(t *testing.T) {
	binary := compileFixture(t)
	store := t.TempDir()
	cases := []struct {
		name   string
		params map[string]any
	}{
		{
			name: "reify_inspect",
			params: map[string]any{
				"path": binary,
				"view": "detect",
			},
		},
		{
			name: "reify_analyze",
			params: map[string]any{
				"path":   binary,
				"action": "disasm",
				"all":    true,
				"limit":  1,
			},
		},
		{
			name: "reify_search",
			params: map[string]any{
				"path":    binary,
				"action":  "strings",
				"min_len": 4,
				"limit":   5,
			},
		},
		{
			name: "reify_project",
			params: map[string]any{
				"op":    "list",
				"store": store,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tool := findTool(t, tc.name)
			params := aitool.InvokeParams{}
			for key, value := range tc.params {
				params[key] = value
			}
			params["runtime_id"] = "runtime-test-id"
			result, err := tool.InvokeWithParams(params)
			require.NoError(t, err)
			require.Truef(t, result.Success, "invoke failed: %#v", result)
			execResult, ok := result.Data.(*aitool.ToolExecutionResult)
			require.Truef(t, ok, "data type = %T", result.Data)
			semantic, ok := execResult.Result.(map[string]any)
			require.Truef(t, ok, "result type = %T", execResult.Result)
			require.Equalf(t, true, semantic["ok"], "semantic result: %#v", semantic)
		})
	}
}
