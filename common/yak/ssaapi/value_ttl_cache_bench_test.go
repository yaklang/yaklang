package ssaapi

import (
	"fmt"
	"math/rand"
	"testing"
	"time"
)

// BenchmarkValueTTLCacheMixed measures the sharded cache under the access mix
// a scan produces: mostly reads with periodic writes.
func BenchmarkValueTTLCacheMixed(b *testing.B) {
	for _, entries := range []int{1000, 50000} {
		for _, goroutines := range []int{1, 16} {
			name := fmt.Sprintf("entries=%d/goroutines=%d", entries, goroutines)
			b.Run(name, func(b *testing.B) {
				c := newValueTTLCache(8 * time.Second)
				keys := make([]string, entries)
				for i := 0; i < entries; i++ {
					keys[i] = fmt.Sprintf("node-%d", i)
					c.Set(keys[i], &Value{})
				}
				b.ResetTimer()
				b.RunParallel(func(pb *testing.PB) {
					r := rand.New(rand.NewSource(time.Now().UnixNano()))
					local := make([]string, 0, 8)
					for i := 0; i < 8; i++ {
						local = append(local, keys[r.Intn(len(keys))])
					}
					i := 0
					for pb.Next() {
						k := local[i&7]
						i++
						if i%10 == 0 {
							c.Set(k, &Value{})
						} else {
							c.Get(k)
						}
					}
				})
			})
		}
	}
}

// BenchmarkValueTTLCacheCount measures the per-rule Count() cost.
func BenchmarkValueTTLCacheCount(b *testing.B) {
	c := newValueTTLCache(8 * time.Second)
	for i := 0; i < 50000; i++ {
		c.Set(fmt.Sprintf("node-%d", i), &Value{})
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.Count()
	}
}
