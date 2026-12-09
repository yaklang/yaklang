package yakgrpc

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
)

// TestGRPCMUSTPASS_MITMV2_BeforeRequest_GzipRequest ensures beforeRequest
// receives the decoded request body for gzip/chunked requests, and that the
// rewritten request forwarded upstream has matching framing headers.
func TestGRPCMUSTPASS_MITMV2_BeforeRequest_GzipRequest(t *testing.T) {
	for _, tc := range []struct {
		name    string
		chunked bool
	}{
		{name: "gzip"},
		{name: "chunked-gzip", chunked: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(utils.TimeoutContextSeconds(20))
			defer cancel()

			const (
				originToken   = "before-request-gzip-origin-token"
				modifiedToken = "before-request-gzip-modified-token"
			)

			gzipBody, err := utils.GzipCompress([]byte(originToken))
			require.NoError(t, err)
			seenCh := make(chan []byte, 1)
			mockHost, mockPort := utils.DebugMockHTTPExContext(ctx, func(req []byte) []byte {
				select {
				case seenCh <- bytes.Clone(req):
				default:
				}
				return []byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nOK")
			})

			script := fmt.Sprintf(`
beforeRequest = func(isHttps, originReq, req) {
    if !originReq.Contains(%q) || !req.Contains(%q) {
        return req
    }
    return poc.ReplaceHTTPPacketBody(req, %q)
}
`, originToken, originToken, modifiedToken)

			target := utils.HostPort(mockHost, mockPort)
			request := buildEncodedMITMRequest(t, target, gzipBody, tc.chunked)
			runMITMV2HotPatchForRawRequest(t, ctx, script, func(mitmPort int) {
				resp := sendRawMITMV2Packet(t, mitmPort, request)
				require.Contains(t, string(resp), "HTTP/1.1 200 OK")
			})
			requireUpstreamPlainRequest(t, seenCh, modifiedToken)
		})
	}
}

// TestGRPCMUSTPASS_MITMV2_BeforeRequest_OriginRequestUnmodified verifies that
// beforeRequest.originReq is the decoded original request even after
// hijackHTTPRequest rewrote the current request.
func TestGRPCMUSTPASS_MITMV2_BeforeRequest_OriginRequestUnmodified(t *testing.T) {
	ctx, cancel := context.WithCancel(utils.TimeoutContextSeconds(20))
	defer cancel()

	const (
		originToken = "before-request-origin-token"
		hookToken   = "before-request-hijack-token"
		finalToken  = "before-request-final-token"
	)

	gzipBody, err := utils.GzipCompress([]byte(originToken))
	require.NoError(t, err)
	seenCh := make(chan []byte, 1)
	mockHost, mockPort := utils.DebugMockHTTPExContext(ctx, func(req []byte) []byte {
		select {
		case seenCh <- bytes.Clone(req):
		default:
		}
		return []byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nOK")
	})

	script := fmt.Sprintf(`
hijackHTTPRequest = func(isHttps, url, req, forward, drop) {
    forward(poc.ReplaceHTTPPacketBody(req, %q))
}

beforeRequest = func(isHttps, originReq, req) {
    // originReq must be the decoded original request, not the hijacked one.
    if !originReq.Contains(%q) {
        return nil
    }
    if originReq.Contains(%q) || originReq.Contains(%q) {
        return nil
    }
    // req must be the decoded hijack result.
    if !req.Contains(%q) || req.Contains(%q) {
        return nil
    }
    return poc.ReplaceHTTPPacketBody(req, %q)
}
`, hookToken, originToken, hookToken, finalToken, hookToken, originToken, finalToken)

	target := utils.HostPort(mockHost, mockPort)
	request := buildEncodedMITMRequest(t, target, gzipBody, false)
	runMITMV2HotPatchForRawRequest(t, ctx, script, func(mitmPort int) {
		resp := sendRawMITMV2Packet(t, mitmPort, request)
		require.Contains(t, string(resp), "HTTP/1.1 200 OK")
	})
	requireUpstreamPlainRequest(t, seenCh, finalToken)
}

// TestGRPCMUSTPASS_MITMV2_BeforeRequest_ReturningOriginalKeepsWireRequest
// verifies that returning the decoded request unchanged does not rewrite the
// original wire request sent upstream.
func TestGRPCMUSTPASS_MITMV2_BeforeRequest_ReturningOriginalKeepsWireRequest(t *testing.T) {
	for _, tc := range []struct {
		name    string
		chunked bool
	}{
		{name: "gzip"},
		{name: "chunked-gzip", chunked: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(utils.TimeoutContextSeconds(20))
			defer cancel()

			const originToken = "before-request-noop-origin-token"
			gzipBody, err := utils.GzipCompress([]byte(originToken))
			require.NoError(t, err)
			seenCh := make(chan []byte, 1)
			mockHost, mockPort := utils.DebugMockHTTPExContext(ctx, func(req []byte) []byte {
				select {
				case seenCh <- bytes.Clone(req):
				default:
				}
				return []byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nOK")
			})

			script := fmt.Sprintf(`
beforeRequest = func(isHttps, originReq, req) {
    if !originReq.Contains(%q) || !req.Contains(%q) {
        return nil
    }
    return req
}
`, originToken, originToken)

			target := utils.HostPort(mockHost, mockPort)
			request := buildEncodedMITMRequest(t, target, gzipBody, tc.chunked)
			runMITMV2HotPatchForRawRequest(t, ctx, script, func(mitmPort int) {
				resp := sendRawMITMV2Packet(t, mitmPort, request)
				require.Contains(t, string(resp), "HTTP/1.1 200 OK")
			})
			requireUpstreamWireRequest(t, seenCh, originToken, tc.chunked)
		})
	}
}

func buildEncodedMITMRequest(t *testing.T, targetHostPort string, body []byte, chunked bool) []byte {
	t.Helper()

	request := []byte("POST http://" + targetHostPort + "/ HTTP/1.1\r\nHost: " + targetHostPort + "\r\nContent-Type: text/plain\r\nConnection: close\r\n")
	request = lowhttp.ReplaceHTTPPacketHeader(request, "Content-Encoding", "gzip")
	return lowhttp.ReplaceHTTPPacketBody(request, body, chunked)
}

func sendRawMITMV2Packet(t *testing.T, mitmPort int, request []byte) []byte {
	t.Helper()

	conn, err := net.DialTimeout("tcp", utils.HostPort("127.0.0.1", mitmPort), 5*time.Second)
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.SetDeadline(time.Now().Add(10*time.Second)))

	_, err = conn.Write(request)
	require.NoError(t, err)
	raw, err := io.ReadAll(conn)
	require.NoError(t, err)
	require.NotEmpty(t, raw)
	return raw
}

func requireUpstreamPlainRequest(t *testing.T, seenCh <-chan []byte, expectedBody string) {
	t.Helper()

	select {
	case seen := <-seenCh:
		require.Empty(t, lowhttp.GetHTTPPacketHeader(seen, "Content-Encoding"))
		require.Empty(t, lowhttp.GetHTTPPacketHeader(seen, "Transfer-Encoding"))
		require.Equal(t, strconv.Itoa(len(expectedBody)), lowhttp.GetHTTPPacketHeader(seen, "Content-Length"))
		require.Equal(t, expectedBody, string(lowhttp.GetHTTPPacketBody(seen)))
	case <-time.After(5 * time.Second):
		t.Fatal("upstream did not receive the request")
	}
}

func requireUpstreamWireRequest(t *testing.T, seenCh <-chan []byte, expectedBody string, chunked bool) {
	t.Helper()

	select {
	case seen := <-seenCh:
		require.Equal(t, "gzip", lowhttp.GetHTTPPacketHeader(seen, "Content-Encoding"))
		body := lowhttp.GetHTTPPacketBody(seen)
		if chunked {
			require.Contains(t, lowhttp.GetHTTPPacketHeader(seen, "Transfer-Encoding"), "chunked")
			decoded, err := codec.HTTPChunkedDecode(body)
			require.NoError(t, err)
			body = decoded
		} else {
			require.Empty(t, lowhttp.GetHTTPPacketHeader(seen, "Transfer-Encoding"))
		}
		decoded, err := utils.GzipDeCompress(body)
		require.NoError(t, err)
		require.Equal(t, expectedBody, string(decoded))
	case <-time.After(5 * time.Second):
		t.Fatal("upstream did not receive the request")
	}
}
