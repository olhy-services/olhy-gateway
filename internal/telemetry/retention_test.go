package telemetry

import (
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/config"
)

func TestRetentionDropsOldEntriesOnLoadAndCapture(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "telemetry.jsonl")
	oldEntry := Entry{ID: "old", Time: time.Now().Add(-72 * time.Hour), Status: 500, Method: "GET"}
	newEntry := Entry{ID: "new", Time: time.Now().Add(-time.Hour), Status: 500, Method: "GET"}
	oldRaw, _ := json.Marshal(oldEntry)
	newRaw, _ := json.Marshal(newEntry)
	if err := os.WriteFile(path, append(append(oldRaw, '\n'), append(newRaw, '\n')...), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Telemetry{File: path, MaxEntries: 100, MaxFileMB: 1, RetentionDays: 1}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	store, err := New(cfg, log)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if store.Count() != 1 {
		t.Fatalf("loaded entries = %d, want 1 (old one expired)", store.Count())
	}
	entries := store.List(Filter{})
	if len(entries) != 1 || entries[0].ID != "new" {
		t.Fatalf("entries = %+v", entries)
	}
	store.Capture(Entry{ID: "fresh", Time: time.Now(), Status: 503, Method: "POST"})
	if store.Count() != 2 {
		t.Fatalf("count after capture = %d, want 2", store.Count())
	}
}
