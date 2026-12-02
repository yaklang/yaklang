package aicommon

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
)

func TestEndpoint_Basic(t *testing.T) {
	t.Run("feed wakes waiter with params", func(t *testing.T) {
		manager := NewEndpointManager()
		ep := manager.CreateEndpoint()
		manager.Feed("unknown", nil)
		manager.Feed("", nil)
		require.False(t, ep.WaitTimeout(time.Millisecond))

		params := aitool.InvokeParams{"key": "first"}
		go manager.Feed(ep.GetId(), params)
		require.True(t, ep.WaitTimeout(testAsyncTimeout))
		require.Equal(t, params, ep.GetParams())

		updated := aitool.InvokeParams{"key": "updated"}
		manager.Feed(ep.GetId(), updated)
		require.Equal(t, updated, ep.GetParams())
		manager.Feed(ep.GetId(), nil)
		require.Equal(t, updated, ep.GetParams())
		manager.Feed(ep.GetId(), aitool.InvokeParams{})
		require.Empty(t, ep.GetParams())
	})

	t.Run("concurrent feeds publish complete params", func(t *testing.T) {
		manager := NewEndpointManager()
		ep := manager.CreateEndpoint()
		start := make(chan struct{})
		var wg sync.WaitGroup
		for writer := 0; writer < 8; writer++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				for revision := 0; revision < 16; revision++ {
					value := writer*16 + revision
					manager.Feed(ep.GetId(), aitool.InvokeParams{"value": value, "copy": value})
					got := ep.GetParams()
					if v, ok := got["value"].(int); !ok || got["copy"] != v {
						t.Errorf("incomplete params from concurrent feed: %v", got)
						return
					}
				}
			}()
		}
		close(start)
		wg.Wait()
	})
}
