package constraints

import (
	"net"
	"net/http"
	"sync"
	"time"
)

// Limiter is a fixed-window rate limiter. All keys share one window and every
// count is dropped when it ends, so memory is bounded by the keys seen in one
// window. A client can send up to twice the limit across a window boundary.
type Limiter struct {
	mu     sync.Mutex
	window time.Duration
	max    int
	start  time.Time
	counts map[string]int
	now    func() time.Time // replaced in tests
}

func NewLimiter(window time.Duration, max int) *Limiter {
	return &Limiter{window: window, max: max, counts: make(map[string]int), now: time.Now}
}

// Allow counts one request for key and reports whether it is within the limit.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now := l.now(); now.Sub(l.start) >= l.window {
		l.start = now
		l.counts = make(map[string]int)
	}
	if l.counts[key] >= l.max {
		return false
	}
	l.counts[key]++
	return true
}

var limiter *Limiter

// InitLimiter installs the limiter used by ExceededLimitReq. nil turns it off.
func InitLimiter(l *Limiter) {
	limiter = l
}

// ExceededLimitReq counts req against its client IP and path, and reports
// whether the client is over the configured limit.
func ExceededLimitReq(req *http.Request) bool {
	if limiter == nil {
		return false
	}
	return !limiter.Allow(clientIP(req.RemoteAddr) + " " + req.URL.Path)
}

// clientIP drops the port from a host:port address, including IPv6 ones.
func clientIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	return host
}
