// Package health runs active health checks against upstream targets.
package health

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/balancer"
	"github.com/olhy-services/olhy-gateway/internal/config"
)

// State is the last check result for a target.
type State struct {
	URL          string    `json:"url"`
	Upstream     string    `json:"upstream"`
	Healthy      bool      `json:"healthy"`
	LastCheck    time.Time `json:"last_check"`
	LastError    string    `json:"last_error,omitempty"`
	LatencyMS    int64     `json:"latency_ms"`
	CheckCount   int64     `json:"check_count"`
	FailureCount int64     `json:"failure_count"`
}

// Manager owns the lifecycle of every active checker.
type Manager struct {
	log    *slog.Logger
	groups map[string]*balancer.Group
	client *http.Client

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	mu     sync.RWMutex
	states map[string]map[string]*State // upstream -> target -> state
}

// NewManager creates a manager. groups is keyed by upstream name.
func NewManager(groups map[string]*balancer.Group, insecureTLS bool, log *slog.Logger) *Manager {
	transport := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DialContext:         (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns:        64,
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     90 * time.Second,
		// #nosec G402 -- mirrors the operator-controlled upstream TLS setting.
		TLSClientConfig: &tls.Config{InsecureSkipVerify: insecureTLS, MinVersion: tls.VersionTLS12},
	}
	if log == nil {
		log = slog.Default()
	}
	return &Manager{
		log:    log,
		groups: groups,
		client: &http.Client{Transport: transport},
		states: map[string]map[string]*State{},
	}
}

// Start launches every configured check. It is safe to call once.
func (m *Manager) Start(cfg *config.Config) {
	m.ctx, m.cancel = context.WithCancel(context.Background())
	for _, u := range cfg.Upstreams {
		if u.HealthChecks == nil || u.HealthChecks.Active == nil {
			continue
		}
		group := m.groups[u.Name]
		if group == nil {
			continue
		}
		active := u.HealthChecks.Active
		for _, target := range u.Targets {
			m.ensureState(u.Name, target.URL)
			m.wg.Add(1)
			go func(upstream string, tgt config.Target, a *config.ActiveHealth) {
				defer m.wg.Done()
				m.run(upstream, group, tgt.URL, a)
			}(u.Name, target, active)
		}
	}
}

// Stop cancels all checkers and waits for them.
func (m *Manager) Stop() {
	if m.cancel != nil {
		m.cancel()
	}
	m.wg.Wait()
}

// Snapshot returns the last state of all checked targets.
func (m *Manager) Snapshot() map[string][]State {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string][]State, len(m.states))
	for upstream, targets := range m.states {
		list := make([]State, 0, len(targets))
		for _, s := range targets {
			list = append(list, *s)
		}
		out[upstream] = list
	}
	return out
}

func (m *Manager) run(upstream string, group *balancer.Group, raw string, a *config.ActiveHealth) {
	interval := a.Interval.D()
	if interval <= 0 {
		interval = 10 * time.Second
	}
	timeout := a.Timeout.D()
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	healthyThreshold := a.HealthyThreshold
	if healthyThreshold <= 0 {
		healthyThreshold = 2
	}
	unhealthyThreshold := a.UnhealthyThreshold
	if unhealthyThreshold <= 0 {
		unhealthyThreshold = 3
	}
	checkURL, err := probeURL(raw, a.Path)
	if err != nil {
		m.log.Error("health check url invalid", "upstream", upstream, "target", raw, "error", err)
		return
	}

	healthy := true
	successes, failures := 0, 0
	check := func() {
		start := time.Now()
		checkErr := m.probe(checkURL, timeout, a.StatusCodes)
		latency := time.Since(start)

		if checkErr != nil {
			failures++
			successes = 0
		} else {
			successes++
			failures = 0
		}

		next := healthy
		if checkErr != nil && failures >= unhealthyThreshold {
			next = false
		}
		if checkErr == nil && successes >= healthyThreshold {
			next = true
		}
		if next != healthy {
			healthy = next
			group.SetHealthy(raw, healthy)
			if healthy {
				m.log.Info("target marked healthy", "upstream", upstream, "target", raw)
			} else {
				m.log.Warn("target marked unhealthy", "upstream", upstream, "target", raw, "error", checkErr)
			}
		}

		m.mu.Lock()
		st := m.states[upstream][raw]
		if st == nil {
			st = &State{URL: raw, Upstream: upstream}
			m.states[upstream][raw] = st
		}
		st.Healthy = healthy
		st.LastCheck = time.Now()
		st.LatencyMS = latency.Milliseconds()
		st.CheckCount++
		if checkErr != nil {
			st.LastError = checkErr.Error()
			st.FailureCount++
		} else {
			st.LastError = ""
		}
		m.mu.Unlock()
	}

	check()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-ticker.C:
			check()
		}
	}
}

func (m *Manager) probe(checkURL string, timeout time.Duration, allowed []int) error {
	ctx, cancel := context.WithTimeout(m.ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, checkURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "olhy-gateway-healthcheck")
	resp, err := m.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if !statusAllowed(resp.StatusCode, allowed) {
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	return nil
}

func (m *Manager) ensureState(upstream, target string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.states[upstream] == nil {
		m.states[upstream] = map[string]*State{}
	}
	if m.states[upstream][target] == nil {
		m.states[upstream][target] = &State{URL: target, Upstream: upstream, Healthy: true}
	}
}

func probeURL(base, path string) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	if path == "" {
		path = "/"
	}
	u.Path = joinPath(u.Path, path)
	u.RawQuery = ""
	return u.String(), nil
}

func joinPath(base, p string) string {
	if base == "" || base == "/" {
		return p
	}
	return strings.TrimSuffix(base, "/") + "/" + strings.TrimPrefix(p, "/")
}

func statusAllowed(code int, list []int) bool {
	if len(list) == 0 {
		return code >= 200 && code < 300
	}
	for _, c := range list {
		if c == code {
			return true
		}
	}
	return false
}
