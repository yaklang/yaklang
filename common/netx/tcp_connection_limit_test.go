package netx

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestTCPConnectionLimiterCountsLiveSockets(t *testing.T) {
	limiter := NewTCPConnectionLimiter(2, 1, nil)
	dialer := DialX_WithDialer(func(time.Duration, string) (net.Conn, error) {
		conn, peer := net.Pipe()
		t.Cleanup(func() { _ = peer.Close() })
		return conn, nil
	})
	dial := func(addr string) (net.Conn, error) {
		return DialX(addr, dialer, DialX_WithDisableProxy(true), DialX_WithTCPConnectionLimiter(limiter))
	}
	first, err := dial("127.0.0.1:8081")
	require.NoError(t, err)
	defer first.Close()
	_, err = dial("127.0.0.1:8081")
	require.ErrorIs(t, err, ErrTCPHostConnectionLimit)
	second, err := dial("127.0.0.1:8082")
	require.NoError(t, err)
	defer second.Close()
	_, err = dial("127.0.0.1:8083")
	require.ErrorIs(t, err, ErrTCPConnectionLimit)
	require.NoError(t, first.Close())
	require.NoError(t, first.Close())
	third, err := dial("127.0.0.1:8083")
	require.NoError(t, err)
	defer third.Close()
	_, err = dial("127.0.0.1:8081")
	require.ErrorIs(t, err, ErrTCPConnectionLimit)
}

func TestTCPConnectionLimiterRetainsCanceledLegacyDialSocket(t *testing.T) {
	limiter := NewTCPConnectionLimiter(1, 1, nil)
	opts := []DialXOption{DialX_WithDisableProxy(true), DialX_WithTCPConnectionLimiter(limiter)}
	late, peer := net.Pipe()
	defer peer.Close()
	started, release := make(chan struct{}), make(chan struct{}, 1)
	defer close(release)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := DialX("127.0.0.1:8081", append(opts, DialX_WithContext(ctx), DialX_WithDialer(func(time.Duration, string) (net.Conn, error) {
			close(started)
			<-release
			return late, nil
		}))...)
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("dial did not start")
	}
	cancel()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("canceled caller still waiting")
	}
	_, err := DialX("127.0.0.1:8082", opts...)
	require.ErrorIs(t, err, ErrTCPConnectionLimit)
	require.NoError(t, peer.SetReadDeadline(time.Now().Add(time.Second)))
	release <- struct{}{}
	_, err = peer.Read(make([]byte, 1))
	require.ErrorIs(t, err, io.EOF)
	require.Eventually(t, func() bool {
		limiter.mu.Lock()
		defer limiter.mu.Unlock()
		return limiter.sockets.total == 0 && limiter.dials.total == 0
	}, time.Second, time.Millisecond)
}

func TestDialXCancelDuringTLSClosesUpstream(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	started := make(chan struct{})
	closed := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			closed <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		var packet [1]byte
		if _, err := conn.Read(packet[:]); err != nil {
			closed <- err
			return
		}
		close(started)
		_, err = io.Copy(io.Discard, conn)
		closed <- err
	}()

	limiter := NewTCPConnectionLimiter(1, 1, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		conn, err := DialX(listener.Addr().String(), DialX_WithDisableProxy(true),
			DialX_WithTLS(true), DialX_WithContext(ctx), DialX_WithTCPConnectionLimiter(limiter))
		if conn != nil {
			_ = conn.Close()
		}
		done <- err
	}()
	select {
	case <-started:
	case err := <-closed:
		t.Fatalf("upstream closed before TLS handshake started: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("TLS handshake never started")
	}
	cancel()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("TLS handshake ignored cancellation")
	}
	select {
	case err := <-closed:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("upstream did not receive EOF")
	}
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	require.Zero(t, limiter.sockets.total)
	require.Zero(t, limiter.dials.total)
}

func TestDialXZeroTimeoutRetriesMakesOneAttempt(t *testing.T) {
	calls := 0
	_, err := DialX("127.0.0.1:8081", DialX_WithDisableProxy(true), DialX_WithTimeoutRetry(0),
		DialX_WithDialer(func(time.Duration, string) (net.Conn, error) {
			calls++
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: context.DeadlineExceeded}
		}))
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Equal(t, 1, calls)
}
