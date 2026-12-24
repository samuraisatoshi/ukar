package agentregistry

import "testing"

// CD-1278: the identity inbox address is deterministic, casing-insensitive on the
// workspace, and distinct per alias — so send and drain agree on one stable
// address across restarts.
func TestIdentityInboxAddr_DeterministicAndCasingInsensitive(t *testing.T) {
	a := IdentityInboxAddr("BACK-END", "go-workers")
	b := IdentityInboxAddr("back-end", "go-workers") // casing variant
	if a == "" {
		t.Fatal("identity inbox address must be non-empty")
	}
	if a != b {
		t.Fatalf("workspace casing must not change the address: %q vs %q", a, b)
	}
	if a == IdentityInboxAddr("BACK-END", "semantic-data") {
		t.Fatal("different aliases must yield different addresses")
	}
	// A restart uses the same (workspace, alias) → the same address.
	if a != IdentityInboxAddr("BACK-END", "go-workers") {
		t.Fatal("address must be stable across calls (restart-invariant)")
	}
}

// CD-1278: FixedIdentityInbox resolves a live fixed identity's durable address and
// declines for non-fixed / unknown targets (caller keeps instance addressing).
func TestFixedIdentityInbox(t *testing.T) {
	r := NewSessionRoster(0)
	r.Announce(RosterEntry{SessionID: "sessA", WorkspaceID: "BACK-END", Alias: "go-workers", Kind: KindFixed})
	r.Announce(RosterEntry{SessionID: "spw", WorkspaceID: "BACK-END", Alias: "helper", Kind: KindSpawned})

	if got, ok := r.FixedIdentityInbox("go-workers"); !ok || got != IdentityInboxAddr("BACK-END", "go-workers") {
		t.Fatalf("fixed identity must resolve to its durable inbox, got %q ok=%v", got, ok)
	}
	// Spawned is not a durable resident → no identity inbox rerouting.
	if _, ok := r.FixedIdentityInbox("helper"); ok {
		t.Fatal("spawned identity must not reroute to an identity inbox")
	}
	if _, ok := r.FixedIdentityInbox("unknown-alias"); ok {
		t.Fatal("unknown target must not resolve")
	}
}

// CD-1278: IdentityForSession returns the durable identity of a fixed session
// (used by the drain to additively read the identity inbox).
func TestIdentityForSession(t *testing.T) {
	r := NewSessionRoster(0)
	r.Announce(RosterEntry{SessionID: "sessA", WorkspaceID: "BACK-END", Alias: "go-workers", Kind: KindFixed})

	ws, alias, ok := r.IdentityForSession("sessA")
	if !ok || ws != "BACK-END" || alias != "go-workers" {
		t.Fatalf("IdentityForSession = (%q,%q,%v), want (BACK-END, go-workers, true)", ws, alias, ok)
	}
	if _, _, ok := r.IdentityForSession("nobody"); ok {
		t.Fatal("unknown session must yield ok=false")
	}
}
