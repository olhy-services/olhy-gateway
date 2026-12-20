package plugin

import (
	"testing"
	"time"
)

func TestRevocationStoreLifecycle(t *testing.T) {
	s := NewRevocationStore(2)
	exp := time.Now().Add(time.Minute)
	s.Revoke("a", exp)
	s.Revoke("b", exp)
	if !s.IsRevoked("a") || !s.IsRevoked("b") {
		t.Fatal("revoked entries not detected")
	}
	if len(s.List()) != 2 {
		t.Fatalf("list = %+v", s.List())
	}
	// Bounded store evicts the entry closest to expiration.
	s.Revoke("c", exp.Add(time.Minute))
	if len(s.List()) != 2 {
		t.Fatalf("bounded list = %+v", s.List())
	}
	s.Unrevoke("c")
	if s.IsRevoked("c") {
		t.Fatal("unrevoke failed")
	}
	s.Revoke("expired", time.Now().Add(-time.Second))
	if s.IsRevoked("expired") {
		t.Fatal("expired revocation still active")
	}
}

func TestRevocationRedisKey(t *testing.T) {
	if got := revocationRedisKey(""); got != "olhy-gateway:jwt:revoked" {
		t.Fatalf("default key = %q", got)
	}
	if got := revocationRedisKey("custom"); got != "custom:jwt:revoked" {
		t.Fatalf("custom key = %q", got)
	}
}
