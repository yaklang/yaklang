package ssadb

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/require"
)

func TestNameCacheInternOwnsAndSharesStrings(t *testing.T) {
	cache := NewNameCache("intern-only", false)
	input := strings.Clone(strings.Repeat("prefix", 10000) + "qualified.Type")
	name := input[len(input)-len("qualified.Type"):]
	first := cache.Intern(name)
	require.Equal(t, name, first)
	require.True(t, unsafe.StringData(name) != unsafe.StringData(first), "pool must not retain the input buffer via a substring")
	require.Len(t, cache.unnumbered, 1)
	for key := range cache.unnumbered {
		require.True(t, unsafe.StringData(key) == unsafe.StringData(first), "map key and value must share the owned string")
	}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if unsafe.StringData(cache.Intern(strings.Clone(name))) != unsafe.StringData(first) {
				t.Error("concurrent intern returned different string storage")
			}
		}()
	}
	wg.Wait()
	require.Zero(t, cache.nextID, "interning type strings must not consume name IDs")
	require.Empty(t, cache.nameToId)
	require.Empty(t, cache.idToName)
	id := cache.GetID(first)
	require.Empty(t, cache.unnumbered)
	require.True(t, unsafe.StringData(cache.Intern(name)) == unsafe.StringData(first))
	require.Equal(t, id, cache.GetID(strings.Clone(name)))
	require.Equal(t, first, cache.GetName(id))
}

func TestNameCacheConcurrentInternAndAssign(t *testing.T) {
	c := NewNameCache("intern-race", false)
	const name = "member.part"
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			<-start
			var id int64
			if n%2 == 0 {
				id = c.GetID(strings.Clone(name))
			}
			got := c.Intern(strings.Clone(name))
			if n%2 != 0 {
				id = c.GetID(strings.Clone(name))
			}
			if id != 1 || unsafe.StringData(c.GetName(id)) != unsafe.StringData(got) {
				t.Errorf("non-canonical name or duplicate id %d", id)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	require.Equal(t, []int64{1}, c.GetIDsByPattern("member.*", GlobCompare))
	require.Equal(t, "only.interned", c.Intern("only.interned"))
	require.Empty(t, c.GetIDsByPattern("only.*", GlobCompare))
}

func BenchmarkNameCacheAssign(b *testing.B) {
	names := make([]string, 16384)
	for i := range names {
		names[i] = fmt.Sprintf("function%d.local", i)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		c := NewNameCache("names", false)
		for _, name := range names {
			c.GetID(name)
		}
	}
}
