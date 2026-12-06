package balancer

import (
	"net/http"
	"testing"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/config"
)

func targets(urls ...string) []config.Target {
	out := make([]config.Target, len(urls))
	for i, u := range urls {
		out[i] = config.Target{URL: u, Weight: 100}
	}
	return out
}

func TestRoundRobin(t *testing.T) {
	g, err := New("u", "round_robin", "", targets("http://a:1", "http://b:2", "http://c:3"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for i := 0; i < 30; i++ {
		n := g.Pick(Request{ClientIP: "1.2.3.4"})
		counts[n.Raw]++
	}
	for _, u := range []string{"http://a:1", "http://b:2", "http://c:3"} {
		if counts[u] != 10 {
			t.Fatalf("expected 10 picks for %s, got %d (%v)", u, counts[u], counts)
		}
	}
}

func TestWeighted(t *testing.T) {
	g, err := New("u", "weighted_round_robin", "", []config.Target{
		{URL: "http://a", Weight: 3},
		{URL: "http://b", Weight: 1},
	}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for i := 0; i < 40; i++ {
		counts[g.Pick(Request{}).Raw]++
	}
	if counts["http://a"] != 30 || counts["http://b"] != 10 {
		t.Fatalf("unexpected distribution: %v", counts)
	}
}

func TestLeastConnections(t *testing.T) {
	g, _ := New("u", "least_connections", "", targets("http://a", "http://b"), Options{})
	a := g.Nodes[0]
	a.Acquire()
	a.Acquire()
	n := g.Pick(Request{})
	if n != g.Nodes[1] {
		t.Fatalf("expected least loaded node b, got %s", n.Raw)
	}
}

func TestConsistentHashStable(t *testing.T) {
	g, _ := New("u", "consistent_hash", "header:X-User", targets("http://a", "http://b", "http://c"), Options{})
	h := http.Header{"X-User": {"42"}}
	first := g.Pick(Request{Header: h})
	for i := 0; i < 50; i++ {
		if got := g.Pick(Request{Header: h}); got != first {
			t.Fatalf("hash not stable: %s vs %s", got.Raw, first.Raw)
		}
	}
}

func TestPassiveEjection(t *testing.T) {
	g, _ := New("u", "round_robin", "", targets("http://a", "http://b"), Options{
		Passive: &config.PassiveHealth{UnhealthyThreshold: 2, Timeout: config.Duration(time.Minute)},
	})
	a := g.Nodes[0]
	g.Report(a, true, 500)
	if !a.healthy.Load() {
		t.Fatal("should still be healthy after one failure")
	}
	g.Report(a, true, 500)
	if a.eligible(time.Now()) {
		t.Fatal("node should be ejected")
	}
	for i := 0; i < 10; i++ {
		if n := g.Pick(Request{}); n == a {
			t.Fatal("ejected node selected")
		}
	}
}

func TestFailOpen(t *testing.T) {
	g, _ := New("u", "round_robin", "", targets("http://a"), Options{})
	g.Nodes[0].healthy.Store(false)
	if n := g.Pick(Request{}); n != nil {
		t.Fatal("expected nil with all nodes unhealthy")
	}
	g.FailOpen = true
	if n := g.Pick(Request{}); n == nil {
		t.Fatal("fail_open should still return a node")
	}
}

func TestActiveHealthOverride(t *testing.T) {
	g, _ := New("u", "round_robin", "", targets("http://a", "http://b"), Options{})
	g.SetHealthy("http://a", false)
	if g.HealthyCount() != 1 {
		t.Fatalf("expected 1 healthy, got %d", g.HealthyCount())
	}
	for i := 0; i < 10; i++ {
		if n := g.Pick(Request{}); n.Raw != "http://b" {
			t.Fatalf("expected b, got %s", n.Raw)
		}
	}
	g.SetHealthy("http://a", true)
	if g.HealthyCount() != 2 {
		t.Fatalf("expected 2 healthy, got %d", g.HealthyCount())
	}
}
