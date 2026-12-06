// Package cache implements an in-process LRU response cache.
package cache

import (
	"container/list"
	"sync"
	"time"
)

// Memory is a bounded LRU cache with per item TTL.
type Memory struct {
	max int

	mu    sync.Mutex
	ll    *list.List
	items map[string]*entry
}

type entry struct {
	key     string
	value   []byte
	expires time.Time
	elem    *list.Element
}

// NewMemory creates a cache holding at most max entries.
func NewMemory(max int) *Memory {
	if max <= 0 {
		max = 10000
	}
	return &Memory{max: max, ll: list.New(), items: make(map[string]*entry, max)}
}

// Get returns a value if present and not expired.
func (m *Memory) Get(key string) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.items[key]
	if !ok {
		return nil, false
	}
	if !e.expires.IsZero() && time.Now().After(e.expires) {
		m.removeLocked(e)
		return nil, false
	}
	m.ll.MoveToFront(e.elem)
	return e.value, true
}

// Set stores a value.
func (m *Memory) Set(key string, value []byte, ttl time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var expires time.Time
	if ttl > 0 {
		expires = time.Now().Add(ttl)
	}
	if e, ok := m.items[key]; ok {
		e.value = value
		e.expires = expires
		m.ll.MoveToFront(e.elem)
		return
	}
	for len(m.items) >= m.max {
		back := m.ll.Back()
		if back == nil {
			break
		}
		m.removeLocked(m.items[back.Value.(string)])
	}
	e := &entry{key: key, value: value, expires: expires}
	e.elem = m.ll.PushFront(key)
	m.items[key] = e
}

// Delete removes a key.
func (m *Memory) Delete(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.items[key]; ok {
		m.removeLocked(e)
	}
}

// Len returns the number of stored entries.
func (m *Memory) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.items)
}

func (m *Memory) removeLocked(e *entry) {
	m.ll.Remove(e.elem)
	delete(m.items, e.key)
}
