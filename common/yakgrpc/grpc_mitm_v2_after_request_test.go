package yakgrpc

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// TestGRPCMUSTPASS_MITMV2_AfterRequest_GzipResponse ensures afterRequest receives
// the same decoded response body as hijackHTTPResponseEx. The raw response on
// the wire is gzip-encoded (optionally chunked); a hook that only rewrites the
// plaintext body must still be able to see and modify it.
func TestGRPCMUSTPASS_MITMV2_AfterRequest_GzipResponse(t *testing.T) {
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
				originToken   = "after-request-gzip-origin-token"
				modifiedToken = "after-request-gzip-modified-token"
			)

			gzipBody, err := utils.GzipCompress([]byte(originToken))
			require.NoError(t, err)
			mockHost, mockPort := utils.DebugMockHTTPEx(func(req []byte) []byte {
				if tc.chunked {
					rsp := []byte("HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Encoding: gzip\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n")
					return lowhttp.ReplaceHTTPPacketBody(rsp, gzipBody, true)
				}
				header := fmt.Sprintf(
					"HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Encoding: gzip\r\nContent-Length: %d\r\nConnection: close\r\n\r\n",
					len(gzipBody),
				)
				return append([]byte(header), gzipBody...)
			})

			script := fmt.Sprintf(`
afterRequest = func(isHttps, originReq, req, originRsp, rsp) {
    if !originRsp.Contains(%q) || !rsp.Contains(%q) {
        return rsp
    }
    return poc.ReplaceHTTPPacketBody(rsp, %q)
}
`, originToken, originToken, modifiedToken)

			runMITMV2HotPatchForRawRequest(t, ctx, script, func(mitmPort int) {
				raw := sendRawMITMV2Request(t, mitmPort, utils.HostPort(mockHost, mockPort))
				requireMITMPlainResponse(t, raw, modifiedToken)
			})
		})
	}
}

// TestGRPCMUSTPASS_MITMV2_AfterRequest_OriginResponseUnmodified verifies that
// afterRequest.originRsp is the decoded original response even when other MITM
// hooks (hijackHTTPResponseEx) have already rewritten the current response.
// It also checks that the final afterRequest replacement reaches the client as
// a well-formed response body.
func TestGRPCMUSTPASS_MITMV2_AfterRequest_OriginResponseUnmodified(t *testing.T) {
	ctx, cancel := context.WithCancel(utils.TimeoutContextSeconds(20))
	defer cancel()

	const (
		originToken = "after-request-origin-token"
		hookToken   = "after-request-hijack-token"
		finalToken  = "after-request-final-token"
	)

	gzipBody, err := utils.GzipCompress([]byte(originToken))
	require.NoError(t, err)
	mockHost, mockPort := utils.DebugMockHTTPEx(func(req []byte) []byte {
		header := fmt.Sprintf(
			"HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Encoding: gzip\r\nContent-Length: %d\r\nConnection: close\r\n\r\n",
			len(gzipBody),
		)
		return append([]byte(header), gzipBody...)
	})

	script := fmt.Sprintf(`
hijackHTTPResponseEx = func(isHttps, url, req, rsp, forward, drop) {
    forward(poc.ReplaceHTTPPacketBody(rsp, %q))
}

afterRequest = func(isHttps, originReq, req, originRsp, rsp) {
    // originRsp must be the decoded original response, not the hijacked one.
    if !originRsp.Contains(%q) {
        return nil
    }
    if originRsp.Contains(%q) || originRsp.Contains(%q) {
        return nil
    }
    // rsp must be the decoded hijack result, not the original response.
    if !rsp.Contains(%q) || rsp.Contains(%q) {
        return nil
    }
    return poc.ReplaceHTTPPacketBody(rsp, %q)
}
`, hookToken, originToken, hookToken, finalToken, hookToken, originToken, finalToken)

	runMITMV2HotPatchForRawRequest(t, ctx, script, func(mitmPort int) {
		raw := sendRawMITMV2Request(t, mitmPort, utils.HostPort(mockHost, mockPort))
		requireMITMPlainResponse(t, raw, finalToken)
	})
}

// TestGRPCMUSTPASS_MITMV2_AfterRequest_ReturningOriginalKeepsClientResponseValid
// verifies that a hook returning the decoded response unchanged does not corrupt
// the packet sent to the client.
func TestGRPCMUSTPASS_MITMV2_AfterRequest_ReturningOriginalKeepsClientResponseValid(t *testing.T) {
	ctx, cancel := context.WithCancel(utils.TimeoutContextSeconds(20))
	defer cancel()

	const originToken = "after-request-noop-origin-token"
	gzipBody, err := utils.GzipCompress([]byte(originToken))
	require.NoError(t, err)
	mockHost, mockPort := utils.DebugMockHTTPEx(func(req []byte) []byte {
		header := fmt.Sprintf(
			"HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Encoding: gzip\r\nContent-Length: %d\r\nConnection: close\r\n\r\n",
			len(gzipBody),
		)
		return append([]byte(header), gzipBody...)
	})

	script := fmt.Sprintf(`
afterRequest = func(isHttps, originReq, req, originRsp, rsp) {
    if !originRsp.Contains(%q) || !rsp.Contains(%q) {
        return nil
    }
    return rsp
}
`, originToken, originToken)

	runMITMV2HotPatchForRawRequest(t, ctx, script, func(mitmPort int) {
		raw := sendRawMITMV2Request(t, mitmPort, utils.HostPort(mockHost, mockPort))
		requireMITMPlainResponse(t, raw, originToken)
	})
}

func runMITMV2HotPatchForRawRequest(
	t *testing.T,
	ctx context.Context,
	script string,
	onReady func(mitmPort int),
) {
	t.Helper()

	mitmPort := utils.GetRandomAvailableTCPPort()
	client, err := NewLocalClient()
	require.NoError(t, err)
	stream, err := client.MITMV2(ctx)
	require.NoError(t, err)
	require.NoError(t, stream.Send(&ypb.MITMV2Request{
		Host: "127.0.0.1",
		Port: uint32(mitmPort),
	}))

	for {
		data, err := stream.Recv()
		if err != nil {
			break
		}
		if data.GetMessage().GetIsMessage() {
			msg := string(data.GetMessage().GetMessage())
			if !strings.Contains(msg, "starting mitm server") {
				continue
			}
			require.NoError(t, stream.Send(&ypb.MITMV2Request{
				SetYakScript:     true,
				YakScriptContent: script,
			}))
			require.NoError(t, stream.Send(&ypb.MITMV2Request{
				SetAutoForward:   true,
				AutoForwardValue: true,
			}))
			continue
		}
		if data.GetCurrentHook && len(data.GetHooks()) > 0 {
			onReady(mitmPort)
			return
		}
	}
	t.Fatal("MITM v2 did not load the hot-patch script in time")
}

func sendRawMITMV2Request(t *testing.T, mitmPort int, targetHostPort string) []byte {
	t.Helper()

	conn, err := net.DialTimeout("tcp", utils.HostPort("127.0.0.1", mitmPort), 5*time.Second)
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.SetDeadline(time.Now().Add(10*time.Second)))

	request := "GET http://" + targetHostPort + "/ HTTP/1.1\r\nHost: " + targetHostPort + "\r\nAccept-Encoding: gzip\r\nConnection: close\r\n\r\n"
	_, err = io.WriteString(conn, request)
	require.NoError(t, err)
	raw, err := io.ReadAll(conn)
	require.NoError(t, err)
	require.NotEmpty(t, raw)
	return raw
}

func requireMITMPlainResponse(t *testing.T, raw []byte, expectedBody string) {
	t.Helper()

	require.Contains(t, string(raw), "HTTP/1.1 200 OK")
	require.Empty(t, lowhttp.GetHTTPPacketHeader(raw, "Content-Encoding"))
	require.Empty(t, lowhttp.GetHTTPPacketHeader(raw, "Transfer-Encoding"))
	require.Equal(t, strconv.Itoa(len(expectedBody)), lowhttp.GetHTTPPacketHeader(raw, "Content-Length"))
	_, body := lowhttp.SplitHTTPHeadersAndBodyFromPacket(raw)
	require.Equal(t, expectedBody, string(body))
}

// TestGRPCMUSTPASS_MITMV2_AfterRequest_GzipRequestArgs verifies that afterRequest
// also receives decoded request arguments: originReq is the original request
// and req is the current hijack result, even when the wire request is gzip.
func TestGRPCMUSTPASS_MITMV2_AfterRequest_GzipRequestArgs(t *testing.T) {
	ctx, cancel := context.WithCancel(utils.TimeoutContextSeconds(20))
	defer cancel()

	const (
		originReqToken = "after-request-origin-req-token"
		hookReqToken   = "after-request-hijack-req-token"
		originRspToken = "after-request-origin-rsp-token"
		finalRspToken  = "after-request-final-rsp-token"
	)

	gzipReqBody, err := utils.GzipCompress([]byte(originReqToken))
	require.NoError(t, err)
	seenCh := make(chan []byte, 1)
	mockHost, mockPort := utils.DebugMockHTTPExContext(ctx, func(req []byte) []byte {
		select {
		case seenCh <- bytes.Clone(req):
		default:
		}
		return []byte(fmt.Sprintf(
			"HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
			len(originRspToken), originRspToken,
		))
	})

	script := fmt.Sprintf(`
hijackHTTPRequest = func(isHttps, url, req, forward, drop) {
    forward(poc.ReplaceHTTPPacketBody(req, %q))
}

afterRequest = func(isHttps, originReq, req, originRsp, rsp) {
    // Request arguments must be decoded too.
    if !originReq.Contains(%q) {
        return nil
    }
    if originReq.Contains(%q) || originReq.Contains(%q) {
        return nil
    }
    if !req.Contains(%q) || req.Contains(%q) {
        return nil
    }
    return poc.ReplaceHTTPPacketBody(rsp, %q)
}
`, hookReqToken, originReqToken, hookReqToken, finalRspToken, hookReqToken, originReqToken, finalRspToken)

	target := utils.HostPort(mockHost, mockPort)
	request := buildEncodedMITMRequest(t, target, gzipReqBody, false)
	runMITMV2HotPatchForRawRequest(t, ctx, script, func(mitmPort int) {
		raw := sendRawMITMV2Packet(t, mitmPort, request)
		requireMITMPlainResponse(t, raw, finalRspToken)
	})
	requireUpstreamPlainRequest(t, seenCh, hookReqToken)
}
