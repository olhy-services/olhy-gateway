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
	nonceSeq := 0
	sign := func(sigSecret, signature string) map[string]string {
		nonceSeq++
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		nonce := "nonce-" + strconv.Itoa(nonceSeq)
		sum := sha256.Sum256([]byte(body))
		canonical := strings.Join([]string{http.MethodPost, "/internal", "", ts, nonce, hex.EncodeToString(sum[:])}, "\n")
		mac := hmac.New(sha256.New, []byte(sigSecret))
		_, _ = mac.Write([]byte(canonical))
		return map[string]string{
			"X-Gateway-Key-Id":    keyID,
			"X-Gateway-Timestamp": ts,
			"X-Gateway-Nonce":     nonce,
			"X-Gateway-Signature": signature + hex.EncodeToString(mac.Sum(nil)),
		}
	}

	validHeaders := sign(secret, "sha256=")
	rec := h.do(t, http.MethodPost, "/internal", validHeaders, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid signature status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Consumer-Username"); got != "billing" {
		t.Fatalf("valid signature X-Consumer-Username = %q, want billing", got)
	}
	replay := h.do(t, http.MethodPost, "/internal", validHeaders, body)
	if replay.Code != http.StatusUnauthorized {
		t.Fatalf("replayed signature status = %d, want 401", replay.Code)
	}
	rec = h.do(t, http.MethodPost, "/internal", sign("wrong", "sha256="), body)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid signature status = %d, want 401", rec.Code)
	}
	if got := rec.Header().Get("X-Consumer-Username"); got != "" {
		t.Fatalf("invalid signature leaked consumer identity: %q", got)
	}
}

func TestHMACAuthInvalidDoesNotRunConsumerChain(t *testing.T) {
	const (
		keyID  = "billing-v1"
		secret = "hmac-secret"
	)
	h := newHarness(t, func(cfg *config.Config, _ string) {
		cfg.Consumers = []config.Consumer{{
			Username: "billing",
			HMAC:     []config.HMACCred{{KeyID: keyID, Secret: secret}},
			Plugins: []config.Plugin{{Name: "ip-acl", Config: map[string]any{
				"allow": []any{"10.0.0.0/8"},
			}}},
		}}
		cfg.Routes = []config.Route{route("signed", "test", []string{"/internal"}, "private",
			config.Plugin{Name: "hmac-auth", Config: map[string]any{"mode": "verify"}},
		)}
	})
	body := `{"amount":10}`
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := "bad-nonce"
	sum := sha256.Sum256([]byte(body))
	canonical := strings.Join([]string{http.MethodPost, "/internal", "", ts, nonce, hex.EncodeToString(sum[:])}, "\n")
	mac := hmac.New(sha256.New, []byte("wrong-secret"))
	_, _ = mac.Write([]byte(canonical))
	headers := map[string]string{
		"X-Gateway-Key-Id":    keyID,
		"X-Gateway-Timestamp": ts,
		"X-Gateway-Nonce":     nonce,
		"X-Gateway-Signature": "sha256=" + hex.EncodeToString(mac.Sum(nil)),
	}
	rec := h.do(t, http.MethodPost, "/internal", headers, body)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid signature status = %d, want 401 (consumer chain must not run)", rec.Code)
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

func TestTraceparentPropagation(t *testing.T) {
	h := newHarness(t, func(cfg *config.Config, _ string) {
		cfg.Routes = []config.Route{route("public", "test", []string{"/public"}, "public")}
	})
	traceID := "4bf92f3577b34da6a3ce929d0e0e4736"
	rec := h.do(t, http.MethodGet, "/public", map[string]string{
		"Traceparent": "00-" + traceID + "-00f067aa0ba902b7-01",
	}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := rec.Header().Get("X-Trace-Id"); got != traceID {
		t.Fatalf("X-Trace-Id = %q, want %q", got, traceID)
	}
	hdr := h.lastHdr.Load().(http.Header)
	tp := hdr.Get("Traceparent")
	if !strings.HasPrefix(tp, "00-"+traceID+"-") || !strings.HasSuffix(tp, "-01") {
		t.Fatalf("upstream Traceparent = %q", tp)
	}
	if strings.Contains(tp, "-00f067aa0ba902b7-") {
		t.Fatalf("parent span id was not replaced: %q", tp)
	}
}

func TestRequestIDRejectsUnsafeIncomingValue(t *testing.T) {
	h := newHarness(t, func(cfg *config.Config, _ string) {
		cfg.Routes = []config.Route{route("public", "test", []string{"/public"}, "public")}
	})
	unsafe := strings.Repeat("x", 200) + " injected value"
	rec := h.do(t, http.MethodGet, "/public", map[string]string{"X-Request-Id": unsafe}, "")
	got := rec.Header().Get("X-Request-Id")
	if got == "" || got == unsafe || strings.ContainsAny(got, " \t\r\n") {
		t.Fatalf("X-Request-Id = %q, want a safe generated id", got)
	}
	hdr := h.lastHdr.Load().(http.Header)
	if hdr.Get("X-Request-Id") != got {
		t.Fatalf("upstream X-Request-Id = %q, want %q", hdr.Get("X-Request-Id"), got)
	}
}

func TestProxyIgnoresSpoofedForwardedHeaders(t *testing.T) {
	h := newHarness(t, func(cfg *config.Config, _ string) {
		cfg.Routes = []config.Route{route("public", "test", []string{"/public"}, "public")}
	})
	rec := h.do(t, http.MethodGet, "/public", map[string]string{
		"X-Forwarded-For": "198.51.100.99, 10.0.0.1",
		"X-Real-IP":       "198.51.100.99",
		"Forwarded":       "for=198.51.100.99",
	}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	hdr := h.lastHdr.Load().(http.Header)
	if got := hdr.Get("X-Forwarded-For"); got != "203.0.113.9" {
		t.Fatalf("X-Forwarded-For = %q, want resolved client IP only", got)
	}
	if got := hdr.Get("X-Real-IP"); got != "203.0.113.9" {
		t.Fatalf("X-Real-IP = %q, want resolved client IP", got)
	}
	if got := hdr.Get("Forwarded"); got != "" {
		t.Fatalf("client Forwarded header was forwarded: %q", got)
	}
}

func TestProxyResolvesClientIPBehindTrustedProxy(t *testing.T) {
	h := newHarness(t, func(cfg *config.Config, _ string) {
		cfg.Gateway.TrustedProxies = []string{"203.0.113.0/24"}
		cfg.Routes = []config.Route{route("public", "test", []string{"/public"}, "public")}
	})
	rec := h.do(t, http.MethodGet, "/public", map[string]string{
		"X-Forwarded-For": "198.51.100.99",
	}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	hdr := h.lastHdr.Load().(http.Header)
	if got := hdr.Get("X-Forwarded-For"); got != "198.51.100.99" {
		t.Fatalf("X-Forwarded-For = %q, want resolved client from trusted proxy", got)
	}
}

func TestCacheIsolatesCredentials(t *testing.T) {
	h := newHarness(t, func(cfg *config.Config, _ string) {
		cfg.Routes = []config.Route{route("cached", "test", []string{"/cached"}, "public",
			config.Plugin{Name: "cache", Config: map[string]any{
				"ttl": "30s", "strategy": "memory", "cache_authorized": true,
			}},
		)}
	})
	first := h.do(t, http.MethodGet, "/cached", map[string]string{"Authorization": "Bearer user-a"}, "")
	if first.Code != http.StatusOK {
		t.Fatalf("first status = %d", first.Code)
	}
	second := h.do(t, http.MethodGet, "/cached", map[string]string{"Authorization": "Bearer user-b"}, "")
	if second.Code != http.StatusOK {
		t.Fatalf("second status = %d", second.Code)
	}
	if hits := h.hits.Load(); hits != 2 {
		t.Fatalf("different credentials shared a cache entry: hits = %d, want 2", hits)
	}
	third := h.do(t, http.MethodGet, "/cached", map[string]string{"Authorization": "Bearer user-a"}, "")
	if third.Header().Get("X-Cache-Status") != "hit" {
		t.Fatalf("same credential should hit cache, got %q", third.Header().Get("X-Cache-Status"))
	}
	if hits := h.hits.Load(); hits != 2 {
		t.Fatalf("hits = %d, want 2", hits)
	}
}

func TestTelemetryRedactsCredentials(t *testing.T) {
	h := newHarness(t, func(cfg *config.Config, _ string) {
		cfg.Routes = []config.Route{route("public", "test", []string{"/public"}, "public")}
	})
	rec := h.do(t, http.MethodGet, "/public/boom?token=topsecret&x_custom_secret=leaked&normal=ok", map[string]string{
		"Authorization":       "Bearer super-secret",
		"X-Gateway-Signature": "sha256=deadbeef",
		"X-Custom-Key":        "custom-secret",
	}, "")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", rec.Code)
	}
	entries := h.tel.List(telemetry.Filter{})
	if len(entries) != 1 {
		t.Fatalf("telemetry entries = %d, want 1", len(entries))
	}
	e := entries[0]
	for _, secret := range []string{"topsecret", "leaked", "super-secret", "deadbeef", "custom-secret"} {
		if strings.Contains(e.Path, secret) {
			t.Fatalf("path leaked secret %q: %s", secret, e.Path)
		}
		for name, value := range e.Headers {
			if strings.Contains(value, secret) {
				t.Fatalf("header %s leaked secret %q: %s", name, secret, value)
			}
		}
	}
	if !strings.Contains(e.Path, "normal=ok") {
		t.Fatalf("non-sensitive query parameter was lost: %s", e.Path)
	}
	for _, header := range []string{"Authorization", "X-Gateway-Signature", "X-Custom-Key"} {
		if got := e.Headers[header]; got != "[redacted]" {
			t.Fatalf("header %s = %q, want [redacted]", header, got)
		}
	}
}

func TestMTLSTrustHeaderRequiresTrustedProxy(t *testing.T) {
	routeWithMTLS := func(cfg *config.Config) {
		cfg.Routes = []config.Route{route("mtls", "test", []string{"/mtls"}, "private",
			config.Plugin{Name: "mtls-auth", Config: map[string]any{
				"trust_forwarded_header": true,
			}},
		)}
	}

	untrusted := newHarness(t, func(cfg *config.Config, _ string) { routeWithMTLS(cfg) })
	rec := untrusted.do(t, http.MethodGet, "/mtls", map[string]string{"X-Client-Cert-CN": "service-a"}, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("untrusted forwarded CN status = %d, want 401", rec.Code)
	}

	trusted := newHarness(t, func(cfg *config.Config, _ string) {
		cfg.Gateway.TrustedProxies = []string{"203.0.113.0/24"}
		routeWithMTLS(cfg)
	})
	rec = trusted.do(t, http.MethodGet, "/mtls", map[string]string{"X-Client-Cert-CN": "service-a"}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("trusted proxy forwarded CN status = %d, body = %s", rec.Code, rec.Body.String())
	}
}
