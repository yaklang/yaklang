//go:build ssa2llvm_yak_e2e

package tests

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestYakAOTTools(t *testing.T) {
	t.Run("codec", func(t *testing.T) {
		const sha256Yak = "e378e72a75855c08d49b6421b04374a1c16d36f4f1cec3d06a3da38053a8fdcd"
		checkYakFixture(t, "codec", sha256Yak+"\neWFr\nyak\n79616b\nyak\n")
	})
	t.Run("aes", func(t *testing.T) {
		checkYakFixture(t, "aes", "3b84a2fd51a2b43ca3aeefe28c1d0390\nyak\n")
	})
	t.Run("http_post", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if r.Method != http.MethodPost || r.URL.Path != "/echo" || r.Header.Get("X-Probe") != "ssa2llvm" {
				http.Error(w, "unexpected request", http.StatusBadRequest)
				return
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, "cannot read request body", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			fmt.Fprintf(w, "echo: %s", body)
		}))
		t.Cleanup(srv.Close)
		for _, key := range []string{"YAK_PROXY", "yak_proxy", "HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "proxy"} {
			t.Setenv(key, "")
		}
		t.Setenv("SSA2LLVM_ECHO_PORT", strconv.Itoa(srv.Listener.Addr().(*net.TCPAddr).Port))
		checkYakFixture(t, "http_post", "201\necho: hello from Yak\n")
		require.EqualValues(t, 1, calls.Load(), "expected one request to the loopback server")
	})
}
