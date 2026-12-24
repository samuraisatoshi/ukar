package agentregistry

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	domainagent "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
	"github.com/google/uuid"
)

// ErrInvalidAlias is returned by SetAlias when the alias is UUID-format or exceeds 64 chars.
var ErrInvalidAlias = errors.New("agentregistry: alias must be ≤64 chars and not UUID-format")

// uuidPattern matches the standard 8-4-4-4-12 UUID format to reject UUID-like aliases
// that would collide with session_id or instanceID in Resolve.
var uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ErrAliasConflict is returned by SetAlias when the alias is already held by a different identity.
var ErrAliasConflict = errors.New("agentregistry: alias already registered by another session")

// ErrSessionNotFound is returned by SetAlias when the session is not in the roster.
var ErrSessionNotFound = errors.New("agentregistry: session not in roster")

// Agent kinds govern identity durability and GC (EP-120).
const (
	// KindFixed is the resident agent of a workspace: one per workspace, alias =
	// canonical workspace name. Durable — listed even when offline.
	KindFixed = "fixed"
	// KindSpawned is an ephemeral spawned agent: many per workspace, own alias.
	// Reaped when its instance ends or its TTL elapses.
	KindSpawned = "spawned"
	// KindTransient is a session with no resolvable workspace: keyed by instance,
	// short-lived, never a durable identity.
	KindTransient = "transient"
)

// defaultRosterTTL is the CRASH-FALLBACK window, not the definition of "online":
// liveness follows the session lifecycle (announced on SessionStart → online, until
// Deregister on Stop → offline; CD-A2A-LIVENESS). The TTL only bounds how long a
// session that vanished WITHOUT a Deregister (crash, kill -9, laptop sleep) may linger
// before it is presumed dead. The refresher keeps an announced-and-not-deregistered
// session online across this window; a brief idle gap never marks a live CLI offline.
// Fixed identities persist past TTL (listed offline); spawned/transient are reaped.
const defaultRosterTTL = 4 * time.Hour

// transientTTL is the crash-fallback window for workspace-less sessions. They have no
// durable (workspace, alias) identity to anchor on, so absent an explicit Deregister
// they are presumed crashed only after this generous silence (CD-A2A-LIVENESS: 90min —
// a live CLI without a resolved workspace is still a live CLI, not a zombie at 30min).
const transientTTL = 90 * time.Minute

// RosterEntry is a live A2A session's presence record. The durable identity is
// (WorkspaceID, Alias); SessionID/InstanceID are attributes of the current live
// instance and are refreshed on every (re)announce (EP-120).
type RosterEntry struct {
	SessionID     string    `json:"session_id"`
	InstanceID    string    `json:"instance_id"`
	WorkspaceID   string    `json:"workspace_id,omitempty"` // attribution (domain the agent represents)
	Kind          string    `json:"kind,omitempty"`         // fixed | spawned | transient
	Client        string    `json:"client,omitempty"`       // "claude-code" | "opencode" | custom
	Cwd           string    `json:"cwd,omitempty"`
	Branch        string    `json:"branch,omitempty"`
	Model         string    `json:"model,omitempty"`
	Alias         string    `json:"alias,omitempty"`
	Online        bool      `json:"online"` // computed in List; not persisted authoritatively
	LastSeen      time.Time `json:"last_seen"`
	LastHeartbeat time.Time `json:"last_heartbeat"` // set only by Announce, not by refreshAll
}

// SessionRoster is an in-core, thread-safe registry of A2A identities keyed by
// (workspace_id, alias) for durable agents (fixed/spawned) and by instance for
// transient sessions. A restart re-announces the same identity and collapses onto
// the same row instead of accumulating (EP-120). It replaces the env-var
// (UKAR_AGENT_NAME) identity with discoverable, restart-invariant identity.
type SessionRoster struct {
	mu         sync.RWMutex
	entries    map[string]RosterEntry // identityKey -> entry
	byInstance map[string]string      // instanceID -> identityKey
	bySession  map[string]string      // sessionID  -> identityKey
	aliasCache map[string]string      // alias -> identityKey (persists beyond TTL, CD-998)
	ttl        time.Duration
	now        func() time.Time
	store      PresenceStore // CD-1131: durable PG backing; nil = in-memory only
}

// NewSessionRoster builds a roster with the given liveness TTL (<=0 uses the default).
func NewSessionRoster(ttl time.Duration) *SessionRoster {
	return NewSessionRosterWithStore(ttl, nil)
}

// NewSessionRosterWithStore builds a roster backed by a durable PresenceStore (CD-1131).
func NewSessionRosterWithStore(ttl time.Duration, store PresenceStore) *SessionRoster {
	if ttl <= 0 {
		ttl = defaultRosterTTL
	}
	return &SessionRoster{
		entries:    map[string]RosterEntry{},
		byInstance: map[string]string{},
		bySession:  map[string]string{},
		aliasCache: map[string]string{},
		ttl:        ttl,
		now:        time.Now,
		store:      store,
	}
}

// InstanceIDForSession derives the deterministic instanceID for a session_id — the
// same uuid v5 derivation used by the inbox/topic, so a roster entry maps to the
// exact A2A delivery target.
func InstanceIDForSession(sessionID string) domainagent.InstanceID {
	return domainagent.InstanceID(uuid.NewSHA1(uuid.NameSpaceDNS, []byte(sessionID)).String())
}

// NormalizeWorkspace upper-cases and trims a workspace_id so casing variants
// (acme-api vs acme-api) resolve to one identity (EP-120).
func NormalizeWorkspace(ws string) string { return strings.ToUpper(strings.TrimSpace(ws)) }

// deriveKind picks the kind when the caller did not set one: fixed when a workspace
// is known, transient otherwise. Callers (spawn) pass KindSpawned explicitly.
func deriveKind(kind, workspaceID string) string {
	switch kind {
	case KindFixed, KindSpawned, KindTransient:
		return kind
	default:
		if workspaceID != "" {
			return KindFixed
		}
		return KindTransient
	}
}

// identityKey is the durable key for fixed/spawned agents ((workspace, alias)); a
// transient session (no workspace/alias) is keyed by its instance so it stays
// distinct and short-lived.
func identityKey(workspaceID, alias, kind, instanceID string) string {
	if kind != KindTransient && workspaceID != "" && alias != "" {
		return "wsid\x1f" + workspaceID + "\x1f" + alias
	}
	return "inst\x1f" + instanceID
}

// ttlFor returns the expiry window for a kind: transient sessions expire fast.
func (r *SessionRoster) ttlFor(kind string) time.Duration {
	if kind == KindTransient {
		if transientTTL < r.ttl {
			return transientTTL
		}
	}
	return r.ttl
}

// isDurable reports whether an entry survives offline in the roster. Only a fixed
// identity WITH an alias is durable — a fixed row without an alias is incomplete
// (legacy/hydrated) and is reaped like an ephemeral one so it cannot linger.
func isDurable(e RosterEntry) bool { return e.Kind == KindFixed && e.Alias != "" }

// Announce upserts an identity's presence and refreshes its heartbeat. WorkspaceID is
// normalized; kind is derived when unset. When the same session moves to a different
// identity (e.g. transient -> fixed once its workspace resolves), the stale key is
// dropped. Metadata fields are updated only when non-empty. Returns the entry.
func (r *SessionRoster) Announce(e RosterEntry) RosterEntry {
	return r.AnnounceWithFallback(e, "")
}

// AnnounceWithFallback is Announce plus a default alias (CD-1270/CD-1271). The
// fallback is applied only AFTER merging with the session's established identity,
// only when the merged identity still has no alias — so a custom alias set via
// agent.iam is never clobbered by a bare heartbeat — and only when the
// (workspace, fallback) row is free, expired, or already this session's — so the
// workspace default alias names at most ONE live resident and concurrent sessions
// in the same workspace never collapse onto (and ping-pong over) a single row.
func (r *SessionRoster) AnnounceWithFallback(e RosterEntry, fallbackAlias string) RosterEntry {
	r.mu.Lock()
	defer r.mu.Unlock()

	e.WorkspaceID = NormalizeWorkspace(e.WorkspaceID)
	instanceID := string(InstanceIDForSession(e.SessionID))

	// Merge with the session's established identity FIRST, so a bare heartbeat
	// (empty workspace/alias/kind) keeps the identity instead of resetting it.
	var cur RosterEntry
	oldKey, hadOld := r.bySession[e.SessionID]
	if hadOld {
		cur = r.entries[oldKey]
	}
	if e.WorkspaceID != "" {
		cur.WorkspaceID = e.WorkspaceID
	}
	if e.Alias != "" {
		cur.Alias = e.Alias
	}
	// Kind resolution: an explicit request kind wins; otherwise inherit the
	// established kind, but re-derive from workspace presence when it is unset or
	// transient — so a session that gains a workspace (or a row hydrated with the
	// default 'transient') upgrades to fixed, while an explicit spawned kind sticks.
	kind := e.Kind
	if kind == "" {
		kind = cur.Kind
	}
	if kind == "" || kind == KindTransient {
		kind = deriveKind("", cur.WorkspaceID)
	}
	cur.Kind = kind
	cur.SessionID = e.SessionID
	cur.InstanceID = instanceID
	if e.Cwd != "" {
		cur.Cwd = e.Cwd
	}
	if e.Branch != "" {
		cur.Branch = e.Branch
	}
	if e.Model != "" {
		cur.Model = e.Model
	}
	if cur.Client == "" {
		if e.Client != "" {
			cur.Client = e.Client
		} else {
			cur.Client = "claude-code"
		}
	}
	now := r.now()
	cur.LastSeen = now
	cur.LastHeartbeat = now

	// CD-1270: the default alias applies only when the merged identity still has
	// none. CD-1271: and only when its (workspace, alias) row is claimable — a
	// second live session in the same workspace keeps its own instance-keyed row
	// instead of stealing the resident's.
	if cur.Alias == "" && fallbackAlias != "" && cur.WorkspaceID != "" {
		if r.aliasRowClaimableLocked(cur.WorkspaceID, fallbackAlias, cur.Kind, e.SessionID, now) {
			cur.Alias = fallbackAlias
		}
	}

	// Compute the key from the MERGED identity; drop the prior key when it moved
	// (transient->fixed, re-alias) so one session never occupies two rows.
	key := identityKey(cur.WorkspaceID, cur.Alias, cur.Kind, instanceID)
	// Identity takeover (EP-120 restart semantics — same explicit alias, new
	// session): evict the previous owner's reverse indexes so Resolve never returns
	// another session's instance (CD-1271). Fallback aliases never reach here while
	// the owner is live — aliasRowClaimableLocked refused the claim above.
	if owner, exists := r.entries[key]; exists && owner.SessionID != cur.SessionID {
		r.evictOwnerLocked(key, owner)
	}
	if hadOld && oldKey != key {
		r.dropKeyLocked(oldKey)
	}
	r.entries[key] = cur
	r.byInstance[instanceID] = key
	r.bySession[e.SessionID] = key
	if cur.Alias != "" {
		r.aliasCache[cur.Alias] = instanceID // CD-998: persists beyond reap for ResolveStale
	}
	r.persist(cur)
	return cur
}

// aliasRowClaimableLocked reports whether the (workspace, alias) row may be claimed
// by sessionID's fallback: free, expired, or already owned by that session. A live
// row owned by another session is never claimable via fallback (CD-1271). Caller
// holds r.mu.
func (r *SessionRoster) aliasRowClaimableLocked(workspaceID, alias, kind, sessionID string, now time.Time) bool {
	key := identityKey(workspaceID, alias, kind, "")
	owner, exists := r.entries[key]
	if !exists || owner.SessionID == sessionID {
		return true
	}
	_, live := r.liveEntryLocked(key, now)
	return !live
}

// evictOwnerLocked removes a displaced owner's reverse indexes and persisted row
// when its (workspace, alias) key is taken over by a different session, so
// Resolve(oldSession) can never return the new owner's instance (CD-1271
// anti-misrouting). The entries[key] slot itself is overwritten by the caller.
// Caller holds r.mu.
func (r *SessionRoster) evictOwnerLocked(key string, owner RosterEntry) {
	if r.bySession[owner.SessionID] == key {
		delete(r.bySession, owner.SessionID)
	}
	if r.byInstance[owner.InstanceID] == key {
		delete(r.byInstance, owner.InstanceID)
	}
	r.removePersisted(owner.InstanceID)
}

// dropKeyLocked removes an entry and its reverse-index rows. Caller holds r.mu.
func (r *SessionRoster) dropKeyLocked(key string) {
	e, ok := r.entries[key]
	if !ok {
		return
	}
	delete(r.entries, key)
	delete(r.byInstance, e.InstanceID)
	delete(r.bySession, e.SessionID)
	r.removePersisted(e.InstanceID)
}

// List returns the roster: every fixed identity (with Online reflecting liveness,
// so a resident stays a known member even when offline) plus spawned/transient
// identities that are still live. Expired spawned/transient are reaped here.
func (r *SessionRoster) List() []RosterEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	out := make([]RosterEntry, 0, len(r.entries))
	for key, e := range r.entries {
		online := e.LastSeen.After(now.Add(-r.ttlFor(e.Kind)))
		if !online && !isDurable(e) {
			r.dropKeyLocked(key) // reap expired ephemeral / incomplete identities
			continue
		}
		e.Online = online
		out = append(out, e)
	}
	return out
}

// liveEntryLocked returns the entry for key when it is still online. Caller holds r.mu.
func (r *SessionRoster) liveEntryLocked(key string, now time.Time) (RosterEntry, bool) {
	e, ok := r.entries[key]
	if !ok || !e.LastSeen.After(now.Add(-r.ttlFor(e.Kind))) {
		return RosterEntry{}, false
	}
	return e, true
}

// Resolve maps a target (instanceID, session_id, alias, or "workspace/alias") to a
// live instanceID for delivery. Returns ("", false) when no live identity matches.
func (r *SessionRoster) Resolve(target string) (domainagent.InstanceID, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	now := r.now()

	// Direct reverse-index hits: instance_id, session_id, then alias.
	if key, ok := r.byInstance[target]; ok {
		if e, live := r.liveEntryLocked(key, now); live {
			return domainagent.InstanceID(e.InstanceID), true
		}
	}
	if key, ok := r.bySession[target]; ok {
		if e, live := r.liveEntryLocked(key, now); live {
			return domainagent.InstanceID(e.InstanceID), true
		}
	}
	if id, ok := r.resolveAliasLocked(target, now); ok {
		return id, true
	}
	// "workspace/alias" tuple form.
	if ws, alias, found := strings.Cut(target, "/"); found {
		key := identityKey(NormalizeWorkspace(ws), alias, KindFixed, "")
		if e, live := r.liveEntryLocked(key, now); live {
			return domainagent.InstanceID(e.InstanceID), true
		}
	}
	return "", false
}

// resolveAliasLocked resolves a bare alias to a live instance, rejecting ambiguous
// matches (same alias live in >1 workspace). Caller holds r.mu.
func (r *SessionRoster) resolveAliasLocked(alias string, now time.Time) (domainagent.InstanceID, bool) {
	var matched *RosterEntry
	for i := range r.entries {
		e := r.entries[i]
		if e.Alias == "" || !strings.EqualFold(e.Alias, alias) {
			continue
		}
		if !e.LastSeen.After(now.Add(-r.ttlFor(e.Kind))) {
			continue
		}
		if matched != nil {
			return "", false // ambiguous across workspaces
		}
		cp := e
		matched = &cp
	}
	if matched != nil {
		return domainagent.InstanceID(matched.InstanceID), true
	}
	return "", false
}

// ResolveStale returns the last-known instanceID for an alias ignoring TTL (CD-998),
// so agent.send reaches the correct durable inbox even when the identity is offline.
func (r *SessionRoster) ResolveStale(alias string) (domainagent.InstanceID, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if id, ok := r.aliasCache[alias]; ok {
		return domainagent.InstanceID(id), true
	}
	return "", false
}

// LookupIdentity returns the entry for a (workspace, alias) identity regardless of
// liveness (a durable/fixed identity is deliverable even when offline via its inbox).
// Used by broadcast tuple fan-out (EP-120 W6).
func (r *SessionRoster) LookupIdentity(workspaceID, alias string) (RosterEntry, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	key := identityKey(NormalizeWorkspace(workspaceID), alias, KindFixed, "")
	e, ok := r.entries[key]
	if ok {
		e.Online = e.LastSeen.After(r.now().Add(-r.ttlFor(e.Kind)))
	}
	return e, ok
}

// ListByWorkspace returns the live identities of a workspace, optionally filtered to
// residents only (kind=fixed). Used by broadcast fan-out (EP-120 W6).
func (r *SessionRoster) ListByWorkspace(workspaceID string, includeSpawned bool) []RosterEntry {
	target := NormalizeWorkspace(workspaceID)
	out := make([]RosterEntry, 0)
	for _, e := range r.List() {
		if e.WorkspaceID != target {
			continue
		}
		if !includeSpawned && e.Kind != KindFixed {
			continue
		}
		out = append(out, e)
	}
	return out
}

// SetAlias overrides an identity's alias (agent.iam, CD-762), re-keying it and
// refreshing its heartbeat. ErrInvalidAlias for UUID/oversized aliases,
// ErrAliasConflict when another live identity in the same workspace holds it,
// ErrSessionNotFound when the session is absent.
func (r *SessionRoster) SetAlias(sessionID, alias string) (RosterEntry, error) {
	if len(alias) > 64 || uuidPattern.MatchString(alias) {
		return RosterEntry{}, ErrInvalidAlias
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	key, ok := r.bySession[sessionID]
	if !ok {
		return RosterEntry{}, ErrSessionNotFound
	}
	cur := r.entries[key]
	now := r.now()
	cutoff := now.Add(-r.ttl)
	for _, e := range r.entries {
		if e.SessionID == sessionID {
			continue
		}
		if strings.EqualFold(e.Alias, alias) && e.WorkspaceID == cur.WorkspaceID && e.LastSeen.After(cutoff) {
			return RosterEntry{}, fmt.Errorf("%w: owned by session %s", ErrAliasConflict, e.SessionID)
		}
	}

	r.dropKeyLocked(key)
	cur.Alias = alias
	cur.LastSeen = now
	newKey := identityKey(cur.WorkspaceID, cur.Alias, cur.Kind, cur.InstanceID)
	// The conflict scan above only blocks LIVE owners; an expired session may still
	// occupy newKey — evict its reverse indexes before overwriting (CD-1271).
	if owner, exists := r.entries[newKey]; exists && owner.SessionID != sessionID {
		r.evictOwnerLocked(newKey, owner)
	}
	r.entries[newKey] = cur
	r.byInstance[cur.InstanceID] = newKey
	r.bySession[sessionID] = newKey
	r.aliasCache[alias] = cur.InstanceID
	r.persist(cur)
	return cur, nil
}

// StartRefresher renews LastSeen for live entries at TTL/2, keeping idle sessions
// discoverable, and reaps expired ephemeral identities. Stops when ctx is cancelled.
func (r *SessionRoster) StartRefresher(ctx context.Context) {
	interval := r.ttl / 2
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				r.refreshAll()
			}
		}
	}()
}

// refreshAll keeps announced-and-not-deregistered sessions online, and reaps only
// those presumed crashed. Liveness follows the session lifecycle (CD-A2A-LIVENESS):
// an identity whose last real heartbeat is within its per-kind crash-fallback window
// (ttlFor) is kept online (LastSeen bumped) — a brief idle gap must NOT drop a live
// CLI, so the gate is the full window, not a short TTL/4 fraction. Only after silence
// exceeds the window is a session presumed crashed: non-durable identities are reaped;
// fixed identities persist listed-offline. An explicit Deregister (Stop hook) is the
// authoritative offline and removes the entry immediately, regardless of this window.
func (r *SessionRoster) refreshAll() {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	for key, e := range r.entries {
		window := r.ttlFor(e.Kind)
		if e.LastHeartbeat.After(now.Add(-window)) {
			e.LastSeen = now
			r.entries[key] = e
			continue
		}
		if !isDurable(e) && !e.LastSeen.After(now.Add(-window)) {
			r.dropKeyLocked(key)
		}
	}
}

// Deregister removes a session's identity immediately (Stop/SessionEnd or despawn,
// CD-763). Idempotent. For spawned agents this is the reap on task end (EP-120).
func (r *SessionRoster) Deregister(sessionID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if key, ok := r.bySession[sessionID]; ok {
		// A clean Stop is authoritative: also clear the stale-alias cache so
		// ResolveStale (CD-998) no longer routes agent.send to this dead session's
		// durable inbox (ghost-inbox, CD-A2A-ROUTING). Guard on instanceID so a newer
		// session that took over the same alias keeps its cache entry. Reap/re-key
		// paths intentionally keep aliasCache (an offline session may return).
		if e, exists := r.entries[key]; exists && e.Alias != "" && r.aliasCache[e.Alias] == e.InstanceID {
			delete(r.aliasCache, e.Alias)
		}
		r.dropKeyLocked(key)
	}
}
