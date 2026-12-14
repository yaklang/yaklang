package arptable

import (
	"errors"
	"fmt"
	"net"
	"sync"
	"time"
)

type ArpTable map[string]string

var (
	initOnce sync.Once
	stopMu   sync.Mutex
	stop     = make(chan struct{})
	arpCache = &cache{
		table: make(ArpTable),
	}
)

func ensureInit() {
	initOnce.Do(func() {
		arpCache.Refresh()
		startAutoRefresh(10 * time.Second)
	})
}

func startAutoRefresh(t time.Duration) {
	stopMu.Lock()
	ch := stop
	stopMu.Unlock()
	go func(quit <-chan struct{}) {
		ticker := time.NewTicker(t)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				arpCache.Refresh()
			case <-quit:
				return
			}
		}
	}(ch)
}

func AutoRefresh(t time.Duration) {
	ensureInit()
	startAutoRefresh(t)
}

func StopAutoRefresh() {
	stopMu.Lock()
	close(stop)
	stop = make(chan struct{})
	stopMu.Unlock()
}

func CacheUpdate() {
	ensureInit()
	arpCache.Refresh()
}

func CacheLastUpdate() time.Time {
	ensureInit()
	return arpCache.LastUpdate()
}

func CacheUpdateCount() int {
	ensureInit()
	return arpCache.UpdateCount()
}

// Search looks up the MAC address for an IP address
// in the arpx table
func Search(ip string) string {
	ensureInit()
	return arpCache.Search(ip)
}

func SearchHardware(ip string) (net.HardwareAddr, error) {
	result := Search(ip)
	if result != "" {
		return net.ParseMAC(result)
	}
	return nil, errors.New(fmt.Sprintf("arpx search table failed: %s", ip))
}
