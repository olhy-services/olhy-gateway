// Package telemetry captures request failures for the admin console. Entries
// are kept in a bounded in-memory ring and appended to a rotating JSONL file so
// they survive restarts.
package telemetry

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/olhy-services/olhy-gateway/internal/config"
)

// Entry is one captured failure.
type Entry struct {
	ID         string            `json:"id"`
	Time       time.Time         `json:"time"`
	Level      string            `json:"level"`
	Status     int               `json:"status"`
	Method     string            `json:"method"`
	Path       string            `json:"path"`
	Route      string            `json:"route,omitempty"`
	Service    string            `json:"service,omitempty"`
	Upstream   string            `json:"upstream,omitempty"`
	Target     string            `json:"target,omitempty"`
	Consumer   string            `json:"consumer,omitempty"`
	ClientIP   string            `json:"client_ip,omitempty"`
	RequestID  string            `json:"request_id,omitempty"`
	TraceID    string            `json:"trace_id,omitempty"`
	SpanID     string            `json:"span_id,omitempty"`
	UserAgent  string            `json:"user_agent,omitempty"`
	Message    string            `json:"message,omitempty"`
	Error      string            `json:"error,omitempty"`
	DurationMS float64           `json:"duration_ms"`
	Bytes      int64             `json:"bytes,omitempty"`
	Tags       []string          `json:"tags,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
}

// Filter selects entries for the admin API.
type Filter struct {
	Limit  int
	Offset int
	Status int
	Query  string
	Route  string
	Since  time.Time
	Level  string
}

// Store is the process wide failure store.
type Store struct {
	mu        sync.RWMutex
	entries   []Entry
	max       int
	cfg       config.Telemetry
	file      *os.File
	path      string
	size      int64
	maxSize   int64
	retention time.Duration
	lastPrune time.Time
	log       *slog.Logger
}

// New creates a store. It loads the existing file when present.
func New(cfg config.Telemetry, log *slog.Logger) (*Store, error) {
	if log == nil {
		log = slog.Default()
	}
	s := &Store{max: cfg.MaxEntries, cfg: cfg, log: log}
	if err := s.Configure(cfg); err != nil {
		return nil, err
	}
	return s, nil
}

// Configure applies new retention settings and reopens the backing file.
func (s *Store) Configure(cfg config.Telemetry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cfg.MaxEntries <= 0 {
		cfg.MaxEntries = 1000
	}
	if cfg.MaxFileMB <= 0 {
		cfg.MaxFileMB = 16
	}
	s.cfg = cfg
	s.max = cfg.MaxEntries
	s.maxSize = int64(cfg.MaxFileMB) << 20
	if cfg.RetentionDays > 0 {
		s.retention = time.Duration(cfg.RetentionDays) * 24 * time.Hour
	} else {
		s.retention = 0
	}

	if s.file != nil {
		_ = s.file.Close()
		s.file = nil
	}
	if cfg.File == "" {
		return nil
	}
	if !enabled(cfg) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(cfg.File), 0o750); err != nil && filepath.Dir(cfg.File) != "." {
		return fmt.Errorf("telemetry: create directory: %w", err)
	}
	entries, err := readEntries(cfg.File, s.max)
	if err != nil && !os.IsNotExist(err) {
		s.log.Warn("telemetry: could not read previous file", "error", err)
	}
	if len(entries) > 0 {
		s.entries = s.applyRetention(entries)
	}
	f, err := os.OpenFile(cfg.File, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("telemetry: open file: %w", err)
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	s.file = f
	s.path = cfg.File
	s.size = st.Size()
	return nil
}

func enabled(cfg config.Telemetry) bool { return cfg.Enabled == nil || *cfg.Enabled }

// Enabled reports whether capture is on.
func (s *Store) Enabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return enabled(s.cfg)
}

// Capture stores an entry when it is a failure worth keeping.
func (s *Store) Capture(e Entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !enabled(s.cfg) {
		return
	}
	if e.Status < 500 && !s.cfg.Capture4xx {
		return
	}
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	if e.ID == "" {
		e.ID = newID()
	}
	if e.Level == "" {
		if e.Status >= 500 {
			e.Level = "error"
		} else {
			e.Level = "warn"
		}
	}
	e.Headers = sanitizeHeaders(e.Headers)
	s.entries = append([]Entry{e}, s.entries...)
	if len(s.entries) > s.max {
		s.entries = s.entries[:s.max]
	}
	if s.retention > 0 && time.Since(s.lastPrune) > time.Minute {
		s.lastPrune = time.Now()
		s.entries = s.applyRetention(s.entries)
	}
	s.writeLocked(e)
}

// applyRetention drops entries older than the configured retention window.
// s.entries is ordered newest first.
func (s *Store) applyRetention(entries []Entry) []Entry {
	if s.retention <= 0 {
		return entries
	}
	cutoff := time.Now().Add(-s.retention)
	kept := entries[:0]
	for _, e := range entries {
		if !e.Time.Before(cutoff) {
			kept = append(kept, e)
		}
	}
	return kept
}

// List returns a filtered snapshot ordered newest first.
func (s *Store) List(f Filter) []Entry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if limit > len(s.entries) {
		limit = len(s.entries)
	}
	query := strings.ToLower(strings.TrimSpace(f.Query))
	out := make([]Entry, 0, limit)
	skipped := 0
	for _, e := range s.entries {
		if f.Status != 0 && e.Status != f.Status {
			continue
		}
		if f.Route != "" && !strings.EqualFold(e.Route, f.Route) {
			continue
		}
		if f.Level != "" && !strings.EqualFold(e.Level, f.Level) {
			continue
		}
		if !f.Since.IsZero() && e.Time.Before(f.Since) {
			continue
		}
		if query != "" && !entryMatches(e, query) {
			continue
		}
		if skipped < f.Offset {
			skipped++
			continue
		}
		out = append(out, e)
		if len(out) >= limit {
			break
		}
	}
	return out
}

// Get returns one entry by id.
func (s *Store) Get(id string) (Entry, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, e := range s.entries {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

// Clear removes every entry and truncates the file.
func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries = nil
	if s.file != nil {
		if err := s.file.Truncate(0); err != nil {
			return err
		}
		if _, err := s.file.Seek(0, 0); err != nil {
			return err
		}
		s.size = 0
	}
	return nil
}

// Count returns the number of stored entries.
func (s *Store) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.entries)
}

// Summary aggregates entries by status and route.
func (s *Store) Summary() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	byStatus := map[string]int{}
	byRoute := map[string]int{}
	var last time.Time
	for _, e := range s.entries {
		byStatus[fmt.Sprintf("%d", e.Status)]++
		route := e.Route
		if route == "" {
			route = "(unmatched)"
		}
		byRoute[route]++
		if e.Time.After(last) {
			last = e.Time
		}
	}
	var lastValue any
	if !last.IsZero() {
		lastValue = last
	}
	return map[string]any{
		"total":      len(s.entries),
		"by_status":  byStatus,
		"by_route":   byRoute,
		"last_error": lastValue,
	}
}

// Close closes the backing file.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file != nil {
		err := s.file.Close()
		s.file = nil
		return err
	}
	return nil
}

func (s *Store) writeLocked(e Entry) {
	if s.file == nil {
		return
	}
	line, err := json.Marshal(e)
	if err != nil {
		return
	}
	if s.maxSize > 0 && s.size+int64(len(line))+1 > s.maxSize {
		s.rotateLocked()
	}
	n, err := s.file.Write(append(line, '\n'))
	if err != nil {
		s.log.Warn("telemetry: write failed", "error", err)
		return
	}
	s.size += int64(n)
}

func (s *Store) rotateLocked() {
	if s.file == nil || s.path == "" {
		return
	}
	_ = s.file.Close()
	s.file = nil
	_ = os.Rename(s.path, s.path+".1")
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		s.log.Warn("telemetry: reopen after rotation failed", "error", err)
		return
	}
	s.file = f
	s.size = 0
}

func readEntries(path string, max int) ([]Entry, error) {
	// #nosec G304 -- telemetry file path is an operator configuration value.
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var entries []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil {
			continue
		}
		entries = append(entries, e)
	}
	if err := sc.Err(); err != nil {
		return entries, err
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Time.After(entries[j].Time) })
	if max > 0 && len(entries) > max {
		entries = entries[:max]
	}
	return entries, nil
}

func entryMatches(e Entry, query string) bool {
	fields := []string{e.Method, e.Path, e.Route, e.Service, e.Upstream, e.Target, e.Consumer, e.ClientIP, e.RequestID, e.Message, e.Error}
	for _, v := range fields {
		if strings.Contains(strings.ToLower(v), query) {
			return true
		}
	}
	return false
}

func sanitizeHeaders(h map[string]string) map[string]string {
	if len(h) == 0 {
		return nil
	}
	out := make(map[string]string, len(h))
	for k, v := range h {
		if IsSecretHeader(k) {
			out[k] = "[redacted]"
			continue
		}
		if len(v) > 512 {
			v = v[:512]
		}
		out[k] = v
	}
	return out
}

// IsSecretHeader reports whether a header name is likely to carry a credential
// or signature. It covers the built-in plugin headers and custom auth header
// names configured per route.
func IsSecretHeader(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return false
	}
	switch lower {
	case "authorization", "proxy-authorization", "cookie", "set-cookie",
		"apikey", "x-api-key", "x-admin-token", "x-gateway-signature",
		"x-hmac-signature", "x-signature", "x-auth-token", "x-access-token":
		return true
	}
	for _, marker := range []string{
		"token", "secret", "password", "passwd", "apikey", "api-key", "api_key",
		"authorization", "cookie", "signature", "credential",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return strings.HasSuffix(lower, "-key") || lower == "key"
}

func sensitiveQueryKey(raw string) bool {
	key := strings.ToLower(strings.TrimSpace(raw))
	if key == "" {
		return false
	}
	for _, marker := range []string{
		"token", "secret", "password", "passwd", "key", "signature", "sign",
		"auth", "credential",
	} {
		if strings.Contains(key, marker) {
			return true
		}
	}
	return false
}

// RedactQuery masks the value of credential-like query parameters so paths
// recorded in access logs and telemetry never retain secrets.
func RedactQuery(raw string) string {
	if raw == "" {
		return ""
	}
	parts := strings.Split(raw, "&")
	for i, part := range parts {
		key := part
		if idx := strings.IndexByte(part, '='); idx >= 0 {
			key = part[:idx]
		}
		decoded := key
		if unescaped, err := url.QueryUnescape(key); err == nil {
			decoded = unescaped
		}
		if sensitiveQueryKey(decoded) {
			parts[i] = key + "=[redacted]"
		}
	}
	return strings.Join(parts, "&")
}

func newID() string {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("err-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf[:])
}
