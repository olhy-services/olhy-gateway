package admin

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/config"
)

type pendingChange struct {
	ID    string
	Actor string
	Time  time.Time
	Hash  string
	Raw   []byte
}

func hashRawConfig(cfg *config.Config) string {
	raw, err := config.MarshalJSONDoc(cfg)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

func (s *Server) proposeChange(actor string, raw []byte, hash string) *pendingChange {
	var idBuf [8]byte
	var id string
	if _, err := rand.Read(idBuf[:]); err == nil {
		id = "chg-" + hex.EncodeToString(idBuf[:])
	} else {
		s.changeMu.Lock()
		s.changeSeq++
		id = "chg-" + strconv.FormatUint(s.changeSeq, 10)
		s.changeMu.Unlock()
	}
	ch := &pendingChange{
		ID:    id,
		Actor: actor,
		Time:  time.Now().UTC(),
		Hash:  hash,
		Raw:   append([]byte(nil), raw...),
	}
	s.changeMu.Lock()
	if s.changes == nil {
		s.changes = map[string]*pendingChange{}
	}
	s.changes[id] = ch
	s.changeMu.Unlock()
	return ch
}

func (s *Server) handleConfigHistory(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"versions": s.Control.History(limit),
		"count":    len(s.Control.History(0)),
	})
}

func (s *Server) handleConfigVersion(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	raw, entry, err := s.Control.Version(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if r.URL.Query().Get("secrets") == "1" {
		if roleRank(principalFrom(r).Role) < roleRank(RoleAdmin) {
			writeError(w, http.StatusForbidden, "admin role required to export secrets")
			return
		}
		s.auditRequest(r, "config.version_secrets", id, "")
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(raw)
		return
	}
	cfg, err := config.Parse(raw)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	redactSecrets(cfg)
	out, err := config.MarshalYAML(cfg)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("X-Config-Hash", entry.Hash)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(out)
}

func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p := principalFrom(r)
	if err := s.Control.Rollback(id, p.Name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.auditRequest(r, "config.rollback", id, "new_version="+s.Control.Status().Version)
	writeJSON(w, http.StatusOK, map[string]any{
		"rolled_back_to": id,
		"status":         s.Control.Status(),
	})
}

func (s *Server) handleListChanges(w http.ResponseWriter, r *http.Request) {
	s.changeMu.Lock()
	out := make([]map[string]any, 0, len(s.changes))
	for _, c := range s.changes {
		out = append(out, map[string]any{
			"id":     c.ID,
			"actor":  c.Actor,
			"time":   c.Time,
			"hash":   c.Hash,
			"status": "pending",
		})
	}
	s.changeMu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		ti, _ := out[i]["time"].(time.Time)
		tj, _ := out[j]["time"].(time.Time)
		return ti.Before(tj)
	})
	writeJSON(w, http.StatusOK, map[string]any{"changes": out, "count": len(out)})
}

func (s *Server) handleApproveChange(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p := principalFrom(r)
	s.changeMu.Lock()
	ch := s.changes[id]
	s.changeMu.Unlock()
	if ch == nil {
		writeError(w, http.StatusNotFound, "pending change not found")
		return
	}
	if ch.Actor == p.Name {
		writeError(w, http.StatusConflict, "two-person approval requires a different principal")
		return
	}
	cfg, err := config.Unmarshal(ch.Raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Control.ApplyAs(cfg, true, p.Name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.changeMu.Lock()
	delete(s.changes, id)
	s.changeMu.Unlock()
	s.auditRequest(r, "config.approve", id, "proposed_by="+ch.Actor+" hash="+ch.Hash)
	writeJSON(w, http.StatusOK, map[string]any{
		"applied":     true,
		"approved_by": p.Name,
		"status":      s.Control.Status(),
	})
}

func (s *Server) handleRejectChange(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p := principalFrom(r)
	s.changeMu.Lock()
	ch := s.changes[id]
	s.changeMu.Unlock()
	if ch == nil {
		writeError(w, http.StatusNotFound, "pending change not found")
		return
	}
	if ch.Actor == p.Name {
		writeError(w, http.StatusConflict, "two-person rejection requires a different principal")
		return
	}
	s.changeMu.Lock()
	delete(s.changes, id)
	s.changeMu.Unlock()
	s.auditRequest(r, "config.reject", id, "proposed_by="+ch.Actor)
	writeJSON(w, http.StatusOK, map[string]any{"rejected": true, "rejected_by": p.Name})
}
