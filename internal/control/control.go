// Package control owns the live configuration: it validates, compiles, swaps,
// persists and versions snapshots.
package control

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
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
	Version     string    `json:"config_version,omitempty"`
	LastError   string    `json:"last_error,omitempty"`
}

// HistoryEntry is one accepted configuration revision.
type HistoryEntry struct {
	ID     string    `json:"id"`
	Time   time.Time `json:"time"`
	Hash   string    `json:"hash"`
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	File   string    `json:"-"`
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

	historyDir string
	history    []HistoryEntry
}

// New creates a controller. persist enables writing accepted configurations to
// the backing file. Accepted revisions are also kept in a versioned history
// directory next to the configuration file for inspection and rollback.
func New(st *store.File, rm *runtime.Manager, tel *telemetry.Store, m *metrics.Metrics, log *slog.Logger, persist bool) *Controller {
	if log == nil {
		log = slog.Default()
	}
	c := &Controller{store: st, runtime: rm, tel: tel, metrics: m, log: log, persist: persist}
	if st != nil && st.Path() != "" {
		c.historyDir = filepath.Join(filepath.Dir(st.Path()), ".olhy-config-history")
		c.loadHistory()
	}
	return c
}

// Bootstrap applies the configuration loaded at process start.
func (c *Controller) Bootstrap(cfg *config.Config) error {
	c.loadedAt = time.Now()
	return c.apply(cfg, false, "bootstrap", "bootstrap")
}

// Apply validates, compiles and swaps a configuration.
func (c *Controller) Apply(cfg *config.Config, persist bool) error {
	return c.apply(cfg, persist, "system", "apply")
}

// ApplyAs is Apply recording the acting principal in the history/audit chain.
func (c *Controller) ApplyAs(cfg *config.Config, persist bool, actor string) error {
	return c.apply(cfg, persist, actor, "apply")
}

func (c *Controller) apply(cfg *config.Config, persist bool, actor, action string) error {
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
	hash := hashConfig(cfg)
	if err := c.saveHistoryLocked(cfg, hash, actor, action); err != nil {
		c.log.Warn("configuration history could not be persisted", "error", err)
	}
	c.log.Info("configuration accepted", "hash", hash, "persist", persist, "actor", actor, "action", action)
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
func (c *Controller) Reload() error { return c.ReloadAs("reload") }

// ReloadAs re-reads the backing file recording the acting principal.
func (c *Controller) ReloadAs(actor string) error {
	if c.store == nil || !c.store.Exists() {
		return fmt.Errorf("no configuration file to reload")
	}
	cfg, err := c.store.Load()
	if err != nil {
		c.setError(err)
		return err
	}
	return c.apply(cfg, false, actor, "reload")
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
	if n := len(c.history); n > 0 {
		out.Version = c.history[n-1].ID
	}
	if snap := c.runtime.Current(); snap != nil {
		out.BuildID = snap.BuildID
	}
	return out
}

// History returns accepted revisions, newest first.
func (c *Controller) History(limit int) []HistoryEntry {
	c.mu.RLock()
	defer c.mu.RUnlock()
	n := len(c.history)
	if limit > 0 && n > limit {
		n = limit
	}
	out := make([]HistoryEntry, 0, n)
	for i := len(c.history) - 1; i >= 0 && len(out) < n; i-- {
		out = append(out, c.history[i])
	}
	return out
}

// Version returns the stored YAML for one revision.
func (c *Controller) Version(id string) ([]byte, HistoryEntry, error) {
	c.mu.RLock()
	var entry *HistoryEntry
	for i := range c.history {
		if c.history[i].ID == id {
			e := c.history[i]
			entry = &e
			break
		}
	}
	c.mu.RUnlock()
	if entry == nil {
		return nil, HistoryEntry{}, fmt.Errorf("configuration version %q not found", id)
	}
	if entry.File == "" {
		return nil, HistoryEntry{}, fmt.Errorf("configuration version %q has no stored file", id)
	}
	raw, err := os.ReadFile(entry.File)
	if err != nil {
		return nil, HistoryEntry{}, err
	}
	return raw, *entry, nil
}

// Rollback applies a previously stored revision and records a new revision.
func (c *Controller) Rollback(id, actor string) error {
	raw, _, err := c.Version(id)
	if err != nil {
		return err
	}
	cfg, err := config.Parse(raw)
	if err != nil {
		c.setError(err)
		return err
	}
	return c.apply(cfg, true, actor, "rollback")
}

// SetUIBranding updates the console title, logo and accent color and persists.
func (c *Controller) SetUIBranding(title, logo, accent string) error {
	return c.SetUIBrandingAs("system", title, logo, accent)
}

// SetUIBrandingAs updates branding recording the acting principal.
func (c *Controller) SetUIBrandingAs(actor, title, logo, accent string) error {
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
	return c.apply(cfg, true, actor, "ui.update")
}

// RotateAdminToken generates and persists a new legacy admin token.
func (c *Controller) RotateAdminToken(token string) error {
	cfg, err := c.Current()
	if err != nil {
		return err
	}
	cfg.Admin.Token = token
	cfg.Admin.AllowInsecure = false
	return c.apply(cfg, true, "system", "token.rotate")
}

// RotateAdminTokenAs rotates the legacy admin token recording the actor.
func (c *Controller) RotateAdminTokenAs(actor, token string) error {
	cfg, err := c.Current()
	if err != nil {
		return err
	}
	cfg.Admin.Token = token
	cfg.Admin.AllowInsecure = false
	return c.apply(cfg, true, actor, "token.rotate")
}

// RotateNamedAdminToken rotates one named token entry.
func (c *Controller) RotateNamedAdminToken(actor, name, token string) error {
	cfg, err := c.Current()
	if err != nil {
		return err
	}
	if name == "default" {
		cfg.Admin.Token = token
		return c.apply(cfg, true, actor, "token.rotate")
	}
	for i := range cfg.Admin.Tokens {
		if cfg.Admin.Tokens[i].Name == name {
			cfg.Admin.Tokens[i].Token = token
			return c.apply(cfg, true, actor, "token.rotate")
		}
	}
	return fmt.Errorf("admin token %q not found", name)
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
	prevTokens := make(map[string]string, len(prev.Admin.Tokens))
	for _, t := range prev.Admin.Tokens {
		prevTokens[t.Name] = t.Token
	}
	for i := range next.Admin.Tokens {
		if next.Admin.Tokens[i].Token == "" {
			if tok, ok := prevTokens[next.Admin.Tokens[i].Name]; ok {
				next.Admin.Tokens[i].Token = tok
			}
		}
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

func (c *Controller) loadHistory() {
	if c.historyDir == "" {
		return
	}
	f, err := os.Open(filepath.Join(c.historyDir, "index.jsonl"))
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		var e HistoryEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.ID != "" {
			e.File = filepath.Join(c.historyDir, e.ID+".yaml")
			c.history = append(c.history, e)
		}
	}
	sort.SliceStable(c.history, func(i, j int) bool { return c.history[i].Time.Before(c.history[j].Time) })
}

func (c *Controller) saveHistoryLocked(cfg *config.Config, hash, actor, action string) error {
	if c.historyDir == "" {
		return nil
	}
	if err := os.MkdirAll(c.historyDir, 0o750); err != nil && filepath.Dir(c.historyDir) != "." {
		return err
	}
	raw, err := config.MarshalYAML(cfg)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	short := hash
	if len(short) > 12 {
		short = short[:12]
	}
	id := fmt.Sprintf("%d-%s", now.UnixNano(), short)
	file := filepath.Join(c.historyDir, id+".yaml")
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, file); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	entry := HistoryEntry{ID: id, Time: now, Hash: hash, Actor: actor, Action: action, File: file}
	line, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	idx, err := os.OpenFile(filepath.Join(c.historyDir, "index.jsonl"), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	_, werr := idx.Write(append(line, '\n'))
	cerr := idx.Close()
	if werr != nil {
		return werr
	}
	if cerr != nil {
		return cerr
	}
	c.history = append(c.history, entry)
	return nil
}
