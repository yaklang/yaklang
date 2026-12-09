package lowhttp

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestWindowSizeControlUsesExactCredit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	window := newControl(100)
	for _, maximum := range []int64{100, 150} {
		credit, err := window.take(ctx, maximum)
		if err != nil || credit != 100 {
			t.Fatalf("window credit = %d, error = %v", credit, err)
		}
		window.increaseWindowSize(100)
	}
}

func TestWindowSizeControlCancellationDoesNotConsumeCredit(t *testing.T) {
	window := newControl(0)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := window.take(ctx, 50); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("flow-control wait returned %v", err)
	}
	window.increaseWindowSize(50)
	ctx, cancel = context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if credit, err := window.take(ctx, 50); credit != 50 || err != nil {
		t.Fatalf("credit after cancellation = %d, error = %v", credit, err)
	}
}

func TestWindowSizeControlConcurrentSafety(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	window := newControl(3)
	var workers sync.WaitGroup
	for i := 0; i < 10; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for j := 0; j < 100; j++ {
				credit, err := window.take(ctx, 1)
				if err != nil || credit != 1 {
					t.Errorf("flow-control wait = %d, %v", credit, err)
					return
				}
				window.increaseWindowSize(credit)
			}
		}()
	}
	workers.Wait()
}

func TestStreamID_UniqueAndOdd(t *testing.T) {
	h2Conn := &http2ClientConn{
		mu:              new(sync.Mutex),
		currentStreamID: 1,
	}

	const N = 100
	seen := make(map[uint32]struct{}, N)
	for i := 0; i < N; i++ {
		id := h2Conn.getNewStreamID()
		if id%2 == 0 {
			t.Fatalf("client stream ID must be odd, got %d", id)
		}
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate stream ID: %d", id)
		}
		seen[id] = struct{}{}
	}
	if len(seen) != N {
		t.Fatalf("expected %d unique IDs, got %d", N, len(seen))
	}
}
