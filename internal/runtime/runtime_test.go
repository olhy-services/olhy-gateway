package runtime_test

import (
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/olhy-services/olhy-gateway/internal/config"
	"github.com/olhy-services/olhy-gateway/internal/metrics"
	"github.com/olhy-services/olhy-gateway/internal/runtime"
)

func baseConfig() *config.Config {
	cfg := config.Default()
	cfg.Admin.Token = "test-admin-token"
	cfg.Upstreams = []config.Upstream{{
		Name:    "api",
		Targets: []config.Target{{URL: "http://127.0.0.1:9000"}},
	}}
	cfg.Services = []config.Service{{Name: "api", Upstream: "api"}}
	cfg.Routes = []config.Route{{Name: "api", Service: "api", Paths: []string{"/api"}}}
	return cfg
}

func newManager(t *testing.T) *runtime.Manager {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := runtime.NewManager(metrics.New(), log)
	t.Cleanup(m.Close)
	return m
}

func TestApplyBuildsSnapshot(t *testing.T) {
	m := newManager(t)
	cfg := baseConfig()
	if err := m.Apply(cfg); err != nil {
		t.Fatalf("apply: %v", err)
	}
	snap := m.Current()
	if snap == nil {
		t.Fatal("snapshot is nil")
	}
	if len(snap.Routes) != 1 || len(snap.Services) != 1 || len(snap.Upstreams) != 1 {
		t.Fatalf("counts = %d/%d/%d", len(snap.Routes), len(snap.Services), len(snap.Upstreams))
	}
	if snap.GlobalChain == nil || !contains(snap.GlobalChain.Names(), "request-id") {
		t.Fatalf("global chain = %v", snap.GlobalChain.Names())
	}
	if snap.Routes["api"].StripPath != true {
		t.Fatal("strip_path should default to true")
	}
}

func TestPrivateRouteRequiresAuth(t *testing.T) {
	m := newManager(t)
	cfg := baseConfig()
	cfg.Routes[0].Visibility = "private"
	err := m.Apply(cfg)
	if err == nil {
		t.Fatal("expected an error for a private route without auth")
	}
	if !strings.Contains(err.Error(), "no authentication plugin") {
		t.Fatalf("error = %v", err)
	}
	if m.Current() != nil {
		t.Fatal("failed apply must not swap the snapshot")
	}
}

func TestPrivateRouteWithKeyAuth(t *testing.T) {
	m := newManager(t)
	cfg := baseConfig()
	cfg.Consumers = []config.Consumer{{Username: "app", KeyAuth: []string{"k"}}}
	cfg.Routes[0].Visibility = "private"
	cfg.Routes[0].Plugins = []config.Plugin{{Name: "key-auth"}}
	if err := m.Apply(cfg); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !m.Current().Routes["api"].Private {
		t.Fatal("route should be private")
	}
}

func TestInvalidTrustedProxy(t *testing.T) {
	m := newManager(t)
	cfg := baseConfig()
	cfg.Gateway.TrustedProxies = []string{"not-a-cidr"}
	if err := m.Apply(cfg); err == nil {
		t.Fatal("expected an error for an invalid trusted proxy")
	}
}

func TestHotSwapKeepsPreviousSnapshotUsable(t *testing.T) {
	m := newManager(t)
	first := baseConfig()
	if err := m.Apply(first); err != nil {
		t.Fatal(err)
	}
	old := m.Acquire()
	if old == nil {
		t.Fatal("could not acquire first snapshot")
	}
	defer old.Release()

	second := baseConfig()
	second.Routes = append(second.Routes, config.Route{Name: "extra", Service: "api", Paths: []string{"/extra"}})
	if err := m.Apply(second); err != nil {
		t.Fatal(err)
	}
	if len(old.Routes) != 1 {
		t.Fatalf("old snapshot changed: %d routes", len(old.Routes))
	}
	if len(m.Current().Routes) != 2 {
		t.Fatalf("new snapshot routes = %d", len(m.Current().Routes))
	}
	if m.Current().BuildID <= old.BuildID {
		t.Fatalf("build id did not advance: %d -> %d", old.BuildID, m.Current().BuildID)
	}
}

func TestConsumerChains(t *testing.T) {
	m := newManager(t)
	cfg := baseConfig()
	cfg.Consumers = []config.Consumer{{
		Username: "app",
		Plugins: []config.Plugin{{
			Name:   "rate-limit",
			Config: map[string]any{"limit": 1, "window": "1m", "key": "consumer"},
		}},
	}}
	if err := m.Apply(cfg); err != nil {
		t.Fatal(err)
	}
	chain := m.Current().ConsumerChains["app"]
	if chain == nil || chain.Len() != 1 {
		t.Fatalf("consumer chain = %v", chain)
	}
}

func TestServiceWithDirectURL(t *testing.T) {
	m := newManager(t)
	cfg := baseConfig()
	cfg.Upstreams = nil
	cfg.Services = []config.Service{{Name: "direct", URL: "http://127.0.0.1:9100"}}
	cfg.Routes = []config.Route{{Name: "direct", Service: "direct", Paths: []string{"/direct"}}}
	if err := m.Apply(cfg); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if m.Current().Services["direct"].Group == nil {
		t.Fatal("direct service has no target group")
	}
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}
