package chanx

import "context"

// PipeIO is the channel abstraction used by pipeline.Pipe for bounded and
// unbounded buffering strategies.
type PipeIO[T any] interface {
	OutputChannel() <-chan T
	SafeFeed(T)
	FeedWithDone(T, <-chan struct{}) bool
	Close()
}

// LimitedChan is a fixed-capacity channel wrapper implementing PipeIO.
type LimitedChan[T any] struct {
	ctx context.Context
	ch  chan T
}

func NewLimitedChan[T any](ctx context.Context, bufSize int) *LimitedChan[T] {
	if ctx == nil {
		ctx = context.Background()
	}
	if bufSize < 0 {
		bufSize = 0
	}
	return &LimitedChan[T]{
		ctx: ctx,
		ch:  make(chan T, bufSize),
	}
}

func (c *LimitedChan[T]) OutputChannel() <-chan T {
	return c.ch
}

func (c *LimitedChan[T]) SafeFeed(item T) {
	_ = c.FeedWithDone(item, nil)
}

func (c *LimitedChan[T]) FeedWithDone(item T, done <-chan struct{}) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	var ctxDone <-chan struct{}
	if c.ctx != nil {
		ctxDone = c.ctx.Done()
	}
	select {
	case <-done:
		return false
	case <-ctxDone:
		return false
	default:
	}
	select {
	case <-done:
		return false
	case <-ctxDone:
		return false
	case c.ch <- item:
		return true
	}
}

func (c *LimitedChan[T]) Close() {
	close(c.ch)
}

var (
	_ PipeIO[int] = (*UnlimitedChan[int])(nil)
	_ PipeIO[int] = (*LimitedChan[int])(nil)
)
