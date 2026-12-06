// Package control owns the live configuration: it validates, compiles, swaps
// and persists snapshots.
package control

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/config"
	"github.com/olhy-services/olhy-gateway/internal/metrics"
	"github.com/olhy-services/olhy-gateway/internal/runtime"
	"github.com/olhy-services/olhy-gateway/internal/store"
	"github.com/olhy-services/olhy-gateway/internal/telemetry"
)

// Status is a small control plane summary.
type Status struct {
	Source      string    `json:"source"`
	LoadedAt    time.Time `json:"loaded_at"`
	AppliedAt   time.Time `json:"applied_at"`
	Hash        string    `json:"hash"`
	Routes      int       `json:"routes"`
	Services    int       `json:"services"`
	Upstreams   int       `json:"upstreams"`
	Consumers   int       `json:"consumers"`
	Plugins     int       `json:"plugins"`
	BuildID     uint64    `json:"build_id"`
	PersistMode bool      `json:"persist"`
	LastError   string    `json:"last_error,omitempty"`
}

// Controller coordinates configuration changes.
type Controller struct {
	mu      sync.RWMutex
	store   *store.File
	runtime *runtime.Manager
	tel     *telemetry.Store
	metrics *metrics.Metrics
	log     *slog.Logger

	cfg       *config.Config
	loadedAt  time.Time
	appliedAt time.Time
	lastError string
	persist   bool
}

// New creates a controller. persist enables writing accepted configurations to
// the backing file.
func New(st *store.File, rm *runtime.Manager, tel *telemetry.Store, m *metrics.Metrics, log *slog.Logger, persist bool) *Controller {
	if log == nil {
		log = slog.Default()
	}
	return &Controller{store: st, runtime: rm, tel: tel, metrics: m, log: log, persist: persist}
}

// Bootstrap applies the configuration loaded at process start.
func (c *Controller) Bootstrap(cfg *config.Config) error {
	c.loadedAt = time.Now()
	return c.Apply(cfg, false)
}

// Apply validates, compiles and swaps a configuration.
func (c *Controller) Apply(cfg *config.Config, persist bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if cfg == nil {
		return fmt.Errorf("configuration is empty")
	}
	cfg.ApplyDefaults()
	if c.cfg != nil {
		keepSecrets(cfg, c.cfg)
	}
	if err := cfg.Validate(); err != nil {
		c.lastError = err.Error()
		if c.metrics != nil {
			c.metrics.ConfigErrors.Inc()
		}
		return err
	}
	if err := c.runtime.Apply(cfg); err != nil {
		c.lastError = err.Error()
		if c.metrics != nil {
			c.metrics.ConfigErrors.Inc()
		}
		return err
	}
	if c.tel != nil {
		if err := c.tel.Configure(cfg.Telemetry); err != nil {
			c.log.Warn("telemetry configuration failed", "error", err)
		}
	}
	if persist && c.persist {
		if err := c.store.Save(cfg); err != nil {
			c.lastError = err.Error()
			return fmt.Errorf("configuration is live but could not be persisted: %w", err)
		}
	}
	c.cfg = cfg
	c.appliedAt = time.Now()
	c.lastError = ""
	c.log.Info("configuration accepted", "hash", hashConfig(cfg), "persist", persist)
	return nil
}

// ApplyBytes parses, validates and applies YAML or JSON.
func (c *Controller) ApplyBytes(raw []byte, persist bool) error {
	cfg, err := config.Parse(raw)
	if err != nil {
		c.setError(err)
		return err
	}
	return c.Apply(cfg, persist)
}

// Reload re-reads the backing file and applies it.
func (c *Controller) Reload() error {
	if c.store == nil || !c.store.Exists() {
		return fmt.Errorf("no configuration file to reload")
	}
	cfg, err := c.store.Load()
	if err != nil {
		c.setError(err)
		return err
	}
	return c.Apply(cfg, false)
}

// Current returns a deep copy of the current configuration.
func (c *Controller) Current() (*config.Config, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.cfg == nil {
		return nil, fmt.Errorf("configuration not loaded")
	}
	return c.cfg.Clone()
}

// CurrentRef returns the current configuration without copying. Callers must
// treat it as read-only.
func (c *Controller) CurrentRef() *config.Config {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg
}

// Snapshot returns the current runtime snapshot.
func (c *Controller) Snapshot() *runtime.Snapshot { return c.runtime.Current() }

// Status reports control plane state.
func (c *Controller) Status() Status {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := Status{
		LoadedAt:    c.loadedAt,
		AppliedAt:   c.appliedAt,
		PersistMode: c.persist,
		LastError:   c.lastError,
	}
	if c.store != nil {
		out.Source = c.store.Path()
	}
	if c.cfg != nil {
		out.Hash = hashConfig(c.cfg)
		out.Routes = len(c.cfg.Routes)
		out.Services = len(c.cfg.Services)
		out.Upstreams = len(c.cfg.Upstreams)
		out.Consumers = len(c.cfg.Consumers)
		out.Plugins = len(c.cfg.Plugins)
	}
	if snap := c.runtime.Current(); snap != nil {
		out.BuildID = snap.BuildID
	}
	return out
}

// SetUIBranding updates the console title, logo and accent color and persists.
func (c *Controller) SetUIBranding(title, logo, accent string) error {
	cfg, err := c.Current()
	if err != nil {
		return err
	}
	if title != "" {
		cfg.UI.Title = title
	}
	if logo != "" {
		cfg.UI.LogoText = logo
	}
	if accent != "" {
		cfg.UI.Accent = accent
	}
	return c.Apply(cfg, true)
}

// RotateAdminToken generates and persists a new admin token.
func (c *Controller) RotateAdminToken(token string) error {
	cfg, err := c.Current()
	if err != nil {
		return err
	}
	cfg.Admin.Token = token
	cfg.Admin.AllowInsecure = false
	return c.Apply(cfg, true)
}

func (c *Controller) setError(err error) {
	c.mu.Lock()
	c.lastError = err.Error()
	c.mu.Unlock()
}

func keepSecrets(next, prev *config.Config) {
	if next.Admin.Token == "" {
		next.Admin.Token = prev.Admin.Token
	}
	if next.Redis != nil && prev.Redis != nil && next.Redis.Password == "" {
		next.Redis.Password = prev.Redis.Password
	}
}

func hashConfig(cfg *config.Config) string {
	b, err := config.MarshalJSONDoc(cfg)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}
