// Package config defines the declarative gateway configuration, its defaults
// and validation rules.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var accentPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Config is the complete gateway configuration. It is the source of truth for
// both the data plane and the admin API.
type Config struct {
	Version   string     `yaml:"version,omitempty" json:"version,omitempty"`
	Gateway   Gateway    `yaml:"gateway" json:"gateway"`
	Admin     Admin      `yaml:"admin" json:"admin"`
	UI        UI         `yaml:"ui,omitempty" json:"ui,omitempty"`
	Telemetry Telemetry  `yaml:"telemetry,omitempty" json:"telemetry,omitempty"`
	Redis     *Redis     `yaml:"redis,omitempty" json:"redis,omitempty"`
	Plugins   []Plugin   `yaml:"plugins,omitempty" json:"plugins,omitempty"`
	Consumers []Consumer `yaml:"consumers,omitempty" json:"consumers,omitempty"`
	Upstreams []Upstream `yaml:"upstreams,omitempty" json:"upstreams,omitempty"`
	Services  []Service  `yaml:"services,omitempty" json:"services,omitempty"`
	Routes    []Route    `yaml:"routes,omitempty" json:"routes,omitempty"`
}

// UI holds branding preferences edited from the console.
type UI struct {
	Title    string `yaml:"title,omitempty" json:"title,omitempty"`
	Accent   string `yaml:"accent,omitempty" json:"accent,omitempty"`
	LogoText string `yaml:"logo_text,omitempty" json:"logo_text,omitempty"`
}

// Telemetry controls error capture and retention.
type Telemetry struct {
	Enabled       *bool  `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	File          string `yaml:"file,omitempty" json:"file,omitempty"`
	MaxEntries    int    `yaml:"max_entries,omitempty" json:"max_entries,omitempty"`
	MaxFileMB     int    `yaml:"max_file_mb,omitempty" json:"max_file_mb,omitempty"`
	Capture4xx    bool   `yaml:"capture_4xx,omitempty" json:"capture_4xx,omitempty"`
	RetentionDays int    `yaml:"retention_days,omitempty" json:"retention_days,omitempty"`
}

// Gateway configures listeners and process-wide behaviour.
type Gateway struct {
	ProxyListen       string   `yaml:"proxy_listen" json:"proxy_listen"`
	AdminListen       string   `yaml:"admin_listen" json:"admin_listen"`
	ProxyTLS          *TLS     `yaml:"proxy_tls,omitempty" json:"proxy_tls,omitempty"`
	AdminTLS          *TLS     `yaml:"admin_tls,omitempty" json:"admin_tls,omitempty"`
	HTTP2             *bool    `yaml:"http2,omitempty" json:"http2,omitempty"`
	ReadHeaderTimeout Duration `yaml:"read_header_timeout,omitempty" json:"read_header_timeout,omitempty"`
	ReadTimeout       Duration `yaml:"read_timeout,omitempty" json:"read_timeout,omitempty"`
	WriteTimeout      Duration `yaml:"write_timeout,omitempty" json:"write_timeout,omitempty"`
	IdleTimeout       Duration `yaml:"idle_timeout,omitempty" json:"idle_timeout,omitempty"`
	ShutdownTimeout   Duration `yaml:"shutdown_timeout,omitempty" json:"shutdown_timeout,omitempty"`
	MaxHeaderBytes    int      `yaml:"max_header_bytes,omitempty" json:"max_header_bytes,omitempty"`
	MaxBodyBytes      int64    `yaml:"max_body_bytes,omitempty" json:"max_body_bytes,omitempty"`
	MaxRequestBytes   int64    `yaml:"max_request_bytes,omitempty" json:"max_request_bytes,omitempty"`
	MaxInFlight       int      `yaml:"max_in_flight,omitempty" json:"max_in_flight,omitempty"`
	AccessLog         *bool    `yaml:"access_log,omitempty" json:"access_log,omitempty"`
	RequestIDHeader   string   `yaml:"request_id_header,omitempty" json:"request_id_header,omitempty"`
	ServerHeader      string   `yaml:"server_header,omitempty" json:"server_header,omitempty"`
	TrustedProxies    []string `yaml:"trusted_proxies,omitempty" json:"trusted_proxies,omitempty"`
	InsecureUpstreams bool     `yaml:"insecure_upstreams,omitempty" json:"insecure_upstreams,omitempty"`
}

// TLS configures a listener or upstream TLS settings.
type TLS struct {
	CertFile   string `yaml:"cert_file" json:"cert_file"`
	KeyFile    string `yaml:"key_file" json:"key_file"`
	ClientCA   string `yaml:"client_ca,omitempty" json:"client_ca,omitempty"`
	ClientCRL  string `yaml:"client_crl,omitempty" json:"client_crl,omitempty"`
	MinVersion string `yaml:"min_version,omitempty" json:"min_version,omitempty"`
}

// Admin configures the control plane API.
type Admin struct {
	Token           string       `yaml:"token,omitempty" json:"token,omitempty"`
	AllowInsecure   bool         `yaml:"allow_insecure,omitempty" json:"allow_insecure,omitempty"`
	CORSOrigins     []string     `yaml:"cors_origins,omitempty" json:"cors_origins,omitempty"`
	Disabled        bool         `yaml:"disabled,omitempty" json:"disabled,omitempty"`
	Tokens          []AdminToken `yaml:"tokens,omitempty" json:"tokens,omitempty"`
	RequireApproval bool         `yaml:"require_approval,omitempty" json:"require_approval,omitempty"`
	AuditFile       string       `yaml:"audit_file,omitempty" json:"audit_file,omitempty"`
	OIDC            *AdminOIDC   `yaml:"oidc,omitempty" json:"oidc,omitempty"`
}

// AdminToken is a named static control-plane credential with a role.
type AdminToken struct {
	Name  string `yaml:"name" json:"name"`
	Token string `yaml:"token,omitempty" json:"token,omitempty"`
	Role  string `yaml:"role,omitempty" json:"role,omitempty"`
}

// AdminOIDC configures bearer JWT authentication against an OIDC provider for
// the control plane. MFA is enforced by requiring an ACR/AMR claim.
type AdminOIDC struct {
	Issuer       string            `yaml:"issuer" json:"issuer"`
	Audience     string            `yaml:"audience" json:"audience"`
	JWKSURL      string            `yaml:"jwks_url" json:"jwks_url"`
	RolesClaim   string            `yaml:"roles_claim,omitempty" json:"roles_claim,omitempty"`
	SubjectClaim string            `yaml:"subject_claim,omitempty" json:"subject_claim,omitempty"`
	RequireMFA   bool              `yaml:"require_mfa,omitempty" json:"require_mfa,omitempty"`
	MFAACRValues []string          `yaml:"mfa_acr_values,omitempty" json:"mfa_acr_values,omitempty"`
	Roles        map[string]string `yaml:"roles,omitempty" json:"roles,omitempty"`
}

// Redis configures the optional shared Redis used by rate limiting and caching.
type Redis struct {
	URL      string   `yaml:"url" json:"url"`
	Password string   `yaml:"password,omitempty" json:"password,omitempty"`
	DB       int      `yaml:"db,omitempty" json:"db,omitempty"`
	Prefix   string   `yaml:"prefix,omitempty" json:"prefix,omitempty"`
	Timeout  Duration `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	PoolSize int      `yaml:"pool_size,omitempty" json:"pool_size,omitempty"`
}

// Service is an upstream application.
type Service struct {
	Name           string   `yaml:"name" json:"name"`
	URL            string   `yaml:"url,omitempty" json:"url,omitempty"`
	Protocol       string   `yaml:"protocol,omitempty" json:"protocol,omitempty"`
	Host           string   `yaml:"host,omitempty" json:"host,omitempty"`
	Port           int      `yaml:"port,omitempty" json:"port,omitempty"`
	Path           string   `yaml:"path,omitempty" json:"path,omitempty"`
	Upstream       string   `yaml:"upstream,omitempty" json:"upstream,omitempty"`
	Retries        int      `yaml:"retries,omitempty" json:"retries,omitempty"`
	ConnectTimeout Duration `yaml:"connect_timeout,omitempty" json:"connect_timeout,omitempty"`
	ReadTimeout    Duration `yaml:"read_timeout,omitempty" json:"read_timeout,omitempty"`
	WriteTimeout   Duration `yaml:"write_timeout,omitempty" json:"write_timeout,omitempty"`
	TLSVerify      *bool    `yaml:"tls_verify,omitempty" json:"tls_verify,omitempty"`
	Enabled        *bool    `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	Tags           []string `yaml:"tags,omitempty" json:"tags,omitempty"`
	Plugins        []Plugin `yaml:"plugins,omitempty" json:"plugins,omitempty"`
}

// Upstream is a load-balanced set of targets.
type Upstream struct {
	Name         string        `yaml:"name" json:"name"`
	Algorithm    string        `yaml:"algorithm,omitempty" json:"algorithm,omitempty"`
	HashOn       string        `yaml:"hash_on,omitempty" json:"hash_on,omitempty"`
	FailOpen     bool          `yaml:"fail_open,omitempty" json:"fail_open,omitempty"`
	Targets      []Target      `yaml:"targets" json:"targets"`
	HealthChecks *HealthChecks `yaml:"health_checks,omitempty" json:"health_checks,omitempty"`
	Tags         []string      `yaml:"tags,omitempty" json:"tags,omitempty"`
}

// Target is a single upstream address.
type Target struct {
	URL    string   `yaml:"url" json:"url"`
	Weight int      `yaml:"weight,omitempty" json:"weight,omitempty"`
	Tags   []string `yaml:"tags,omitempty" json:"tags,omitempty"`
}

// HealthChecks groups active and passive checks.
type HealthChecks struct {
	Active  *ActiveHealth  `yaml:"active,omitempty" json:"active,omitempty"`
	Passive *PassiveHealth `yaml:"passive,omitempty" json:"passive,omitempty"`
}

// ActiveHealth periodically probes every target.
type ActiveHealth struct {
	Path               string   `yaml:"path,omitempty" json:"path,omitempty"`
	Interval           Duration `yaml:"interval,omitempty" json:"interval,omitempty"`
	Timeout            Duration `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	HealthyThreshold   int      `yaml:"healthy_threshold,omitempty" json:"healthy_threshold,omitempty"`
	UnhealthyThreshold int      `yaml:"unhealthy_threshold,omitempty" json:"unhealthy_threshold,omitempty"`
	StatusCodes        []int    `yaml:"status_codes,omitempty" json:"status_codes,omitempty"`
}

// PassiveHealth ejects targets based on live traffic.
type PassiveHealth struct {
	HealthyThreshold   int      `yaml:"healthy_threshold,omitempty" json:"healthy_threshold,omitempty"`
	UnhealthyThreshold int      `yaml:"unhealthy_threshold,omitempty" json:"unhealthy_threshold,omitempty"`
	Timeout            Duration `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	StatusCodes        []int    `yaml:"status_codes,omitempty" json:"status_codes,omitempty"`
}

// Route maps incoming requests to a service.
type Route struct {
	Name          string              `yaml:"name" json:"name"`
	Service       string              `yaml:"service" json:"service"`
	Protocols     []string            `yaml:"protocols,omitempty" json:"protocols,omitempty"`
	Methods       []string            `yaml:"methods,omitempty" json:"methods,omitempty"`
	Hosts         []string            `yaml:"hosts,omitempty" json:"hosts,omitempty"`
	Paths         []string            `yaml:"paths,omitempty" json:"paths,omitempty"`
	Headers       map[string][]string `yaml:"headers,omitempty" json:"headers,omitempty"`
	StripPath     *bool               `yaml:"strip_path,omitempty" json:"strip_path,omitempty"`
	PreserveHost  bool                `yaml:"preserve_host,omitempty" json:"preserve_host,omitempty"`
	RegexPriority int                 `yaml:"regex_priority,omitempty" json:"regex_priority,omitempty"`
	Priority      int                 `yaml:"priority,omitempty" json:"priority,omitempty"`
	Visibility    string              `yaml:"visibility,omitempty" json:"visibility,omitempty"`
	Enabled       *bool               `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	Tags          []string            `yaml:"tags,omitempty" json:"tags,omitempty"`
	Plugins       []Plugin            `yaml:"plugins,omitempty" json:"plugins,omitempty"`
}

// Plugin attaches a plugin implementation to a scope.
type Plugin struct {
	Name    string         `yaml:"name" json:"name"`
	Enabled *bool          `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	Config  map[string]any `yaml:"config,omitempty" json:"config,omitempty"`
	Tags    []string       `yaml:"tags,omitempty" json:"tags,omitempty"`
}

// Consumer identifies the caller of an authenticated request.
type Consumer struct {
	Username  string      `yaml:"username" json:"username"`
	CustomID  string      `yaml:"custom_id,omitempty" json:"custom_id,omitempty"`
	Tags      []string    `yaml:"tags,omitempty" json:"tags,omitempty"`
	KeyAuth   []string    `yaml:"key_auth,omitempty" json:"key_auth,omitempty"`
	BasicAuth []BasicCred `yaml:"basic_auth,omitempty" json:"basic_auth,omitempty"`
	JWT       []JWTSecret `yaml:"jwt,omitempty" json:"jwt,omitempty"`
	HMAC      []HMACCred  `yaml:"hmac,omitempty" json:"hmac,omitempty"`
	Plugins   []Plugin    `yaml:"plugins,omitempty" json:"plugins,omitempty"`
}

// HMACCred is a service-to-service signing credential.
type HMACCred struct {
	KeyID  string `yaml:"key_id" json:"key_id"`
	Secret string `yaml:"secret" json:"secret"`
}

// BasicCred is a username/password credential.
type BasicCred struct {
	Username string `yaml:"username" json:"username"`
	Password string `yaml:"password" json:"password"`
}

// JWTSecret binds a JWT issuer/key to a consumer.
type JWTSecret struct {
	Key       string `yaml:"key" json:"key"`
	Secret    string `yaml:"secret,omitempty" json:"secret,omitempty"`
	PublicKey string `yaml:"public_key,omitempty" json:"public_key,omitempty"`
	Algorithm string `yaml:"algorithm,omitempty" json:"algorithm,omitempty"`
}

// Default returns a configuration with production-safe defaults.
func Default() *Config {
	return &Config{
		Version: "1",
		Gateway: Gateway{
			ProxyListen:       ":8080",
			AdminListen:       "127.0.0.1:8001",
			ReadHeaderTimeout: Duration(10 * time.Second),
			ReadTimeout:       Duration(60 * time.Second),
			WriteTimeout:      Duration(60 * time.Second),
			IdleTimeout:       Duration(120 * time.Second),
			ShutdownTimeout:   Duration(15 * time.Second),
			MaxHeaderBytes:    1 << 20,
			MaxBodyBytes:      10 << 20,
			RequestIDHeader:   "X-Request-Id",
			ServerHeader:      "olhy-gateway",
		},
		Admin: Admin{},
	}
}

// ApplyDefaults fills unset fields without overriding explicit zero values
// where a zero is meaningful. It is idempotent.
func (c *Config) ApplyDefaults() {
	if c.Version == "" {
		c.Version = "1"
	}
	g := &c.Gateway
	if g.ProxyListen == "" {
		g.ProxyListen = ":8080"
	}
	if g.AdminListen == "" {
		g.AdminListen = "127.0.0.1:8001"
	}
	if g.ReadHeaderTimeout == 0 {
		g.ReadHeaderTimeout = Duration(10 * time.Second)
	}
	if g.ReadTimeout == 0 {
		g.ReadTimeout = Duration(60 * time.Second)
	}
	if g.WriteTimeout == 0 {
		g.WriteTimeout = Duration(60 * time.Second)
	}
	if g.IdleTimeout == 0 {
		g.IdleTimeout = Duration(120 * time.Second)
	}
	if g.ShutdownTimeout == 0 {
		g.ShutdownTimeout = Duration(15 * time.Second)
	}
	if g.MaxHeaderBytes == 0 {
		g.MaxHeaderBytes = 1 << 20
	}
	if g.MaxBodyBytes == 0 {
		g.MaxBodyBytes = 10 << 20
	}
	if g.MaxRequestBytes == 0 {
		g.MaxRequestBytes = 10 << 20
	}
	if g.RequestIDHeader == "" {
		g.RequestIDHeader = "X-Request-Id"
	}
	if g.ServerHeader == "" {
		g.ServerHeader = "olhy-gateway"
	}
	if c.UI.Title == "" {
		c.UI.Title = "Olhy Gateway"
	}
	if c.UI.LogoText == "" {
		c.UI.LogoText = "OLHY"
	}
	if c.UI.Accent == "" {
		c.UI.Accent = "#0b6b4f"
	}
	if c.Telemetry.Enabled == nil {
		on := true
		c.Telemetry.Enabled = &on
	}
	if c.Telemetry.MaxEntries <= 0 {
		c.Telemetry.MaxEntries = 1000
	}
	if c.Telemetry.MaxFileMB <= 0 {
		c.Telemetry.MaxFileMB = 16
	}
	for i := range c.Routes {
		if c.Routes[i].Visibility == "" {
			c.Routes[i].Visibility = "public"
		}
	}
	if c.Redis != nil {
		if c.Redis.Timeout == 0 {
			c.Redis.Timeout = Duration(2 * time.Second)
		}
		if c.Redis.Prefix == "" {
			c.Redis.Prefix = "olhy-gateway"
		}
		if c.Redis.PoolSize <= 0 {
			c.Redis.PoolSize = 32
		}
	}
	for i := range c.Upstreams {
		u := &c.Upstreams[i]
		if u.Algorithm == "" {
			u.Algorithm = "round_robin"
		}
		for j := range u.Targets {
			if u.Targets[j].Weight <= 0 {
				u.Targets[j].Weight = 100
			}
		}
		if u.HealthChecks != nil {
			if a := u.HealthChecks.Active; a != nil {
				if a.Path == "" {
					a.Path = "/"
				}
				if a.Interval == 0 {
					a.Interval = Duration(10 * time.Second)
				}
				if a.Timeout == 0 {
					a.Timeout = Duration(2 * time.Second)
				}
				if a.HealthyThreshold <= 0 {
					a.HealthyThreshold = 2
				}
				if a.UnhealthyThreshold <= 0 {
					a.UnhealthyThreshold = 3
				}
			}
			if p := u.HealthChecks.Passive; p != nil {
				if p.HealthyThreshold <= 0 {
					p.HealthyThreshold = 2
				}
				if p.UnhealthyThreshold <= 0 {
					p.UnhealthyThreshold = 5
				}
				if p.Timeout == 0 {
					p.Timeout = Duration(30 * time.Second)
				}
			}
		}
	}
	for i := range c.Services {
		s := &c.Services[i]
		if s.Protocol == "" {
			s.Protocol = "http"
		}
		if s.Retries <= 0 {
			s.Retries = 2
		}
		if s.ConnectTimeout == 0 {
			s.ConnectTimeout = Duration(5 * time.Second)
		}
		if s.ReadTimeout == 0 {
			s.ReadTimeout = Duration(60 * time.Second)
		}
		if s.WriteTimeout == 0 {
			s.WriteTimeout = Duration(60 * time.Second)
		}
	}
	for i := range c.Consumers {
		for j := range c.Consumers[i].JWT {
			if c.Consumers[i].JWT[j].Algorithm == "" {
				c.Consumers[i].JWT[j].Algorithm = "HS256"
			}
		}
	}
}

// Clone returns a deep copy via JSON round-trip.
func (c *Config) Clone() (*Config, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	var out Config
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ApplyEnv overrides secrets and endpoints from the environment. It is called
// once at process start, never on admin config writes. *_FILE variables follow
// the container secret convention and take precedence over plain variables.
func (c *Config) ApplyEnv() {
	if v := envSecret("OLHY_ADMIN_TOKEN", "OLHY_ADMIN_TOKEN_FILE"); v != "" {
		c.Admin.Token = v
	}
	if v := os.Getenv("OLHY_PROXY_LISTEN"); v != "" {
		c.Gateway.ProxyListen = v
	}
	if v := os.Getenv("OLHY_ADMIN_LISTEN"); v != "" {
		c.Gateway.AdminListen = v
	}
	if v := envSecret("OLHY_REDIS_PASSWORD", "OLHY_REDIS_PASSWORD_FILE"); v != "" {
		if c.Redis == nil {
			c.Redis = &Redis{}
		}
		c.Redis.Password = v
	}
	if v := os.Getenv("OLHY_REDIS_URL"); v != "" {
		if c.Redis == nil {
			c.Redis = &Redis{}
		}
		c.Redis.URL = v
	}
	if v := os.Getenv("OLHY_ADMIN_AUDIT_FILE"); v != "" {
		c.Admin.AuditFile = v
	}
}

// envSecret resolves a secret from a *_FILE path (preferred for secret mounts)
// or the plain environment variable.
func envSecret(plain, fileVar string) string {
	if path := strings.TrimSpace(os.Getenv(fileVar)); path != "" {
		// #nosec G304,G703 -- secret mount path is controlled by the operator.
		if raw, err := os.ReadFile(path); err == nil {
			if v := strings.TrimSpace(string(raw)); v != "" {
				return v
			}
		}
		return ""
	}
	return os.Getenv(plain)
}

// ServiceByName returns a pointer to a service or nil.
func (c *Config) ServiceByName(name string) *Service {
	for i := range c.Services {
		if c.Services[i].Name == name {
			return &c.Services[i]
		}
	}
	return nil
}

// UpstreamByName returns a pointer to an upstream or nil.
func (c *Config) UpstreamByName(name string) *Upstream {
	for i := range c.Upstreams {
		if c.Upstreams[i].Name == name {
			return &c.Upstreams[i]
		}
	}
	return nil
}

// ConsumerByName returns a pointer to a consumer or nil.
func (c *Config) ConsumerByName(name string) *Consumer {
	for i := range c.Consumers {
		if c.Consumers[i].Username == name {
			return &c.Consumers[i]
		}
	}
	return nil
}

// RouteByName returns a pointer to a route or nil.
func (c *Config) RouteByName(name string) *Route {
	for i := range c.Routes {
		if c.Routes[i].Name == name {
			return &c.Routes[i]
		}
	}
	return nil
}

// IsEnabled reports whether an entity with an optional enabled flag is on.
func IsEnabled(enabled *bool) bool { return enabled == nil || *enabled }

// StripPath reports whether a route should strip its matched prefix.
func (r *Route) StripPathEnabled() bool { return r.StripPath == nil || *r.StripPath }

// TargetURLs returns the upstream base URLs declared directly on the service.
func (s *Service) TargetURLs() ([]string, error) {
	if !IsEnabled(s.Enabled) {
		return nil, nil
	}
	if s.Upstream != "" {
		return nil, nil
	}
	if s.URL != "" {
		return []string{s.URL}, nil
	}
	if s.Host == "" {
		return nil, fmt.Errorf("service %q: url, host or upstream is required", s.Name)
	}
	proto := strings.ToLower(s.Protocol)
	if proto == "" {
		proto = "http"
	}
	port := s.Port
	if port == 0 {
		if proto == "https" {
			port = 443
		} else {
			port = 80
		}
	}
	host := strings.Trim(s.Host, "[]")
	u := url.URL{Scheme: proto, Host: net.JoinHostPort(host, strconv.Itoa(port)), Path: s.Path}
	return []string{u.String()}, nil
}

// Validate checks structural integrity and returns every problem found.
func (c *Config) Validate() error {
	var issues []string
	add := func(format string, args ...any) { issues = append(issues, fmt.Sprintf(format, args...)) }

	if c.Admin.AllowInsecure && !c.Admin.Disabled {
		add("admin.allow_insecure is not supported (fail-closed): configure admin.token, admin.tokens or admin.oidc")
	}
	adminAuthConfigured := c.Admin.Token != "" || len(c.Admin.Tokens) > 0 || c.Admin.OIDC != nil
	if !c.Admin.Disabled && !adminAuthConfigured {
		add("admin.token is required (set OLHY_ADMIN_TOKEN) when admin is enabled, unless admin.tokens or admin.oidc is configured")
	}
	tokenNames := map[string]bool{}
	if c.Admin.Token != "" {
		tokenNames["default"] = true
	}
	for _, t := range c.Admin.Tokens {
		name := strings.TrimSpace(t.Name)
		if name == "" {
			add("admin.tokens: name is required")
		} else if tokenNames[name] {
			add("admin.tokens: duplicate name %q", name)
		}
		tokenNames[name] = true
		if strings.TrimSpace(t.Token) == "" {
			add("admin token %q: secret is required", name)
		}
		switch t.Role {
		case "viewer", "operator", "admin":
		default:
			add("admin token %q: role must be viewer, operator or admin", name)
		}
	}
	if c.Admin.OIDC != nil {
		o := c.Admin.OIDC
		if o.Issuer == "" || o.Audience == "" || o.JWKSURL == "" {
			add("admin.oidc: issuer, audience and jwks_url are required")
		}
		if len(o.Roles) == 0 {
			add("admin.oidc.roles: at least one role mapping is required")
		}
		for claim, role := range o.Roles {
			switch role {
			case "viewer", "operator", "admin":
			default:
				add("admin.oidc.roles[%q]: role must be viewer, operator or admin", claim)
			}
		}
	}
	if c.Telemetry.RetentionDays < 0 {
		add("telemetry.retention_days cannot be negative")
	}
	validateListen := func(field, addr string) {
		if addr == "" {
			add("%s is required", field)
			return
		}
		_, port, err := net.SplitHostPort(addr)
		if err != nil {
			add("%s %q is not a valid host:port", field, addr)
			return
		}
		if _, err := strconv.Atoi(port); err != nil {
			add("%s %q has a non numeric port", field, addr)
		}
	}
	validateListen("gateway.proxy_listen", c.Gateway.ProxyListen)
	if !c.Admin.Disabled {
		validateListen("gateway.admin_listen", c.Gateway.AdminListen)
	}
	for _, t := range []*TLS{c.Gateway.ProxyTLS, c.Gateway.AdminTLS} {
		if t == nil {
			continue
		}
		if t.CertFile == "" || t.KeyFile == "" {
			add("tls.cert_file and tls.key_file are required")
		}
		if t.ClientCRL != "" && t.ClientCA == "" {
			add("tls.client_crl requires tls.client_ca")
		}
	}
	if c.Redis != nil && c.Redis.URL != "" {
		if _, err := url.Parse(c.Redis.URL); err != nil {
			add("redis.url is invalid: %v", err)
		}
	}
	if c.UI.Accent != "" {
		if !accentPattern.MatchString(c.UI.Accent) {
			add("ui.accent must be a hex color like #0b6b4f")
		}
	}
	if len([]rune(c.UI.Title)) > 120 {
		add("ui.title must be at most 120 characters")
	}
	if len([]rune(c.UI.LogoText)) > 32 {
		add("ui.logo_text must be at most 32 characters")
	}
	if c.Telemetry.File != "" && c.Telemetry.MaxFileMB <= 0 {
		add("telemetry.max_file_mb must be greater than zero")
	}

	serviceNames := map[string]bool{}
	for _, s := range c.Services {
		if s.Name == "" {
			add("service with empty name")
			continue
		}
		if serviceNames[s.Name] {
			add("duplicate service name %q", s.Name)
		}
		serviceNames[s.Name] = true
		if s.URL != "" {
			u, err := url.Parse(s.URL)
			if err != nil || u.Scheme == "" || u.Host == "" {
				add("service %q: invalid url %q", s.Name, s.URL)
			} else if u.Scheme != "http" && u.Scheme != "https" {
				add("service %q: url scheme must be http or https", s.Name)
			}
		} else if s.Upstream == "" {
			if s.Host == "" {
				add("service %q: url, host or upstream is required", s.Name)
			}
			if s.Protocol != "" && s.Protocol != "http" && s.Protocol != "https" {
				add("service %q: protocol must be http or https", s.Name)
			}
			if s.Port < 0 || s.Port > 65535 {
				add("service %q: port out of range", s.Name)
			}
		}
		if s.Path != "" && !strings.HasPrefix(s.Path, "/") {
			add("service %q: path must start with /", s.Name)
		}
		for _, p := range s.Plugins {
			validatePlugin(add, "service "+s.Name, p)
		}
	}

	upstreamNames := map[string]bool{}
	for _, u := range c.Upstreams {
		if u.Name == "" {
			add("upstream with empty name")
			continue
		}
		if upstreamNames[u.Name] {
			add("duplicate upstream name %q", u.Name)
		}
		upstreamNames[u.Name] = true
		if len(u.Targets) == 0 {
			add("upstream %q has no targets", u.Name)
		}
		for _, t := range u.Targets {
			parsed, err := url.Parse(t.URL)
			if err != nil || parsed.Scheme == "" || parsed.Host == "" {
				add("upstream %q: invalid target %q", u.Name, t.URL)
				continue
			}
			if parsed.Scheme != "http" && parsed.Scheme != "https" {
				add("upstream %q: target %q must use http or https", u.Name, t.URL)
			}
			if t.Weight < 0 {
				add("upstream %q: target %q has negative weight", u.Name, t.URL)
			}
		}
		switch u.Algorithm {
		case "", "round_robin", "weighted_round_robin", "least_connections", "random", "consistent_hash", "ip_hash":
		default:
			add("upstream %q: unknown algorithm %q", u.Name, u.Algorithm)
		}
	}
	for _, s := range c.Services {
		if s.Upstream != "" && !upstreamNames[s.Upstream] {
			add("service %q references unknown upstream %q", s.Name, s.Upstream)
		}
	}

	routeNames := map[string]bool{}
	for _, r := range c.Routes {
		if r.Name == "" {
			add("route with empty name")
			continue
		}
		if routeNames[r.Name] {
			add("duplicate route name %q", r.Name)
		}
		routeNames[r.Name] = true
		if r.Service == "" {
			add("route %q: service is required", r.Name)
		} else if !serviceNames[r.Service] {
			add("route %q references unknown service %q", r.Name, r.Service)
		}
		if len(r.Paths) == 0 && len(r.Hosts) == 0 {
			add("route %q: at least one path or host is required", r.Name)
		}
		for _, p := range r.Paths {
			if err := validatePathPattern(p); err != nil {
				add("route %q: %v", r.Name, err)
			}
		}
		for _, h := range r.Hosts {
			if err := validateHostPattern(h); err != nil {
				add("route %q: %v", r.Name, err)
			}
		}
		for _, m := range r.Methods {
			switch strings.ToUpper(m) {
			case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "TRACE", "CONNECT":
			default:
				add("route %q: invalid method %q", r.Name, m)
			}
		}
		switch r.Visibility {
		case "", "public", "private":
		default:
			add("route %q: visibility must be public or private", r.Name)
		}
		for _, h := range r.Headers {
			if len(h) == 0 {
				add("route %q: header matcher with no values", r.Name)
			}
		}
		for _, p := range r.Plugins {
			validatePlugin(add, "route "+r.Name, p)
		}
	}

	consumerNames := map[string]bool{}
	for _, c := range c.Consumers {
		if c.Username == "" {
			add("consumer with empty username")
			continue
		}
		if consumerNames[c.Username] {
			add("duplicate consumer username %q", c.Username)
		}
		consumerNames[c.Username] = true
		for _, k := range c.KeyAuth {
			if strings.TrimSpace(k) == "" {
				add("consumer %q: empty key_auth value", c.Username)
			}
		}
		for _, b := range c.BasicAuth {
			if b.Username == "" {
				add("consumer %q: basic_auth username is required", c.Username)
			}
			if b.Password == "" {
				add("consumer %q: basic_auth password is required", c.Username)
			}
		}
		for _, j := range c.JWT {
			if j.Key == "" {
				add("consumer %q: jwt key is required", c.Username)
			}
			if j.Secret == "" && j.PublicKey == "" {
				add("consumer %q: jwt secret or public_key is required", c.Username)
			}
		}
		for _, h := range c.HMAC {
			if h.KeyID == "" {
				add("consumer %q: hmac key_id is required", c.Username)
			}
			if h.Secret == "" {
				add("consumer %q: hmac secret is required", c.Username)
			}
		}
		for _, p := range c.Plugins {
			validatePlugin(add, "consumer "+c.Username, p)
		}
	}
	for _, p := range c.Plugins {
		validatePlugin(add, "global", p)
	}

	if len(issues) > 0 {
		return &ValidationError{Issues: issues}
	}
	return nil
}

func validatePlugin(add func(string, ...any), scope string, p Plugin) {
	if strings.TrimSpace(p.Name) == "" {
		add("%s: plugin with empty name", scope)
	}
}

func validatePathPattern(p string) error {
	if p == "" {
		return errors.New("empty path")
	}
	if strings.HasPrefix(p, "~") {
		if strings.TrimSpace(strings.TrimPrefix(p, "~")) == "" {
			return fmt.Errorf("empty regex path")
		}
		return nil
	}
	if strings.HasPrefix(p, "=") {
		if !strings.HasPrefix(strings.TrimPrefix(p, "="), "/") {
			return fmt.Errorf("exact path %q must start with /", p)
		}
		return nil
	}
	if !strings.HasPrefix(p, "/") {
		return fmt.Errorf("path %q must start with /, = or ~", p)
	}
	return nil
}

func validateHostPattern(h string) error {
	if h == "" {
		return errors.New("empty host")
	}
	if strings.Contains(h, "://") || strings.ContainsAny(h, "/ ") {
		return fmt.Errorf("invalid host %q", h)
	}
	host := h
	if i := strings.LastIndex(host, ":"); i >= 0 {
		// allow host:port patterns
		port := host[i+1:]
		if _, err := strconv.Atoi(port); err != nil {
			return fmt.Errorf("invalid host %q", h)
		}
		host = host[:i]
	}
	if host == "*" {
		return nil
	}
	if strings.HasPrefix(host, "*.") {
		host = strings.TrimPrefix(host, "*.")
	}
	if host == "" {
		return fmt.Errorf("invalid host %q", h)
	}
	for _, r := range host {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '.' || r == '_' {
			continue
		}
		return fmt.Errorf("invalid host %q", h)
	}
	return nil
}

// ValidationError aggregates configuration problems.
type ValidationError struct {
	Issues []string
}

func (e *ValidationError) Error() string {
	if len(e.Issues) == 1 {
		return "invalid configuration: " + e.Issues[0]
	}
	return fmt.Sprintf("invalid configuration (%d issues):\n  - %s", len(e.Issues), strings.Join(e.Issues, "\n  - "))
}
