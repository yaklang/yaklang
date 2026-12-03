package ssaapi

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

func splitmix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

func makeBenchKeys(n int) []string {
	keys := make([]string, n)
	for i := 0; i < n; i++ {
		keys[i] = fmt.Sprintf("node-%d", i)
	}
	return keys
}

func preloadValueTTLCache(keys []string, ttl time.Duration) *valueTTLCache {
	c := newValueTTLCache(ttl)
	val := &Value{}
	for _, k := range keys {
		c.Set(k, val)
	}
	return c
}

// BenchmarkValueTTLCacheHotspot measures 90% Get / 10% Set on a small per-worker
// hotspot (8 deterministic keys per worker) inside a preloaded cache.
// Control worker count explicitly with `go test -cpu=1,16`.
func BenchmarkValueTTLCacheHotspot(b *testing.B) {
	for _, entries := range []int{1000, 50000} {
		keys := makeBenchKeys(entries)
		b.Run(fmt.Sprintf("entries=%d", entries), func(b *testing.B) {
			c := preloadValueTTLCache(keys, 8*time.Second)
			val := &Value{}
			var workerSeq atomic.Uint64
			b.ReportAllocs()
			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				seed := splitmix64(workerSeq.Add(1))
				var local [8]string
				for j := range local {
					seed = splitmix64(seed)
					local[j] = keys[seed%uint64(len(keys))]
				}
				step := 0
				for pb.Next() {
					k := local[step&7]
					step++
					if step%10 == 0 {
						c.Set(k, val)
					} else {
						c.Get(k)
					}
				}
			})
		})
	}
}

// BenchmarkValueTTLCacheWide measures 90% Get / 10% Set spread uniformly across
// the entire preloaded key range using a deterministic per-worker sequence.
// Control worker count explicitly with `go test -cpu=1,16`.
func BenchmarkValueTTLCacheWide(b *testing.B) {
	for _, entries := range []int{1000, 50000} {
		keys := makeBenchKeys(entries)
		b.Run(fmt.Sprintf("entries=%d", entries), func(b *testing.B) {
			c := preloadValueTTLCache(keys, 8*time.Second)
			val := &Value{}
			var workerSeq atomic.Uint64
			n := uint64(len(keys))
			b.ReportAllocs()
			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				state := splitmix64(workerSeq.Add(1))
				if state == 0 {
					state = 1
				}
				step := 0
				for pb.Next() {
					state ^= state >> 12
					state ^= state << 25
					state ^= state >> 27
					idx := (state * 0x2545F4914F6CDD1D) % n
					k := keys[idx]
					step++
					if step%10 == 0 {
						c.Set(k, val)
					} else {
						c.Get(k)
					}
				}
			})
		})
	}
}

// BenchmarkValueTTLCacheReadOnlyHotspot measures pure concurrent Get hits on a
// shared 8-key hotspot inside a 50k-entry cache.
func BenchmarkValueTTLCacheReadOnlyHotspot(b *testing.B) {
	keys := makeBenchKeys(50000)
	c := preloadValueTTLCache(keys, 8*time.Second)
	var hot [8]string
	for i := range hot {
		hot[i] = keys[i*6250]
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		step := 0
		for pb.Next() {
			c.Get(hot[step&7])
			step++
		}
	})
}

// BenchmarkValueTTLCacheReadOnlyWide measures pure concurrent Get hits spread
// across all 50k keys using a deterministic sequence.
func BenchmarkValueTTLCacheReadOnlyWide(b *testing.B) {
	keys := makeBenchKeys(50000)
	c := preloadValueTTLCache(keys, 8*time.Second)
	var workerSeq atomic.Uint64
	n := uint64(len(keys))
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		state := splitmix64(workerSeq.Add(1))
		if state == 0 {
			state = 1
		}
		for pb.Next() {
			state ^= state >> 12
			state ^= state << 25
			state ^= state >> 27
			c.Get(keys[(state*0x2545F4914F6CDD1D)%n])
		}
	})
}

// BenchmarkValueTTLCacheCount measures the per-rule Count() cost on 50k entries.
func BenchmarkValueTTLCacheCount(b *testing.B) {
	keys := makeBenchKeys(50000)
	c := preloadValueTTLCache(keys, 8*time.Second)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.Count()
	}
}
