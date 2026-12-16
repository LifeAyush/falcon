package balancer

import (
	"net/url"
	"sync"
)

type Balancer interface {
	Next() *Server
	AddServer(url *url.URL, varName string)
	GetServers() []*Server
	CountServers() int
}

type Server struct {
	URL        *url.URL
	IsDead     bool
	Wt         uint32
	HealthPath string
	Mu         sync.RWMutex
}

func (s *Server) SetDead(d bool) {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	s.IsDead = d
}

func (s *Server) GetIsDead() bool {
	s.Mu.RLock()
	defer s.Mu.RUnlock()
	return s.IsDead
}

func (s *Server) GetURL() *url.URL {
	s.Mu.RLock()
	defer s.Mu.RUnlock()
	return s.URL
}

// SetURL points the server at a new address. The old address's health result
// says nothing about the new one, so the server starts out alive again.
func (s *Server) SetURL(u *url.URL) {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	s.URL = u
	s.IsDead = false
}

// SetProbeResult records a health check of u. It is ignored if the server was
// pointed at a different URL while the check was running. It reports whether
// the server went up or down.
func (s *Server) SetProbeResult(u *url.URL, healthy bool) (changed bool) {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	if s.URL != u || s.IsDead == !healthy {
		return false
	}
	s.IsDead = !healthy
	return true
}

// Alive returns the servers not marked dead. Balancers choose from this
// snapshot, so a request only fails when every backend is down. The input
// slice is returned as is when nothing is dead, which avoids an allocation.
func Alive(servers []*Server) []*Server {
	for i, s := range servers {
		if !s.GetIsDead() {
			continue
		}
		alive := make([]*Server, i, len(servers))
		copy(alive, servers[:i])
		for _, rest := range servers[i+1:] {
			if !rest.GetIsDead() {
				alive = append(alive, rest)
			}
		}
		return alive
	}
	return servers
}
