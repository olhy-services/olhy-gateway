// Package runtime compiles the declarative configuration into the live data
// plane: router, balancers, plugin chains, consumer index and health checks.
// A Manager swaps snapshots atomically so configuration changes never drop an
// in-flight request.
package runtime

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/balancer"
	"github.com/olhy-services/olhy-gateway/internal/config"
	"github.com/olhy-services/olhy-gateway/internal/health"
	"github.com/olhy-services/olhy-gateway/internal/metrics"
	"github.com/olhy-services/olhy-gateway/internal/plugin"
	_ "github.com/olhy-services/olhy-gateway/internal/plugins"
	"github.com/olhy-services/olhy-gateway/internal/redis"
	"github.com/olhy-services/olhy-gateway/internal/router"
)

// Route is a compiled route.
type Route struct {
	Config       config.Route
	Service      *Service
	Chain        *plugin.Chain
	StripPath    bool
	PreserveHost bool
	Private      bool
}

// Service is a compiled upstream service.
type Service struct {
	Config    *config.Service
	Group     *balancer.Group
	Upstream  string
	BasePath  string
	Retries   int
	Transport *http.Transport
	Chain     *plugin.Chain
	Secure    bool
}

// Snapshot is an immutable, reference counted view of the data plane.
type Snapshot struct {
	Config         *config.Config
	Router         *router.Router
	Routes         map[string]*Route
	Services       map[string]*Service
	Upstreams      map[string]*balancer.Group
	Consumers      *plugin.Consumers
	ConsumerChains map[string]*plugin.Chain
	GlobalChain    *plugin.Chain
	Health         *health.Manager
	Redis          *redis.Client
	Metrics        *metrics.Metrics
	Logger         *slog.Logger
	TrustedProxies []*net.IPNet
	Started        time.Time
	BuildID        uint64

	refs      atomic.Int64
	retired   atomic.Bool
	closeOnce sync.Once
}

// Manager owns the current snapshot.
type Manager struct {
	mu          sync.Mutex
	current     atomic.Pointer[Snapshot]
	metrics     *metrics.Metrics
	logger      *slog.Logger
	builds      atomic.Uint64
	revocations *plugin.RevocationStore
}

// NewManager creates a runtime manager.
func NewManager(m *metrics.Metrics, log *slog.Logger) *Manager {
	if log == nil {
		log = slog.Default()
	}
	return &Manager{metrics: m, logger: log, revocations: plugin.NewRevocationStore(100000)}
}

// Revocations returns the process-wide JWT revocation store.
func (m *Manager) Revocations() *plugin.RevocationStore { return m.revocations }

// Acquire returns the current snapshot with a reference held. The caller must
// call Release when done.
func (m *Manager) Acquire() *Snapshot {
	s := m.current.Load()
	if s != nil {
		s.refs.Add(1)
	}
	return s
}

// Current returns the current snapshot without taking a reference. It is meant
// for quick read-only inspection and admin reporting.
func (m *Manager) Current() *Snapshot { return m.current.Load() }

// Apply builds and swaps a new snapshot. On failure the previous snapshot keeps
// serving traffic.
func (m *Manager) Apply(cfg *config.Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	next, err := m.build(cfg)
	if err != nil {
		if m.metrics != nil {
			m.metrics.ConfigErrors.Inc()
		}
		return err
	}
	if next.Health != nil {
		next.Health.Start(cfg)
	}
	prev := m.current.Swap(next)
	if prev != nil {
		prev.Retire()
	}
	if m.metrics != nil {
		m.metrics.ConfigReloads.Inc()
	}
	m.logger.Info("configuration applied",
		"routes", len(next.Routes),
		"services", len(next.Services),
		"upstreams", len(next.Upstreams),
		"consumers", len(cfg.Consumers),
	)
	return nil
}

// Close retires the current snapshot.
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.current.Swap(nil); s != nil {
		s.Retire()
	}
}

func (m *Manager) build(cfg *config.Config) (*Snapshot, error) {
	cfg.ApplyDefaults()
	start := time.Now()

	snap := &Snapshot{
		Config:         cfg,
		Routes:         map[string]*Route{},
		Services:       map[string]*Service{},
		Upstreams:      map[string]*balancer.Group{},
		ConsumerChains: map[string]*plugin.Chain{},
		Metrics:        m.metrics,
		Logger:         m.logger,
		Started:        start,
		BuildID:        m.builds.Add(1),
	}
	cleanup := func() {
		if snap.Redis != nil {
			_ = snap.Redis.Close()
		}
		for _, svc := range snap.Services {
			if svc.Transport != nil {
				svc.Transport.CloseIdleConnections()
			}
		}
	}

	trusted, err := parseTrustedProxies(cfg.Gateway.TrustedProxies)
	if err != nil {
		cleanup()
		return nil, err
	}
	snap.TrustedProxies = trusted

	consumers, err := plugin.BuildConsumers(cfg)
	if err != nil {
		cleanup()
		return nil, err
	}
	snap.Consumers = consumers

	if cfg.Redis != nil && cfg.Redis.URL != "" {
		client, err := redis.Dial(
			context.Background(),
			cfg.Redis.URL,
			cfg.Redis.Password,
			cfg.Redis.DB,
			cfg.Redis.PoolSize,
			cfg.Redis.Timeout.D(),
		)
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("redis: %w", err)
		}
		snap.Redis = client
	}

	redisPrefix := "olhy-gateway"
	if cfg.Redis != nil && cfg.Redis.Prefix != "" {
		redisPrefix = cfg.Redis.Prefix
	}
	env := &plugin.Env{
		Redis:          snap.Redis,
		RedisPrefix:    redisPrefix,
		Metrics:        m.metrics,
		Logger:         m.logger,
		Consumers:      consumers,
		Config:         cfg,
		TrustedProxies: trusted,
		Revocations:    m.revocations,
	}

	for i := range cfg.Upstreams {
		u := &cfg.Upstreams[i]
		opts := balancer.Options{FailOpen: u.FailOpen, Passive: passiveOf(u.HealthChecks)}
		group, err := balancer.New(u.Name, u.Algorithm, u.HashOn, u.Targets, opts)
		if err != nil {
			cleanup()
			return nil, err
		}
		snap.Upstreams[u.Name] = group
		if m.metrics != nil {
			m.metrics.UpstreamTargets.With(u.Name).Set(int64(len(group.Nodes)))
			m.metrics.HealthyTargets.With(u.Name).Set(int64(group.HealthyCount()))
		}
	}

	for i := range cfg.Services {
		svc := &cfg.Services[i]
		if !config.IsEnabled(svc.Enabled) {
			continue
		}
		compiled, err := buildService(svc, cfg, snap.Upstreams, env)
		if err != nil {
			cleanup()
			return nil, err
		}
		snap.Services[svc.Name] = compiled
	}

	globalNames := map[string]bool{}
	globalItems, err := buildPlugins("global", cfg.Plugins, env)
	if err != nil {
		cleanup()
		return nil, err
	}
	for _, p := range cfg.Plugins {
		if config.IsEnabled(p.Enabled) {
			globalNames[normalize(p.Name)] = true
		}
	}
	if !globalNames["request-id"] {
		id, err := plugin.Build("request-id", map[string]any{"header": cfg.Gateway.RequestIDHeader}, env)
		if err != nil {
			cleanup()
			return nil, err
		}
		globalItems = append(globalItems, id)
	}
	snap.GlobalChain = plugin.NewChain(globalItems)

	for i := range cfg.Routes {
		route := &cfg.Routes[i]
		if !config.IsEnabled(route.Enabled) {
			continue
		}
		svc := snap.Services[route.Service]
		if svc == nil {
			cleanup()
			return nil, fmt.Errorf("route %q references service %q which is disabled or missing", route.Name, route.Service)
		}
		items := make([]plugin.Instance, 0, len(globalItems)+len(svc.Config.Plugins)+len(route.Plugins))
		items = append(items, globalItems...)
		serviceItems, err := buildPlugins("service "+svc.Config.Name, svc.Config.Plugins, env)
		if err != nil {
			cleanup()
			return nil, err
		}
		items = append(items, serviceItems...)
		routeItems, err := buildPlugins("route "+route.Name, route.Plugins, env)
		if err != nil {
			cleanup()
			return nil, err
		}
		items = append(items, routeItems...)
		chain := plugin.NewChain(items)

		private := route.Visibility == "private"
		if private && !hasAuth(chain.Names()) {
			cleanup()
			return nil, fmt.Errorf("route %q is private but has no authentication plugin", route.Name)
		}
		snap.Routes[route.Name] = &Route{
			Config:       *route,
			Service:      svc,
			Chain:        chain,
			StripPath:    route.StripPathEnabled(),
			PreserveHost: route.PreserveHost,
			Private:      private,
		}
	}

	compiledRoutes := make([]router.Route, 0, len(snap.Routes))
	for _, r := range snap.Routes {
		compiledRoutes = append(compiledRoutes, router.Route{
			Name:          r.Config.Name,
			Hosts:         r.Config.Hosts,
			Methods:       r.Config.Methods,
			Paths:         r.Config.Paths,
			Headers:       r.Config.Headers,
			StripPath:     r.StripPath,
			RegexPriority: r.Config.RegexPriority,
			Priority:      r.Config.Priority,
		})
	}
	rt, err := router.New(compiledRoutes)
	if err != nil {
		cleanup()
		return nil, err
	}
	snap.Router = rt

	for i := range cfg.Consumers {
		consumer := &cfg.Consumers[i]
		if len(consumer.Plugins) == 0 {
			continue
		}
		items, err := buildPlugins("consumer "+consumer.Username, consumer.Plugins, env)
		if err != nil {
			cleanup()
			return nil, err
		}
		snap.ConsumerChains[consumer.Username] = plugin.NewChain(items)
	}

	snap.Health = health.NewManager(snap.Upstreams, !verifyUpstreamTLS(cfg), m.logger)
	return snap, nil
}

func buildService(svc *config.Service, cfg *config.Config, upstreams map[string]*balancer.Group, env *plugin.Env) (*Service, error) {
	basePath := svc.Path
	if basePath != "" && !strings.HasPrefix(basePath, "/") {
		basePath = "/" + basePath
	}
	compiled := &Service{
		Config:   svc,
		Upstream: svc.Upstream,
		BasePath: strings.TrimSuffix(basePath, "/"),
		Retries:  svc.Retries,
	}

	group := upstreams[svc.Upstream]
	if svc.Upstream == "" {
		urls, err := svc.TargetURLs()
		if err != nil {
			return nil, err
		}
		targets := make([]config.Target, 0, len(urls))
		for _, u := range urls {
			targets = append(targets, config.Target{URL: u, Weight: 100})
		}
		g, err := balancer.New(svc.Name, "round_robin", "", targets, balancer.Options{})
		if err != nil {
			return nil, err
		}
		group = g
	}
	if group == nil {
		return nil, fmt.Errorf("service %q has no targets", svc.Name)
	}
	compiled.Group = group

	insecure := cfg.Gateway.InsecureUpstreams
	if svc.TLSVerify != nil {
		insecure = !*svc.TLSVerify
	}
	dialer := &net.Dialer{Timeout: svc.ConnectTimeout.D(), KeepAlive: 30 * time.Second}
	compiled.Transport = &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          256,
		MaxIdleConnsPerHost:   64,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
		ResponseHeaderTimeout: svc.ReadTimeout.D(),
		// #nosec G402 -- operator-controlled tls_verify/insecure_upstreams setting.
		TLSClientConfig: &tls.Config{InsecureSkipVerify: insecure, MinVersion: tls.VersionTLS12},
	}
	compiled.Secure = svc.Protocol == "https" || strings.HasPrefix(svc.URL, "https://")

	items, err := buildPlugins("service "+svc.Name, svc.Plugins, env)
	if err != nil {
		compiled.Transport.CloseIdleConnections()
		return nil, err
	}
	compiled.Chain = plugin.NewChain(items)
	return compiled, nil
}

func buildPlugins(scope string, list []config.Plugin, env *plugin.Env) ([]plugin.Instance, error) {
	items := make([]plugin.Instance, 0, len(list))
	for _, p := range list {
		if !config.IsEnabled(p.Enabled) {
			continue
		}
		inst, err := plugin.Build(p.Name, p.Config, env)
		if err != nil {
			return nil, fmt.Errorf("%s: plugin %q: %w", scope, p.Name, err)
		}
		items = append(items, inst)
	}
	return items, nil
}

func hasAuth(names []string) bool {
	for _, name := range names {
		switch name {
		case "key-auth", "basic-auth", "jwt", "hmac-auth", "mtls-auth":
			return true
		}
	}
	return false
}

func normalize(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

func passiveOf(h *config.HealthChecks) *config.PassiveHealth {
	if h == nil {
		return nil
	}
	return h.Passive
}

func verifyUpstreamTLS(cfg *config.Config) bool {
	if cfg.Gateway.InsecureUpstreams {
		return false
	}
	return true
}

func parseTrustedProxies(list []string) ([]*net.IPNet, error) {
	out := make([]*net.IPNet, 0, len(list))
	for _, raw := range list {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if ip := net.ParseIP(raw); ip != nil {
			bits := 128
			if ip.To4() != nil {
				bits = 32
				ip = ip.To4()
			}
			out = append(out, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			continue
		}
		_, network, err := net.ParseCIDR(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy %q: %w", raw, err)
		}
		out = append(out, network)
	}
	return out, nil
}

// Acquire increments the snapshot reference count.
func (s *Snapshot) Acquire() { s.refs.Add(1) }

// Release decrements the reference count and closes the snapshot when it is
// retired and no request is using it.
func (s *Snapshot) Release() {
	if s.refs.Add(-1) <= 0 && s.retired.Load() {
		s.close()
	}
}

// Retire marks the snapshot for shutdown.
func (s *Snapshot) Retire() {
	s.retired.Store(true)
	if s.refs.Load() <= 0 {
		s.close()
	}
}

func (s *Snapshot) close() {
	s.closeOnce.Do(func() {
		if s.Health != nil {
			s.Health.Stop()
		}
		if s.Redis != nil {
			_ = s.Redis.Close()
		}
		for _, svc := range s.Services {
			if svc.Transport != nil {
				svc.Transport.CloseIdleConnections()
			}
		}
	})
}
