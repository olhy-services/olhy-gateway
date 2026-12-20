package admin

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/plugin"
	"github.com/olhy-services/olhy-gateway/internal/redis"
)

func (s *Server) revocationRedis() (*redis.Client, string) {
	snap := s.Runtime.Current()
	if snap == nil || snap.Redis == nil {
		return nil, ""
	}
	prefix := "olhy-gateway"
	if snap.Config != nil && snap.Config.Redis != nil && snap.Config.Redis.Prefix != "" {
		prefix = snap.Config.Redis.Prefix
	}
	return snap.Redis, prefix
}

func (s *Server) handleRotateNamedToken(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	token, err := newToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not generate a new token")
		return
	}
	actor := principalFrom(r).Name
	if err := s.Control.RotateNamedAdminToken(actor, name, token); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	s.auditRequest(r, "token.rotate", name, "")
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "rotated": true, "name": name})
}

func (s *Server) handleRevocationList(w http.ResponseWriter, r *http.Request) {
	merged := map[string]time.Time{}
	for _, e := range s.Runtime.Revocations().List() {
		merged[e.JTI] = e.ExpiresAt
	}
	if client, prefix := s.revocationRedis(); client != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		remote, err := plugin.ListRevokedJTI(ctx, client, prefix)
		cancel()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "could not read shared revocation store")
			return
		}
		for _, e := range remote {
			if cur, ok := merged[e.JTI]; !ok || e.ExpiresAt.After(cur) {
				merged[e.JTI] = e.ExpiresAt
			}
		}
	}
	entries := make([]plugin.RevocationEntry, 0, len(merged))
	for jti, exp := range merged {
		entries = append(entries, plugin.RevocationEntry{JTI: jti, ExpiresAt: exp})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].JTI < entries[j].JTI })
	writeJSON(w, http.StatusOK, map[string]any{"revocations": entries, "count": len(entries)})
}

func (s *Server) handleRevokeJTI(w http.ResponseWriter, r *http.Request) {
	var body struct {
		JTI        string `json:"jti"`
		TTLSeconds int64  `json:"ttl_seconds"`
		ExpiresAt  string `json:"expires_at"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	jti := strings.TrimSpace(body.JTI)
	if jti == "" || len(jti) > 256 {
		writeError(w, http.StatusBadRequest, "jti is required and must be at most 256 characters")
		return
	}
	var expires time.Time
	switch {
	case strings.TrimSpace(body.ExpiresAt) != "":
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(body.ExpiresAt))
		if err != nil {
			writeError(w, http.StatusBadRequest, "expires_at must be RFC3339")
			return
		}
		expires = t
	case body.TTLSeconds > 0:
		if body.TTLSeconds > int64(30*24*time.Hour/time.Second) {
			body.TTLSeconds = int64(30 * 24 * time.Hour / time.Second)
		}
		expires = time.Now().Add(time.Duration(body.TTLSeconds) * time.Second)
	default:
		expires = time.Now().Add(24 * time.Hour)
	}
	if !expires.After(time.Now()) {
		writeError(w, http.StatusBadRequest, "expires_at must be in the future")
		return
	}
	if client, prefix := s.revocationRedis(); client != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		err := plugin.RevokeJTI(ctx, client, prefix, jti, expires)
		cancel()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "could not persist revocation in shared store")
			return
		}
	}
	s.Runtime.Revocations().Revoke(jti, expires)
	s.auditRequest(r, "jwt.revoke", jti, "expires_at="+expires.UTC().Format(time.RFC3339))
	writeJSON(w, http.StatusOK, map[string]any{"jti": jti, "expires_at": expires.UTC(), "revoked": true})
}

func (s *Server) handleUnrevokeJTI(w http.ResponseWriter, r *http.Request) {
	jti := r.PathValue("jti")
	if strings.TrimSpace(jti) == "" {
		writeError(w, http.StatusBadRequest, "jti is required")
		return
	}
	if client, prefix := s.revocationRedis(); client != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		err := plugin.UnrevokeJTI(ctx, client, prefix, jti)
		cancel()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "could not update shared revocation store")
			return
		}
	}
	s.Runtime.Revocations().Unrevoke(jti)
	s.auditRequest(r, "jwt.unrevoke", jti, "")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	entries := s.Audit.List(1000)
	if limit := r.URL.Query().Get("limit"); limit != "" {
		if n, err := strconv.Atoi(limit); err == nil && n > 0 && n < len(entries) {
			entries = entries[:n]
		}
	}
	err := s.Audit.VerifyChain()
	resp := map[string]any{
		"entries":  entries,
		"count":    len(entries),
		"verified": err == nil,
	}
	if err != nil {
		resp["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}
