package dbcache_test

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/dbcache"
)

// Start the barrier after the first batch failed and while the saver still
// owns the last requests. Returning at this point used to race the callbacks.
func TestBarrierJoinsAlreadyFailedSaver(t *testing.T) {
	for _, total := range []int{1001, 2000, 2701} {
		t.Run(fmt.Sprint(total), func(t *testing.T) {
			cache, _, release := startSettleFailureCache(t, total)
			var called atomic.Int64
			blocked := make(chan struct{})
			proceed := make(chan struct{})
			cache.SetSettlementCallback(func(_ int64, _ uint64, _ dbcache.PersistOutcome) {
				if called.Add(1) == int64(total)-1 {
					close(blocked)
					<-proceed
				}
			})
			close(release)
			select {
			case <-blocked:
			case <-time.After(3 * time.Second):
				close(proceed)
				t.Fatal("trailing batch did not reach the callback")
			}
			done := make(chan error, 1)
			go func() { done <- cache.Barrier() }()
			select {
			case err := <-done:
				close(proceed)
				_ = cache.Close()
				t.Fatalf("barrier returned before settlement: %v", err)
			case <-time.After(25 * time.Millisecond):
				close(proceed)
			}
			select {
			case err := <-done:
				require.ErrorIs(t, err, errSettleSave)
			case <-time.After(3 * time.Second):
				t.Fatal("barrier failed to drain after release")
			}
			require.Equal(t, int64(total), called.Load())
			require.Zero(t, cache.Stats().Saver.Pending)
			_ = cache.Close()
		})
	}
}

func TestBarrierSettlesCallbackFailures(t *testing.T) {
	for _, mode := range []string{"ok", "marshal", "save", "marshal error", "save error"} {
		t.Run(mode, func(t *testing.T) {
			var written, called, settled, bad atomic.Int64
			cache := dbcache.NewCache(time.Duration(0), 0,
				func(v *settleItem, _ utils.EvictionReason) (int64, error) {
					if v.id == 2 {
						switch mode {
						case "marshal":
							panic("marshal example")
						case "marshal error":
							return 0, errSettleSave
						}
					}
					return v.id, nil
				},
				func(rows []int64) error {
					called.Add(1)
					switch mode {
					case "save":
						panic("save example")
					case "save error":
						return errSettleSave
					}
					written.Add(int64(len(rows)))
					return nil
				}, nil, dbcache.WithMarshalLimit(3), dbcache.WithSaveTimeout(time.Millisecond))
			defer cache.CloseWithoutSave()
			cache.SetSettlementCallback(func(key int64, _ uint64, outcome dbcache.PersistOutcome) {
				settled.Add(1)
				want := dbcache.PersistSuccess
				if mode == "save" || mode == "save error" {
					want = dbcache.PersistFailed
				}
				if key == 2 && (mode == "marshal" || mode == "marshal error") {
					want = dbcache.PersistMarshalFailed
				}
				if outcome != want {
					bad.Add(1)
				}
			})
			var ids []int64
			for i := int64(1); i <= 17; i++ {
				cache.Set(&settleItem{id: i})
				ids = append(ids, i)
			}
			cache.Evict(ids, utils.EvictionReasonCapacityReached)
			done := make(chan error, 1)
			go func() { done <- cache.Barrier() }()
			select {
			case err := <-done:
				switch mode {
				case "ok":
					require.NoError(t, err)
				case "marshal", "save":
					require.ErrorContains(t, err, mode+" panic")
				default:
					require.ErrorIs(t, err, errSettleSave)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("barrier did not drain")
			}
			require.Equal(t, int64(len(ids)), settled.Load())
			require.Zero(t, bad.Load())
			require.Zero(t, cache.Stats().Saver.Pending)
			switch mode {
			case "ok":
				require.Equal(t, int64(17), written.Load())
			case "marshal", "marshal error":
				require.Equal(t, int64(16), written.Load())
			default:
				require.Equal(t, int64(1), called.Load())
				cache.EnableSave()
				require.True(t, cache.IsSaveDisabled())
			}
		})
	}
}

func TestBarrierWaitsForMarshalFailureNotification(t *testing.T) {
	cache := dbcache.NewCache(time.Duration(0), 0, func(*settleItem, utils.EvictionReason) (int64, error) {
		return 0, errSettleSave
	}, func([]int64) error { return nil }, nil)
	defer cache.CloseWithoutSave()
	blocked, proceed := make(chan struct{}), make(chan struct{})
	cache.SetSettlementCallback(func(_ int64, _ uint64, _ dbcache.PersistOutcome) {
		close(blocked)
		<-proceed
	})
	cache.Set(&settleItem{id: 1})
	cache.Evict([]int64{1}, utils.EvictionReasonExpired)
	select {
	case <-blocked:
	case <-time.After(3 * time.Second):
		close(proceed)
		t.Fatal("marshal notification did not start")
	}
	done := make(chan error, 1)
	go func() { done <- cache.Barrier() }()
	select {
	case err := <-done:
		close(proceed)
		t.Fatalf("barrier returned before notification: %v", err)
	case <-time.After(20 * time.Millisecond):
		close(proceed)
	}
	select {
	case err := <-done:
		require.ErrorIs(t, err, errSettleSave)
	case <-time.After(3 * time.Second):
		t.Fatal("marshal failure never settled")
	}
}

func TestSettlementPanicDoesNotDropTail(t *testing.T) {
	for _, marshalError := range []bool{false, true} {
		t.Run(fmt.Sprint(marshalError), func(t *testing.T) {
			var seen atomic.Int64
			cache := dbcache.NewCache(time.Duration(0), 0, func(v *settleItem, _ utils.EvictionReason) (int64, error) {
				if marshalError && v.id == 1 {
					return 0, errSettleSave
				}
				return v.id, nil
			}, func([]int64) error { return nil }, nil, dbcache.WithSaveTimeout(time.Millisecond))
			var ids []int64
			for i := int64(1); i <= 11; i++ {
				cache.Set(&settleItem{id: i})
				ids = append(ids, i)
			}
			cache.SetSettlementCallback(func(key int64, _ uint64, _ dbcache.PersistOutcome) {
				seen.Add(1)
				if key == 1 {
					panic("observer example")
				}
			})
			cache.Evict(ids, utils.EvictionReasonCapacityReached)
			done := make(chan error, 1)
			go func() { done <- cache.Barrier() }()
			select {
			case err := <-done:
				if marshalError {
					require.ErrorIs(t, err, errSettleSave)
				} else {
					require.ErrorContains(t, err, "settlement panic")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("observer panic stranded the batch")
			}
			require.Equal(t, int64(len(ids)), seen.Load())
			require.ErrorContains(t, cache.Close(), "settlement panic")
		})
	}
}

func TestBarrierWriteFailureWithAutomaticEviction(t *testing.T) {
	for _, n := range []int{0, 2, 32} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			var saves atomic.Int64
			cache := dbcache.NewCache(time.Millisecond, n,
				func(v *settleItem, _ utils.EvictionReason) (int64, error) { return v.id, nil },
				func([]int64) error { saves.Add(1); return errSettleSave }, nil,
				dbcache.WithSaveTimeout(time.Millisecond))
			for i := int64(1); i <= 128; i++ {
				cache.Set(&settleItem{id: i})
			}
			cache.Evict([]int64{128}, utils.EvictionReasonExpired)
			done := make(chan error, 1)
			go func() { done <- cache.Barrier() }()
			select {
			case err := <-done:
				require.ErrorIs(t, err, errSettleSave)
			case <-time.After(3 * time.Second):
				t.Fatal("failed items kept re-entering the queue")
			}
			require.True(t, cache.IsSaveDisabled())
			require.Equal(t, int64(1), saves.Load())
			require.Equal(t, 128, cache.Count())
			require.ErrorIs(t, cache.Close(), errSettleSave)
		})
	}
}
