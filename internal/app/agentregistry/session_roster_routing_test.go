package agentregistry

import "testing"

// TestResolve_DistinctAliasesSameWorkspace reproduces the #3 report ("2 sessions in the
// same workspace with different aliases → only the main receives") at the roster level.
// If the roster is the culprit this fails; it passing is evidence that resolution is
// correct and the defect lives in the client hooks' session_id/inbox handling
// (CD-A2A-ROUTING).
func TestResolve_DistinctAliasesSameWorkspace(t *testing.T) {
	r := NewSessionRoster(0)
	r.Announce(RosterEntry{SessionID: "sess-A", WorkspaceID: "W", Alias: "alpha", Kind: KindFixed})
	r.Announce(RosterEntry{SessionID: "sess-B", WorkspaceID: "W", Alias: "bravo", Kind: KindFixed})

	instA := string(InstanceIDForSession("sess-A"))
	instB := string(InstanceIDForSession("sess-B"))
	if instA == instB {
		t.Fatal("distinct session_ids must derive distinct instanceIDs")
	}
	if got, ok := r.Resolve("alpha"); !ok || string(got) != instA {
		t.Errorf("Resolve(alpha) = %q,%v; want %s,true", got, ok, instA)
	}
	if got, ok := r.Resolve("bravo"); !ok || string(got) != instB {
		t.Errorf("Resolve(bravo) = %q,%v; want %s,true", got, ok, instB)
	}
	if got, ok := r.Resolve("W/bravo"); !ok || string(got) != instB {
		t.Errorf("Resolve(W/bravo) tuple = %q,%v; want %s,true", got, ok, instB)
	}
	if got, ok := r.Resolve("W/alpha"); !ok || string(got) != instA {
		t.Errorf("Resolve(W/alpha) tuple = %q,%v; want %s,true", got, ok, instA)
	}
}

// TestDeregister_ClearsAliasCache proves the #2 ghost-inbox fix: a clean Deregister
// removes the alias from the stale cache so ResolveStale no longer targets the dead
// session's inbox.
func TestDeregister_ClearsAliasCache(t *testing.T) {
	r := NewSessionRoster(0)
	r.Announce(RosterEntry{SessionID: "s1", WorkspaceID: "W", Alias: "solo", Kind: KindFixed})
	if _, ok := r.ResolveStale("solo"); !ok {
		t.Fatal("alias should be in the stale cache after announce")
	}
	r.Deregister("s1")
	if _, ok := r.ResolveStale("solo"); ok {
		t.Error("Deregister must clear aliasCache — no ghost-inbox routing to a dead session")
	}
}

// TestDeregister_KeepsAliasCacheOfTakeover ensures Deregister does NOT evict a cache
// entry that a newer session already claimed for the same alias.
func TestDeregister_KeepsAliasCacheOfTakeover(t *testing.T) {
	r := NewSessionRoster(0)
	r.Announce(RosterEntry{SessionID: "old", WorkspaceID: "W", Alias: "shared", Kind: KindFixed})
	// A newer session takes over the same alias (its announce overwrites aliasCache).
	r.Announce(RosterEntry{SessionID: "new", WorkspaceID: "W2", Alias: "shared", Kind: KindFixed})
	r.Deregister("old")
	got, ok := r.ResolveStale("shared")
	if !ok || string(got) != string(InstanceIDForSession("new")) {
		t.Errorf("takeover alias cache must survive the old session's deregister, got %q,%v", got, ok)
	}
}
