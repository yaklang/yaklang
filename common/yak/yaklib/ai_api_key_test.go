package yaklib

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
)

// TestGetAIApiKeyByOnlineParsesEnvelope 锁定在线换 Key 的真实契约：
// POST api/apikey 返回 {"ok":true,"apikey":"mf-...","from":"PostApikeyHandler"}，
// 函数必须返回 apikey 本身；把 JSON 信封当成 Key 会让后续请求全部 401。
func TestGetAIApiKeyByOnlineParsesEnvelope(t *testing.T) {
	previousBase, previousProxy := consts.GetOnlineBaseUrl(), consts.GetOnlineBaseUrlProxy()
	t.Cleanup(func() {
		consts.SetOnlineBaseUrl(previousBase)
		consts.SetOnlineBaseUrlProxy(previousProxy)
	})
	consts.SetOnlineBaseUrlProxy("")

	t.Run("success", func(t *testing.T) {
		var gotAuth, gotMethod, gotPath string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotAuth, gotMethod, gotPath = r.Header.Get("Authorization"), r.Method, r.URL.Path
			w.Header().Set("Content-Type", "application/octet-stream")
			fmt.Fprint(w, `{"ok":true,"apikey":"mf-created-key","from":"PostApikeyHandler"}`)
		}))
		defer srv.Close()
		consts.SetOnlineBaseUrl(srv.URL)

		key, err := NewOnlineClient(srv.URL).GetAIApiKeyByOnline(context.Background(), "login-token")
		require.NoError(t, err)
		require.Equal(t, "mf-created-key", key)
		require.Equal(t, "login-token", gotAuth, "登录 token 只作为 Authorization 凭证")
		require.Equal(t, http.MethodPost, gotMethod)
		require.Equal(t, "/api/apikey", gotPath)
	})

	for _, tc := range []struct {
		name    string
		status  int
		body    string
		message string
	}{
		{name: "ok=false", status: http.StatusOK, body: `{"ok":false,"reason":"token expired","message":"please login"}`, message: "token expired"},
		{name: "缺少 apikey", status: http.StatusOK, body: `{"ok":true}`, message: "no apikey"},
		{name: "空 apikey", status: http.StatusOK, body: `{"ok":true,"apikey":"   "}`, message: "no apikey"},
		{name: "非 JSON", status: http.StatusOK, body: `mf-raw-key`, message: "invalid response"},
		{name: "HTTP 401", status: http.StatusUnauthorized, body: `{"reason":"unauthorized"}`, message: "unauthorized"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			consts.SetOnlineBaseUrl(srv.URL)

			key, err := NewOnlineClient(srv.URL).GetAIApiKeyByOnline(context.Background(), "login-token")
			require.Error(t, err)
			require.Empty(t, key)
			require.Contains(t, err.Error(), tc.message)
		})
	}
}
