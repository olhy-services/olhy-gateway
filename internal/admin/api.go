package admin

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/balancer"
	"github.com/olhy-services/olhy-gateway/internal/config"
	"github.com/olhy-services/olhy-gateway/internal/health"
	"github.com/olhy-services/olhy-gateway/internal/plugin"
	"github.com/olhy-services/olhy-gateway/internal/telemetry"
)

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	return nil
}

func isHexColor(value string) bool { return hexColor.MatchString(value) }

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	status := s.Control.Status()
	cfg := s.Control.CurrentRef()
	snap := s.Runtime.Current()

	overview := map[string]any{
		"version":   s.Version,
		"status":    status,
		"uptime_s":  uptime(),
		"started":   started,
		"routes":    status.Routes,
		"services":  status.Services,
		"upstreams": status.Upstreams,
		"consumers": status.Consumers,
		"plugins":   status.Plugins,
		"telemetry": s.telemetrySummary(),
	}
	if s.Metrics != nil {
		overview["metrics"] = map[string]any{
			"requests_total":  s.Metrics.TotalRequests(),
			"upstream_errors": s.Metrics.TotalErrors(),
			"in_flight":       s.Metrics.InFlight.Value(),
			"cache_events":    s.Metrics.Cache.Total(),
			"rate_limited":    s.Metrics.RateLimited.Total(),
			"circuit_open":    s.Metrics.CircuitOpen.Total(),
			"config_reloads":  s.Metrics.ConfigReloads.Value(),
			"config_errors":   s.Metrics.ConfigErrors.Value(),
		}
	}
	if snap != nil {
		total, healthy, ejected := targetSummary(snap.Upstreams)
		overview["targets"] = map[string]int{"total": total, "healthy": healthy, "ejected": ejected}
		overview["build_id"] = snap.BuildID
	}
	if cfg != nil {
		overview["auth_required"] = true
	}
	writeJSON(w, http.StatusOK, overview)
}

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.Control.Current()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	tokenConfigured := cfg.Admin.Token != ""
	for _, t := range cfg.Admin.Tokens {
		if t.Token != "" {
			tokenConfigured = true
		}
	}
	redactSecrets(cfg)
	writeJSON(w, http.StatusOK, map[string]any{
		"config":           cfg,
		"token_configured": tokenConfigured,
		"oidc_configured":  cfg.Admin.OIDC != nil,
	})
}

// redactSecrets blanks fields that the controller preserves on save, so the
// console never echoes them back to the browser.
func redactSecrets(cfg *config.Config) {
	cfg.Admin.Token = ""
	for i := range cfg.Admin.Tokens {
		cfg.Admin.Tokens[i].Token = ""
	}
	if cfg.Redis != nil {
		cfg.Redis.Password = ""
	}
}

// mergeSecretsForValidation copies preserved secret fields from current into
// candidate so validation and proposals see the same document that would be
// applied.
func mergeSecretsForValidation(candidate, current *config.Config) {
	if current == nil {
		return
	}
	if candidate.Admin.Token == "" {
		candidate.Admin.Token = current.Admin.Token
	}
	prev := make(map[string]string, len(current.Admin.Tokens))
	for _, t := range current.Admin.Tokens {
		prev[t.Name] = t.Token
	}
	for i := range candidate.Admin.Tokens {
		if candidate.Admin.Tokens[i].Token == "" {
			if tok, ok := prev[candidate.Admin.Tokens[i].Name]; ok {
				candidate.Admin.Tokens[i].Token = tok
			}
		}
	}
	if candidate.Redis != nil && current.Redis != nil && candidate.Redis.Password == "" {
		candidate.Redis.Password = current.Redis.Password
	}
}

func (s *Server) handlePutConfig(w http.ResponseWriter, r *http.Request) {
	raw, err := readLimited(r, 8<<20)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, err.Error())
		return
	}
	previous := s.Control.CurrentRef()
	cfg, err := config.Unmarshal(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	mergeSecretsForValidation(cfg, previous)
	if err := cfg.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	p := principalFrom(r)
	if previous != nil && previous.Admin.RequireApproval && r.URL.Query().Get("direct") != "1" {
		// Two-person rule: the proposal is stored and must be approved by a
		// different principal before it can reach the data plane.
		change := s.proposeChange(p.Name, raw, hashRawConfig(cfg))
		s.auditRequest(r, "config.propose", change.ID, "hash="+change.Hash)
		writeJSON(w, http.StatusAccepted, map[string]any{
			"pending":           true,
			"requires_approval": true,
			"change_id":         change.ID,
			"proposed_by":       change.Actor,
			"proposed_at":       change.Time,
			"config_hash":       change.Hash,
		})
		return
	}
	// Re-unmarshal a fresh document so applying never shares state with the
	// validation copy above.
	fresh, err := config.Unmarshal(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Control.ApplyAs(fresh, true, p.Name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.auditRequest(r, "config.apply", s.Control.Status().Version, "hash="+s.Control.Status().Hash)
	writeJSON(w, http.StatusOK, map[string]any{
		"applied":  true,
		"status":   s.Control.Status(),
		"warnings": listenerWarnings(previous, fresh),
	})
}

func (s *Server) handleValidateConfig(w http.ResponseWriter, r *http.Request) {
	raw, err := readLimited(r, 8<<20)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, err.Error())
		return
	}
	cfg, err := config.Unmarshal(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	mergeSecretsForValidation(cfg, s.Control.CurrentRef())
	if err := cfg.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"valid":     true,
		"routes":    len(cfg.Routes),
		"services":  len(cfg.Services),
		"upstreams": len(cfg.Upstreams),
		"consumers": len(cfg.Consumers),
	})
}

func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	if err := s.Control.ReloadAs(p.Name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.auditRequest(r, "config.reload", s.Control.Status().Version, "hash="+s.Control.Status().Hash)
	writeJSON(w, http.StatusOK, map[string]any{"reloaded": true, "status": s.Control.Status()})
}

func (s *Server) handleExportConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.Control.Current()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	if r.URL.Query().Get("secrets") != "1" {
		redactSecrets(cfg)
	} else {
		if roleRank(principalFrom(r).Role) < roleRank(RoleAdmin) {
			writeError(w, http.StatusForbidden, "admin role required to export secrets")
			return
		}
		s.auditRequest(r, "config.export_secrets", "", "")
	}
	data, err := config.MarshalYAML(cfg)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="gateway.yaml"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) handleRoutes(w http.ResponseWriter, r *http.Request) {
	cfg := s.Control.CurrentRef()
	snap := s.Runtime.Current()
	if cfg == nil {
		writeJSON(w, http.StatusOK, map[string]any{"routes": []any{}})
		return
	}
	out := make([]map[string]any, 0, len(cfg.Routes))
	for _, route := range cfg.Routes {
		view := map[string]any{
			"name":          route.Name,
			"service":       route.Service,
			"paths":         route.Paths,
			"hosts":         route.Hosts,
			"methods":       route.Methods,
			"private":       route.Visibility == "private",
			"visibility":    route.Visibility,
			"strip_path":    route.StripPathEnabled(),
			"preserve_host": route.PreserveHost,
			"priority":      route.Priority,
			"plugins":       pluginNames(route.Plugins),
			"enabled":       config.IsEnabled(route.Enabled),
		}
		if snap != nil {
			if compiled := snap.Routes[route.Name]; compiled != nil {
				view["effective_plugins"] = compiled.Chain.Names()
				view["targets"] = targetList(compiled.Service.Group)
			}
		}
		out = append(out, view)
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["name"].(string) < out[j]["name"].(string) })
	writeJSON(w, http.StatusOK, map[string]any{"routes": out})
}

func (s *Server) handleServices(w http.ResponseWriter, r *http.Request) {
	cfg := s.Control.CurrentRef()
	snap := s.Runtime.Current()
	if cfg == nil {
		writeJSON(w, http.StatusOK, map[string]any{"services": []any{}})
		return
	}
	out := make([]map[string]any, 0, len(cfg.Services))
	for _, svc := range cfg.Services {
		view := map[string]any{
			"name":            svc.Name,
			"url":             svc.URL,
			"upstream":        svc.Upstream,
			"protocol":        svc.Protocol,
			"path":            svc.Path,
			"retries":         svc.Retries,
			"connect_timeout": svc.ConnectTimeout.String(),
			"read_timeout":    svc.ReadTimeout.String(),
			"plugins":         pluginNames(svc.Plugins),
			"enabled":         config.IsEnabled(svc.Enabled),
		}
		if snap != nil {
			if compiled := snap.Services[svc.Name]; compiled != nil {
				view["targets"] = targetList(compiled.Group)
				view["healthy_targets"] = compiled.Group.HealthyCount()
			}
		}
		out = append(out, view)
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["name"].(string) < out[j]["name"].(string) })
	writeJSON(w, http.StatusOK, map[string]any{"services": out})
}

func (s *Server) handleUpstreams(w http.ResponseWriter, r *http.Request) {
	cfg := s.Control.CurrentRef()
	snap := s.Runtime.Current()
	healthMap := map[string][]health.State{}
	if snap != nil && snap.Health != nil {
		healthMap = snap.Health.Snapshot()
	}
	if cfg == nil {
		writeJSON(w, http.StatusOK, map[string]any{"upstreams": []any{}})
		return
	}
	out := make([]map[string]any, 0, len(cfg.Upstreams))
	for _, up := range cfg.Upstreams {
		view := map[string]any{
			"name":      up.Name,
			"algorithm": up.Algorithm,
			"hash_on":   up.HashOn,
			"fail_open": up.FailOpen,
		}
		if snap != nil {
			if group := snap.Upstreams[up.Name]; group != nil {
				view["targets"] = group.Status()
				view["healthy"] = group.HealthyCount()
			}
		}
		if states, ok := healthMap[up.Name]; ok {
			view["active_checks"] = states
		}
		out = append(out, view)
	}
	writeJSON(w, http.StatusOK, map[string]any{"upstreams": out})
}

func (s *Server) handleConsumers(w http.ResponseWriter, r *http.Request) {
	cfg := s.Control.CurrentRef()
	if cfg == nil {
		writeJSON(w, http.StatusOK, map[string]any{"consumers": []any{}})
		return
	}
	out := make([]map[string]any, 0, len(cfg.Consumers))
	for _, c := range cfg.Consumers {
		out = append(out, map[string]any{
			"username":   c.Username,
			"custom_id":  c.CustomID,
			"tags":       c.Tags,
			"key_auth":   len(c.KeyAuth),
			"basic_auth": len(c.BasicAuth),
			"jwt":        len(c.JWT),
			"hmac":       len(c.HMAC),
			"plugins":    pluginNames(c.Plugins),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["username"].(string) < out[j]["username"].(string) })
	writeJSON(w, http.StatusOK, map[string]any{"consumers": out})
}

func (s *Server) handlePlugins(w http.ResponseWriter, r *http.Request) {
	cfg := s.Control.CurrentRef()
	usage := []map[string]any{}
	add := func(scope, name string, enabled bool) {
		usage = append(usage, map[string]any{"scope": scope, "name": name, "enabled": enabled})
	}
	if cfg != nil {
		for _, p := range cfg.Plugins {
			add("global", p.Name, config.IsEnabled(p.Enabled))
		}
		for _, svc := range cfg.Services {
			for _, p := range svc.Plugins {
				add("service:"+svc.Name, p.Name, config.IsEnabled(p.Enabled))
			}
		}
		for _, route := range cfg.Routes {
			for _, p := range route.Plugins {
				add("route:"+route.Name, p.Name, config.IsEnabled(p.Enabled))
			}
		}
		for _, c := range cfg.Consumers {
			for _, p := range c.Plugins {
				add("consumer:"+c.Username, p.Name, config.IsEnabled(p.Enabled))
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"available": plugin.Available(),
		"usage":     usage,
	})
}

func (s *Server) handleTelemetryList(w http.ResponseWriter, r *http.Request) {
	if s.Telemetry == nil {
		writeJSON(w, http.StatusOK, map[string]any{"entries": []any{}, "total": 0})
		return
	}
	q := r.URL.Query()
	filter := telemetryFilter(q)
	entries := s.Telemetry.List(filter)
	writeJSON(w, http.StatusOK, map[string]any{
		"entries": entries,
		"count":   len(entries),
		"total":   s.Telemetry.Count(),
		"summary": s.Telemetry.Summary(),
	})
}

func (s *Server) handleTelemetryGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	entry, ok := s.Telemetry.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "error entry not found")
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

func (s *Server) handleTelemetryClear(w http.ResponseWriter, r *http.Request) {
	if err := s.Telemetry.Clear(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cleared": true})
}

func (s *Server) handleTelemetrySummary(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.telemetrySummary())
}

func (s *Server) telemetrySummary() map[string]any {
	if s.Telemetry == nil {
		return map[string]any{"enabled": false, "total": 0}
	}
	out := s.Telemetry.Summary()
	out["enabled"] = s.Telemetry.Enabled()
	return out
}

func (s *Server) handleSetUI(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title    string `json:"title"`
		LogoText string `json:"logo_text"`
		Accent   string `json:"accent"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.Accent != "" && !isHexColor(body.Accent) {
		writeError(w, http.StatusBadRequest, "accent must be a hex color like #0b6b4f")
		return
	}
	if err := s.Control.SetUIBrandingAs(principalFrom(r).Name, body.Title, body.LogoText, body.Accent); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.auditRequest(r, "ui.update", "branding", "title="+body.Title+" logo="+body.LogoText)
	cfg := s.Control.CurrentRef()
	writeJSON(w, http.StatusOK, map[string]any{
		"title":     cfg.UI.Title,
		"logo_text": cfg.UI.LogoText,
		"accent":    cfg.UI.Accent,
	})
}

func (s *Server) handleRotateToken(w http.ResponseWriter, r *http.Request) {
	token, err := newToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not generate a new token")
		return
	}
	if err := s.Control.RotateAdminTokenAs(principalFrom(r).Name, token); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.auditRequest(r, "token.rotate", "default", "")
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "rotated": true})
}

func telemetryFilter(q map[string][]string) telemetry.Filter {
	get := func(name string) string {
		if v, ok := q[name]; ok && len(v) > 0 {
			return v[0]
		}
		return ""
	}
	atoi := func(name string) int {
		n, _ := strconv.Atoi(get(name))
		return n
	}
	f := telemetry.Filter{
		Limit:  atoi("limit"),
		Offset: atoi("offset"),
		Status: atoi("status"),
		Query:  get("q"),
		Route:  get("route"),
		Level:  strings.ToLower(get("level")),
	}
	if raw := get("since"); raw != "" {
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			f.Since = t
		} else if d, err := time.ParseDuration(raw); err == nil {
			f.Since = time.Now().Add(-d)
		}
	}
	return f
}

func targetSummary(upstreams map[string]*balancer.Group) (total, healthy, ejected int) {
	for _, group := range upstreams {
		for _, status := range group.Status() {
			total++
			if status.Healthy {
				healthy++
			}
			if status.Ejected {
				ejected++
			}
		}
	}
	return total, healthy, ejected
}

func targetList(group *balancer.Group) []string {
	if group == nil {
		return nil
	}
	statuses := group.Status()
	out := make([]string, 0, len(statuses))
	for _, status := range statuses {
		out = append(out, status.URL)
	}
	return out
}

func pluginNames(list []config.Plugin) []string {
	out := make([]string, 0, len(list))
	for _, p := range list {
		if config.IsEnabled(p.Enabled) {
			out = append(out, p.Name)
		}
	}
	return out
}

func listenerWarnings(previous, next *config.Config) []string {
	if previous == nil || next == nil {
		return nil
	}
	var warnings []string
	if previous.Gateway.ProxyListen != next.Gateway.ProxyListen {
		warnings = append(warnings, "gateway.proxy_listen changed; restart required")
	}
	if previous.Gateway.AdminListen != next.Gateway.AdminListen {
		warnings = append(warnings, "gateway.admin_listen changed; restart required")
	}
	if tlsFingerprint(previous.Gateway.ProxyTLS) != tlsFingerprint(next.Gateway.ProxyTLS) ||
		tlsFingerprint(previous.Gateway.AdminTLS) != tlsFingerprint(next.Gateway.AdminTLS) {
		warnings = append(warnings, "TLS listener settings changed; restart required")
	}
	return warnings
}

func tlsFingerprint(t *config.TLS) string {
	if t == nil {
		return ""
	}
	return fmt.Sprintf("%s|%s|%s|%s", t.CertFile, t.KeyFile, t.ClientCA, t.MinVersion)
}

func readLimited(r *http.Request, limit int64) ([]byte, error) {
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("body exceeds %d bytes", limit)
	}
	return data, nil
}
