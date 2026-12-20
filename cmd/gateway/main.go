// Command gateway runs the Olhy API Gateway data plane and control plane.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/admin"
	"github.com/olhy-services/olhy-gateway/internal/audit"
	"github.com/olhy-services/olhy-gateway/internal/config"
	"github.com/olhy-services/olhy-gateway/internal/control"
	"github.com/olhy-services/olhy-gateway/internal/logging"
	"github.com/olhy-services/olhy-gateway/internal/metrics"
	"github.com/olhy-services/olhy-gateway/internal/proxy"
	"github.com/olhy-services/olhy-gateway/internal/runtime"
	"github.com/olhy-services/olhy-gateway/internal/server"
	"github.com/olhy-services/olhy-gateway/internal/store"
	"github.com/olhy-services/olhy-gateway/internal/telemetry"
	"github.com/olhy-services/olhy-gateway/internal/version"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "olhy-gateway:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		configPath  = flag.String("config", envOr("OLHY_CONFIG", "config/gateway.yaml"), "path to the YAML or JSON configuration file")
		checkOnly   = flag.Bool("check", false, "validate the configuration and exit")
		showVersion = flag.Bool("version", false, "print the version and exit")
		logLevel    = flag.String("log-level", envOr("OLHY_LOG_LEVEL", "info"), "log level: debug, info, warn, error")
		logFormat   = flag.String("log-format", envOr("OLHY_LOG_FORMAT", "json"), "log format: json or text")
		persist     = flag.Bool("persist", envBool("OLHY_PERSIST", true), "persist admin configuration changes to the config file")
	)
	flag.Parse()

	if *showVersion {
		fmt.Println(version.String())
		return nil
	}

	log := logging.New(*logLevel, *logFormat, os.Stdout)
	slog.SetDefault(log)

	cfg, err := loadConfig(*configPath)
	if err != nil {
		return err
	}
	if *checkOnly {
		fmt.Printf("configuration is valid: %d routes, %d services, %d upstreams\n",
			len(cfg.Routes), len(cfg.Services), len(cfg.Upstreams))
		return nil
	}

	m := metrics.New()
	tel, err := telemetry.New(cfg.Telemetry, log)
	if err != nil {
		return fmt.Errorf("telemetry: %w", err)
	}
	defer tel.Close()

	runtimeManager := runtime.NewManager(m, log)
	defer runtimeManager.Close()

	fileStore := store.New(*configPath)
	controller := control.New(fileStore, runtimeManager, tel, m, log, *persist)
	if err := controller.Bootstrap(cfg); err != nil {
		return fmt.Errorf("apply configuration: %w", err)
	}

	proxyHandler := proxy.New(runtimeManager, m, tel, log, version.String())
	adminServer := admin.New(controller, runtimeManager, tel, m, log)
	auditPath := cfg.Admin.AuditFile
	if auditPath == "" && *configPath != "" {
		auditPath = filepath.Join(filepath.Dir(*configPath), "admin-audit.jsonl")
	}
	if auditPath != "" {
		journal, err := audit.Open(auditPath)
		if err != nil {
			return fmt.Errorf("admin audit: %w", err)
		}
		defer journal.Close()
		adminServer.Audit = journal
	}

	srv := server.New(cfg, proxyHandler, adminServer.Handler(), log)
	if err := srv.Start(); err != nil {
		return err
	}

	log.Info("olhy gateway started",
		"version", version.String(),
		"proxy", srv.ProxyAddr(),
		"admin", srv.AdminAddr(),
		"config", *configPath,
	)
	if srv.AdminAddr() != "" {
		scheme := "http"
		if cfg.Gateway.AdminTLS != nil {
			scheme = "https"
		}
		log.Info("admin console available", "url", fmt.Sprintf("%s://%s/", scheme, srv.AdminAddr()))
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	reload := make(chan os.Signal, 1)
	signal.Notify(reload, syscall.SIGHUP)
	defer signal.Stop(reload)

	for {
		select {
		case <-ctx.Done():
			log.Info("shutdown requested")
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			err := srv.Shutdown(shutdownCtx)
			cancel()
			if err != nil && !errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			return nil
		case err := <-srv.Errors():
			if err != nil {
				return err
			}
			return nil
		case <-reload:
			if err := controller.Reload(); err != nil {
				log.Error("configuration reload failed", "error", err)
				continue
			}
			log.Info("configuration reloaded from disk", "path", *configPath)
		}
	}
}

func loadConfig(path string) (*config.Config, error) {
	if _, err := os.Stat(path); err == nil {
		cfg, err := config.Load(path)
		if err != nil {
			return nil, err
		}
		return cfg, nil
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("stat config: %w", err)
	}

	cfg := config.Default()
	cfg.ApplyEnv()
	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("no configuration file found at %s and defaults are not usable: %w\n"+
			"create config/gateway.yaml or set OLHY_ADMIN_TOKEN/OLHY_ADMIN_TOKEN_FILE (or configure admin.tokens/admin.oidc)", path, err)
	}
	return cfg, nil
}

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func envBool(name string, fallback bool) bool {
	v := os.Getenv(name)
	if v == "" {
		return fallback
	}
	switch v {
	case "1", "true", "TRUE", "yes", "on":
		return true
	case "0", "false", "FALSE", "no", "off":
		return false
	}
	return fallback
}
