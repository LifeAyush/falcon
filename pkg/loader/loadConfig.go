package loader

import (
	"fmt"
	"log"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/LifeAyush/falcon/pkg/balancer"
	"github.com/LifeAyush/falcon/pkg/balancer/random"
	"github.com/LifeAyush/falcon/pkg/balancer/roundrobin"
	"github.com/LifeAyush/falcon/pkg/balancer/wroundrobin"
	"github.com/LifeAyush/falcon/pkg/constraints"
	"github.com/LifeAyush/falcon/pkg/constraints/status"
	"github.com/LifeAyush/falcon/pkg/dynamic"
	"github.com/LifeAyush/falcon/pkg/health"
	"github.com/LifeAyush/falcon/pkg/parsing"
)

type BalancerType int

const (
	RoundRobinBalancer  BalancerType = 0
	RandomBalancer      BalancerType = 1
	WRoundRobinBalancer BalancerType = 2
)

type MatchType int

const (
	ExactMatch  MatchType = 0
	PrefixMatch MatchType = 1
	RegexMatch  MatchType = 2
)

type RouteInfo struct {
	Endpoint      string
	Match         MatchType
	Regex         *regexp.Regexp // compiled once at load; set only for RegexMatch routes
	TargetServer  *balancer.Server
	IsMultiTarget bool
	Balancer      balancer.Balancer
}

var (
	Routes []*RouteInfo
)

func loadConfig() error {
	config := parsing.GetConfig()
	if err := config.Validate(); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}
	_ = status.Init()

	if config.LimitReq.Enable {
		window := time.Millisecond * time.Duration(config.LimitReq.Interval)
		constraints.InitLimiter(constraints.NewLimiter(window, config.LimitReq.Frequency))
	}

	Routes = nil
	proxyConfig := config.Proxy
	var allServers []*balancer.Server
	for i := range proxyConfig.Routes {
		routeInfo, err := getRouteInfo(&proxyConfig.Routes[i])
		if err != nil {
			return err
		}
		Routes = append(Routes, routeInfo)
		if routeInfo.IsMultiTarget {
			allServers = append(allServers, routeInfo.Balancer.GetServers()...)
		} else if routeInfo.TargetServer != nil {
			allServers = append(allServers, routeInfo.TargetServer)
		}
	}

	interval := time.Duration(config.Core.HealthIntervalMs) * time.Millisecond
	timeout := time.Duration(config.Core.HealthTimeoutMs) * time.Millisecond
	health.StartProbes(allServers, interval, timeout)

	return nil
}

// NewBalancerForRoute selects a balancer implementation (exported for tests).
func NewBalancerForRoute(bt BalancerType, urls []*url.URL, varNames []string, weights []uint32) balancer.Balancer {
	switch bt {
	case RandomBalancer:
		return random.NewBalancer(urls, varNames)
	case WRoundRobinBalancer:
		return wroundrobin.NewBalancer(urls, varNames, weights)
	default:
		return roundrobin.NewBalancer(urls, varNames)
	}
}

func getRouteInfo(routeConfig *parsing.Route) (*RouteInfo, error) {
	routeInfo := new(RouteInfo)

	if len(routeConfig.Backends) == 0 {
		return nil, fmt.Errorf("route %q: no backends", routeConfig.Endpoint)
	}

	routeInfo.Endpoint = routeConfig.Endpoint
	routeInfo.Match = MatchType(routeConfig.Match)
	if routeInfo.Match == RegexMatch {
		re, err := regexp.Compile(routeConfig.Endpoint)
		if err != nil {
			return nil, fmt.Errorf("route %q: invalid regex endpoint: %w", routeConfig.Endpoint, err)
		}
		routeInfo.Regex = re
	}

	if len(routeConfig.Backends) == 1 {
		routeInfo.IsMultiTarget = false
		u, err := parsing.ParseBackendURL(routeConfig.Backends[0].Url)
		if err != nil {
			return nil, err
		}
		routeInfo.TargetServer = &balancer.Server{
			URL:        u,
			HealthPath: routeConfig.Backends[0].HealthPath,
		}
		if routeConfig.Backends[0].VarName != "" {
			dynamic.DyServers[routeConfig.Backends[0].VarName] = routeInfo.TargetServer
		}
		return routeInfo, nil
	}

	routeInfo.IsMultiTarget = true
	urls := make([]*url.URL, 0, len(routeConfig.Backends))
	varNames := make([]string, 0, len(routeConfig.Backends))
	weights := make([]uint32, 0, len(routeConfig.Backends))
	healthPaths := make([]string, 0, len(routeConfig.Backends))
	for _, b := range routeConfig.Backends {
		curURL, err := parsing.ParseBackendURL(b.Url)
		if err != nil {
			return nil, err
		}
		urls = append(urls, curURL)
		varNames = append(varNames, b.VarName)
		wt := b.Weight
		if wt < 1 {
			wt = 1
		}
		weights = append(weights, wt)
		healthPaths = append(healthPaths, b.HealthPath)
	}

	routeInfo.Balancer = NewBalancerForRoute(BalancerType(routeConfig.Balancer), urls, varNames, weights)
	for i, s := range routeInfo.Balancer.GetServers() {
		if i < len(healthPaths) {
			s.HealthPath = healthPaths[i]
		}
	}

	return routeInfo, nil
}

// Matches reports whether the request path matches this route.
func (routeInfo *RouteInfo) Matches(path string) bool {
	switch routeInfo.Match {
	case ExactMatch:
		return path == routeInfo.Endpoint
	case PrefixMatch:
		return strings.HasPrefix(path, routeInfo.Endpoint)
	case RegexMatch:
		return routeInfo.Regex != nil && routeInfo.Regex.MatchString(path)
	}
	return false
}

func (routeInfo *RouteInfo) GetTargetServer() *balancer.Server {
	if !routeInfo.IsMultiTarget {
		if routeInfo.TargetServer != nil && routeInfo.TargetServer.GetIsDead() {
			return nil
		}
		return routeInfo.TargetServer
	}
	return routeInfo.Balancer.Next()
}

// Load reads the configured TOML file and builds routes. Call once at process start.
func Load() {
	if err := loadConfig(); err != nil {
		log.Fatal(err)
	}
	log.Printf("Loaded %d routes", len(Routes))
}
