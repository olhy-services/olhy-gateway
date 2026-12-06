package proxy_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/config"
	"github.com/olhy-services/olhy-gateway/internal/logging"
	"github.com/olhy-services/olhy-gateway/internal/metrics"
	"github.com/olhy-services/olhy-gateway/internal/proxy"
	"github.com/olhy-services/olhy-gateway/internal/runtime"
	"github.com/olhy-services/olhy-gateway/internal/telemetry"
)

type harness struct {
	proxy    *proxy.Proxy
	upstream *httptest.Server
	hits     atomic.Int64
	lastPath atomic.Value
	lastHdr  atomic.Value
	tel      *telemetry.Store
	manager  *runtime.Manager
}

func newHarness(t *testing.T, build func(cfg *config.Config, upstreamURL string)) *harness {
	t.Helper()
	h := &harness{}
	h.lastPath.Store("")
	h.lastHdr.Store(http.Header{})

	h.upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.hits.Add(1)
		h.lastPath.Store(r.URL.Path)
		h.lastHdr.Store(r.Header.Clone())
		if strings.HasSuffix(r.URL.Path, "/boom") {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":"boom"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		payload := map[string]any{
			"ok":       true,
			"path":     r.URL.Path,
			"query":    r.URL.RawQuery,
			"password": "super-secret",
			"headers":  r.Header,
		}
		_ = json.NewEncoder(w).Encode(payload)
	}))
	t.Cleanup(h.upstream.Close)

	cfg := config.Default()
	cfg.Admin.Token = "admin-token"
	cfg.Telemetry.File = filepath.Join(t.TempDir(), "telemetry.jsonl")
	cfg.Telemetry.Capture4xx = true
	cfg.Upstreams = []config.Upstream{{
		Name:    "test",
		Targets: []config.Target{{URL: h.upstream.URL}},
	}}
	cfg.Services = []config.Service{{
		Name:     "test",
		Upstream: "test",
		Retries:  0,
	}}
	if build != nil {
		build(cfg, h.upstream.URL)
	}
	cfg.ApplyDefaults()

	log := logging.New("error", "text", io.Discard)
	tel, err := telemetry.New(cfg.Telemetry, log)
	if err != nil {
		t.Fatalf("telemetry: %v", err)
	}
	t.Cleanup(func() { _ = tel.Close() })
	h.tel = tel

	manager := runtime.NewManager(metrics.New(), log)
	t.Cleanup(manager.Close)
	if err := manager.Apply(cfg); err != nil {
		t.Fatalf("apply config: %v", err)
	}
	h.manager = manager
	h.proxy = proxy.New(manager, metrics.New(), tel, log, "test")
	return h
}

func (h *harness) do(t *testing.T, method, path string, headers map[string]string, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	req.RemoteAddr = "203.0.113.9:4567"
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.proxy.ServeHTTP(rec, req)
	return rec
}

func route(name, service string, paths []string, visibility string, plugins ...config.Plugin) config.Route {
	return config.Route{
		Name:       name,
		Service:    service,
		Paths:      paths,
		Visibility: visibility,
		Plugins:    plugins,
	}
}

func TestProxyForwardsAndStripsPrefix(t *testing.T) {
	h := newHarness(t, func(cfg *config.Config, _ string) {
		cfg.Routes = []config.Route{route("public", "test", []string{"/public"}, "public")}
	})

	rec := h.do(t, http.MethodGet, "/public/hello?x=1", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := h.lastPath.Load().(string); got != "/hello" {
		t.Fatalf("upstream path = %q, want /hello", got)
	}
	if got := rec.Header().Get("X-Request-Id"); got == "" {
		t.Fatal("missing generated X-Request-Id")
	}
	hdr := h.lastHdr.Load().(http.Header)
	if got := hdr.Get("X-Forwarded-For"); !strings.Contains(got, "203.0.113.9") {
		t.Fatalf("X-Forwarded-For = %q", got)
	}
	if got := hdr.Get("X-Forwarded-Proto"); got != "http" {
		t.Fatalf("X-Forwarded-Proto = %q", got)
	}
}

func TestProxyNotFound(t *testing.T) {
	h := newHarness(t, func(cfg *config.Config, _ string) {
		cfg.Routes = []config.Route{route("public", "test", []string{"/public"}, "public")}
	})
	rec := h.do(t, http.MethodGet, "/missing", nil, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "no route matched") {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

func TestKeyAuth(t *testing.T) {
	h := newHarness(t, func(cfg *config.Config, _ string) {
		cfg.Consumers = []config.Consumer{{Username: "mobile", KeyAuth: []string{"secret-key"}}}
		cfg.Routes = []config.Route{route("private", "test", []string{"/api"}, "private",
			config.Plugin{Name: "key-auth", Config: map[string]any{
				"key_names":        []any{"X-API-Key"},
				"hide_credentials": true,
			}},
		)}
	})

	rec := h.do(t, http.MethodGet, "/api/orders", nil, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing key status = %d, want 401", rec.Code)
	}

	rec = h.do(t, http.MethodGet, "/api/orders", map[string]string{"X-API-Key": "secret-key"}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("valid key status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Consumer-Username"); got != "mobile" {
		t.Fatalf("X-Consumer-Username = %q", got)
	}
	hdr := h.lastHdr.Load().(http.Header)
	if got := hdr.Get("X-API-Key"); got != "" {
		t.Fatalf("credential leaked upstream: %q", got)
	}
}

func TestRateLimit(t *testing.T) {
	h := newHarness(t, func(cfg *config.Config, _ string) {
		cfg.Routes = []config.Route{route("limited", "test", []string{"/limited"}, "public",
			config.Plugin{Name: "rate-limit", Config: map[string]any{
				"limit": 2, "window": "1m", "key": "ip",
			}},
		)}
	})

	for i := 0; i < 2; i++ {
		if rec := h.do(t, http.MethodGet, "/limited", nil, ""); rec.Code != http.StatusOK {
			t.Fatalf("request %d status = %d", i+1, rec.Code)
		}
	}
	rec := h.do(t, http.MethodGet, "/limited", nil, "")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("third status = %d, want 429", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("missing Retry-After")
	}
}

func TestCache(t *testing.T) {
	h := newHarness(t, func(cfg *config.Config, _ string) {
		cfg.Routes = []config.Route{route("cached", "test", []string{"/cached"}, "public",
			config.Plugin{Name: "cache", Config: map[string]any{
				"ttl": "30s", "strategy": "memory",
			}},
		)}
	})

	first := h.do(t, http.MethodGet, "/cached", nil, "")
	if first.Code != http.StatusOK {
		t.Fatalf("first status = %d", first.Code)
	}
	second := h.do(t, http.MethodGet, "/cached", nil, "")
	if second.Code != http.StatusOK {
		t.Fatalf("second status = %d", second.Code)
	}
	if got := second.Header().Get("X-Cache-Status"); got != "hit" {
		t.Fatalf("X-Cache-Status = %q, want hit", got)
	}
	if hits := h.hits.Load(); hits != 1 {
		t.Fatalf("upstream hits = %d, want 1", hits)
	}
}

func TestResponseRedact(t *testing.T) {
	h := newHarness(t, func(cfg *config.Config, _ string) {
		cfg.Routes = []config.Route{route("redacted", "test", []string{"/redacted"}, "public",
			config.Plugin{Name: "response-redact", Config: map[string]any{
				"fields": []any{"password"},
				"mode":   "mask",
			}},
		)}
	})

	rec := h.do(t, http.MethodGet, "/redacted", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "super-secret") {
		t.Fatalf("secret leaked: %s", body)
	}
	if !strings.Contains(body, `"password":"***"`) {
		t.Fatalf("password was not masked: %s", body)
	}
}

func TestHMACAuth(t *testing.T) {
	const (
		keyID  = "billing-v1"
		secret = "hmac-secret"
	)
	h := newHarness(t, func(cfg *config.Config, _ string) {
		cfg.Consumers = []config.Consumer{{
			Username: "billing",
			HMAC:     []config.HMACCred{{KeyID: keyID, Secret: secret}},
		}}
		cfg.Routes = []config.Route{route("signed", "test", []string{"/internal"}, "private",
			config.Plugin{Name: "hmac-auth", Config: map[string]any{
				"mode": "verify", "sign_body": true, "clock_skew": "5m",
			}},
		)}
	})

	body := `{"amount":10}`
	sign := func(sigSecret, signature string) map[string]string {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		sum := sha256.Sum256([]byte(body))
		canonical := strings.Join([]string{http.MethodPost, "/internal", "", ts, hex.EncodeToString(sum[:])}, "\n")
		mac := hmac.New(sha256.New, []byte(sigSecret))
		_, _ = mac.Write([]byte(canonical))
		return map[string]string{
			"X-Gateway-Key-Id":    keyID,
			"X-Gateway-Timestamp": ts,
			"X-Gateway-Signature": signature + hex.EncodeToString(mac.Sum(nil)),
		}
	}

	rec := h.do(t, http.MethodPost, "/internal", sign(secret, "sha256="), body)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid signature status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rec = h.do(t, http.MethodPost, "/internal", sign("wrong", "sha256="), body)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid signature status = %d, want 401", rec.Code)
	}
}

func TestTelemetryCapturesFailures(t *testing.T) {
	h := newHarness(t, func(cfg *config.Config, _ string) {
		cfg.Routes = []config.Route{route("public", "test", []string{"/public"}, "public")}
	})
	rec := h.do(t, http.MethodGet, "/public/boom", nil, "")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", rec.Code)
	}
	entries := h.tel.List(telemetry.Filter{})
	if len(entries) != 1 {
		t.Fatalf("telemetry entries = %d, want 1", len(entries))
	}
	e := entries[0]
	if e.Status != http.StatusInternalServerError || e.Route != "public" || e.Service != "test" {
		t.Fatalf("entry = %+v", e)
	}
	if e.RequestID == "" {
		t.Fatal("entry missing request id")
	}
}

func TestRequestIDPropagation(t *testing.T) {
	h := newHarness(t, func(cfg *config.Config, _ string) {
		cfg.Routes = []config.Route{route("public", "test", []string{"/public"}, "public")}
	})
	rec := h.do(t, http.MethodGet, "/public", map[string]string{"X-Request-Id": "incoming-id"}, "")
	if got := rec.Header().Get("X-Request-Id"); got != "incoming-id" {
		t.Fatalf("X-Request-Id = %q", got)
	}
	hdr := h.lastHdr.Load().(http.Header)
	if got := hdr.Get("X-Request-Id"); got != "incoming-id" {
		t.Fatalf("upstream X-Request-Id = %q", got)
	}
}
