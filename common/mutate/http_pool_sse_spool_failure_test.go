package mutate

import (
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/utils/lowhttp/httpctx"
)

var errSSESpoolDiskFull = errors.New("injected SSE spool failure: no space left on device")

// installSSESpoolOpener replaces the spool opener for one test and returns the
// directory the spool files are created in. The hook is restored after the test,
// by which point the pool has drained and no request goroutine touches it.
func installSSESpoolOpener(t *testing.T, open func(dir, name string) (sseSpoolFile, error)) string {
	t.Helper()

	dir := t.TempDir()
	original := sseSpoolOpenFile
	sseSpoolOpenFile = func(name string) (sseSpoolFile, error) {
		return open(dir, name)
	}
	t.Cleanup(func() {
		sseSpoolOpenFile = original
	})
	return dir
}

// shortWriteSSESpoolFile fails after a number of successful writes, the way a
// full disk shows up mid-stream: Write reports a short write together with an
// error. Writes are counted per file so the header spool stays healthy.
type shortWriteSSESpoolFile struct {
	sseSpoolFile

	mu        sync.Mutex
	writes    int
	failAfter int
}

func (f *shortWriteSSESpoolFile) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes++
	if f.writes > f.failAfter {
		// A short write that also reports the disk error, exactly what a real
		// full disk does to a partial chunk.
		return len(p) / 2, errSSESpoolDiskFull
	}
	return f.sseSpoolFile.Write(p)
}

func serveSSEOversizeEvents(t *testing.T, events []string) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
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
}

func requireNoSpoolFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	require.Empty(t, names, "failed spool must remove its residual files, found %v", names)
}

func requireSpoolFailureKeepsPreview(t *testing.T, final *HttpResult, fullBody string) {
	t.Helper()

	require.NoError(t, final.Error)
	require.NotNil(t, final.LowhttpResponse)
	require.True(t, final.LowhttpResponse.TooLarge,
		"a failed disk capture must keep the too-large flag")
	reqIns := final.LowhttpResponse.RequestInstance
	require.NotNil(t, reqIns)
	require.True(t, httpctx.GetResponseTooLarge(reqIns))
	require.Empty(t, httpctx.GetResponseTooLargeHeaderFile(reqIns),
		"an incomplete header spool must never be published")
	require.Empty(t, httpctx.GetResponseTooLargeBodyFile(reqIns),
		"an incomplete body spool must never be published")
	require.Contains(t, httpctx.GetResponseTooLargeSpoolError(reqIns), errSSESpoolDiskFull.Error(),
		"the request must explicitly record that the complete capture is unavailable")

	// The in-memory preview survives: it is truncated at the limit, not dropped.
	preview := lowhttp.GetHTTPPacketBody(final.ResponseRaw)
	require.Equal(t, sseOversizeLimit, len(preview), "the truncated in-memory preview must still be delivered")
	require.Equal(t, fullBody[:sseOversizeLimit], string(preview))
}

// A disk that starts failing mid-stream must not turn a truncated spool file
// into a published "complete capture".
func TestHTTPPoolSSEOversizeSpoolWriteFailureKeepsPreviewOnly(t *testing.T) {
	events, fullBody := sseOversizeEventsPayload("b")
	dir := installSSESpoolOpener(t, func(dir, name string) (sseSpoolFile, error) {
		fp, err := os.CreateTemp(dir, name)
		if err != nil {
			return nil, err
		}
		if !strings.Contains(name, "response-body") {
			return fp, nil
		}
		// Write 1 is the already buffered body, write 2 the first overflowing
		// chunk; the next chunk is the one that hits the full disk.
		return &shortWriteSSESpoolFile{sseSpoolFile: fp, failAfter: 2}, nil
	})

	final := runSSEOversizePool(t, 10, serveSSEOversizeEvents(t, events))
	requireSpoolFailureKeepsPreview(t, final, fullBody)
	require.Contains(t, final.ExtraInfo[httpPoolExtraInfoSSESpoolError], errSSESpoolDiskFull.Error())
	requireNoSpoolFiles(t, dir)
}

// A spool file that cannot even be created must also end as preview-only, and
// the header that was already created has to be removed.
func TestHTTPPoolSSEOversizeSpoolCreateFailureKeepsPreviewOnly(t *testing.T) {
	events, fullBody := sseOversizeEventsPayload("c")
	dir := installSSESpoolOpener(t, func(dir, name string) (sseSpoolFile, error) {
		if strings.Contains(name, "response-body") {
			return nil, errSSESpoolDiskFull
		}
		return os.CreateTemp(dir, name)
	})

	final := runSSEOversizePool(t, 10, serveSSEOversizeEvents(t, events))
	requireSpoolFailureKeepsPreview(t, final, fullBody)
	require.Contains(t, httpctx.GetResponseTooLargeSpoolError(final.LowhttpResponse.RequestInstance),
		"create SSE response body spool")
	requireNoSpoolFiles(t, dir)
}

type nilErrorShortWriter struct{ *os.File }

func (w nilErrorShortWriter) Write(p []byte) (int, error) {
	return len(p) / 2, nil
}

func TestSSESpoolWriteAllRejectsShortWrite(t *testing.T) {
	fp, err := os.CreateTemp(t.TempDir(), "sse-spool-short-write")
	require.NoError(t, err)
	t.Cleanup(func() { _ = fp.Close() })

	require.NoError(t, sseSpoolWriteAll(fp, []byte("complete")))
	require.ErrorIs(t, sseSpoolWriteAll(nilErrorShortWriter{fp}, []byte("0123456789")), io.ErrShortWrite)
}
