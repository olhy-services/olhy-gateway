package admin_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/olhy-services/olhy-gateway/internal/admin"
	"github.com/olhy-services/olhy-gateway/internal/config"
	"github.com/olhy-services/olhy-gateway/internal/control"
	"github.com/olhy-services/olhy-gateway/internal/metrics"
	"github.com/olhy-services/olhy-gateway/internal/runtime"
	"github.com/olhy-services/olhy-gateway/internal/store"
	"github.com/olhy-services/olhy-gateway/internal/telemetry"
)

const testToken = "admin-test-token"

type fixture struct {
	handler    http.Handler
	controller *control.Controller
	telemetry  *telemetry.Store
	configPath string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(upstream.Close)

	cfg := config.Default()
	cfg.Admin.Token = testToken
	cfg.Telemetry.File = filepath.Join(t.TempDir(), "telemetry.jsonl")
	cfg.Upstreams = []config.Upstream{{Name: "test", Targets: []config.Target{{URL: upstream.URL}}}}
	cfg.Services = []config.Service{{Name: "test", Upstream: "test"}}
	cfg.Routes = []config.Route{{Name: "public", Service: "test", Paths: []string{"/public"}, Visibility: "public"}}
	cfg.ApplyDefaults()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	tel, err := telemetry.New(cfg.Telemetry, log)
	if err != nil {
		t.Fatalf("telemetry: %v", err)
	}
	t.Cleanup(func() { _ = tel.Close() })

	m := metrics.New()
	manager := runtime.NewManager(m, log)
	t.Cleanup(manager.Close)

	configPath := filepath.Join(t.TempDir(), "gateway.yaml")
	st := store.New(configPath)
	controller := control.New(st, manager, tel, m, log, true)
	if err := controller.Bootstrap(cfg); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}

	srv := admin.New(controller, manager, tel, m, log)
	return &fixture{handler: srv.Handler(), controller: controller, telemetry: tel, configPath: configPath}
}

func (f *fixture) request(t *testing.T, method, path, token string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	req.RemoteAddr = "198.51.100.7:5555"
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

func TestAdminRequiresToken(t *testing.T) {
	f := newFixture(t)
	if rec := f.request(t, http.MethodGet, "/health", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("health status = %d", rec.Code)
	}
	if rec := f.request(t, http.MethodGet, "/api/v1/status", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token status = %d, want 401", rec.Code)
	}
	if rec := f.request(t, http.MethodGet, "/api/v1/status", "wrong", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token status = %d, want 401", rec.Code)
	}
	rec := f.request(t, http.MethodGet, "/api/v1/status", testToken, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid token status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["auth"] != true {
		t.Fatalf("auth = %v", payload["auth"])
	}
}

func TestAdminSecurityHeaders(t *testing.T) {
	f := newFixture(t)
	rec := f.request(t, http.MethodGet, "/", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("console status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("Content-Type = %q", ct)
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'self'") {
		t.Fatalf("CSP = %q", csp)
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("X-Frame-Options = %q", rec.Header().Get("X-Frame-Options"))
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", rec.Header().Get("X-Content-Type-Options"))
	}
}

func TestAdminConfigRedactsSecrets(t *testing.T) {
	f := newFixture(t)
	rec := f.request(t, http.MethodGet, "/api/v1/config", testToken, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), testToken) {
		t.Fatal("admin token leaked in config response")
	}
	var payload struct {
		Config          config.Config `json:"config"`
		TokenConfigured bool          `json:"token_configured"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Config.Admin.Token != "" {
		t.Fatal("admin token was not blanked")
	}
	if !payload.TokenConfigured {
		t.Fatal("token_configured should be true")
	}
}

func TestAdminConfigApplyPreservesToken(t *testing.T) {
	f := newFixture(t)
	cfg, err := f.controller.Current()
	if err != nil {
		t.Fatal(err)
	}
	cfg.UI.Title = "Painel Teste"
	cfg.Admin.Token = ""
	// Simulate the console round trip: a redacted document is applied back.
	raw, err := config.MarshalYAML(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(testToken)) {
		t.Fatal("test document should not contain the token")
	}
	rec := f.request(t, http.MethodPut, "/api/v1/config", testToken, raw)
	if rec.Code != http.StatusOK {
		t.Fatalf("apply status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := f.controller.CurrentRef().UI.Title; got != "Painel Teste" {
		t.Fatalf("UI.Title = %q", got)
	}
	stored, err := os.ReadFile(f.configPath)
	if err != nil {
		t.Fatalf("config file: %v", err)
	}
	if !bytes.Contains(stored, []byte(testToken)) {
		t.Fatal("token was not preserved in the persisted file")
	}
	if info, err := os.Stat(f.configPath); err == nil && info.Mode().Perm() != 0o600 {
		t.Fatalf("config file permissions = %o, want 600", info.Mode().Perm())
	}

	ui := f.request(t, http.MethodGet, "/api/v1/public/ui", "", nil)
	if !bytes.Contains(ui.Body.Bytes(), []byte("Painel Teste")) {
		t.Fatalf("public ui = %s", ui.Body.String())
	}
}

func TestAdminExportSecrets(t *testing.T) {
	f := newFixture(t)
	redacted := f.request(t, http.MethodGet, "/api/v1/config/export", testToken, nil)
	if redacted.Code != http.StatusOK {
		t.Fatalf("status = %d", redacted.Code)
	}
	if bytes.Contains(redacted.Body.Bytes(), []byte(testToken)) {
		t.Fatal("token leaked by default export")
	}
	full := f.request(t, http.MethodGet, "/api/v1/config/export?secrets=1", testToken, nil)
	if !bytes.Contains(full.Body.Bytes(), []byte(testToken)) {
		t.Fatal("explicit export should include the token")
	}
}

func TestAdminTelemetryEndpoints(t *testing.T) {
	f := newFixture(t)
	f.telemetry.Capture(telemetry.Entry{
		Status:  http.StatusBadGateway,
		Method:  http.MethodGet,
		Path:    "/api/x",
		Route:   "public",
		Service: "test",
		Error:   "connection refused",
	})
	list := f.request(t, http.MethodGet, "/api/v1/telemetry/errors", testToken, nil)
	if list.Code != http.StatusOK {
		t.Fatalf("list status = %d", list.Code)
	}
	var payload struct {
		Entries []telemetry.Entry `json:"entries"`
		Total   int               `json:"total"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Entries) != 1 || payload.Total != 1 {
		t.Fatalf("entries = %d total = %d", len(payload.Entries), payload.Total)
	}
	id := payload.Entries[0].ID

	detail := f.request(t, http.MethodGet, "/api/v1/telemetry/errors/"+id, testToken, nil)
	if detail.Code != http.StatusOK {
		t.Fatalf("detail status = %d", detail.Code)
	}
	clear := f.request(t, http.MethodDelete, "/api/v1/telemetry/errors", testToken, nil)
	if clear.Code != http.StatusOK {
		t.Fatalf("clear status = %d", clear.Code)
	}
	if f.telemetry.Count() != 0 {
		t.Fatal("telemetry was not cleared")
	}
}

func TestAdminTokenRotation(t *testing.T) {
	f := newFixture(t)
	rec := f.request(t, http.MethodPost, "/api/v1/admin/token/rotate", testToken, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("rotate status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Token) < 32 {
		t.Fatalf("new token too short: %q", payload.Token)
	}
	if rec := f.request(t, http.MethodGet, "/api/v1/status", testToken, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old token status = %d, want 401", rec.Code)
	}
	if rec := f.request(t, http.MethodGet, "/api/v1/status", payload.Token, nil); rec.Code != http.StatusOK {
		t.Fatalf("new token status = %d", rec.Code)
	}
}

func TestAdminRejectsPrivateRouteWithoutAuth(t *testing.T) {
	f := newFixture(t)
	cfg, err := f.controller.Current()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Admin.Token = ""
	cfg.Routes = []config.Route{{Name: "private", Service: "test", Paths: []string{"/private"}, Visibility: "private"}}
	raw, err := config.MarshalYAML(cfg)
	if err != nil {
		t.Fatal(err)
	}
	rec := f.request(t, http.MethodPut, "/api/v1/config", testToken, raw)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "no authentication plugin") {
		t.Fatalf("body = %s", rec.Body.String())
	}
}
