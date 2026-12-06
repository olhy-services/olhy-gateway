package router

import (
	"net/http"
	"testing"
)

func mustRouter(t *testing.T, routes ...Route) *Router {
	t.Helper()
	r, err := New(routes)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return r
}

func TestPrefixAndStrip(t *testing.T) {
	r := mustRouter(t, Route{Name: "api", Paths: []string{"/api"}, StripPath: true})
	m, ok := r.Match(Request{Method: "GET", Host: "x", Path: "/api/users/1"})
	if !ok {
		t.Fatal("expected match")
	}
	if m.Route != "api" || m.Path != "/users/1" {
		t.Fatalf("got %+v", m)
	}
}

func TestPrefixBoundary(t *testing.T) {
	r := mustRouter(t, Route{Name: "api", Paths: []string{"/api"}, StripPath: true})
	if _, ok := r.Match(Request{Method: "GET", Path: "/apix"}); ok {
		t.Fatal("should not match /apix")
	}
}

func TestExactBeatsPrefix(t *testing.T) {
	r := mustRouter(t,
		Route{Name: "prefix", Paths: []string{"/api"}, StripPath: true},
		Route{Name: "exact", Paths: []string{"=/api/health"}, StripPath: true},
	)
	m, _ := r.Match(Request{Method: "GET", Path: "/api/health"})
	if m.Route != "exact" {
		t.Fatalf("expected exact, got %q", m.Route)
	}
	if m.Path != "/" {
		t.Fatalf("expected stripped root, got %q", m.Path)
	}
}

func TestLongestPrefix(t *testing.T) {
	r := mustRouter(t,
		Route{Name: "short", Paths: []string{"/v1"}, StripPath: true},
		Route{Name: "long", Paths: []string{"/v1/orders"}, StripPath: true},
	)
	m, _ := r.Match(Request{Method: "GET", Path: "/v1/orders/42"})
	if m.Route != "long" {
		t.Fatalf("expected long, got %q", m.Route)
	}
	if m.Path != "/42" {
		t.Fatalf("expected /42, got %q", m.Path)
	}
}

func TestRootPrefixDoesNotStripLeadingSlash(t *testing.T) {
	r := mustRouter(t, Route{Name: "root", Paths: []string{"/"}, StripPath: true})
	m, ok := r.Match(Request{Method: "GET", Path: "/anything"})
	if !ok || m.Path != "/anything" {
		t.Fatalf("got %+v ok=%v", m, ok)
	}
}

func TestRegexMatchAndStrip(t *testing.T) {
	r := mustRouter(t, Route{Name: "re", Paths: []string{`~/service/[0-9]+`}, StripPath: true, RegexPriority: 10})
	m, ok := r.Match(Request{Method: "GET", Path: "/service/42/items"})
	if !ok {
		t.Fatal("expected match")
	}
	if m.Path != "/items" {
		t.Fatalf("got %q", m.Path)
	}
}

func TestHostWildcard(t *testing.T) {
	r := mustRouter(t, Route{Name: "wild", Hosts: []string{"*.example.com"}, Paths: []string{"/"}})
	if _, ok := r.Match(Request{Method: "GET", Host: "api.example.com", Path: "/x"}); !ok {
		t.Fatal("expected subdomain match")
	}
	if _, ok := r.Match(Request{Method: "GET", Host: "a.b.example.com", Path: "/x"}); !ok {
		t.Fatal("expected nested subdomain match")
	}
	if _, ok := r.Match(Request{Method: "GET", Host: "example.com", Path: "/x"}); ok {
		t.Fatal("apex should not match wildcard")
	}
}

func TestMethodMismatch(t *testing.T) {
	r := mustRouter(t, Route{Name: "post", Methods: []string{"POST"}, Paths: []string{"/x"}})
	if _, ok := r.Match(Request{Method: "GET", Path: "/x"}); ok {
		t.Fatal("GET should not match POST route")
	}
	if _, ok := r.Match(Request{Method: "POST", Path: "/x"}); !ok {
		t.Fatal("POST should match")
	}
}

func TestHeaderMatching(t *testing.T) {
	r := mustRouter(t, Route{
		Name:    "hdr",
		Paths:   []string{"/x"},
		Headers: map[string][]string{"X-Tenant": {"acme"}, "X-Version": {"~v[0-9]+"}},
	})
	h := http.Header{"X-Tenant": {"acme"}, "X-Version": {"v2"}}
	if _, ok := r.Match(Request{Method: "GET", Path: "/x", Header: h}); !ok {
		t.Fatal("expected header match")
	}
	h.Set("X-Version", "beta")
	if _, ok := r.Match(Request{Method: "GET", Path: "/x", Header: h}); ok {
		t.Fatal("should not match wrong version")
	}
}

func TestHeaderRouteBeatsGeneric(t *testing.T) {
	r := mustRouter(t,
		Route{Name: "generic", Paths: []string{"/x"}},
		Route{Name: "tenant", Paths: []string{"/x"}, Headers: map[string][]string{"X-Tenant": {"acme"}}},
	)
	h := http.Header{"X-Tenant": {"acme"}}
	m, _ := r.Match(Request{Method: "GET", Path: "/x", Header: h})
	if m.Route != "tenant" {
		t.Fatalf("expected tenant route, got %q", m.Route)
	}
}

func TestNoMatch(t *testing.T) {
	r := mustRouter(t, Route{Name: "api", Paths: []string{"/api"}})
	if _, ok := r.Match(Request{Method: "GET", Path: "/other"}); ok {
		t.Fatal("expected no match")
	}
}

func TestPriorityOverride(t *testing.T) {
	r := mustRouter(t,
		Route{Name: "low", Paths: []string{"/x"}, Priority: 0},
		Route{Name: "high", Paths: []string{"/x"}, Priority: 10},
	)
	if m, _ := r.Match(Request{Method: "GET", Path: "/x"}); m.Route != "high" {
		t.Fatalf("expected high priority route, got %q", m.Route)
	}
}

func TestInvalidRegex(t *testing.T) {
	if _, err := New([]Route{{Name: "bad", Paths: []string{"~("}}}); err == nil {
		t.Fatal("expected error")
	}
}
