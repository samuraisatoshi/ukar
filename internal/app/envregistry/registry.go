package envregistry

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"
)

// defaultIdleAfter is how long since last_seen a live row is considered idle when
// listing/reaping. Chosen conservatively so an environment reused across a working
// session is not flagged idle mid-use.
const defaultIdleAfter = 2 * time.Hour

// Registry is the in-memory hot view of provisioned environments, write-through to a
// durable Store. It mirrors agentregistry.SessionRoster: the map is the fast path, the
// Store makes it survive restart, and persistence is best-effort (a failure is logged,
// never swallowed, and never fails the in-memory update). Safe for concurrent use.
type Registry struct {
	mu        sync.Mutex
	store     Store
	envs      map[string]EnvRecord
	clock     func() time.Time
	idleAfter time.Duration
}

// New returns a registry backed by store (nil = in-memory only).
func New(store Store) *Registry {
	return &Registry{
		store:     store,
		envs:      make(map[string]EnvRecord),
		clock:     time.Now,
		idleAfter: defaultIdleAfter,
	}
}

// Record upserts a provisioned environment. CreatedAt is preserved across re-records
// of the same env_id; LastSeen is stamped now; empty Kind/State default to
// worktree/active. A blank EnvID is ignored (nothing to key on).
func (r *Registry) Record(rec EnvRecord) {
	if rec.EnvID == "" {
		return
	}
	now := r.clock()
	r.mu.Lock()
	if existing, ok := r.envs[rec.EnvID]; ok && !existing.CreatedAt.IsZero() {
		rec.CreatedAt = existing.CreatedAt
	}
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = now
	}
	rec.LastSeen = now
	if rec.State == "" {
		rec.State = StateActive
	}
	if rec.Kind == "" {
		rec.Kind = KindWorktree
	}
	r.envs[rec.EnvID] = rec
	r.mu.Unlock()
	r.persist(rec)
}

// Forget removes an environment on clean release/teardown. Idempotent — a delete is
// issued to the store even when the row was not cached, so a stale durable row left by
// a prior process is cleared.
func (r *Registry) Forget(envID string) {
	if envID == "" {
		return
	}
	r.mu.Lock()
	delete(r.envs, envID)
	r.mu.Unlock()
	r.removePersisted(envID)
}

// Touch refreshes last_seen for envID and clears an idle/orphan flag (the environment
// proved live). Unknown ids are ignored.
func (r *Registry) Touch(envID string) {
	now := r.clock()
	r.mu.Lock()
	rec, ok := r.envs[envID]
	if ok {
		rec.LastSeen = now
		if rec.State == StateIdle || rec.State == StateOrphan {
			rec.State = StateActive
		}
		r.envs[envID] = rec
	}
	r.mu.Unlock()
	if ok {
		r.persist(rec)
	}
}

// Filter narrows a List/Reap. Zero fields match everything; State matches the
// effective (idle-derived) state; MinAge requires last_seen older than the cutoff.
type Filter struct {
	WorkspaceID string
	Owner       string
	Kind        Kind
	State       State
	MinAge      time.Duration
}

// List returns a workspace/owner/state/age-filtered snapshot, sorted by env_id, with
// each record's State set to its effective value (a live row past idleAfter reads as
// idle without mutating the stored row).
func (r *Registry) List(f Filter) []EnvRecord {
	now := r.clock()
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]EnvRecord, 0, len(r.envs))
	for _, rec := range r.envs {
		if f.WorkspaceID != "" && rec.WorkspaceID != f.WorkspaceID {
			continue
		}
		if f.Owner != "" && rec.Owner != f.Owner {
			continue
		}
		if f.Kind != "" && rec.Kind != f.Kind {
			continue
		}
		eff := effectiveState(rec, now, r.idleAfter)
		if f.State != "" && eff != f.State {
			continue
		}
		if f.MinAge > 0 && now.Sub(rec.LastSeen) < f.MinAge {
			continue
		}
		rec.State = eff
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EnvID < out[j].EnvID })
	return out
}

// Reconcile aligns the registry with the runtime truth for one workspace: every cached
// row in scope whose env_id is absent from liveIDs is marked orphan (persisted); a row
// that reappears is restored to active. Returns the live ids with no registry row
// (untracked), sorted. workspaceID scopes the comparison to the probed repo — rows of
// other workspaces are out of scope (never orphaned by a probe that didn't cover them);
// an empty workspaceID considers every row. Released rows are left untouched.
func (r *Registry) Reconcile(liveIDs map[string]bool, workspaceID string) []string {
	now := r.clock()
	r.mu.Lock()
	var toPersist []EnvRecord
	seen := make(map[string]bool, len(r.envs))
	for id, rec := range r.envs {
		if workspaceID != "" && rec.WorkspaceID != workspaceID {
			continue
		}
		seen[id] = true
		if rec.State == StateReleased {
			continue
		}
		switch {
		case liveIDs[id] && rec.State == StateOrphan:
			rec.State = StateActive
			rec.LastSeen = now
			r.envs[id] = rec
			toPersist = append(toPersist, rec)
		case !liveIDs[id] && rec.State != StateOrphan:
			rec.State = StateOrphan
			r.envs[id] = rec
			toPersist = append(toPersist, rec)
		}
	}
	r.mu.Unlock()
	for _, rec := range toPersist {
		r.persist(rec)
	}
	var untracked []string
	for id := range liveIDs {
		if !seen[id] {
			untracked = append(untracked, id)
		}
	}
	sort.Strings(untracked)
	return untracked
}

// ReapPolicy selects rows to remove. A row is reaped when its effective state is in
// States (any, when empty) AND — if OlderThan is set — its last_seen is older than the
// cutoff, optionally scoped to one workspace.
type ReapPolicy struct {
	States      []State
	OlderThan   time.Duration
	WorkspaceID string
}

// Reap removes the rows matching policy from the cache and the store, returning the
// removed env_ids sorted. This is the GC absorbed from CD-1256.
func (r *Registry) Reap(p ReapPolicy) []string {
	now := r.clock()
	stateSet := make(map[State]bool, len(p.States))
	for _, s := range p.States {
		stateSet[s] = true
	}
	r.mu.Lock()
	var removed []string
	for id, rec := range r.envs {
		if p.WorkspaceID != "" && rec.WorkspaceID != p.WorkspaceID {
			continue
		}
		if len(stateSet) > 0 && !stateSet[effectiveState(rec, now, r.idleAfter)] {
			continue
		}
		if p.OlderThan > 0 && now.Sub(rec.LastSeen) < p.OlderThan {
			continue
		}
		delete(r.envs, id)
		removed = append(removed, id)
	}
	r.mu.Unlock()
	for _, id := range removed {
		r.removePersisted(id)
	}
	sort.Strings(removed)
	return removed
}

// Claim reassigns ownership of an existing environment (registry-claim), refreshing
// last_seen. ownerKind is updated only when non-empty. Reports false for an unknown id.
func (r *Registry) Claim(envID, owner, ownerKind string) bool {
	now := r.clock()
	r.mu.Lock()
	rec, ok := r.envs[envID]
	if ok {
		rec.Owner = owner
		if ownerKind != "" {
			rec.OwnerKind = ownerKind
		}
		rec.LastSeen = now
		r.envs[envID] = rec
	}
	r.mu.Unlock()
	if ok {
		r.persist(rec)
	}
	return ok
}

// reaperInterval is how often StartReaper garbage-collects terminal/aged rows.
const reaperInterval = 30 * time.Minute

// orphanReapAfter keeps a reconciled orphan around long enough to be inspected/reclaimed
// before it is garbage-collected.
const orphanReapAfter = 24 * time.Hour

// StartReaper runs the durable GC loop (the roster-refresher counterpart): it drops
// released rows and orphans older than orphanReapAfter until ctx is cancelled. Orphan
// detection itself is on-demand via Reconcile (registry-list) — this only collects rows
// already terminal or aged out. No-op semantics when the registry is empty.
func (r *Registry) StartReaper(ctx context.Context) {
	go func() {
		t := time.NewTicker(reaperInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				r.Reap(ReapPolicy{States: []State{StateReleased}})
				r.Reap(ReapPolicy{States: []State{StateOrphan}, OlderThan: orphanReapAfter})
			}
		}
	}()
}

// Hydrate loads all persisted rows into the cache on boot, so a fresh ukar-core process
// immediately sees environments provisioned before the restart. No-op when store is nil.
func (r *Registry) Hydrate(ctx context.Context) error {
	if r.store == nil {
		return nil
	}
	rows, err := r.store.LoadAll(ctx)
	if err != nil {
		return fmt.Errorf("envregistry hydrate: %w", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rec := range rows {
		r.envs[rec.EnvID] = rec
	}
	return nil
}

// effectiveState derives idle from age for otherwise-active rows; orphan/released are
// terminal and returned as stored.
func effectiveState(rec EnvRecord, now time.Time, idleAfter time.Duration) State {
	if rec.State == StateOrphan || rec.State == StateReleased {
		return rec.State
	}
	if idleAfter > 0 && now.Sub(rec.LastSeen) >= idleAfter {
		return StateIdle
	}
	return StateActive
}

func (r *Registry) persist(rec EnvRecord) {
	if r.store == nil {
		return
	}
	if err := r.store.Upsert(context.Background(), rec); err != nil {
		slog.Error("envregistry: upsert failed", "env_id", rec.EnvID, "err", err)
	}
}

func (r *Registry) removePersisted(envID string) {
	if r.store == nil {
		return
	}
	if err := r.store.Delete(context.Background(), envID); err != nil {
		slog.Error("envregistry: delete failed", "env_id", envID, "err", err)
	}
}
