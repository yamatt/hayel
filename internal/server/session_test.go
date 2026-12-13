package server

import (
	"testing"
	"time"
)

func TestSessionStoreLifecycle(t *testing.T) {
	store := newSessionStore(time.Hour)
	store.put("abc", "user-1", nil)
	if !store.valid("abc") {
		t.Fatal("expected session to be valid after put")
	}
	if store.valid("missing") {
		t.Fatal("expected missing session to be invalid")
	}
	store.delete("abc")
	if store.valid("abc") {
		t.Fatal("expected session to be invalid after delete")
	}
}

func TestSessionStoreExpiry(t *testing.T) {
	store := newSessionStore(time.Millisecond)
	store.put("abc", "user-1", nil)
	time.Sleep(10 * time.Millisecond)
	if store.valid("abc") {
		t.Fatal("expected session to be invalid once its ttl has elapsed")
	}
}

func TestSessionStoreCarriesRepoPatterns(t *testing.T) {
	store := newSessionStore(time.Hour)
	store.put("abc", "user-1", []string{"ops/*", "infra/hooks"})
	entry, ok := store.get("abc")
	if !ok {
		t.Fatal("expected session to be present")
	}
	if len(entry.patterns) != 2 || entry.patterns[0] != "ops/*" || entry.patterns[1] != "infra/hooks" {
		t.Fatalf("patterns = %#v, want [ops/* infra/hooks]", entry.patterns)
	}
}
