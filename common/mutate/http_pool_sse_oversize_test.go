package mutate

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/utils/lowhttp/httpctx"
)

const (
	sseOversizeLimit     = 64 * 1024
	sseOversizeEventSize = 64 * 1024
	sseOversizeEvents    = 4
)

// sseOversizeEventsPayload returns the per-event payloads and the concatenation
// of them, which is the complete stream body.
func sseOversizeEventsPayload(fill string) ([]string, string) {
	lines := make([]string, 0, sseOversizeEvents)
	var full strings.Builder
	for i := 0; i < sseOversizeEvents; i++ {
		line := fmt.Sprintf("data: %s\n\n", strings.Repeat(fill, sseOversizeEventSize))
		lines = append(lines, line)
		full.WriteString(line)
	}
	return lines, full.String()
}

// runSSEOversizePoolRequests drives the pool over the given paths and returns
// the final aggregated result of each request, skipping incremental updates.
func runSSEOversizePoolRequests(t *testing.T, srv *httptest.Server, timeoutSeconds float64, targets ...string) []*HttpResult {
	t.Helper()

	host, port, err := utils.ParseStringToHostPort(srv.URL)
	require.NoError(t, err)
	rawRequests := make([]string, 0, len(targets))
	for _, target := range targets {
		rawRequests = append(rawRequests, fmt.Sprintf(
			"GET %v HTTP/1.1\r\nHost: %v\r\nAccept: text/event-stream\r\n\r\n",
			target,
			utils.HostPort(host, port),
		))
	}

	results, err := _httpPool(
		rawRequests,
		_httpPool_Host(srv.URL, false),
		_httpPool_SetSize(len(rawRequests)),
		_httpPool_PerRequestTimeout(timeoutSeconds),
		_httpPool_MaxContentLength(sseOversizeLimit),
	)
	require.NoError(t, err)

	var finals []*HttpResult
	for result := range results {
		if result == nil {
			continue
		}
		if result.ExtraInfo != nil && result.ExtraInfo[httpPoolExtraInfoSSEUpdate] == "1" {
			continue
		}
		finals = append(finals, result)
	}
	return finals
}

func runSSEOversizePool(t *testing.T, timeoutSeconds float64, handler http.HandlerFunc) *HttpResult {
	t.Helper()

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	finals := runSSEOversizePoolRequests(t, srv, timeoutSeconds, "/events")
	require.Len(t, finals, 1)
	return finals[0]
}

func spoolPaths(t *testing.T, result *HttpResult) (string, string) {
	t.Helper()

	require.NotNil(t, result.LowhttpResponse)
	require.True(t, result.LowhttpResponse.TooLarge, "oversized SSE response must be marked as too large")
	require.NotNil(t, result.LowhttpResponse.RequestInstance)

	headerFile := httpctx.GetResponseTooLargeHeaderFile(result.LowhttpResponse.RequestInstance)
	bodyFile := httpctx.GetResponseTooLargeBodyFile(result.LowhttpResponse.RequestInstance)
	require.NotEmpty(t, headerFile, "spooled response header path must be recorded")
	require.NotEmpty(t, bodyFile, "spooled response body path must be recorded")
	t.Cleanup(func() {
		_ = os.Remove(headerFile)
		_ = os.Remove(bodyFile)
	})
	return headerFile, bodyFile
}

func requireSSEOversizeSpill(t *testing.T, result *HttpResult, wantBody string) (string, string) {
	t.Helper()

	require.NoError(t, result.Error)
	headerFile, bodyFile := spoolPaths(t, result)

	headerRaw, err := os.ReadFile(headerFile)
	require.NoError(t, err)
	require.Contains(t, string(headerRaw), "text/event-stream", "spooled header must be the response header")

	bodyRaw, err := os.ReadFile(bodyFile)
	require.NoError(t, err)
	require.Equal(t, wantBody, string(bodyRaw), "spooled body must keep every byte beyond the limit")

	// The in-memory response stays truncated at the limit; only the spooled file is complete.
	require.Equal(t, sseOversizeLimit, len(lowhttp.GetHTTPPacketBody(result.ResponseRaw)))
	return headerFile, bodyFile
}

func TestHTTPPoolSSEOversizeResponseSpill(t *testing.T) {
	events, fullBody := sseOversizeEventsPayload("a")
	writeEvents := func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, ok := w.(http.Flusher)
		require.True(t, ok)
		for _, event := range events {
			_, err := w.Write([]byte(event))
			require.NoError(t, err)
			flusher.Flush()
			time.Sleep(300 * time.Millisecond)
		}
	}

	t.Run("stream reaches end of body", func(t *testing.T) {
		final := runSSEOversizePool(t, 10, func(w http.ResponseWriter, r *http.Request) {
			writeEvents(w)
		})
		requireSSEOversizeSpill(t, final, fullBody)
	})

	// A timeout is the normal way an SSE stream ends, and it can leave lowhttp
	// without a response instance; the oversize marker must survive that path.
	t.Run("stream times out", func(t *testing.T) {
		release := make(chan struct{})
		final := runSSEOversizePool(t, 2, func(w http.ResponseWriter, r *http.Request) {
			writeEvents(w)
			select {
			case <-release:
			case <-r.Context().Done():
			}
		})
		t.Cleanup(func() { close(release) })
		requireSSEOversizeSpill(t, final, fullBody)
	})
}

// Concurrent oversized streams must not share spool files: a fixed name would
// let one response overwrite the body of another.
func TestHTTPPoolSSEOversizeSpillIsPerResponse(t *testing.T) {
	type stream struct {
		events   []string
		fullBody string
	}
	streams := map[string]*stream{}
	for _, name := range []string{"a", "b"} {
		events, fullBody := sseOversizeEventsPayload(name)
		streams["/events/"+name] = &stream{events: events, fullBody: fullBody}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, ok := streams[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, ok := w.(http.Flusher)
		require.True(t, ok)
		for _, event := range s.events {
			_, err := w.Write([]byte(event))
			require.NoError(t, err)
			flusher.Flush()
			time.Sleep(300 * time.Millisecond)
		}
	}))
	t.Cleanup(srv.Close)

	finals := runSSEOversizePoolRequests(t, srv, 10, "/events/a", "/events/b")
	require.Len(t, finals, 2)

	bodyFiles := make(map[string]string, len(finals))
	for _, final := range finals {
		parsed, err := url.Parse(final.Url)
		require.NoError(t, err)
		want, ok := streams[parsed.Path]
		require.True(t, ok, "unexpected response url %q", final.Url)
		headerFile, bodyFile := requireSSEOversizeSpill(t, final, want.fullBody)
		bodyFiles[bodyFile] = headerFile
	}
	require.Len(t, bodyFiles, 2, "each stream needs its own spooled body file")
	headerFiles := make(map[string]struct{}, len(bodyFiles))
	for _, headerFile := range bodyFiles {
		headerFiles[headerFile] = struct{}{}
	}
	require.Len(t, headerFiles, 2, "each stream needs its own spooled header file")
}
