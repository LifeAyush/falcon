package parsing

import (
	"fmt"
	"net/url"
	"strings"
)

// Defaults for settings left out of the config (or set to 0).
const (
	DefaultListen                = 80
	DefaultApiPort               = 9900
	DefaultApiHost               = "127.0.0.1"
	DefaultReadHeaderTimeout     = 10  // seconds
	DefaultIdleTimeout           = 120 // seconds
	DefaultResponseHeaderTimeout = 60  // seconds
)

func (c *Core) applyDefaults() {
	setInt := func(v *int, def int) {
		if *v == 0 {
			*v = def
		}
	}
	setInt(&c.Listen, DefaultListen)
	setInt(&c.ApiPort, DefaultApiPort)
	setInt(&c.ReadHeaderTimeout, DefaultReadHeaderTimeout)
	setInt(&c.IdleTimeout, DefaultIdleTimeout)
	setInt(&c.ResponseHeaderTimeout, DefaultResponseHeaderTimeout)
	if c.ApiHost == "" {
		c.ApiHost = DefaultApiHost
	}
}

// ParseBackendURL accepts only URLs falcon can proxy to. url.Parse alone
// accepts things like "localhost:3001", which it reads as scheme "localhost".
func ParseBackendURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, fmt.Errorf("invalid backend url %q: want http://host[:port] or https://host[:port]", raw)
	}
	return u, nil
}

// Validate reports the first setting that falcon could not act on. Regex
// endpoints are checked by the loader, which compiles them.
func (c *Config) Validate() error {
	for _, p := range []struct {
		name string
		port int
	}{{"core.listen", c.Core.Listen}, {"core.apiport", c.Core.ApiPort}} {
		if p.port < 0 || p.port > 65535 {
			return fmt.Errorf("%s: %d is not a valid port", p.name, p.port)
		}
	}
	if c.Core.Listen == c.Core.ApiPort {
		return fmt.Errorf("core.listen and core.apiport are both %d", c.Core.Listen)
	}
	for _, n := range []struct {
		name  string
		value int
	}{
		{"core.limitMaxConn", c.Core.LimitMaxConn},
		{"core.readTimeout", c.Core.ReadTimeout},
		{"core.readHeaderTimeout", c.Core.ReadHeaderTimeout},
		{"core.writeTimeout", c.Core.WriteTimeout},
		{"core.idleTimeout", c.Core.IdleTimeout},
		{"core.responseHeaderTimeout", c.Core.ResponseHeaderTimeout},
		{"core.healthIntervalMs", c.Core.HealthIntervalMs},
		{"core.healthTimeoutMs", c.Core.HealthTimeoutMs},
	} {
		if n.value < 0 {
			return fmt.Errorf("%s: must not be negative", n.name)
		}
	}
	if c.LimitReq.Enable && (c.LimitReq.Interval <= 0 || c.LimitReq.Frequency <= 0) {
		return fmt.Errorf("limitReq: interval and frequency must both be above 0 when enabled")
	}
	if len(c.Proxy.Routes) == 0 {
		return fmt.Errorf("proxy.routes: at least one route is required")
	}
	names := make(map[string]bool)
	for i := range c.Proxy.Routes {
		if err := c.Proxy.Routes[i].validate(names); err != nil {
			return fmt.Errorf("route %d (%q): %w", i+1, c.Proxy.Routes[i].Endpoint, err)
		}
	}
	return nil
}

func (r *Route) validate(names map[string]bool) error {
	if r.Match < 0 || r.Match > 2 {
		return fmt.Errorf("match %d is not 0 (exact), 1 (prefix) or 2 (regex)", r.Match)
	}
	if r.Balancer < 0 || r.Balancer > 2 {
		return fmt.Errorf("balancer %d is not 0 (round-robin), 1 (random) or 2 (weighted)", r.Balancer)
	}
	if r.Endpoint == "" {
		return fmt.Errorf("endpoint is empty")
	}
	if r.Match != 2 && !strings.HasPrefix(r.Endpoint, "/") {
		return fmt.Errorf("endpoint must start with /")
	}
	if len(r.Backends) == 0 {
		return fmt.Errorf("no backends")
	}
	for _, b := range r.Backends {
		if _, err := ParseBackendURL(b.Url); err != nil {
			return err
		}
		if b.HealthPath != "" && !strings.HasPrefix(b.HealthPath, "/") {
			return fmt.Errorf("healthPath %q must start with /", b.HealthPath)
		}
		if b.VarName != "" {
			if names[b.VarName] {
				return fmt.Errorf("varName %q is used by more than one backend", b.VarName)
			}
			names[b.VarName] = true
		}
	}
	return nil
}
