package admin

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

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
	entries := s.Runtime.Revocations().List()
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
