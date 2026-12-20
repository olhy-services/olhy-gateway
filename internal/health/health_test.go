package health

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/balancer"
	"github.com/olhy-services/olhy-gateway/internal/config"
)

func TestActiveHealthCheckMarksUnhealthy(t *testing.T) {
	var status atomic.Int32
	status.Store(http.StatusOK)
	var pathHit atomic.Value
	pathHit.Store("")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pathHit.Store(r.URL.Path)
		w.WriteHeader(int(status.Load()))
	}))
	defer upstream.Close()

	group, err := balancer.New("u", "round_robin", "", []config.Target{{URL: upstream.URL}}, balancer.Options{})
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Upstreams = []config.Upstream{{
		Name:    "u",
		Targets: []config.Target{{URL: upstream.URL}},
		HealthChecks: &config.HealthChecks{Active: &config.ActiveHealth{
			Path:               "/healthz",
			Interval:           config.Duration(15 * time.Millisecond),
			Timeout:            config.Duration(200 * time.Millisecond),
			HealthyThreshold:   1,
			UnhealthyThreshold: 1,
		}},
	}}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mgr := NewManager(map[string]*balancer.Group{"u": group}, false, log)
	mgr.Start(cfg)
	defer mgr.Stop()

	waitFor := func(healthy bool) bool {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			states := mgr.Snapshot()["u"]
			if len(states) == 1 && states[0].Healthy == healthy && states[0].CheckCount > 0 {
				return true
			}
			time.Sleep(10 * time.Millisecond)
		}
		return false
	}
	if !waitFor(true) {
		t.Fatal("target was not marked healthy")
	}
	if got := pathHit.Load().(string); got != "/healthz" {
		t.Fatalf("probe path = %q", got)
	}
	status.Store(http.StatusInternalServerError)
	if !waitFor(false) {
		t.Fatal("target was not marked unhealthy")
	}
	if group.HealthyCount() != 0 {
		t.Fatalf("healthy count = %d, want 0", group.HealthyCount())
	}
	status.Store(http.StatusOK)
	if !waitFor(true) {
		t.Fatal("target did not recover")
	}
}

func TestProbeURLAndStatusAllowed(t *testing.T) {
	u, err := probeURL("http://example.test/base", "/health")
	if err != nil || u != "http://example.test/base/health" {
		t.Fatalf("probeURL = %q, %v", u, err)
	}
	if !statusAllowed(204, nil) || statusAllowed(404, nil) {
		t.Fatal("default statusAllows should accept only 2xx")
	}
	if !statusAllowed(503, []int{200, 503}) || statusAllowed(500, []int{200, 503}) {
		t.Fatal("explicit statusAllows failed")
	}
}
