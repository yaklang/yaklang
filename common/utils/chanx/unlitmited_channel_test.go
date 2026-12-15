package chanx

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOverflowBufferAllocatesOnlyOnWrite(t *testing.T) {
	r := NewRingBuffer[int](4)
	for cycle := 0; cycle < 2; cycle++ {
		require.Nil(t, r.core.buf)
		require.Equal(t, 4, r.Capacity())
		require.True(t, r.IsEmpty())
		_, err := r.Read()
		require.ErrorIs(t, err, ErrIsEmpty)
		for i := 0; i < 10; i++ {
			r.Write(i)
		}
		for i := 0; i < 6; i++ {
			require.Equal(t, i, r.Peek())
			require.Equal(t, i, r.Pop())
		}
		require.Equal(t, 4, r.Len())
		r.Reset()
	}
}

func TestFeedWithDoneRejectsClosedInputs(t *testing.T) {
	input := make(chan int, 1)
	ch := &UnlimitedChan[int]{innerIn: input}
	done := make(chan struct{})
	close(done)
	for i := 0; i < 64; i++ {
		require.False(t, ch.FeedWithDone(i, done), "already canceled with room in the queue")
	}
	require.Empty(t, input)
	close(input)
	require.False(t, ch.FeedWithDone(1, nil), "the reader has closed the input")
}

func TestUnlimitedChan_BasicSendReceive(t *testing.T) {
	ch := NewUnlimitedChan[int](context.Background(), 2)
	ch.FeedBlock(1)
	ch.FeedBlock(2)
	ch.FeedBlock(3)
	out := ch.OutputChannel()
	var results []int
	for i := 0; i < 3; i++ {
		results = append(results, <-out)
	}
	if results[0] != 1 || results[1] != 2 || results[2] != 3 {
		t.Errorf("unexpected results: %v", results)
	}
	ch.Close()
}

func TestUnlimitedChan_BufferOverflow(t *testing.T) {
	ch := NewUnlimitedChan[int](context.Background(), 1)
	for i := 0; i < 10; i++ {
		ch.FeedBlock(i)
	}
	out := ch.OutputChannel()
	var results []int
	for i := 0; i < 10; i++ {
		results = append(results, <-out)
	}
	for i := 0; i < 10; i++ {
		if results[i] != i {
			t.Errorf("buffer overflow test failed, got %v", results)
			break
		}
	}
	ch.Close()
}

func TestUnlimitedChan_ConcurrentFeed(t *testing.T) {
	ch := NewUnlimitedChan[int](context.Background(), 2)
	wg := sync.WaitGroup{}
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(val int) {
			defer wg.Done()
			ch.FeedBlock(val)
		}(i)
	}
	wg.Wait()
	out := ch.OutputChannel()
	got := make(map[int]bool)
	for i := 0; i < 5; i++ {
		got[<-out] = true
	}
	for i := 0; i < 5; i++ {
		if !got[i] {
			t.Errorf("missing value %d in concurrent feed", i)
		}
	}
	ch.Close()
}

func TestUnlimitedChan_Close(t *testing.T) {
	ch := NewUnlimitedChan[int](context.Background(), 2)
	ch.FeedBlock(42)
	ch.Close()
	out := ch.OutputChannel()
	val, ok := <-out
	if !ok {
		t.Errorf("channel closed before reading value")
	}
	if val != 42 {
		t.Errorf("expected 42, got %d", val)
	}
	_, ok = <-out
	if ok {
		t.Errorf("channel should be closed")
	}
}

// Feed is on the hot path of every scan stage: a rule result, an IR batch, a
// cache write. Each feed used to allocate a 3 second timer for its write
// deadline, which then stayed in the runtime timer heap until it fired. One
// dotCMS scan allocated 3.1 GB of those timers.
func TestUnlimitedChan_FeedDoesNotAllocateTimersWhenBufferHasRoom(t *testing.T) {
	ch := NewUnlimitedChan[int](context.Background(), 64)
	defer ch.CloseForce()

	allocs := testing.AllocsPerRun(200, func() {
		if !ch.SafeFeedWithResult(1) {
			t.Fatalf("feed into a channel with free capacity must succeed")
		}
	})
	require.Zero(t, allocs, "feeding a free slot allocated %v objects", allocs)
}

func TestUnlimitedChan_FeedStillTimesOutWhenConsumerIsStuck(t *testing.T) {
	in := make(chan int, 1)
	out := make(chan int)
	// No process goroutine: the buffer fills and the writer must report a stall
	// instead of blocking forever.
	ch := &UnlimitedChan[int]{innerIn: in, innerOut: out, buffer: newRingBufferCore(1), ctx: context.Background()}
	in <- 1
	start := time.Now()
	require.False(t, ch.SafeFeedWithResult(2))
	require.GreaterOrEqual(t, time.Since(start), chanFeedTimeout)
}

func TestUnlimitedChan_FeedWithDoneWaitsPastSafeFeedTimeoutAndRespectsChannelCtx(t *testing.T) {
	// 1. Unlike SafeFeed, FeedWithDone must not drop items after 3s if the
	// forwarder resumes shortly after.
	in := make(chan int, 1)
	ch := &UnlimitedChan[int]{innerIn: in, ctx: context.Background()}
	in <- 1
	go func() {
		time.Sleep(chanFeedTimeout + 100*time.Millisecond)
		<-in
	}()
	start := time.Now()
	require.True(t, ch.FeedWithDone(2, nil))
	require.GreaterOrEqual(t, time.Since(start), chanFeedTimeout)
	require.Equal(t, 2, <-in)

	// 2. FeedWithDone must also unblock when the channel's own context is canceled.
	ctx, cancel := context.WithCancel(context.Background())
	in2 := make(chan int, 1)
	ch2 := &UnlimitedChan[int]{innerIn: in2, ctx: ctx}
	in2 <- 1
	done := make(chan bool, 1)
	go func() {
		done <- ch2.FeedWithDone(2, nil)
	}()
	cancel()
	select {
	case ok := <-done:
		require.False(t, ok)
	case <-time.After(time.Second):
		t.Fatal("FeedWithDone did not unblock when channel context was canceled")
	}
}

func TestLimitedChan_FeedWithDone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := NewLimitedChan[int](ctx, 1)
	require.True(t, ch.FeedWithDone(1, nil))

	done := make(chan bool, 1)
	go func() {
		done <- ch.FeedWithDone(2, nil)
	}()
	cancel()
	select {
	case ok := <-done:
		require.False(t, ok)
	case <-time.After(time.Second):
		t.Fatal("LimitedChan.FeedWithDone did not unblock on context cancel")
	}
	ch.Close()
	require.False(t, ch.FeedWithDone(3, nil))
}
