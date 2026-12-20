package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadAppliesEnvTokenBeforeValidation(t *testing.T) {
	example, err := filepath.Abs("../../config/gateway.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(example); err != nil {
		t.Fatalf("example config missing: %v", err)
	}

	t.Setenv("OLHY_ADMIN_TOKEN", "")
	if _, err := Load(example); err == nil || !strings.Contains(err.Error(), "admin.token is required") {
		t.Fatalf("without a token Load should fail closed, got %v", err)
	}

	t.Setenv("OLHY_ADMIN_TOKEN", "test-token-from-env")
	cfg, err := Load(example)
	if err != nil {
		t.Fatalf("Load with OLHY_ADMIN_TOKEN set: %v", err)
	}
	if cfg.Admin.Token != "test-token-from-env" {
		t.Fatalf("admin token = %q, want the value from the environment", cfg.Admin.Token)
	}
}
