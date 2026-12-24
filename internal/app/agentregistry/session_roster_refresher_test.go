package agentregistry

import (
	"context"
	"testing"
	"time"
)

func TestDefaultTTL_FourHours(t *testing.T) {
	if defaultRosterTTL != 4*time.Hour {
		t.Errorf("defaultRosterTTL = %v, want 4h", defaultRosterTTL)
	}
}

func TestStartRefresher_KeepsLiveEntriesVisible(t *testing.T) {
	ttl := 200 * time.Millisecond
	r := NewSessionRoster(ttl)

	// Use a controllable clock
	now := time.Now()
	r.now = func() time.Time { return now }

	r.Announce(RosterEntry{SessionID: "s1", Cwd: "/tmp"})

	// Advance time past TTL without a heartbeat — entry would expire
	now = now.Add(ttl + 10*time.Millisecond)

	// Without refresher: entry is expired
	if len(r.List()) != 0 {
		t.Fatal("expected expired entry before refresher runs")
	}

	// Reset clock, re-announce (simulate refresher bump)
	now = time.Now()
	r.Announce(RosterEntry{SessionID: "s1"})
	if len(r.List()) != 1 {
		t.Fatal("entry should be live after re-announce")
	}
}

func TestStartRefresher_StopsOnContextCancel(t *testing.T) {
	r := NewSessionRoster(2 * time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	r.StartRefresher(ctx)
	cancel() // should not block or panic
	time.Sleep(10 * time.Millisecond)
}

func TestRefreshAll_BumpsRecentHeartbeat(t *testing.T) {
	r := NewSessionRoster(1 * time.Hour) // TTL=1h, TTL/4=15min
	base := time.Now()
	r.now = func() time.Time { return base }
	r.Announce(RosterEntry{SessionID: "s1"}) // LastHeartbeat = base

	// Advance clock by 10 min (< TTL/4 = 15min) — heartbeat still fresh
	r.now = func() time.Time { return base.Add(10 * time.Minute) }
	r.refreshAll()

	r.mu.RLock()
	var entry RosterEntry
	for _, e := range r.entries {
		entry = e
	}
	r.mu.RUnlock()

	if !entry.LastSeen.Equal(base.Add(10 * time.Minute)) {
		t.Errorf("recent heartbeat: LastSeen not bumped: got %v", entry.LastSeen)
	}
}

func TestRefreshAll_DoesNotBumpAfterCrashWindow(t *testing.T) {
	r := NewSessionRoster(1 * time.Hour) // crash-fallback window = 1h for these entries
	base := time.Now()
	r.now = func() time.Time { return base }
	// Fixed identity so it persists (listed offline) rather than being reaped, letting
	// us inspect that it was NOT bumped.
	r.Announce(RosterEntry{SessionID: "s1", WorkspaceID: "WS", Alias: "a", Kind: KindFixed})

	// Silent for 90min (> 1h window) — presumed crashed, must NOT be bumped.
	r.now = func() time.Time { return base.Add(90 * time.Minute) }
	r.refreshAll()

	r.mu.RLock()
	var entry RosterEntry
	for _, e := range r.entries {
		entry = e
	}
	r.mu.RUnlock()

	if entry.LastSeen.Equal(base.Add(90 * time.Minute)) {
		t.Errorf("session silent beyond its crash-fallback window must not be bumped")
	}
}

// TestRefreshAll_KeepsIdleSessionOnlinePastOldGate is the CD-A2A-LIVENESS fix: a live
// CLI idle for 2h (well past the old TTL/4 = 1h zombie gate) but within its 4h
// crash-fallback window stays online — the refresher keeps bumping it. Under the old
// TTL/4 gate this session would have been abandoned and aged out.
func TestRefreshAll_KeepsIdleSessionOnlinePastOldGate(t *testing.T) {
	r := NewSessionRoster(0) // default 4h window
	base := time.Now()
	r.now = func() time.Time { return base }
	r.Announce(RosterEntry{SessionID: "s1", WorkspaceID: "WS", Alias: "dev", Kind: KindFixed})

	r.now = func() time.Time { return base.Add(2 * time.Hour) } // idle 2h > old 1h gate
	r.refreshAll()

	r.mu.RLock()
	var entry RosterEntry
	for _, e := range r.entries {
		entry = e
	}
	r.mu.RUnlock()
	if !entry.LastSeen.Equal(base.Add(2 * time.Hour)) {
		t.Errorf("idle-but-alive session within the crash window must stay refreshed (online), got LastSeen=%v", entry.LastSeen)
	}
}

// TestDeregisterIsAuthoritativeOffline: Deregister (Stop hook) removes the session
// immediately, regardless of any liveness window.
func TestDeregisterIsAuthoritativeOffline(t *testing.T) {
	r := NewSessionRoster(0)
	r.Announce(RosterEntry{SessionID: "s1", WorkspaceID: "WS", Alias: "dev", Kind: KindFixed})
	if len(r.List()) != 1 {
		t.Fatal("session should be online after announce")
	}
	r.Deregister("s1")
	for _, e := range r.List() {
		if e.SessionID == "s1" {
			t.Fatal("Deregister must remove the session immediately (authoritative offline)")
		}
	}
}
