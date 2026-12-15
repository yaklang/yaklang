package mcp

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestWebFuzzerProjectSwitchDuringExecution(t *testing.T) {
	for _, tc := range []struct {
		name               string
		sequence, syncSave bool
	}{{"tab-sync", false, true}, {"sequence-async", true, false}} {
		t.Run(tc.name, func(t *testing.T) {
			srv, ctx := newWebFuzzerToolTestServer(t)
			original := consts.CaptureProjectDatabaseBinding()
			syncSave, saveFlows := consts.GLOBAL_DB_SAVE_SYNC.IsSet(), consts.GLOBAL_HTTP_FLOW_SAVE.IsSet()
			dir := t.TempDir()
			open := func(name string) *gorm.DB {
				db, err := consts.CreateProjectDatabase(filepath.Join(dir, name))
				require.NoError(t, err)
				t.Cleanup(func() { db.Close() })
				return db
			}
			a, b := open("a.db"), open("b.db")
			t.Cleanup(func() {
				consts.BindProjectDatabaseWithReader(original.Database, original.ReadDatabase, original.Path)
				consts.GLOBAL_DB_SAVE_SYNC.SetTo(syncSave)
				consts.GLOBAL_HTTP_FLOW_SAVE.SetTo(saveFlows)
			})
			consts.BindProjectDatabaseWithReader(a, nil, filepath.Join(dir, "a.db"))
			consts.GLOBAL_DB_SAVE_SYNC.SetTo(tc.syncSave)
			consts.GLOBAL_HTTP_FLOW_SAVE.SetTo(true)
			// Both projects allocate the same first task ID. A late Save must not overwrite B.
			sentinel := &schema.WebFuzzerTask{FuzzerIndex: "keep-in-b"}
			require.NoError(t, b.Create(sentinel).Error)
			var once sync.Once
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// Start the first task in A, switch before its first response and any child task.
				once.Do(func() { consts.BindProjectDatabaseWithReader(b, nil, filepath.Join(dir, "b.db")) })
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("local result"))
			}))
			defer target.Close()
			packet := fmt.Sprintf("GET / HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", strings.TrimPrefix(target.URL, "http://"))
			invokeWebFuzzerTool(t, ctx, srv, "create_web_fuzzer_group", map[string]any{
				"groupId": "a-group", "groupName": "Project A", "initialTabs": []any{map[string]any{"tabId": "local", "request": packet, "isHttps": false}},
			})
			tool, args, want := "execute_web_fuzzer_tab", map[string]any{"tabId": "local"}, 1
			if tc.sequence {
				invokeWebFuzzerTool(t, ctx, srv, "set_web_fuzzer_sequence", map[string]any{"groupId": "a-group",
					"steps": []any{map[string]any{"tabId": "local"}, map[string]any{"tabId": "local"}}})
				tool, args, want = "execute_web_fuzzer_sequence", map[string]any{"groupId": "a-group"}, 2
			}
			res, err := InvokeBuiltinTool(ctx, srv, tool, args)
			require.NoError(t, err)
			require.Same(t, b, consts.GetGormProjectDatabase())
			drained := make(chan struct{})
			require.NoError(t, yakit.EnqueueDBSave(func(*gorm.DB) error { close(drained); return nil }))
			select {
			case <-drained:
			case <-time.After(5 * time.Second):
				t.Fatal("database queue did not drain")
			}
			count := func(db *gorm.DB, model any, expected int) {
				var n int
				require.NoError(t, db.Model(model).Count(&n).Error)
				assert.Equal(t, expected, n, "%T", model)
			}
			count(a, &schema.WebFuzzerTask{}, want)
			count(a, &schema.WebFuzzerResponse{}, want)
			count(a, &schema.HTTPFlow{}, want)
			count(b, &schema.WebFuzzerTask{}, 1)
			count(b, &schema.WebFuzzerResponse{}, 0)
			count(b, &schema.HTTPFlow{}, 0)
			var kept schema.WebFuzzerTask
			require.NoError(t, b.First(&kept, sentinel.ID).Error)
			assert.Equal(t, "keep-in-b", kept.FuzzerIndex)
			var tasks []schema.WebFuzzerTask
			require.NoError(t, a.Find(&tasks).Error)
			for _, task := range tasks {
				assert.True(t, task.Ok, task.Reason)
			}
			payload := decodeWebFuzzerToolResult(t, res)
			assert.Equal(t, true, payload["ok"])
			assert.Equal(t, true, payload["projectChanged"])
		})
	}
}

func TestWebFuzzerRejectsStaleProjectAtRPCEntry(t *testing.T) {
	srv, ctx := newWebFuzzerToolTestServer(t)
	// Simulate a switch after MCP checked the snapshot but before gRPC accepted it.
	plan := webFuzzerEnginePlan{
		DB: srv.getProjectDatabase(), ProjectID: "previous-project", Timeout: 5 * time.Second,
		Steps: []webFuzzerEngineStep{{Request: &ypb.FuzzerRequest{FuzzerIndex: "stale"}}},
	}
	for _, sequence := range []bool{false, true} {
		res, err := plan.execute(ctx, srv.grpcClient, sequence)
		require.NoError(t, err)
		require.True(t, res.IsError)
		require.Contains(t, decodeWebFuzzerToolResult(t, res)["reason"], "project changed before execution")
	}
}
