package constraints

import (
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLimiterBlocksOverLimitThenResets(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewLimiter(time.Second, 3)
	l.now = func() time.Time { return now }

	for i := 1; i <= 3; i++ {
		if !l.Allow("k") {
			t.Fatalf("request %d should be allowed", i)
		}
	}
	if l.Allow("k") {
		t.Fatal("4th request in the window should be blocked")
	}
	if !l.Allow("other") {
		t.Fatal("another client should not be affected")
	}
	now = now.Add(time.Second)
	if !l.Allow("k") {
		t.Fatal("a new window should allow requests again")
	}
}

// A client that stays under the limit must never be blocked. The old limiter
// kept counting for as long as traffic continued.
func TestLimiterAllowsSteadyTrafficUnderLimit(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewLimiter(time.Second, 5)
	l.now = func() time.Time { return now }
	for i := 0; i < 200; i++ {
		if !l.Allow("k") {
			t.Fatalf("request %d blocked at 4 per second with a limit of 5", i)
		}
		now = now.Add(250 * time.Millisecond)
	}
}

func TestLimiterIsExactUnderConcurrency(t *testing.T) {
	l := NewLimiter(time.Hour, 100)
	var allowed int64
	var wg sync.WaitGroup
	for g := 0; g < 20; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				if l.Allow("k") {
					atomic.AddInt64(&allowed, 1)
				}
			}
		}()
	}
	wg.Wait()
	if allowed != 100 {
		t.Fatalf("allowed %d, want exactly 100", allowed)
	}
}

func TestExceededLimitReqKeysOnIPAndPath(t *testing.T) {
	InitLimiter(NewLimiter(time.Hour, 1))
	defer InitLimiter(nil)
	hit := func(addr, path string) bool {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = addr
		return ExceededLimitReq(r)
	}
	if hit("[2001:db8::1]:1000", "/x") {
		t.Fatal("first request should pass")
	}
	if !hit("[2001:db8::1]:2000", "/x") {
		t.Fatal("same client on a new port should be limited")
	}
	if hit("[2001:db8::2]:1000", "/x") {
		t.Fatal("a different IPv6 client should have its own limit")
	}
	if hit("[2001:db8::1]:1000", "/y") {
		t.Fatal("a different path should have its own limit")
	}
}
