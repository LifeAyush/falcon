package loader

import (
	"fmt"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
)

// While one backend is alive, no balancer may come back empty, whatever the
// weights and however many requests arrive at once.
func TestBalancersAlwaysFindTheLiveBackend(t *testing.T) {
	for _, bt := range []BalancerType{RoundRobinBalancer, RandomBalancer, WRoundRobinBalancer} {
		t.Run(fmt.Sprintf("balancer %d", bt), func(t *testing.T) {
			urls := []*url.URL{mustURL(t, "http://a:1"), mustURL(t, "http://b:2"), mustURL(t, "http://c:3")}
			b := NewBalancerForRoute(bt, urls, nil, []uint32{100, 50, 1})
			live := b.GetServers()[2]
			b.GetServers()[0].SetDead(true)
			b.GetServers()[1].SetDead(true)

			var wrong int64
			var wg sync.WaitGroup
			for g := 0; g < 20; g++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for i := 0; i < 1000; i++ {
						if b.Next() != live {
							atomic.AddInt64(&wrong, 1)
						}
					}
				}()
			}
			wg.Wait()
			if wrong != 0 {
				t.Fatalf("%d of 20000 picks missed the live backend", wrong)
			}
		})
	}
}

func TestDeadBackendShareIsSplitByWeight(t *testing.T) {
	urls := []*url.URL{mustURL(t, "http://a:1"), mustURL(t, "http://b:2"), mustURL(t, "http://c:3")}
	b := NewBalancerForRoute(WRoundRobinBalancer, urls, nil, []uint32{5, 1, 3})
	b.GetServers()[0].SetDead(true)
	counts := map[string]int{}
	for i := 0; i < 400; i++ {
		counts[b.Next().URL.Host]++
	}
	if counts["b:2"] != 100 || counts["c:3"] != 300 {
		t.Fatalf("got %v, want b=100 c=300", counts)
	}
}
