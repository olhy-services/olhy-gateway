// Package ratelimit implements a local token bucket limiter.
package ratelimit

import (
	"sync"
	"time"
)

// Bucket is a keyed token bucket.
type Bucket struct {
	limit  float64
	window time.Duration

	mu       sync.Mutex
	states   map[string]*state
	lastGC   time.Time
	capacity int
}

type state struct {
	tokens float64
	last   time.Time
}

// New creates a limiter allowing limit requests per window with bursts up to
// limit.
func New(limit int, window time.Duration) *Bucket {
	if limit <= 0 {
		limit = 1
	}
	if window <= 0 {
		window = time.Minute
	}
	return &Bucket{
		limit:    float64(limit),
		window:   window,
		states:   map[string]*state{},
		lastGC:   time.Now(),
		capacity: limit,
	}
}

// Allow consumes one token for key.
func (b *Bucket) Allow(key string) (allowed bool, remaining int, reset time.Duration) {
	return b.AllowAt(key, time.Now())
}

// AllowAt is Allow with an injectable clock, used by tests.
func (b *Bucket) AllowAt(key string, now time.Time) (bool, int, time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.gcLocked(now)
	st := b.states[key]
	if st == nil {
		st = &state{tokens: b.limit, last: now}
		b.states[key] = st
	}
	refill := b.limit / b.window.Seconds() * now.Sub(st.last).Seconds()
	if refill > 0 {
		st.tokens += refill
		if st.tokens > b.limit {
			st.tokens = b.limit
		}
		st.last = now
	}
	if st.tokens < 1 {
		needed := 1 - st.tokens
		wait := time.Duration(needed / (b.limit / b.window.Seconds()) * float64(time.Second))
		return false, 0, wait
	}
	st.tokens--
	return true, int(st.tokens), b.window
}

func (b *Bucket) gcLocked(now time.Time) {
	// Cleanup runs at most once per minute (independent of map size) so an
	// attacker cannot force an O(n) scan on every request. Any state idle for
	// two windows can be dropped: a fresh state starts full, which is exactly
	// what the idle state would have refilled to anyway.
	if now.Sub(b.lastGC) < time.Minute {
		return
	}
	b.lastGC = now
	cutoff := now.Add(-2 * b.window)
	for k, st := range b.states {
		if st.last.Before(cutoff) {
			delete(b.states, k)
		}
	}
}
