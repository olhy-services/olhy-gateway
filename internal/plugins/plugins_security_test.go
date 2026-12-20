package plugins

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/plugin"
)

func buildPlugin(t *testing.T, name string, raw map[string]any) plugin.Instance {
	t.Helper()
	inst, err := plugin.Build(name, raw, &plugin.Env{})
	if err != nil {
		t.Fatalf("build %s: %v", name, err)
	}
	return inst
}

func newPluginContext(method, target, body string, headers map[string]string) (*plugin.Context, *httptest.ResponseRecorder) {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	ctx := plugin.NewContext(rec, req, "route", "svc", "upstream", "target", "203.0.113.9")
	return ctx, rec
}

func TestRequestValidationPlugin(t *testing.T) {
	inst := buildPlugin(t, "request-validation", map[string]any{
		"max_body": 512,
		"schema": map[string]any{
			"type":                 "object",
			"required":             []any{"amount"},
			"additionalProperties": false,
			"properties": map[string]any{
				"amount":   map[string]any{"type": "number", "minimum": 0},
				"currency": map[string]any{"type": "string", "enum": []any{"BRL", "USD"}, "maxLength": 3},
			},
		},
	})
	rv := inst.(*requestValidation)

	validBody := `{"amount":10.5,"currency":"BRL"}`
	ctx, _ := newPluginContext(http.MethodPost, "/pay", validBody, nil)
	if err := rv.OnRequest(ctx); err != nil {
		t.Fatal(err)
	}
	if ctx.Aborted() {
		t.Fatalf("valid payload rejected: %+v", ctx.Resp)
	}
	restored, _ := io.ReadAll(ctx.R.Body)
	if string(restored) != validBody {
		t.Fatalf("body was not restored: %q", restored)
	}

	cases := []struct {
		name string
		body string
		want int
	}{
		{"missing required", `{"currency":"BRL"}`, http.StatusBadRequest},
		{"additional property", `{"amount":1,"extra":true}`, http.StatusBadRequest},
		{"wrong type", `{"amount":"ten"}`, http.StatusBadRequest},
		{"negative", `{"amount":-1}`, http.StatusBadRequest},
		{"bad enum", `{"amount":1,"currency":"EUR"}`, http.StatusBadRequest},
		{"invalid json", `{"amount":`, http.StatusBadRequest},
		{"trailing json", `{"amount":1} {"amount":2}`, http.StatusBadRequest},
		{"too large", `{"amount":1,"pad":"` + strings.Repeat("x", 600) + `"}`, http.StatusRequestEntityTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, _ := newPluginContext(http.MethodPost, "/pay", tc.body, nil)
			if err := rv.OnRequest(ctx); err != nil {
				t.Fatal(err)
			}
			if !ctx.Aborted() || ctx.Resp == nil || ctx.Resp.Status != tc.want {
				t.Fatalf("status = %+v, want %d", ctx.Resp, tc.want)
			}
		})
	}
}

func TestIdempotencyPlugin(t *testing.T) {
	inst := buildPlugin(t, "idempotency", map[string]any{
		"ttl": "1m", "required": true,
	})
	idem := inst.(*idempotency)

	ctx1, _ := newPluginContext(http.MethodPost, "/payments", `{"amount":1}`, map[string]string{"Idempotency-Key": "pay-1"})
	if err := idem.OnRequest(ctx1); err != nil {
		t.Fatal(err)
	}
	if ctx1.Aborted() {
		t.Fatalf("first request aborted: %+v", ctx1.Resp)
	}
	// In-flight duplicate is rejected until the first completes.
	ctx2, _ := newPluginContext(http.MethodPost, "/payments", `{"amount":1}`, map[string]string{"Idempotency-Key": "pay-1"})
	_ = idem.OnRequest(ctx2)
	if !ctx2.Aborted() || ctx2.Resp.Status != http.StatusConflict {
		t.Fatalf("pending duplicate status = %+v, want 409", ctx2.Resp)
	}
	ctx1.Resp = &plugin.Response{
		Status: http.StatusCreated,
		Header: http.Header{"Content-Type": {"application/json"}},
		Body:   []byte(`{"id":"p1"}`),
	}
	if err := idem.OnResponse(ctx1); err != nil {
		t.Fatal(err)
	}
	ctx3, _ := newPluginContext(http.MethodPost, "/payments", `{"amount":1}`, map[string]string{"Idempotency-Key": "pay-1"})
	_ = idem.OnRequest(ctx3)
	if !ctx3.Aborted() || ctx3.Resp.Status != http.StatusCreated || string(ctx3.Resp.Body) != `{"id":"p1"}` {
		t.Fatalf("replay = %+v", ctx3.Resp)
	}
	if ctx3.Resp.Header.Get("X-Idempotency-Replayed") != "true" {
		t.Fatal("replay marker missing")
	}

	// A 5xx releases the key so the client can retry.
	ctx4, _ := newPluginContext(http.MethodPost, "/payments", `{}`, map[string]string{"Idempotency-Key": "pay-2"})
	_ = idem.OnRequest(ctx4)
	ctx4.Resp = &plugin.Response{Status: http.StatusBadGateway, Header: make(http.Header)}
	_ = idem.OnResponse(ctx4)
	ctx5, _ := newPluginContext(http.MethodPost, "/payments", `{}`, map[string]string{"Idempotency-Key": "pay-2"})
	_ = idem.OnRequest(ctx5)
	if ctx5.Aborted() {
		t.Fatalf("failed request kept key locked: %+v", ctx5.Resp)
	}

	// Missing key is rejected when required and invalid keys are rejected.
	ctx6, _ := newPluginContext(http.MethodPost, "/payments", `{}`, nil)
	_ = idem.OnRequest(ctx6)
	if !ctx6.Aborted() || ctx6.Resp.Status != http.StatusBadRequest {
		t.Fatalf("missing key status = %+v", ctx6.Resp)
	}
	ctx7, _ := newPluginContext(http.MethodPost, "/payments", `{}`, map[string]string{"Idempotency-Key": "bad key value!"})
	_ = idem.OnRequest(ctx7)
	if !ctx7.Aborted() || ctx7.Resp.Status != http.StatusBadRequest {
		t.Fatalf("invalid key status = %+v", ctx7.Resp)
	}
}

func TestWAFPlugin(t *testing.T) {
	inst := buildPlugin(t, "waf", map[string]any{
		"rules": []any{
			map[string]any{"name": "traversal", "target": "path", "pattern": `\.\./`},
			map[string]any{"name": "sqli", "target": "query", "pattern": `(?i)union.*select`},
			map[string]any{"name": "bad-ua", "target": "user_agent", "pattern": `(?i)sqlmap`},
			map[string]any{"name": "bad-header", "target": "header", "header": "X-Internal-Cmd", "pattern": `(?i)exec`},
		},
	})
	waf := inst.(*waf)
	cases := []struct {
		name    string
		target  string
		headers map[string]string
		blocked bool
	}{
		{"normal", "/public?x=1", nil, false},
		{"traversal path", "/public/../../etc/passwd", nil, true},
		{"sqli query", "/public?id=1%20UNION%20SELECT%20password", nil, true},
		{"sqlmap ua", "/public", map[string]string{"User-Agent": "sqlmap/1.7"}, true},
		{"header rule", "/public", map[string]string{"X-Internal-Cmd": "exec rm"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, _ := newPluginContext(http.MethodGet, tc.target, "", tc.headers)
			if err := waf.OnRequest(ctx); err != nil {
				t.Fatal(err)
			}
			if ctx.Aborted() != tc.blocked {
				t.Fatalf("blocked = %v, want %v", ctx.Aborted(), tc.blocked)
			}
			if tc.blocked && ctx.Resp.Status != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", ctx.Resp.Status)
			}
		})
	}
}

func TestHMACNonceReplayProtection(t *testing.T) {
	inst := buildPlugin(t, "hmac-auth", map[string]any{
		"mode": "verify", "key_id": "k1", "secret": "s3cret", "sign_body": true,
	})
	h := inst.(*hmacAuth)
	body := `{"amount":1}`
	buildHeaders := func(ts, nonce, secret string) map[string]string {
		sum := sha256.Sum256([]byte(body))
		canonical := strings.Join([]string{http.MethodPost, "/internal", "", ts, nonce, hex.EncodeToString(sum[:])}, "\n")
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write([]byte(canonical))
		return map[string]string{
			"X-Gateway-Key-Id":    "k1",
			"X-Gateway-Timestamp": ts,
			"X-Gateway-Nonce":     nonce,
			"X-Gateway-Signature": "sha256=" + hex.EncodeToString(mac.Sum(nil)),
		}
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	headers := buildHeaders(ts, "nonce-1", "s3cret")
	ctx, _ := newPluginContext(http.MethodPost, "/internal", body, headers)
	if err := h.OnRequest(ctx); err != nil {
		t.Fatal(err)
	}
	if ctx.Aborted() {
		t.Fatalf("valid request blocked: %+v", ctx.Resp)
	}
	replayCtx, _ := newPluginContext(http.MethodPost, "/internal", body, headers)
	_ = h.OnRequest(replayCtx)
	if !replayCtx.Aborted() || replayCtx.Resp.Status != http.StatusUnauthorized {
		t.Fatalf("replay = %+v, want 401", replayCtx.Resp)
	}
	// Missing nonce is rejected when required (default).
	noNonce, _ := newPluginContext(http.MethodPost, "/internal", body, map[string]string{
		"X-Gateway-Key-Id": "k1", "X-Gateway-Timestamp": ts, "X-Gateway-Signature": headers["X-Gateway-Signature"],
	})
	_ = h.OnRequest(noNonce)
	if !noNonce.Aborted() || noNonce.Resp.Status != http.StatusUnauthorized {
		t.Fatalf("missing nonce = %+v, want 401", noNonce.Resp)
	}
	// Legacy mode without nonce still works when explicitly disabled.
	legacy := buildPlugin(t, "hmac-auth", map[string]any{
		"mode": "verify", "key_id": "k1", "secret": "s3cret", "sign_body": true, "require_nonce": false,
	}).(*hmacAuth)
	sum := sha256.Sum256([]byte(body))
	canonical := strings.Join([]string{http.MethodPost, "/internal", "", ts, hex.EncodeToString(sum[:])}, "\n")
	mac := hmac.New(sha256.New, []byte("s3cret"))
	_, _ = mac.Write([]byte(canonical))
	legacyCtx, _ := newPluginContext(http.MethodPost, "/internal", body, map[string]string{
		"X-Gateway-Key-Id": "k1", "X-Gateway-Timestamp": ts, "X-Gateway-Signature": "sha256=" + hex.EncodeToString(mac.Sum(nil)),
	})
	_ = legacy.OnRequest(legacyCtx)
	if legacyCtx.Aborted() {
		t.Fatalf("legacy nonce-less request blocked: %+v", legacyCtx.Resp)
	}
}

func TestRequestIDTraceparentPropagation(t *testing.T) {
	inst := buildPlugin(t, "request-id", nil)
	rid := inst.(*requestID)
	parentTrace := "4bf92f3577b34da6a3ce929d0e0e4736"
	ctx, _ := newPluginContext(http.MethodGet, "/x", "", map[string]string{
		"Traceparent": "00-" + parentTrace + "-00f067aa0ba902b7-01",
	})
	if err := rid.OnRequest(ctx); err != nil {
		t.Fatal(err)
	}
	if ctx.TraceID != parentTrace || len(ctx.SpanID) != 16 || ctx.SpanID == "00f067aa0ba902b7" {
		t.Fatalf("trace=%q span=%q", ctx.TraceID, ctx.SpanID)
	}
	out := ctx.R.Header.Get("Traceparent")
	if !strings.HasPrefix(out, "00-"+parentTrace+"-"+ctx.SpanID+"-01") {
		t.Fatalf("outgoing Traceparent = %q", out)
	}
	_ = rid.OnResponse(ctx)
	if got := ctx.Resp.Header.Get("X-Trace-Id"); got != parentTrace {
		t.Fatalf("X-Trace-Id = %q", got)
	}

	// Invalid incoming traceparent is replaced by a fresh valid one.
	ctx2, _ := newPluginContext(http.MethodGet, "/x", "", map[string]string{"Traceparent": "garbage"})
	_ = rid.OnRequest(ctx2)
	if len(ctx2.TraceID) != 32 || !strings.HasPrefix(ctx2.R.Header.Get("Traceparent"), "00-"+ctx2.TraceID+"-") {
		t.Fatalf("generated traceparent = %q", ctx2.R.Header.Get("Traceparent"))
	}
}
