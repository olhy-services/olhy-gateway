// Package admin implements the control plane HTTP API and the embedded web
// console.
package admin

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/audit"
	"github.com/olhy-services/olhy-gateway/internal/config"
	"github.com/olhy-services/olhy-gateway/internal/control"
	"github.com/olhy-services/olhy-gateway/internal/jwt"
	"github.com/olhy-services/olhy-gateway/internal/metrics"
	"github.com/olhy-services/olhy-gateway/internal/runtime"
	"github.com/olhy-services/olhy-gateway/internal/telemetry"
	"github.com/olhy-services/olhy-gateway/internal/version"
)

//go:embed web
var webFiles embed.FS

// Server is the admin control plane.
type Server struct {
	Control   *control.Controller
	Runtime   *runtime.Manager
	Telemetry *telemetry.Store
	Metrics   *metrics.Metrics
	Logger    *slog.Logger
	Version   string

	limiter *authLimiter
	assets  http.Handler

	// Audit is the control-plane hash-chained journal. main() points it at a
	// persistent file; tests and embedded use get an in-memory journal.
	Audit *audit.Store

	oidcMu    sync.Mutex
	oidcCache map[string]*jwt.Verifier

	changeMu  sync.Mutex
	changes   map[string]*pendingChange
	changeSeq uint64
}

// New creates the admin server.
func New(c *control.Controller, rm *runtime.Manager, tel *telemetry.Store, m *metrics.Metrics, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	sub, err := fs.Sub(webFiles, "web")
	var assets http.Handler
	if err == nil {
		assets = http.FileServer(http.FS(sub))
	}
	journal, _ := audit.Open("")
	return &Server{
		Control:   c,
		Runtime:   rm,
		Telemetry: tel,
		Metrics:   m,
		Logger:    log,
		Version:   version.String(),
		limiter:   newAuthLimiter(30, time.Minute),
		assets:    assets,
		Audit:     journal,
		changes:   map[string]*pendingChange{},
	}
}

// Handler returns the complete admin HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/ready", s.handleReady)
	mux.Handle("/metrics", s.requireAuth(http.HandlerFunc(s.handleMetrics)))
	mux.HandleFunc("/api/v1/public/ui", s.handlePublicUI)
	mux.Handle("/api/v1/", s.requireAuth(s.apiMux()))
	mux.HandleFunc("/", s.handleUI)
	return s.secure(s.cors(mux))
}

func (s *Server) apiMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/overview", s.requireRole(RoleViewer, s.handleOverview))
	mux.HandleFunc("GET /api/v1/status", s.requireRole(RoleViewer, s.handleStatus))
	mux.HandleFunc("GET /api/v1/config", s.requireRole(RoleViewer, s.handleGetConfig))
	mux.HandleFunc("PUT /api/v1/config", s.requireRole(RoleOperator, s.handlePutConfig))
	mux.HandleFunc("POST /api/v1/config", s.requireRole(RoleOperator, s.handlePutConfig))
	mux.HandleFunc("POST /api/v1/config/validate", s.requireRole(RoleOperator, s.handleValidateConfig))
	mux.HandleFunc("POST /api/v1/config/reload", s.requireRole(RoleOperator, s.handleReload))
	mux.HandleFunc("GET /api/v1/config/export", s.requireRole(RoleViewer, s.handleExportConfig))
	mux.HandleFunc("GET /api/v1/config/history", s.requireRole(RoleViewer, s.handleConfigHistory))
	mux.HandleFunc("GET /api/v1/config/history/{id}", s.requireRole(RoleOperator, s.handleConfigVersion))
	mux.HandleFunc("POST /api/v1/config/rollback/{id}", s.requireRole(RoleAdmin, s.handleRollback))
	mux.HandleFunc("GET /api/v1/config/changes", s.requireRole(RoleViewer, s.handleListChanges))
	mux.HandleFunc("POST /api/v1/config/changes/{id}/approve", s.requireRole(RoleOperator, s.handleApproveChange))
	mux.HandleFunc("POST /api/v1/config/changes/{id}/reject", s.requireRole(RoleOperator, s.handleRejectChange))
	mux.HandleFunc("GET /api/v1/routes", s.requireRole(RoleViewer, s.handleRoutes))
	mux.HandleFunc("GET /api/v1/services", s.requireRole(RoleViewer, s.handleServices))
	mux.HandleFunc("GET /api/v1/upstreams", s.requireRole(RoleViewer, s.handleUpstreams))
	mux.HandleFunc("GET /api/v1/consumers", s.requireRole(RoleViewer, s.handleConsumers))
	mux.HandleFunc("GET /api/v1/plugins", s.requireRole(RoleViewer, s.handlePlugins))
	mux.HandleFunc("GET /api/v1/telemetry/errors", s.requireRole(RoleViewer, s.handleTelemetryList))
	mux.HandleFunc("GET /api/v1/telemetry/errors/{id}", s.requireRole(RoleViewer, s.handleTelemetryGet))
	mux.HandleFunc("DELETE /api/v1/telemetry/errors", s.requireRole(RoleOperator, s.handleTelemetryClear))
	mux.HandleFunc("GET /api/v1/telemetry/summary", s.requireRole(RoleViewer, s.handleTelemetrySummary))
	mux.HandleFunc("POST /api/v1/ui", s.requireRole(RoleOperator, s.handleSetUI))
	mux.HandleFunc("POST /api/v1/admin/token/rotate", s.requireRole(RoleAdmin, s.handleRotateToken))
	mux.HandleFunc("POST /api/v1/admin/tokens/{name}/rotate", s.requireRole(RoleAdmin, s.handleRotateNamedToken))
	mux.HandleFunc("GET /api/v1/security/jwt/revocations", s.requireRole(RoleViewer, s.handleRevocationList))
	mux.HandleFunc("POST /api/v1/security/jwt/revocations", s.requireRole(RoleOperator, s.handleRevokeJTI))
	mux.HandleFunc("DELETE /api/v1/security/jwt/revocations/{jti}", s.requireRole(RoleOperator, s.handleUnrevokeJTI))
	mux.HandleFunc("GET /api/v1/audit", s.requireRole(RoleAdmin, s.handleAudit))
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	snap := s.Runtime.Current()
	if snap == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "starting"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ready", "build_id": snap.BuildID})
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if s.Metrics == nil {
		http.Error(w, "metrics disabled", http.StatusNotFound)
		return
	}
	s.Metrics.Handler().ServeHTTP(w, r)
}

func (s *Server) handleUI(w http.ResponseWriter, r *http.Request) {
	if s.assets == nil {
		http.Error(w, "console unavailable", http.StatusServiceUnavailable)
		return
	}
	clean := path.Clean(r.URL.Path)
	if clean == "/" || clean == "." {
		s.serveIndex(w, r)
		return
	}
	clean = strings.TrimPrefix(clean, "/")
	if strings.Contains(clean, "..") {
		http.NotFound(w, r)
		return
	}
	if _, err := fs.Stat(mustSub(webFiles, "web"), clean); err != nil {
		s.serveIndex(w, r)
		return
	}
	if ext := path.Ext(clean); ext != "" {
		if ct := mime.TypeByExtension(ext); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
	}
	if strings.HasSuffix(clean, ".js") || strings.HasSuffix(clean, ".css") || strings.HasSuffix(clean, ".svg") {
		w.Header().Set("Cache-Control", "public, max-age=300")
	}
	http.StripPrefix("/", s.assets).ServeHTTP(w, r)
}

func (s *Server) serveIndex(w http.ResponseWriter, r *http.Request) {
	data, err := webFiles.ReadFile("web/index.html")
	if err != nil {
		http.Error(w, "console unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func mustSub(f fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(f, dir)
	if err != nil {
		return f
	}
	return sub
}

func (s *Server) handlePublicUI(w http.ResponseWriter, r *http.Request) {
	cfg := s.Control.CurrentRef()
	resp := map[string]any{
		"title":     "Olhy Gateway",
		"logo_text": "OLHY",
		"accent":    "#0b6b4f",
		"version":   s.Version,
	}
	if cfg != nil {
		resp["title"] = cfg.UI.Title
		resp["logo_text"] = cfg.UI.LogoText
		resp["accent"] = cfg.UI.Accent
		resp["auth_required"] = true
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) adminConfig() *config.Config {
	return s.Control.CurrentRef()
}

func (s *Server) authRequired() bool {
	// Fail-closed: o painel administrativo sempre exige credencial válida.
	return true
}

func (s *Server) validToken(given string) bool {
	cfg := s.adminConfig()
	if cfg == nil || cfg.Admin.Token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(given), []byte(cfg.Admin.Token)) == 1
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.authRequired() {
			next.ServeHTTP(w, r)
			return
		}
		ip := clientIP(r)
		if !s.limiter.allow(ip) {
			w.Header().Set("Retry-After", "60")
			writeError(w, http.StatusTooManyRequests, "too many failed authentication attempts")
			if s.Metrics != nil {
				s.Metrics.AdminAuthFailures.Inc()
			}
			return
		}
		p, ok := s.authenticate(r)
		if !ok {
			s.limiter.fail(ip)
			if s.Metrics != nil {
				s.Metrics.AdminAuthFailures.Inc()
			}
			w.Header().Set("WWW-Authenticate", `Bearer realm="olhy-gateway-admin"`)
			writeError(w, http.StatusUnauthorized, "invalid or missing admin credential")
			return
		}
		s.limiter.success(ip)
		next.ServeHTTP(w, withPrincipal(r, p))
	})
}

func requestToken(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if v := r.Header.Get("X-Admin-Token"); v != "" {
		return v
	}
	return ""
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"version":   s.Version,
		"control":   s.Control.Status(),
		"uptime":    uptime(),
		"auth":      s.authRequired(),
		"telemetry": telemetryEnabled(s.Control.CurrentRef()),
	})
}

func uptime() float64 {
	return time.Since(started).Seconds()
}

var started = time.Now()

func telemetryEnabled(cfg *config.Config) bool {
	if cfg == nil {
		return false
	}
	return cfg.Telemetry.Enabled == nil || *cfg.Telemetry.Enabled
}

func (s *Server) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
		if r.TLS != nil {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/metrics" {
			h.Set("Cache-Control", "no-store")
			h.Set("Pragma", "no-cache")
		}
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/" || strings.HasSuffix(r.URL.Path, ".html") {
			h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; font-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := s.adminConfig()
		origin := r.Header.Get("Origin")
		if cfg != nil && origin != "" && originAllowed(cfg.Admin.CORSOrigins, origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Admin-Token")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Max-Age", "600")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func originAllowed(list []string, origin string) bool {
	for _, allowed := range list {
		if allowed == "*" && origin != "" {
			return true
		}
		if strings.EqualFold(strings.TrimSpace(allowed), origin) {
			return true
		}
	}
	return false
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"error": message, "status": status})
}

func newToken() (string, error) {
	var buf [24]byte
	if _, err := rand.Read(buf[:]); err != nil {
		// Never fall back to a predictable token.
		return "", errors.New("could not read cryptographically secure randomness")
	}
	return hex.EncodeToString(buf[:]), nil
}

// authLimiter throttles failed attempts per client address.
type authLimiter struct {
	mu       sync.Mutex
	limit    int
	window   time.Duration
	attempts map[string]*attemptState
	lastGC   time.Time
}

type attemptState struct {
	count int
	until time.Time
}

func newAuthLimiter(limit int, window time.Duration) *authLimiter {
	return &authLimiter{limit: limit, window: window, attempts: map[string]*attemptState{}, lastGC: time.Now()}
}

func (l *authLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.gcLocked()
	st := l.attempts[ip]
	if st == nil {
		return true
	}
	if time.Now().Before(st.until) && st.count >= l.limit {
		return false
	}
	if time.Now().After(st.until) {
		delete(l.attempts, ip)
	}
	return true
}

func (l *authLimiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	st := l.attempts[ip]
	if st == nil {
		st = &attemptState{}
		l.attempts[ip] = st
	}
	st.count++
	st.until = time.Now().Add(l.window)
}

func (l *authLimiter) success(ip string) {
	l.mu.Lock()
	delete(l.attempts, ip)
	l.mu.Unlock()
}

func (l *authLimiter) gcLocked() {
	if time.Since(l.lastGC) < time.Minute {
		return
	}
	l.lastGC = time.Now()
	now := time.Now()
	for ip, st := range l.attempts {
		if now.After(st.until) {
			delete(l.attempts, ip)
		}
	}
}
