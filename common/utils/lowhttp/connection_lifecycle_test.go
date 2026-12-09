package lowhttp

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/netx"
	"github.com/yaklang/yaklang/common/utils/lowhttp/httpctx"
)

func TestH2PoolSharesDialFailuresWithWaiters(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	pool := NewH2ConnPool(ctx, 10, time.Second, time.Second)
	defer pool.Clear()
	origin := &connectKey{addr: "127.0.0.1:8081", scheme: H2}
	started, release := make(chan struct{}), make(chan struct{}, 1)
	defer close(release)
	failure := errors.New("local dial failure")
	var attempts atomic.Int32
	options := []netx.DialXOption{netx.DialX_WithDisableProxy(true), netx.DialX_WithDialer(func(time.Duration, string) (net.Conn, error) {
		if attempts.Add(1) == 1 {
			close(started)
			<-release
		}
		return nil, failure
	})}
	results := make(chan error, 2)
	go func() {
		_, err := pool.GetOrCreate(ctx, origin, options)
		results <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("connection attempt never started")
	}

	waiting := make(chan struct{}, 1)
	go func() {
		_, err := pool.getOrCreateObserved(ctx, origin, options, func(event httpctx.UpstreamEvent) {
			if event.Phase == httpctx.UpstreamPoolWait {
				waiting <- struct{}{}
			}
		}, time.Second)
		results <- err
	}()
	select {
	case <-waiting:
	case <-ctx.Done():
		t.Fatal("second request never joined dial")
	}
	release <- struct{}{}

	for i := 0; i < 2; i++ {
		select {
		case err := <-results:
			require.ErrorIs(t, err, failure)
		case <-ctx.Done():
			t.Fatal("request remained waiting after dial failure")
		}
	}
	require.EqualValues(t, 1, attempts.Load())
}

func TestWebsocketOpeningTimeoutClosesOwnedConnection(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "http://127.0.0.1:8081/", nil)
	require.NoError(t, err)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	conn, peer := net.Pipe()
	defer peer.Close()
	observed := make(chan error, 1)
	go func() {
		_ = peer.SetDeadline(time.Now().Add(3 * time.Second))
		_, err := io.Copy(io.Discard, peer)
		observed <- err
	}()

	_, err = NewWebsocketClientByUpgradeRequest(req, WithWebsocketPort(8081),
		WithWebsocketHandshakeTimeout(60*time.Millisecond), WithWebsocketDialer(func(context.Context, string, bool) (net.Conn, error) {
			return conn, nil
		}))
	require.Error(t, err)
	require.True(t, strings.Contains(err.Error(), "timeout") || errors.Is(err, context.DeadlineExceeded), "unexpected WebSocket opening error: %v", err)
	select {
	case err := <-observed:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("upstream did not see WebSocket cleanup")
	}
}

func TestH2PoolClearClosesRetiredConnection(t *testing.T) {
	pool := NewH2ConnPool(context.Background(), 10, time.Minute, time.Minute)
	defer pool.Clear()
	conn, peer := net.Pipe()
	defer peer.Close()
	require.NoError(t, peer.SetReadDeadline(time.Now().Add(time.Second)))
	entry := &h2ConnEntry{
		conn: conn, pool: pool, cacheKey: &connectKey{scheme: H2, addr: "127.0.0.1:8081"},
	}
	pool.initH2Conn(entry)
	entry.alt.mu.Lock()
	entry.alt.activeStreams = 1
	entry.alt.mu.Unlock()
	pool.connMap[entry.cacheKey.hash()] = entry
	pool.owned[entry] = struct{}{}
	entry.alt.retire()
	require.Empty(t, pool.connMap)
	require.Contains(t, pool.owned, entry)
	pool.Clear()
	_, err := peer.Read(make([]byte, 1))
	require.ErrorIs(t, err, io.EOF)
	require.Empty(t, pool.owned)
}
