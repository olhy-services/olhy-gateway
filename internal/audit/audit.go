// Package audit stores a tamper-evident, hash-chained journal of control-plane
// actions. Each entry commits to the previous entry hash, so removing or
// editing a line breaks verification from that point on. For regulatory use the
// file should also be shipped to append-only/WORM storage or a SIEM.
package audit

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Entry is one administrative action in the chain.
type Entry struct {
	Seq      int64     `json:"seq"`
	Time     time.Time `json:"time"`
	Actor    string    `json:"actor"`
	Role     string    `json:"role"`
	Action   string    `json:"action"`
	Target   string    `json:"target,omitempty"`
	Detail   string    `json:"detail,omitempty"`
	PrevHash string    `json:"prev_hash"`
	Hash     string    `json:"hash"`
}

// Store is a hash-chained append-only journal. It is safe for concurrent use.
type Store struct {
	mu      sync.Mutex
	path    string
	file    *os.File
	entries []Entry
}

// Open loads an existing journal (if any) and verifies its chain before
// allowing new entries. An empty path keeps the journal in memory only.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	if path != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil && filepath.Dir(path) != "." {
			return nil, fmt.Errorf("audit: create directory: %w", err)
		}
		// #nosec G304 -- audit file path is an operator configuration value.
		if f, err := os.Open(path); err == nil {
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
			for sc.Scan() {
				if len(sc.Bytes()) == 0 {
					continue
				}
				var e Entry
				if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
					_ = f.Close()
					return nil, fmt.Errorf("audit: corrupt journal: %w", err)
				}
				s.entries = append(s.entries, e)
			}
			err := sc.Err()
			_ = f.Close()
			if err != nil {
				return nil, err
			}
			if err := Verify(s.entries); err != nil {
				return nil, fmt.Errorf("audit: journal integrity check failed: %w", err)
			}
		} else if !os.IsNotExist(err) {
			return nil, err
		}
		// #nosec G304 -- audit file path is an operator configuration value.
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
		if err != nil {
			return nil, err
		}
		s.file = f
	}
	return s, nil
}

// Append records one action and returns the sealed entry.
func (s *Store) Append(actor, role, action, target, detail string) Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := ""
	var seq int64 = 1
	if n := len(s.entries); n > 0 {
		prev = s.entries[n-1].Hash
		seq = s.entries[n-1].Seq + 1
	}
	e := Entry{
		Seq:      seq,
		Time:     time.Now().UTC(),
		Actor:    actor,
		Role:     role,
		Action:   action,
		Target:   target,
		Detail:   detail,
		PrevHash: prev,
	}
	e.Hash = entryHash(e)
	s.entries = append(s.entries, e)
	if s.file != nil {
		if raw, err := json.Marshal(e); err == nil {
			if _, err := s.file.Write(append(raw, '\n')); err == nil {
				_ = s.file.Sync()
			}
		}
	}
	return e
}

// List returns up to limit entries, newest first. A non-positive limit returns
// every entry.
func (s *Store) List(limit int) []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.entries)
	if limit > 0 && n > limit {
		n = limit
	}
	out := make([]Entry, 0, n)
	for i := len(s.entries) - 1; i >= 0 && len(out) < n; i-- {
		out = append(out, s.entries[i])
	}
	return out
}

// VerifyChain verifies the in-memory journal hash chain.
func (s *Store) VerifyChain() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Verify(s.entries)
}

// Close closes the backing journal.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil
	}
	err := s.file.Close()
	s.file = nil
	return err
}

// Verify validates sequence numbers, previous hashes and entry hashes.
func Verify(entries []Entry) error {
	prev := ""
	for i, e := range entries {
		if e.Seq != int64(i+1) {
			return fmt.Errorf("entry %d: seq = %d, want %d", i, e.Seq, i+1)
		}
		if e.PrevHash != prev {
			return fmt.Errorf("entry %d: prev_hash mismatch", i)
		}
		if entryHash(e) != e.Hash {
			return fmt.Errorf("entry %d: hash mismatch", i)
		}
		prev = e.Hash
	}
	return nil
}

func entryHash(e Entry) string {
	canonical := fmt.Sprintf("%d|%s|%s|%s|%s|%s|%s|%s",
		e.Seq, e.Time.UTC().Format(time.RFC3339Nano), e.Actor, e.Role,
		e.Action, e.Target, e.Detail, e.PrevHash)
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}
