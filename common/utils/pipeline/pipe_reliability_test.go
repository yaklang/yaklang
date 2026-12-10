package pipeline

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils"
)

type recordingPipeIO[T any] struct {
	ch                chan T
	safeFeedCalls     atomic.Int64
	feedWithDoneCalls atomic.Int64
	blockOutput       chan struct{}
	closeOnce         sync.Once
}

func (r *recordingPipeIO[T]) OutputChannel() <-chan T { return r.ch }

func (r *recordingPipeIO[T]) SafeFeed(item T) {
	r.safeFeedCalls.Add(1)
	r.ch <- item
}

func (r *recordingPipeIO[T]) FeedWithDone(item T, done <-chan struct{}) (ok bool) {
	r.feedWithDoneCalls.Add(1)
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	if r.blockOutput != nil {
		select {
		case <-r.blockOutput:
		case <-done:
			return false
		}
	}
	select {
	case <-done:
		return false
	default:
	}
	select {
	case r.ch <- item:
		return true
	case <-done:
		return false
	}
}

func (r *recordingPipeIO[T]) Close() {
	r.closeOnce.Do(func() { close(r.ch) })
}

func TestPipeUsesFeedWithDoneInsteadOfTimedSafeFeed(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	inIO := &recordingPipeIO[int]{ch: make(chan int, 8)}
	outIO := &recordingPipeIO[int]{ch: make(chan int, 8)}
	p := &Pipe[int, int]{
		ctx: ctx,
		in:  inIO,
		out: outIO,
		handler: func(item int, _ *utils.SafeMap[any]) (int, error) {
			return item * 2, nil
		},
		swg: utils.NewSizedWaitGroup(2),
	}
	for i := 0; i < 2; i++ {
		p.swg.Add(1)
		go func() {
			defer p.swg.Done()
			p.worker()
		}()
	}

	for i := 1; i <= 5; i++ {
		require.True(t, p.FeedWithResult(i))
	}
	p.Close()

	var got []int
	for v := range p.Out() {
		got = append(got, v)
	}
	require.ElementsMatch(t, []int{2, 4, 6, 8, 10}, got)
	require.Zero(t, inIO.safeFeedCalls.Load(), "Pipe input must not use timed SafeFeed")
	require.Zero(t, outIO.safeFeedCalls.Load(), "Pipe output must not use timed SafeFeed")
	require.Equal(t, int64(5), inIO.feedWithDoneCalls.Load())
	require.Equal(t, int64(5), outIO.feedWithDoneCalls.Load())
}

func TestPipeInvokesOnOutputDroppedWhenCanceledMidDelivery(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	inIO := &recordingPipeIO[int]{ch: make(chan int, 2)}
	outIO := &recordingPipeIO[int]{ch: make(chan int, 2), blockOutput: make(chan struct{})}

	handled := make(chan struct{})
	dropped := make(chan int, 1)

	p := &Pipe[int, int]{
		ctx: ctx,
		in:  inIO,
		out: outIO,
		handler: func(item int, _ *utils.SafeMap[any]) (int, error) {
			close(handled)
			return item + 100, nil
		},
		onOutputDropped: func(v int) {
			dropped <- v
		},
		swg: utils.NewSizedWaitGroup(1),
	}
	p.swg.Add(1)
	go func() {
		defer p.swg.Done()
		p.worker()
	}()

	require.True(t, p.FeedWithResult(7))
	select {
	case <-handled:
	case <-time.After(2 * time.Second):
		t.Fatal("worker did not run handler")
	}

	// Cancel while worker is blocked writing to outIO.
	cancel()

	select {
	case v := <-dropped:
		require.Equal(t, 107, v)
	case <-time.After(2 * time.Second):
		t.Fatal("onOutputDropped was not invoked when output write failed on cancel")
	}
	p.Close()
	require.False(t, p.FeedWithResult(8), "FeedWithResult must return false after cancel/close")
}
