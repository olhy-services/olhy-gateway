package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/olhy-services/olhy-gateway/internal/config"
)

func TestApplyEnvReadsSecretFiles(t *testing.T) {
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "admin-token")
	redisFile := filepath.Join(dir, "redis-password")
	if err := os.WriteFile(tokenFile, []byte("from-secret-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(redisFile, []byte("redis-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OLHY_ADMIN_TOKEN", "plain-env-token")
	t.Setenv("OLHY_ADMIN_TOKEN_FILE", tokenFile)
	t.Setenv("OLHY_REDIS_PASSWORD", "plain-redis")
	t.Setenv("OLHY_REDIS_PASSWORD_FILE", redisFile)

	cfg := config.Default()
	cfg.ApplyEnv()
	if cfg.Admin.Token != "from-secret-file" {
		t.Fatalf("admin token = %q", cfg.Admin.Token)
	}
	if cfg.Redis == nil || cfg.Redis.Password != "redis-secret" {
		t.Fatalf("redis config = %+v", cfg.Redis)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}

	// Unreadable *_FILE fails closed instead of falling back to the plain env.
	t.Setenv("OLHY_ADMIN_TOKEN_FILE", filepath.Join(dir, "missing"))
	cfg2 := config.Default()
	cfg2.ApplyEnv()
	if cfg2.Admin.Token != "" {
		t.Fatalf("unreadable secret file fell back to %q", cfg2.Admin.Token)
	}
	if err := cfg2.Validate(); err == nil {
		t.Fatal("missing admin credential should fail validation")
	}
}
