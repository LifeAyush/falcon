package health

import (
	"log"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/LifeAyush/falcon/pkg/balancer"
)

// ProbeGET hits path on the server URL and returns whether the backend looks healthy.
func ProbeGET(client *http.Client, base *url.URL, path string) bool {
	if base == nil || path == "" {
		return true
	}
	u := *base
	u.Path = path
	u.RawQuery = ""
	resp, err := client.Get(u.String())
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}

// StartProbes checks every backend that has a health path once before it
// returns, so the first request already avoids dead ones, and then keeps
// checking in the background.
func StartProbes(servers []*balancer.Server, interval, timeout time.Duration) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	client := &http.Client{Timeout: timeout}

	probeAll(client, servers)
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for range ticker.C {
			probeAll(client, servers)
		}
	}()
}

// probeAll checks the backends at the same time, so a slow one does not delay
// the others. It takes at most the client's timeout.
func probeAll(client *http.Client, servers []*balancer.Server) {
	var wg sync.WaitGroup
	for _, s := range servers {
		if s.HealthPath == "" {
			continue
		}
		wg.Add(1)
		go func(s *balancer.Server) {
			defer wg.Done()
			u := s.GetURL()
			healthy := ProbeGET(client, u, s.HealthPath)
			if s.SetProbeResult(u, healthy) {
				if healthy {
					log.Printf("backend %s is up", u.Host)
				} else {
					log.Printf("backend %s is down", u.Host)
				}
			}
		}(s)
	}
	wg.Wait()
}
