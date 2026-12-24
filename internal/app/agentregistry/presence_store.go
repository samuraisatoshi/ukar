package agentregistry

import (
	"context"
	"fmt"
	"log/slog"
)

// PresenceStore is the durable backing for the session roster (CD-1131). It is
// implemented by infra/postgres over an UNLOGGED table: cheap hi-frequency heartbeat
// writes that survive a normal ukar-core process restart (Postgres keeps running). A
// nil store means the roster is in-memory only (no durability across restart).
type PresenceStore interface {
	Upsert(ctx context.Context, e RosterEntry) error
	Delete(ctx context.Context, instanceID string) error
	LoadAll(ctx context.Context) ([]RosterEntry, error)
}

// Hydrate loads all persisted presence rows into the in-memory cache on boot, so a
// fresh ukar-core process immediately sees the sessions that announced before the
// restart (fixes the "restart wipes the roster" invisibility). Call once at startup;
// no-op when store is nil.
func (r *SessionRoster) Hydrate(ctx context.Context) error {
	if r.store == nil {
		return nil
	}
	rows, err := r.store.LoadAll(ctx)
	if err != nil {
		return fmt.Errorf("roster hydrate: %w", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range rows {
		e.WorkspaceID = NormalizeWorkspace(e.WorkspaceID)
		if e.Kind == "" {
			e.Kind = deriveKind("", e.WorkspaceID)
		}
		key := identityKey(e.WorkspaceID, e.Alias, e.Kind, e.InstanceID)
		r.entries[key] = e
		r.byInstance[e.InstanceID] = key
		if e.SessionID != "" {
			r.bySession[e.SessionID] = key
		}
		if e.Alias != "" {
			r.aliasCache[e.Alias] = e.InstanceID
		}
	}
	return nil
}

// persist write-throughs a single entry to the durable store (CD-1131). Best-effort:
// a failure is logged (never silently swallowed) but does not fail the in-memory
// update — liveness stays correct and the next heartbeat retries the write. Invoked
// under r.mu; the UNLOGGED upsert is cheap (lock-granularity tuning is CD-1134).
func (r *SessionRoster) persist(e RosterEntry) {
	if r.store == nil {
		return
	}
	if err := r.store.Upsert(context.Background(), e); err != nil {
		slog.Error("roster: presence upsert failed", "instance_id", e.InstanceID, "err", err)
	}
}

// removePersisted deletes an entry from the durable store (CD-1131). Best-effort, logged.
func (r *SessionRoster) removePersisted(instanceID string) {
	if r.store == nil {
		return
	}
	if err := r.store.Delete(context.Background(), instanceID); err != nil {
		slog.Error("roster: presence delete failed", "instance_id", instanceID, "err", err)
	}
}
