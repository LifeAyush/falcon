package proxy

import (
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"sync"
	"time"

	"github.com/LifeAyush/falcon/pkg/balancer"
	"github.com/LifeAyush/falcon/pkg/constraints"
	"github.com/LifeAyush/falcon/pkg/constraints/status"
	"github.com/LifeAyush/falcon/pkg/loader"
	"github.com/LifeAyush/falcon/pkg/parsing"
	"golang.org/x/net/netutil"
)

// upstreamTransport is shared by every proxied request so connections to
// backends are pooled and reused. http.DefaultTransport keeps only 2 idle
// connections per host, so under concurrent load nearly every request dialed
// a new connection and the host ran out of ephemeral ports.
var upstreamTransport = func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConns = 1024
	t.MaxIdleConnsPerHost = 256
	return t
}()

type Proxy struct{}

func (p *Proxy) ServeHTTP(res http.ResponseWriter, req *http.Request) {
	if parsing.GetConfig().LimitReq.Enable {
		if constraints.ExceededLimitReq(req) {
			http.Error(res, "Too Many Requests", http.StatusTooManyRequests)
			return
		}
	}

	if parsing.GetConfig().Core.EnableServerStats {
		status.Instance().AddReqCount()
		defer status.Instance().SubReqCount()
	}

	// First matching route wins, in config order.
	var route *loader.RouteInfo
	for _, r := range loader.Routes {
		if r.Matches(req.URL.Path) {
			route = r
			break
		}
	}

	if route == nil {
		http.NotFound(res, req)
		return
	}

	target := route.GetTargetServer()
	if target == nil {
		http.Error(res, "Bad Gateway", http.StatusBadGateway)
		return
	}

	reverseProxyFor(target).ServeHTTP(res, req)
}

// reverseProxies caches one ReverseProxy per backend. The rewrite reads the
// backend URL on every request, so a URL change made through the management
// API is picked up without rebuilding the proxy.
var reverseProxies sync.Map // *balancer.Server -> *httputil.ReverseProxy

func reverseProxyFor(server *balancer.Server) *httputil.ReverseProxy {
	if rp, ok := reverseProxies.Load(server); ok {
		return rp.(*httputil.ReverseProxy)
	}
	rp, _ := reverseProxies.LoadOrStore(server, newHostReverseProxy(server))
	return rp.(*httputil.ReverseProxy)
}

func newHostReverseProxy(server *balancer.Server) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			// ReverseProxy drops query parameters it cannot parse; the
			// backend should see exactly what the client sent.
			r.Out.URL.RawQuery = r.In.URL.RawQuery
			r.SetURL(server.GetURL())
			// Append to what the client sent. Only the last address is
			// vouched for by falcon; the earlier ones can be forged.
			r.Out.Header["X-Forwarded-For"] = r.In.Header["X-Forwarded-For"]
			r.SetXForwarded()
		},
		Transport:    upstreamTransport,
		ErrorHandler: upstreamError,
	}
}

// upstreamError answers 504 when the backend took too long and 502 for any
// other failure to reach it.
func upstreamError(w http.ResponseWriter, r *http.Request, err error) {
	log.Printf("proxy error: %s %s: %v", r.Method, r.URL.Host, err)
	code := http.StatusBadGateway
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		code = http.StatusGatewayTimeout
	}
	http.Error(w, http.StatusText(code), code)
}

type GateServer struct{}

func (s *GateServer) proxy80() *http.Server {
	core := parsing.GetConfig().Core
	upstreamTransport.ResponseHeaderTimeout = seconds(core.ResponseHeaderTimeout)

	addr := fmt.Sprintf(":%d", core.Listen)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("proxy: %v", err)
	}

	if core.LimitMaxConn > 0 {
		ln = netutil.LimitListener(ln, core.LimitMaxConn)
	}

	// ReadTimeout and WriteTimeout cover the whole body and are off unless
	// configured, because they would cut off large uploads and streams.
	srv := &http.Server{
		Addr:              addr,
		Handler:           &Proxy{},
		ReadHeaderTimeout: seconds(core.ReadHeaderTimeout),
		ReadTimeout:       seconds(core.ReadTimeout),
		WriteTimeout:      seconds(core.WriteTimeout),
		IdleTimeout:       seconds(core.IdleTimeout),
	}

	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Fatalf("proxy: %v", err)
		}
	}()
	return srv
}

func seconds(n int) time.Duration { return time.Duration(n) * time.Second }

func (s *GateServer) Run() []*http.Server {
	loader.Load()
	return []*http.Server{s.proxy80()}
}
