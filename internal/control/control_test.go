package control_test

import (
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/olhy-services/olhy-gateway/internal/config"
	"github.com/olhy-services/olhy-gateway/internal/control"
	"github.com/olhy-services/olhy-gateway/internal/metrics"
	"github.com/olhy-services/olhy-gateway/internal/runtime"
	"github.com/olhy-services/olhy-gateway/internal/store"
	"github.com/olhy-services/olhy-gateway/internal/telemetry"
)

func testConfig() *config.Config {
	cfg := config.Default()
	cfg.Admin.Token = "admin-token"
	cfg.Telemetry.File = ""
	cfg.Upstreams = []config.Upstream{{Name: "api", Targets: []config.Target{{URL: "http://127.0.0.1:9000"}}}}
	cfg.Services = []config.Service{{Name: "api", Upstream: "api"}}
	cfg.Routes = []config.Route{{Name: "api", Service: "api", Paths: []string{"/api"}}}
	cfg.ApplyDefaults()
	return cfg
}

func TestHistoryAndRollback(t *testing.T) {
	dir := t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := metrics.New()
	rm := runtime.NewManager(m, log)
	t.Cleanup(rm.Close)
	tel, err := telemetry.New(config.Telemetry{}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Close() })
	st := store.New(filepath.Join(dir, "gateway.yaml"))
	ctrl := control.New(st, rm, tel, m, log, true)

	base := testConfig()
	if err := ctrl.Bootstrap(base); err != nil {
		t.Fatal(err)
	}
	history := ctrl.History(0)
	if len(history) != 1 || history[0].Action != "bootstrap" {
		t.Fatalf("history = %+v", history)
	}
	firstID := history[0].ID

	changed := testConfig()
	changed.UI.Title = "Changed"
	if err := ctrl.ApplyAs(changed, true, "alice"); err != nil {
		t.Fatal(err)
	}
	if got := ctrl.CurrentRef().UI.Title; got != "Changed" {
		t.Fatalf("UI.Title = %q", got)
	}
	if got := ctrl.Status().Version; got == "" || got == firstID {
		t.Fatalf("config_version = %q", got)
	}
	history = ctrl.History(10)
	if len(history) != 2 || history[0].Actor != "alice" {
		t.Fatalf("history = %+v", history)
	}

	if err := ctrl.Rollback(firstID, "bob"); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if got := ctrl.CurrentRef().UI.Title; got != "Olhy Gateway" {
		t.Fatalf("UI.Title after rollback = %q", got)
	}
	history = ctrl.History(10)
	if len(history) != 3 || history[0].Action != "rollback" || history[0].Actor != "bob" {
		t.Fatalf("history after rollback = %+v", history)
	}

	// Secrets submitted blank are preserved by the controller.
	blankSecret := testConfig()
	blankSecret.Admin.Token = ""
	if err := ctrl.ApplyAs(blankSecret, false, "alice"); err != nil {
		t.Fatal(err)
	}
	cur, err := ctrl.Current()
	if err != nil {
		t.Fatal(err)
	}
	if cur.Admin.Token != "admin-token" {
		t.Fatalf("admin token was not preserved: %q", cur.Admin.Token)
	}

	// Failed configs do not add history.
	bad := testConfig()
	bad.Admin.Token = ""
	bad.Routes = append(bad.Routes, config.Route{Name: "bad", Service: "missing", Paths: []string{"/bad"}})
	before := len(ctrl.History(0))
	if err := ctrl.ApplyAs(bad, false, "eve"); err == nil {
		t.Fatal("invalid config was accepted")
	}
	if after := len(ctrl.History(0)); after != before {
		t.Fatalf("failed apply changed history: %d -> %d", before, after)
	}
}

func TestNamedTokenRotationAndRedactionPreservation(t *testing.T) {
	dir := t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := metrics.New()
	rm := runtime.NewManager(m, log)
	t.Cleanup(rm.Close)
	tel, _ := telemetry.New(config.Telemetry{}, log)
	t.Cleanup(func() { _ = tel.Close() })
	st := store.New(filepath.Join(dir, "gateway.yaml"))
	ctrl := control.New(st, rm, tel, m, log, true)

	cfg := testConfig()
	cfg.Admin.Tokens = []config.AdminToken{{Name: "alice", Token: "alice-token", Role: "operator"}}
	if err := ctrl.Bootstrap(cfg); err != nil {
		t.Fatal(err)
	}
	if err := ctrl.RotateNamedAdminToken("root", "alice", "new-token"); err != nil {
		t.Fatal(err)
	}
	cur, _ := ctrl.Current()
	if len(cur.Admin.Tokens) != 1 || cur.Admin.Tokens[0].Token != "new-token" {
		t.Fatalf("tokens = %+v", cur.Admin.Tokens)
	}
	if err := ctrl.RotateNamedAdminToken("root", "missing", "x"); err == nil {
		t.Fatal("rotating unknown token should fail")
	}
	// Blank token in a submitted document is restored by name.
	next := testConfig()
	next.Admin.Token = ""
	next.Admin.Tokens = []config.AdminToken{{Name: "alice", Token: "", Role: "operator"}}
	if err := ctrl.ApplyAs(next, false, "root"); err != nil {
		t.Fatalf("apply with blank named token: %v", err)
	}
	cur, _ = ctrl.Current()
	if cur.Admin.Tokens[0].Token != "new-token" {
		t.Fatalf("named token not preserved: %+v", cur.Admin.Tokens)
	}
}
