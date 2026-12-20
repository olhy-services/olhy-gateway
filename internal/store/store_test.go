package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/olhy-services/olhy-gateway/internal/config"
)

func TestSaveLoadAtomicPermissionsAndJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "gateway.yaml")
	st := New(path)
	if st.Exists() {
		t.Fatal("file should not exist yet")
	}
	if cfg, err := st.Load(); err != nil || cfg != nil {
		t.Fatalf("Load missing = %v, %v", cfg, err)
	}
	cfg := config.Default()
	cfg.Admin.Token = "super-secret-token"
	if err := st.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if !st.Exists() {
		t.Fatal("file should exist after Save")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("permissions = %o, want 600", info.Mode().Perm())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "super-secret-token") {
		t.Fatal("saved config missing token")
	}
	loaded, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Admin.Token != "super-secret-token" {
		t.Fatalf("token = %q", loaded.Admin.Token)
	}
	// JSON path writes valid JSON.
	jsonPath := filepath.Join(dir, "gateway.json")
	jst := New(jsonPath)
	if err := jst.Save(cfg); err != nil {
		t.Fatal(err)
	}
	jraw, _ := os.ReadFile(jsonPath)
	if !strings.HasPrefix(strings.TrimSpace(string(jraw)), "{") {
		t.Fatalf("json output = %s", jraw[:20])
	}
	if loaded, err := jst.Load(); err != nil || loaded.Admin.Token != "super-secret-token" {
		t.Fatalf("json load = %+v, %v", loaded, err)
	}
	// Save rejects empty path.
	if err := New("").Save(cfg); err == nil {
		t.Fatal("empty store path should fail")
	}
}
