package plugin

import (
	"sync"
	"time"
)

// RevocationEntry is one revoked JWT ID.
type RevocationEntry struct {
	JTI       string    `json:"jti"`
	ExpiresAt time.Time `json:"expires_at"`
}

// RevocationStore keeps revoked JWT IDs until the token would have expired.
// It is process-local; for multi-replica deployments the revocation list must
// be propagated by the operator (or backed by shared storage).
type RevocationStore struct {
	mu      sync.Mutex
	entries map[string]time.Time
	max     int
}

// NewRevocationStore creates a bounded revocation store.
func NewRevocationStore(max int) *RevocationStore {
	if max <= 0 {
		max = 100000
	}
	return &RevocationStore{entries: map[string]time.Time{}, max: max}
}

// Revoke adds a JTI until expiresAt.
func (s *RevocationStore) Revoke(jti string, expiresAt time.Time) {
	if s == nil || jti == "" {
		return
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	if _, exists := s.entries[jti]; !exists && len(s.entries) >= s.max {
		// Drop the entry closest to expiry to keep the store bounded.
		var oldest string
		var oldestAt time.Time
		for k, v := range s.entries {
			if oldest == "" || v.Before(oldestAt) {
				oldest, oldestAt = k, v
			}
		}
		if oldest != "" {
			delete(s.entries, oldest)
		}
	}
	s.entries[jti] = expiresAt
}

// Unrevoke removes a revocation entry.
func (s *RevocationStore) Unrevoke(jti string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	delete(s.entries, jti)
	s.mu.Unlock()
}

// IsRevoked reports whether jti is currently revoked.
func (s *RevocationStore) IsRevoked(jti string) bool {
	if s == nil || jti == "" {
		return false
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.entries[jti]
	if !ok {
		return false
	}
	if !now.Before(exp) {
		delete(s.entries, jti)
		return false
	}
	return true
}

// List returns active revocations.
func (s *RevocationStore) List() []RevocationEntry {
	if s == nil {
		return nil
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	out := make([]RevocationEntry, 0, len(s.entries))
	for jti, exp := range s.entries {
		out = append(out, RevocationEntry{JTI: jti, ExpiresAt: exp})
	}
	return out
}

func (s *RevocationStore) pruneLocked(now time.Time) {
	for jti, exp := range s.entries {
		if !now.Before(exp) {
			delete(s.entries, jti)
		}
	}
}
