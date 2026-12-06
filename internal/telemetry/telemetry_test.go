package telemetry_test

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/config"
	"github.com/olhy-services/olhy-gateway/internal/telemetry"
)

func newStore(t *testing.T, cfg config.Telemetry) *telemetry.Store {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s, err := telemetry.New(cfg, log)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestCaptureFiltersByStatus(t *testing.T) {
	path := filepath.Join(t.TempDir(), "errors.jsonl")
	s := newStore(t, config.Telemetry{File: path, MaxEntries: 10})

	s.Capture(telemetry.Entry{Status: 404, Path: "/four"})
	if got := s.Count(); got != 0 {
		t.Fatalf("4xx captured with capture_4xx off: %d", got)
	}
	s.Capture(telemetry.Entry{Status: 500, Path: "/five"})
	if got := s.Count(); got != 1 {
		t.Fatalf("5xx not captured: %d", got)
	}

	on := true
	s2 := newStore(t, config.Telemetry{Enabled: &on, File: filepath.Join(t.TempDir(), "e.jsonl"), MaxEntries: 10, Capture4xx: true})
	s2.Capture(telemetry.Entry{Status: 401, Path: "/unauth"})
	if got := s2.Count(); got != 1 {
		t.Fatalf("4xx not captured with capture_4xx on: %d", got)
	}
}

func TestListFilters(t *testing.T) {
	s := newStore(t, config.Telemetry{File: filepath.Join(t.TempDir(), "e.jsonl"), MaxEntries: 100})
	s.Capture(telemetry.Entry{Status: 500, Route: "a", Path: "/a", Error: "timeout"})
	s.Capture(telemetry.Entry{Status: 502, Route: "b", Path: "/b", Error: "refused"})
	s.Capture(telemetry.Entry{Status: 500, Route: "a", Path: "/c", ClientIP: "10.0.0.1"})

	if got := len(s.List(telemetry.Filter{Status: 500})); got != 2 {
		t.Fatalf("status filter = %d, want 2", got)
	}
	if got := len(s.List(telemetry.Filter{Route: "b"})); got != 1 {
		t.Fatalf("route filter = %d, want 1", got)
	}
	if got := len(s.List(telemetry.Filter{Query: "refused"})); got != 1 {
		t.Fatalf("query filter = %d, want 1", got)
	}
	if got := len(s.List(telemetry.Filter{Limit: 1})); got != 1 {
		t.Fatalf("limit = %d, want 1", got)
	}
	entries := s.List(telemetry.Filter{})
	if entries[0].Path != "/c" {
		t.Fatalf("newest first ordering failed: %s", entries[0].Path)
	}
}

func TestHeadersAreSanitized(t *testing.T) {
	s := newStore(t, config.Telemetry{File: filepath.Join(t.TempDir(), "e.jsonl"), MaxEntries: 10})
	s.Capture(telemetry.Entry{
		Status: 500,
		Headers: map[string]string{
			"Authorization": "Bearer very-secret",
			"X-Api-Key":     "abc",
			"User-Agent":    "probe",
		},
	})
	e := s.List(telemetry.Filter{})[0]
	if e.Headers["Authorization"] != "[redacted]" {
		t.Fatalf("authorization = %q", e.Headers["Authorization"])
	}
	if e.Headers["X-Api-Key"] != "[redacted]" {
		t.Fatalf("api key = %q", e.Headers["X-Api-Key"])
	}
	if e.Headers["User-Agent"] != "probe" {
		t.Fatalf("user agent = %q", e.Headers["User-Agent"])
	}
}

func TestPersistenceAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "errors.jsonl")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s, err := telemetry.New(config.Telemetry{File: path, MaxEntries: 10}, log)
	if err != nil {
		t.Fatal(err)
	}
	s.Capture(telemetry.Entry{Status: 500, Path: "/persisted", Time: time.Now()})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("file was not written: %v", err)
	}

	again, err := telemetry.New(config.Telemetry{File: path, MaxEntries: 10}, log)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if got := again.Count(); got != 1 {
		t.Fatalf("reloaded entries = %d, want 1", got)
	}
	if got := again.List(telemetry.Filter{})[0].Path; got != "/persisted" {
		t.Fatalf("reloaded path = %q", got)
	}
}

func TestClear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "errors.jsonl")
	s := newStore(t, config.Telemetry{File: path, MaxEntries: 10})
	s.Capture(telemetry.Entry{Status: 500, Path: "/x"})
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if s.Count() != 0 {
		t.Fatal("entries kept after clear")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 0 {
		t.Fatalf("file size = %d after clear", info.Size())
	}
}

func TestSummary(t *testing.T) {
	s := newStore(t, config.Telemetry{File: filepath.Join(t.TempDir(), "e.jsonl"), MaxEntries: 10})
	s.Capture(telemetry.Entry{Status: 500, Route: "a"})
	s.Capture(telemetry.Entry{Status: 500, Route: "a"})
	s.Capture(telemetry.Entry{Status: 502, Route: ""})
	sum := s.Summary()
	if sum["total"] != 3 {
		t.Fatalf("total = %v", sum["total"])
	}
	byStatus, _ := sum["by_status"].(map[string]int)
	if byStatus["500"] != 2 || byStatus["502"] != 1 {
		t.Fatalf("by_status = %v", byStatus)
	}
	byRoute, _ := sum["by_route"].(map[string]int)
	if byRoute["(unmatched)"] != 1 {
		t.Fatalf("by_route = %v", byRoute)
	}
}
