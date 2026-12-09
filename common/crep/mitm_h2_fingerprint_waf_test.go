package crep

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils"
	"golang.org/x/net/http2"
)

// h2FingerprintWAF models an origin that advertises h2 and completes the h2
// connection preface — so any ALPN+SETTINGS probe concludes "h2 works" — but
// never answers an actual h2 request. Browser-fingerprinting endpoints behave
// exactly like this: real browsers get h2, non-browser h2 clients get stalled.
// Over HTTP/1.1 the same origin answers normally.
func h2FingerprintWAF(t *testing.T) (addr string, h2Requests *int32) {
	t.Helper()
	cert := h2GenCert(t)
	var h2ReqCount int32

	lis, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{"h2", "http/1.1"},
	})
	require.NoError(t, err)
	t.Cleanup(func() { lis.Close() })

	go func() {
		for {
			conn, err := lis.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				tc := conn.(*tls.Conn)
				if err := tc.Handshake(); err != nil {
					return
				}
				if tc.ConnectionState().NegotiatedProtocol != "h2" {
					// HTTP/1.1: behave like a healthy origin.
					br := bufio.NewReader(conn)
					for {
						req, err := http.ReadRequest(br)
						if err != nil {
							return
						}
						io.Copy(io.Discard, req.Body)
						fmt.Fprint(conn, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: keep-alive\r\n\r\nok")
					}
				}

				// Delay SETTINGS while still completing the HTTP/2 preface.
				time.Sleep(300 * time.Millisecond)
				fr := http2.NewFramer(conn, conn)
				if err := fr.WriteSettings(); err != nil {
					return
				}
				// Consume the client connection preface before reading frames;
				// feeding it to the framer would look like a malformed frame.
				preface := make([]byte, len(http2.ClientPreface))
				if _, err := io.ReadFull(conn, preface); err != nil {
					return
				}
				// A real request (HEADERS) gets the connection dropped, the way
				// these endpoints reject non-browser h2 clients.
				for {
					f, err := fr.ReadFrame()
					if err != nil {
						return
					}
					if _, ok := f.(*http2.HeadersFrame); ok {
						atomic.AddInt32(&h2ReqCount, 1)
						return
					}
				}
			}(conn)
		}
	}()
	return lis.Addr().String(), &h2ReqCount
}

// A dropped HTTP/2 request teaches the proxy to use HTTP/1.1 for later
// requests. Only the GET can be replayed after the first attempt.
func TestMITMH2_FingerprintWAFDoesNotStallLaterRequests(t *testing.T) {
	for _, tc := range []struct {
		method            string
		firstStatus       int
		maxInitialH2Tries int32
	}{
		{http.MethodGet, http.StatusOK, 4},
		{http.MethodPost, http.StatusBadGateway, 1},
	} {
		t.Run(tc.method, func(t *testing.T) {
			originAddr, h2Requests := h2FingerprintWAF(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			addr := fmt.Sprintf("127.0.0.1:%d", utils.GetRandomAvailableTCPPort())
			mServer, err := NewMITMServer(MITM_SetHTTP2(true), MITM_SetDisableSystemProxy(true))
			require.NoError(t, err)
			ready := make(chan struct{})
			go func() {
				_ = mServer.ServeWithListenedCallback(ctx, addr, func() { close(ready) })
			}()
			<-ready

			roundTrip := func(wantStatus int) {
				t.Helper()
				client := h1ClientThroughProxy(t, addr, 5*time.Second)
				defer client.CloseIdleConnections()
				req, err := http.NewRequest(tc.method, "https://"+originAddr+"/", nil)
				require.NoError(t, err)
				resp, err := client.Do(req)
				require.NoError(t, err)
				defer resp.Body.Close()
				body, err := io.ReadAll(resp.Body)
				require.NoError(t, err)
				require.Equal(t, wantStatus, resp.StatusCode)
				if wantStatus == http.StatusOK {
					require.Equal(t, "ok", string(body))
				}
			}

			roundTrip(tc.firstStatus)
			attemptsAfterFirst := atomic.LoadInt32(h2Requests)
			require.Positive(t, attemptsAfterFirst)
			require.LessOrEqual(t, attemptsAfterFirst, tc.maxInitialH2Tries)
			for i := 0; i < 3; i++ {
				roundTrip(http.StatusOK)
				require.Equal(t, attemptsAfterFirst, atomic.LoadInt32(h2Requests),
					"later requests must use the remembered HTTP/1.1 route")
			}
		})
	}
}
