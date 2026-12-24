package agentregistry

import (
	"errors"
	"testing"
	"time"
)

func newTestRoster() *SessionRoster {
	fixed := time.Now()
	r := NewSessionRoster(90 * time.Second)
	r.now = func() time.Time { return fixed }
	return r
}

func announce(r *SessionRoster, sessionID string) {
	r.Announce(RosterEntry{SessionID: sessionID})
}

func TestSetAlias_NoConflict(t *testing.T) {
	r := newTestRoster()
	announce(r, "sess-a")

	entry, err := r.SetAlias("sess-a", "alpha")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if entry.Alias != "alpha" {
		t.Fatalf("want alias %q, got %q", "alpha", entry.Alias)
	}
}

func TestSetAlias_SameSession(t *testing.T) {
	r := newTestRoster()
	announce(r, "sess-a")
	if _, err := r.SetAlias("sess-a", "alpha"); err != nil {
		t.Fatalf("first SetAlias: %v", err)
	}

	// Re-register the same alias for the same session — must succeed.
	if _, err := r.SetAlias("sess-a", "alpha"); err != nil {
		t.Fatalf("re-register same session: %v", err)
	}
}

func TestSetAlias_Conflict(t *testing.T) {
	r := newTestRoster()
	announce(r, "sess-a")
	announce(r, "sess-b")

	if _, err := r.SetAlias("sess-a", "shared"); err != nil {
		t.Fatalf("first SetAlias: %v", err)
	}

	// A different session attempts to claim the same alias.
	_, err := r.SetAlias("sess-b", "shared")
	if !errors.Is(err, ErrAliasConflict) {
		t.Fatalf("want ErrAliasConflict, got %v", err)
	}
}

func TestResolve_Deterministic(t *testing.T) {
	r := newTestRoster()
	announce(r, "sess-a")
	if _, err := r.SetAlias("sess-a", "myagent"); err != nil {
		t.Fatalf("SetAlias: %v", err)
	}

	want := string(InstanceIDForSession("sess-a"))
	for i := range 20 {
		got, ok := r.Resolve("myagent")
		if !ok {
			t.Fatalf("iteration %d: Resolve returned not-found", i)
		}
		if string(got) != want {
			t.Fatalf("iteration %d: want %s, got %s", i, want, got)
		}
	}
}
