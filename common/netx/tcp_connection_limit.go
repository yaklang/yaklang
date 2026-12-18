package netx

import (
	"errors"
	"net"
	"strings"
	"sync"
)

var (
	ErrTCPConnectionLimit     = errors.New("upstream TCP connection limit reached")
	ErrTCPHostConnectionLimit = errors.New("upstream TCP connection limit for target reached")
)

func IsTCPConnectionLimit(err error) bool {
	return errors.Is(err, ErrTCPConnectionLimit) || errors.Is(err, ErrTCPHostConnectionLimit)
}

type tcpConnectionUsage struct {
	total    int
	byTarget map[string]int
}

// TCPConnectionLimiter bounds concurrent resolution/dial work and real TCP
// sockets independently. A socket remains counted while handshaking, active,
// or idle in a pool, until its underlying connection is closed.
type TCPConnectionLimiter struct {
	mu          sync.Mutex
	total       int
	perTarget   int
	dials       tcpConnectionUsage
	sockets     tcpConnectionUsage
	reclaimIdle func(target string) bool
}

// NewTCPConnectionLimiter creates a budget shared by multiple DialX callers.
// A zero limit leaves that dimension unlimited. If supplied, reclaimIdle is
// called outside the limiter lock to close an idle socket when the budget is
// full. An empty target allows reclamation from any destination.
func NewTCPConnectionLimiter(total, perTarget int, reclaimIdle func(target string) bool) *TCPConnectionLimiter {
	return &TCPConnectionLimiter{
		total: total, perTarget: perTarget, reclaimIdle: reclaimIdle,
		dials:   tcpConnectionUsage{byTarget: make(map[string]int)},
		sockets: tcpConnectionUsage{byTarget: make(map[string]int)},
	}
}

// TCPConnectionTarget is the canonical destination used for per-target admission.
func TCPConnectionTarget(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return strings.ToLower(addr)
	}
	return net.JoinHostPort(strings.TrimSuffix(strings.ToLower(host), "."), port)
}

func (l *TCPConnectionLimiter) reserve(usage *tcpConnectionUsage, target string) (func(), error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.perTarget > 0 && usage.byTarget[target] >= l.perTarget {
		return nil, ErrTCPHostConnectionLimit
	}
	if l.total > 0 && usage.total >= l.total {
		return nil, ErrTCPConnectionLimit
	}
	usage.total++
	usage.byTarget[target]++
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		usage.total--
		usage.byTarget[target]--
		if usage.byTarget[target] == 0 {
			delete(usage.byTarget, target)
		}
	}, nil
}

func (l *TCPConnectionLimiter) reserveSocket(target string) (func(), error) {
	release, err := l.reserve(&l.sockets, target)
	if err == nil || l.reclaimIdle == nil {
		return release, err
	}
	idleTarget := ""
	if errors.Is(err, ErrTCPHostConnectionLimit) {
		idleTarget = target
	}
	if l.reclaimIdle(idleTarget) {
		return l.reserve(&l.sockets, target)
	}
	return nil, err
}

type countedTCPConn struct {
	net.Conn
	release  func()
	close    sync.Once
	closeErr error
}

func (c *countedTCPConn) Close() error {
	c.close.Do(func() {
		defer c.release()
		c.closeErr = c.Conn.Close()
	})
	return c.closeErr
}
