package agentregistry

import (
	"errors"
	"testing"
	"time"
)

func TestSetAlias_IgnoresExpiredConflict(t *testing.T) {
	r := NewSessionRoster(1 * time.Hour)
	base := time.Now()
	r.now = func() time.Time { return base }

	// Session A announces and takes alias "bot"
	r.Announce(RosterEntry{SessionID: "sA"})
	if _, err := r.SetAlias("sA", "bot"); err != nil {
		t.Fatalf("SetAlias sA: %v", err)
	}

	// Advance past TTL — session A is now expired
	r.now = func() time.Time { return base.Add(2 * time.Hour) }

	// Session B announces and tries to claim "bot"
	r.Announce(RosterEntry{SessionID: "sB"})
	if _, err := r.SetAlias("sB", "bot"); err != nil {
		t.Errorf("expired session should not block alias reuse: %v", err)
	}
}

func TestSetAlias_RejectsUUIDAliases(t *testing.T) {
	r := NewSessionRoster(0)
	r.Announce(RosterEntry{SessionID: "s1"})

	uuidAlias := "83e83345-ac0b-4014-a2af-a2a09cefc3bd"
	_, err := r.SetAlias("s1", uuidAlias)
	if !errors.Is(err, ErrInvalidAlias) {
		t.Errorf("UUID alias: got %v, want ErrInvalidAlias", err)
	}
}

func TestSetAlias_RejectsTooLongAlias(t *testing.T) {
	r := NewSessionRoster(0)
	r.Announce(RosterEntry{SessionID: "s1"})

	longAlias := "abcdefghijklmnopqrstuvwxyz-abcdefghijklmnopqrstuvwxyz-abcdefghijklm" // 65 chars
	_, err := r.SetAlias("s1", longAlias)
	if !errors.Is(err, ErrInvalidAlias) {
		t.Errorf("long alias: got %v, want ErrInvalidAlias", err)
	}
}

func TestAnnounce_PreservesExplicitAlias(t *testing.T) {
	r := NewSessionRoster(0)
	r.Announce(RosterEntry{SessionID: "s1"})

	// SetAlias sets an explicit alias
	if _, err := r.SetAlias("s1", "my-agent"); err != nil {
		t.Fatalf("SetAlias: %v", err)
	}

	// Announce comes in WITHOUT alias — should not overwrite
	r.Announce(RosterEntry{SessionID: "s1", Cwd: "/new-cwd"})

	list := r.List()
	if len(list) != 1 || list[0].Alias != "my-agent" {
		t.Errorf("alias clobbered by bare Announce: got %+v", list)
	}
}

func TestAnnounce_SeedsAliasWhenEmpty(t *testing.T) {
	r := NewSessionRoster(0)
	// Announce WITH alias on first announce
	r.Announce(RosterEntry{SessionID: "s1", Alias: "seeded"})

	list := r.List()
	if len(list) != 1 || list[0].Alias != "seeded" {
		t.Errorf("alias not seeded: got %+v", list)
	}

	// Second announce without alias — alias must be preserved
	r.Announce(RosterEntry{SessionID: "s1"})
	list = r.List()
	if list[0].Alias != "seeded" {
		t.Errorf("alias cleared by second Announce: got %+v", list)
	}
}

func TestAnnounce_ClientFieldOpenCode(t *testing.T) {
	r := NewSessionRoster(0)
	r.Announce(RosterEntry{SessionID: "oc-1234", Client: "opencode"})
	list := r.List()
	if len(list) != 1 || list[0].Client != "opencode" {
		t.Errorf("opencode client not stored: got %+v", list)
	}
}

func TestAnnounce_ClientDefaultsToClaudeCode(t *testing.T) {
	r := NewSessionRoster(0)
	r.Announce(RosterEntry{SessionID: "cc-5678"}) // no Client field
	list := r.List()
	if len(list) != 1 || list[0].Client != "claude-code" {
		t.Errorf("expected default client=claude-code: got %+v", list)
	}
}

func TestAnnounce_ClientNotOverwrittenOnHeartbeat(t *testing.T) {
	r := NewSessionRoster(0)
	r.Announce(RosterEntry{SessionID: "oc-1234", Client: "opencode"})
	// Heartbeat without client field — must not reset to default
	r.Announce(RosterEntry{SessionID: "oc-1234"})
	list := r.List()
	if list[0].Client != "opencode" {
		t.Errorf("client overwritten on heartbeat: got %+v", list)
	}
}

// ── CD-998: aliasCache tests ──────────────────────────────────────────────────

func TestAliasCache_updatedOnSetAlias(t *testing.T) {
	r := NewSessionRoster(0)
	r.Announce(RosterEntry{SessionID: "s-setaliascheck"})
	if _, err := r.SetAlias("s-setaliascheck", "my-alias"); err != nil {
		t.Fatalf("SetAlias: %v", err)
	}
	id, ok := r.ResolveStale("my-alias")
	if !ok || id == "" {
		t.Error("aliasCache not updated by SetAlias")
	}
}

func TestAliasCache_updatedOnAnnounceWithAlias(t *testing.T) {
	r := NewSessionRoster(0)
	r.Announce(RosterEntry{SessionID: "s-announcealiascheck", Alias: "seeded-alias"})
	id, ok := r.ResolveStale("seeded-alias")
	if !ok || id == "" {
		t.Error("aliasCache not updated by Announce with alias")
	}
}

func TestResolveStale_returnsInstanceIDAfterTTLExpiry(t *testing.T) {
	r := NewSessionRoster(1 * time.Hour)
	base := time.Now()
	r.now = func() time.Time { return base }

	r.Announce(RosterEntry{SessionID: "s-stale-test"})
	if _, err := r.SetAlias("s-stale-test", "stale-alias"); err != nil {
		t.Fatalf("SetAlias: %v", err)
	}

	// Advance past TTL — entry is expired and List() would not return it.
	r.now = func() time.Time { return base.Add(2 * time.Hour) }
	if len(r.List()) != 0 {
		t.Fatal("expected expired entry to be absent from List()")
	}

	// ResolveStale must still find it in aliasCache.
	id, ok := r.ResolveStale("stale-alias")
	if !ok || id == "" {
		t.Error("ResolveStale must return instanceID even after TTL expiry")
	}
}

func TestResolveStale_unknownAlias_returnsFalse(t *testing.T) {
	r := NewSessionRoster(0)
	_, ok := r.ResolveStale("never-registered")
	if ok {
		t.Error("ResolveStale must return false for aliases that were never registered")
	}
}
