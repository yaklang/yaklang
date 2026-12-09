package minimartian

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/minimartian/mitm"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
)

func startLifecycleProxy(t *testing.T, limits ConnectionLimits, wrap func(net.Listener) net.Listener) (string, *Proxy) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	proxy := NewProxy()
	proxy.SetConnectionLimits(limits)
	proxy.SetDisableSystemProxy(true)
	proxy.SetMITM(&mitm.Config{})
	pool := lowhttp.NewHttpConnPool(ctx, 12, 2)
	proxy.SetConnPool(pool)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	if wrap != nil {
		listener = wrap(listener)
	}
	done := make(chan error, 1)
	go func() { done <- proxy.Serve(listener, ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(3 * time.Second):
			t.Error("MITM did not stop")
		}
		pool.Clear()
	})
	return listener.Addr().String(), proxy
}

func connectLifecycleClient(t *testing.T, addr string) *net.TCPConn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.SetDeadline(time.Now().Add(3*time.Second)))
	return conn.(*net.TCPConn)
}

func lifecycleHTTPClient(t *testing.T, proxyAddr string) *http.Client {
	t.Helper()
	transport := &http.Transport{
		Proxy:             http.ProxyURL(&url.URL{Scheme: "http", Host: proxyAddr}),
		DisableKeepAlives: true,
	}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport, Timeout: 2 * time.Second}
}

func TestMITMClientHandshakeTimeoutReleasesAdmission(t *testing.T) {
	const handshake = 350 * time.Millisecond
	proxyAddr, _ := startLifecycleProxy(t, ConnectionLimits{MaxClients: 1, ClientHandshake: handshake}, nil)
	first := connectLifecycleClient(t, proxyAddr)
	_, err := fmt.Fprint(first, "CONNECT 127.0.0.1:8081 HTTP/1.1\r\nHost: 127.0.0.1:8081\r\n\r\n")
	require.NoError(t, err)
	reader := bufio.NewReader(first)
	rsp, err := http.ReadResponse(reader, &http.Request{Method: http.MethodConnect})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, rsp.StatusCode)
	_ = rsp.Body.Close()

	extra := connectLifecycleClient(t, proxyAddr)
	_, err = extra.Read(make([]byte, 1))
	require.ErrorIs(t, err, io.EOF)
	_, err = reader.ReadByte()
	require.ErrorIs(t, err, io.EOF)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()
	client := lifecycleHTTPClient(t, proxyAddr)
	require.Eventually(t, func() bool {
		rsp, err := client.Get(upstream.URL)
		if err != nil {
			return false
		}
		_ = rsp.Body.Close()
		return rsp.StatusCode == http.StatusNoContent
	}, time.Second, 10*time.Millisecond)
}

func TestMITMCloseUnblocksFirstClientRead(t *testing.T) {
	proxyAddr, proxy := startLifecycleProxy(t, ConnectionLimits{ClientHandshake: time.Minute}, nil)
	client := connectLifecycleClient(t, proxyAddr)
	// An incomplete initial request is still owned by the proxy on shutdown.
	_, err := fmt.Fprint(client, "GET ")
	require.NoError(t, err)
	closed := make(chan struct{})
	go func() {
		proxy.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("proxy close left a client reader behind")
	}
	_, err = client.Read(make([]byte, 1))
	require.Error(t, err)
	if netErr, ok := err.(net.Error); ok {
		require.False(t, netErr.Timeout(), "client remained open until its own deadline")
	}
}

func TestMITMHTTPKeepAliveUsesRequestIOTimeout(t *testing.T) {
	const handshake = 250 * time.Millisecond
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(upstream.Close)
	proxyAddr, _ := startLifecycleProxy(t, ConnectionLimits{ClientHandshake: handshake, ClientRequestIO: 2 * time.Second}, nil)
	conn := connectLifecycleClient(t, proxyAddr)
	require.NoError(t, conn.SetDeadline(time.Now().Add(5*time.Second)))
	reader := bufio.NewReader(conn)
	roundTrip := func() {
		t.Helper()
		_, err := fmt.Fprintf(conn, "GET %s/ HTTP/1.1\r\nHost: %s\r\n\r\n", upstream.URL, upstream.Listener.Addr())
		require.NoError(t, err)
		rsp, err := http.ReadResponse(reader, &http.Request{Method: http.MethodGet})
		require.NoError(t, err)
		require.NoError(t, rsp.Body.Close())
		require.Equal(t, http.StatusNoContent, rsp.StatusCode)
		require.False(t, rsp.Close)
	}

	roundTrip()
	time.Sleep(3 * handshake)
	roundTrip()
	_, err := reader.ReadByte()
	require.ErrorIs(t, err, io.EOF, "an idle HTTP connection must still release its slot")
}

func TestMITMConnectPreservesBufferedRequest(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "inner request reached upstream")
	}))
	defer upstream.Close()
	proxyAddr, _ := startLifecycleProxy(t, ConnectionLimits{}, nil)
	client := connectLifecycleClient(t, proxyAddr)
	target := upstream.Listener.Addr().String()
	_, err := fmt.Fprintf(client, "CONNECT %[1]s HTTP/1.1\r\nHost: %[1]s\r\n\r\nGET / HTTP/1.1\r\nHost: %[1]s\r\nConnection: close\r\n\r\n", target)
	require.NoError(t, err)
	reader := bufio.NewReader(client)
	tunnel, err := http.ReadResponse(reader, &http.Request{Method: http.MethodConnect})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, tunnel.StatusCode)
	_ = tunnel.Body.Close()
	rsp, err := http.ReadResponse(reader, &http.Request{Method: http.MethodGet})
	require.NoError(t, err)
	defer rsp.Body.Close()
	body, err := io.ReadAll(rsp.Body)
	require.NoError(t, err)
	require.Equal(t, "inner request reached upstream", string(body))
}

func TestMITMUpstreamBudgetIsolatesSlowTarget(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wait" {
			close(started)
			<-r.Context().Done()
			close(stopped)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer slow.Close()
	defer slow.CloseClientConnections()
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer healthy.Close()
	proxyAddr, _ := startLifecycleProxy(t, ConnectionLimits{MaxUpstream: 2, MaxUpstreamPerTarget: 1}, nil)
	client := lifecycleHTTPClient(t, proxyAddr)
	first := connectLifecycleClient(t, proxyAddr)
	defer first.Close()
	_, err := fmt.Fprintf(first, "GET %s/wait HTTP/1.1\r\nHost: %s\r\n\r\n", slow.URL, slow.Listener.Addr())
	require.NoError(t, err)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("blocking test request did not reach its local origin")
	}
	getStatus := func(url string) (int, error) {
		resp, err := client.Get(url)
		if err != nil {
			return 0, err
		}
		defer resp.Body.Close()
		_, err = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode, err
	}
	status, err := getStatus(slow.URL + "/next")
	require.NoError(t, err)
	require.Equal(t, http.StatusServiceUnavailable, status)
	status, err = getStatus(healthy.URL)
	require.NoError(t, err)
	require.Equal(t, http.StatusNoContent, status)

	require.NoError(t, first.SetLinger(0))
	require.NoError(t, first.Close())
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("origin connection remained open on client cancellation")
	}
	require.Eventually(t, func() bool {
		status, err := getStatus(slow.URL + "/next")
		return err == nil && status == http.StatusNoContent
	}, time.Second, 15*time.Millisecond)
}

type firstAcceptFDLimitListener struct {
	net.Listener
	injected bool
}

func (l *firstAcceptFDLimitListener) Accept() (net.Conn, error) {
	if !l.injected {
		l.injected = true
		return nil, syscall.EMFILE
	}
	return l.Listener.Accept()
}

func TestMITMAcceptRecoversFromTemporaryFDLimit(t *testing.T) {
	proxyAddr, _ := startLifecycleProxy(t, ConnectionLimits{}, func(l net.Listener) net.Listener {
		return &firstAcceptFDLimitListener{Listener: l}
	})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()
	rsp, err := lifecycleHTTPClient(t, proxyAddr).Get(upstream.URL)
	require.NoError(t, err)
	defer rsp.Body.Close()
	require.Equal(t, http.StatusNoContent, rsp.StatusCode)
}

func TestMITMUpstreamBudgetReclaimsAnIdleConnection(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	first, second := httptest.NewServer(handler), httptest.NewServer(handler)
	defer first.Close()
	defer second.Close()
	proxyAddr, _ := startLifecycleProxy(t, ConnectionLimits{MaxUpstream: 1, MaxUpstreamPerTarget: 1}, nil)
	client := lifecycleHTTPClient(t, proxyAddr)
	client.Transport.(*http.Transport).DisableKeepAlives = false
	for _, origin := range []string{first.URL, second.URL, first.URL} {
		rsp, err := client.Get(origin)
		require.NoError(t, err)
		require.NoError(t, rsp.Body.Close())
		require.Equal(t, http.StatusOK, rsp.StatusCode)
	}
}
