//go:build !yakit_exclude

package yakgrpc

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"golang.org/x/sync/errgroup"
)

func TestGRPCMUSTPASS_MITMV2_SaveScopeAndShutdownBacklog(t *testing.T) {
	client := isolateMITMTestSideEffects(t)
	rpcCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	const droppedPath = "/save-scope/included/drop"
	t.Cleanup(yakit.SetGlobalPluginScanLists([]string{droppedPath}, nil))

	jsonBody := []byte("{\"message\":\"" + strings.Repeat("普通文本 \\\"quoted\\\" ", 256) + "\"}")
	binaryBody := []byte{0, 0xff, '\r', '\n', '\\', 'b'}
	bodyByPath := map[string][]byte{droppedPath: jsonBody}
	for i := range 12 {
		body := jsonBody
		if i%2 == 0 {
			body = binaryBody
		}
		bodyByPath[fmt.Sprintf("/save-scope/excluded/%d", i)] = body
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := bodyByPath[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(body)
	}))
	defer upstream.Close()

	streamCtx, stopMITM := context.WithCancel(rpcCtx)
	defer stopMITM()
	stream, err := client.MITMV2(streamCtx)
	require.NoError(t, err)
	port := utils.GetRandomAvailableTCPPort()
	require.NoError(t, stream.Send(&ypb.MITMV2Request{
		Host:                "127.0.0.1",
		Port:                uint32(port),
		SetAutoForward:      true,
		AutoForwardValue:    true,
		DisableTrafficGuard: true,
		DisableSystemProxy:  true,
	}))
	require.True(t, waitMITMV2Started(stream, 10*time.Second))

	observed := &mitmV2TestClient{Yak_MITMV2Client: stream}
	streamDone := make(chan struct{})
	go func() {
		defer close(streamDone)
		for {
			message, err := stream.Recv()
			if err != nil {
				return
			}
			observed.ack.observe(message)
		}
	}()
	defer func() {
		stopMITM()
		<-streamDone
	}()
	sendMITMV2TestControl(t, observed, &ypb.MITMV2Request{
		SetYakScript:     true,
		YakScriptContent: "hijackSaveHTTPFlow = func(flow, modify, drop) { drop() }",
	})

	// Hold the writer before traffic arrives so stopping MITM always exercises
	// queued saves, regardless of SQLite speed.
	writerBlocked := make(chan struct{})
	allowWrites := make(chan struct{})
	releaseWriter := sync.OnceFunc(func() { close(allowWrites) })
	defer releaseWriter()
	require.NoError(t, yakit.EnqueueDBSave(func(*gorm.DB) error {
		close(writerBlocked)
		<-allowWrites
		return nil
	}))
	select {
	case <-writerBlocked:
	case <-rpcCtx.Done():
		t.Fatal("database writer did not reach the backlog barrier")
	}

	proxyAddress := utils.HostPort("127.0.0.1", port)
	transport := &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: proxyAddress})}
	defer transport.CloseIdleConnections()
	browser := &http.Client{Transport: transport}
	requests, requestCtx := errgroup.WithContext(streamCtx)
	requests.SetLimit(4)
	for path, want := range bodyByPath {
		requests.Go(func() error {
			req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, upstream.URL+path, nil)
			if err != nil {
				return err
			}
			resp, err := browser.Do(req)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				return err
			}
			if resp.StatusCode != http.StatusOK || !bytes.Equal(want, body) {
				return fmt.Errorf("%s returned status %d and %d bytes, want 200 and %d bytes", path, resp.StatusCode, len(body), len(want))
			}
			return nil
		})
	}
	require.NoError(t, requests.Wait())

	query := &ypb.QueryHTTPFlowRequest{
		SearchURL:  "/save-scope/",
		SourceType: schema.HTTPFlow_SourceType_MITM,
		SkipTotal:  true,
		Pagination: &ypb.Paging{Page: 1, Limit: int64(len(bodyByPath) + 1), OrderBy: "id", Order: "desc"},
	}
	before, err := client.QueryHTTPFlows(rpcCtx, query)
	require.NoError(t, err)
	require.Empty(t, before.GetData(), "the writer is still blocked")

	transport.CloseIdleConnections()
	stopMITM()
	require.Eventually(t, func() bool {
		conn, err := net.DialTimeout("tcp", proxyAddress, 100*time.Millisecond)
		if err != nil {
			return true
		}
		_ = conn.Close()
		return false
	}, 5*time.Second, 25*time.Millisecond, "MITM still accepts connections during shutdown")
	releaseWriter()
	waitMITMFlowWrites(t)

	list, err := client.QueryHTTPFlows(rpcCtx, query)
	require.NoError(t, err)
	require.Len(t, list.GetData(), len(bodyByPath)-1)
	seen := make(map[string]bool, len(list.GetData()))
	for _, flow := range list.GetData() {
		path := flow.GetPath()
		require.NotEqual(t, droppedPath, path, "the in-scope save hook drops this flow")
		require.False(t, seen[path], "duplicate persisted flow for %s", path)
		seen[path] = true
		want, ok := bodyByPath[path]
		require.True(t, ok, "unexpected persisted URL %s", path)
		_, body := lowhttp.SplitHTTPHeadersAndBodyFromPacket(flow.GetResponse())
		require.Equal(t, want, body, "list response body for %s", path)

		detail, err := client.GetHTTPFlowById(rpcCtx, &ypb.GetHTTPFlowByIdRequest{Id: int64(flow.GetId())})
		require.NoError(t, err)
		require.Equal(t, flow.GetRequest(), detail.GetRequest())
		require.Equal(t, flow.GetResponse(), detail.GetResponse())
	}
}
