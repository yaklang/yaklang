package utils

import (
	"net"
	"sync"
	"time"
)

// WriteTimeoutConn bounds a single blocked write while keeping idle and
// streaming connections available between writes.
type WriteTimeoutConn struct {
	net.Conn
	Timeout time.Duration
	mu      sync.Mutex
}

func (c *WriteTimeoutConn) Write(packet []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.Conn.SetWriteDeadline(time.Now().Add(c.Timeout)); err != nil {
		return 0, err
	}
	defer c.Conn.SetWriteDeadline(time.Time{})
	return c.Conn.Write(packet)
}
