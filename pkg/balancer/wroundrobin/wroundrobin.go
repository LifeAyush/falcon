package wroundrobin

import (
	"net/url"
	"sync/atomic"

	"github.com/LifeAyush/falcon/pkg/balancer"
	"github.com/LifeAyush/falcon/pkg/dynamic"
)

type wroundrobin struct {
	Servers []*balancer.Server
	next    uint32
}

func NewBalancer(urls []*url.URL, varNames []string, weights []uint32) *wroundrobin {
	wrr := &wroundrobin{}
	for i := 0; i < len(urls); i++ {
		name := ""
		if i < len(varNames) {
			name = varNames[i]
		}
		wt := uint32(1)
		if i < len(weights) && weights[i] > 0 {
			wt = weights[i]
		}
		wrr.addServer(urls[i], name, wt)
	}
	return wrr
}

// Next gives each live server Wt consecutive turns. Weights are summed over
// live servers only, so a dead server's share is split among the others in
// proportion to their weights.
func (wrr *wroundrobin) Next() *balancer.Server {
	alive := balancer.Alive(wrr.Servers)
	var total uint64
	for _, s := range alive {
		total += uint64(s.Wt)
	}
	if total == 0 {
		return nil
	}
	slot := uint64(atomic.AddUint32(&wrr.next, 1)-1) % total
	for _, s := range alive {
		if slot < uint64(s.Wt) {
			return s
		}
		slot -= uint64(s.Wt)
	}
	return nil
}

func (wrr *wroundrobin) addServer(u *url.URL, varName string, weight uint32) {
	srv := &balancer.Server{URL: u, Wt: weight}
	if varName != "" {
		dynamic.DyServers[varName] = srv
	}
	wrr.Servers = append(wrr.Servers, srv)
}

func (wrr *wroundrobin) AddServer(u *url.URL, varName string) {
	wrr.addServer(u, varName, 1)
}

func (wrr *wroundrobin) GetServers() []*balancer.Server {
	return wrr.Servers
}

func (wrr *wroundrobin) CountServers() int {
	return len(wrr.Servers)
}
