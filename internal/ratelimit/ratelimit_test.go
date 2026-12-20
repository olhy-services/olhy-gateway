package ratelimit

import (
	"testing"
	"time"
)

func TestAllowRefillsAndLimits(t *testing.T) {
	b := New(2, time.Minute)
	base := time.Now()
	for i := 0; i < 2; i++ {
		if ok, _, _ := b.AllowAt("ip", base); !ok {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
	if ok, _, wait := b.AllowAt("ip", base); ok || wait <= 0 {
		t.Fatalf("third request should be rate limited (ok=%v wait=%v)", ok, wait)
	}
	if ok, _, _ := b.AllowAt("ip", base.Add(2*time.Minute)); !ok {
		t.Fatal("request after window should be allowed")
	}
}

func TestGCReclaimsIdleKeys(t *testing.T) {
	b := New(10, time.Minute)
	base := time.Now()
	for i := 0; i < 5000; i++ {
		b.AllowAt(string(rune('a'+i%26))+time.Duration(i).String(), base)
	}
	if len(b.states) != 5000 {
		t.Fatalf("states = %d, want 5000", len(b.states))
	}
	// Consume most tokens so states are not full, proving GC no longer depends
	// on tokens reaching capacity.
	for i := 0; i < 8; i++ {
		b.AllowAt(string(rune('a'+i%26))+time.Duration(i).String(), base)
	}
	b.AllowAt("fresh", base.Add(10*time.Minute))
	if len(b.states) != 1 {
		t.Fatalf("states after GC = %d, want 1", len(b.states))
	}
}
