package roundrobin

import (
	"net/url"
	"sync/atomic"

	"github.com/LifeAyush/falcon/pkg/balancer"
	"github.com/LifeAyush/falcon/pkg/dynamic"
)

type roundrobin struct {
	Servers []*balancer.Server
	next    uint32
}

func NewBalancer(urls []*url.URL, varNames []string) *roundrobin {
	rr := &roundrobin{}
	for i := 0; i < len(urls); i++ {
		name := ""
		if i < len(varNames) {
			name = varNames[i]
		}
		rr.AddServer(urls[i], name)
	}
	return rr
}

func (rr *roundrobin) Next() *balancer.Server {
	alive := balancer.Alive(rr.Servers)
	if len(alive) == 0 {
		return nil
	}
	seq := atomic.AddUint32(&rr.next, 1) - 1
	return alive[int(seq%uint32(len(alive)))]
}

func (rr *roundrobin) AddServer(u *url.URL, varName string) {
	srv := &balancer.Server{URL: u}
	if varName != "" {
		dynamic.DyServers[varName] = srv
	}
	rr.Servers = append(rr.Servers, srv)
}

func (rr *roundrobin) GetServers() []*balancer.Server {
	return rr.Servers
}

func (rr *roundrobin) CountServers() int {
	return len(rr.Servers)
}
