package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHashChainPersistsAndDetectsTampering(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	store.Append("alice", "operator", "config.apply", "v1", "hash=abc")
	store.Append("bob", "admin", "token.rotate", "alice", "")
	if err := store.VerifyChain(); err != nil {
		t.Fatalf("verify: %v", err)
	}
	entries := store.List(0)
	if len(entries) != 2 || entries[0].Seq != 2 || entries[0].PrevHash != entries[1].Hash {
		t.Fatalf("entries = %+v", entries)
	}
	_ = store.Close()

	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if err := reopened.VerifyChain(); err != nil {
		t.Fatalf("reopened verify: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("journal perms = %o, want 600", info.Mode().Perm())
	}
	_ = reopened.Close()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(raw), "config.apply", "config.applyX", 1)
	if err := os.WriteFile(path, []byte(tampered), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("tampered journal was accepted")
	}
}
