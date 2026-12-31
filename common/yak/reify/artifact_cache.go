package reify

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

const defaultArtifactCacheEntries = 8

type artifactCacheContextKey struct{}

type artifactCacheEntry struct {
	artifact *core.Artifact
	refs     int
	evicted  bool
}

type artifactCache struct {
	mu      sync.Mutex
	max     int
	closed  bool
	entries map[string]*artifactCacheEntry
}

func newArtifactCache(max int) *artifactCache {
	if max <= 0 {
		max = defaultArtifactCacheEntries
	}
	return &artifactCache{max: max, entries: make(map[string]*artifactCacheEntry, max)}
}

func (c *artifactCache) close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.closed = true
	var toClose []*core.Artifact
	for key, entry := range c.entries {
		delete(c.entries, key)
		entry.evicted = true
		if entry.refs == 0 && entry.artifact != nil {
			toClose = append(toClose, entry.artifact)
		}
	}
	c.mu.Unlock()
	for _, artifact := range toClose {
		_ = artifact.Close()
	}
}

func (c *artifactCache) acquire(ctx context.Context, path string, options ...Option) (*core.Artifact, func(), error) {
	key := artifactCacheKey(path, options...)
	c.mu.Lock()
	if entry, ok := c.entries[key]; ok && !entry.evicted {
		entry.refs++
		c.mu.Unlock()
		return entry.artifact, c.releaseFunc(entry), nil
	}
	c.mu.Unlock()

	artifact, _, err := Inspect(ctx, path, options...)
	if err != nil {
		return nil, nil, err
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		_ = artifact.Close()
		return nil, nil, fmt.Errorf("artifact cache is closed")
	}
	if entry, ok := c.entries[key]; ok && !entry.evicted {
		entry.refs++
		c.mu.Unlock()
		_ = artifact.Close()
		return entry.artifact, c.releaseFunc(entry), nil
	}
	entry := &artifactCacheEntry{artifact: artifact, refs: 1}
	c.entries[key] = entry
	c.evictLocked()
	c.mu.Unlock()
	return artifact, c.releaseFunc(entry), nil
}

func (c *artifactCache) releaseFunc(entry *artifactCacheEntry) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			if entry.refs > 0 {
				entry.refs--
			}
			shouldClose := entry.evicted && entry.refs == 0 && entry.artifact != nil
			artifact := entry.artifact
			if shouldClose {
				entry.artifact = nil
			}
			c.mu.Unlock()
			if shouldClose && artifact != nil {
				_ = artifact.Close()
			}
		})
	}
}

func (c *artifactCache) evictLocked() {
	for len(c.entries) > c.max {
		var victimKey string
		var victim *artifactCacheEntry
		for key, entry := range c.entries {
			if entry.refs == 0 && entry.artifact != nil {
				victimKey, victim = key, entry
				break
			}
		}
		if victim == nil {
			return
		}
		delete(c.entries, victimKey)
		victim.evicted = true
		artifact := victim.artifact
		victim.artifact = nil
		_ = artifact.Close()
	}
}

func artifactCacheKey(path string, options ...Option) string {
	canonical := path
	if abs, err := filepath.Abs(path); err == nil {
		canonical = abs
	}
	if resolved, err := filepath.EvalSymlinks(canonical); err == nil && resolved != "" {
		canonical = resolved
	}
	var size, mtime int64
	if info, err := os.Stat(canonical); err == nil {
		size = info.Size()
		mtime = info.ModTime().UnixNano()
	}
	settings := config(options)
	return fmt.Sprintf("%s|%d|%d|%s|%+v", canonical, size, mtime, settings.Format, buildLoadOptions(settings))
}

func artifactCacheFromContext(ctx context.Context) *artifactCache {
	if ctx == nil {
		return nil
	}
	cache, _ := ctx.Value(artifactCacheContextKey{}).(*artifactCache)
	return cache
}

// WithArtifactCache scopes an in-process artifact cache to ctx. The returned
// closer releases every cached artifact when the session ends.
func WithArtifactCache(ctx context.Context) (context.Context, func()) {
	if ctx == nil {
		ctx = context.Background()
	}
	if artifactCacheFromContext(ctx) != nil {
		return ctx, func() {}
	}
	cache := newArtifactCache(defaultArtifactCacheEntries)
	return context.WithValue(ctx, artifactCacheContextKey{}, cache), cache.close
}

// InspectCached opens path through ctx's artifact cache when present. The
// returned release function must be called; when no cache is attached it closes
// the artifact immediately on release.
func InspectCached(ctx context.Context, path string, options ...Option) (*core.Artifact, func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	settings := config(options)
	if settings.Artifact != nil {
		return settings.Artifact, func() {}, nil
	}
	if cache := artifactCacheFromContext(ctx); cache != nil {
		return cache.acquire(ctx, path, options...)
	}
	artifact, _, err := Inspect(ctx, path, options...)
	if err != nil {
		return nil, nil, err
	}
	var once sync.Once
	release := func() {
		once.Do(func() { _ = artifact.Close() })
	}
	return artifact, release, nil
}
