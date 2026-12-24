package agentregistry

import (
	"strings"
	"time"

	"github.com/google/uuid"

	domainagent "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// IdentityInboxAddr is the durable, restart-invariant inbox address of a fixed
// A2A identity (workspace, alias) — a deterministic uuid v5 over the normalized
// identity (EP-123 W1c, CD-1278). Messages for a resident are appended here
// instead of the ephemeral per-session instance (uuid v5 of session_id), so a
// session restart (new session_id → new session instance) still drains its
// backlog. It shares the agent_inbox table's instance_id column — no schema
// change.
func IdentityInboxAddr(workspaceID, alias string) domainagent.InstanceID {
	ws := NormalizeWorkspace(workspaceID)
	return domainagent.InstanceID(uuid.NewSHA1(uuid.NameSpaceDNS, []byte("a2a-identity:"+ws+"/"+alias)).String())
}

// ResolveEntry maps a target (session_id, alias, instance_id, or "workspace/alias")
// to the full live roster entry, so callers can read its durable identity — not
// just the instance id that Resolve returns. Returns false when no live identity
// matches.
func (r *SessionRoster) ResolveEntry(target string) (RosterEntry, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	now := r.now()

	if key, ok := r.byInstance[target]; ok {
		if e, live := r.liveEntryLocked(key, now); live {
			return e, true
		}
	}
	if key, ok := r.bySession[target]; ok {
		if e, live := r.liveEntryLocked(key, now); live {
			return e, true
		}
	}
	if e, ok := r.entryByAliasLocked(target, now); ok {
		return e, true
	}
	return RosterEntry{}, false
}

// entryByAliasLocked returns the unique live entry whose alias matches, rejecting
// ambiguous matches across workspaces. Caller holds r.mu.
func (r *SessionRoster) entryByAliasLocked(alias string, now time.Time) (RosterEntry, bool) {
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
			return RosterEntry{}, false // ambiguous
		}
		cp := e
		matched = &cp
	}
	if matched != nil {
		return *matched, true
	}
	return RosterEntry{}, false
}

// IdentityForSession returns the durable (workspace, alias) of a session when it
// is a fixed identity, regardless of current liveness (the drain path needs it
// even for a session mid-restart). ok is false for transient/spawned or unknown
// sessions.
func (r *SessionRoster) IdentityForSession(sessionID string) (workspaceID, alias string, ok bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	key, found := r.bySession[sessionID]
	if !found {
		return "", "", false
	}
	e, exists := r.entries[key]
	if !exists || e.Kind != KindFixed || e.WorkspaceID == "" || e.Alias == "" {
		return "", "", false
	}
	return e.WorkspaceID, e.Alias, true
}

// WorkspaceForSession returns the workspace a session is currently attributed to
// (any kind), or ("", false) when the session is unknown. Used by the identity
// gate on agent.iam, where the claimed alias belongs to the session's workspace.
func (r *SessionRoster) WorkspaceForSession(sessionID string) (string, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	key, found := r.bySession[sessionID]
	if !found {
		return "", false
	}
	e, exists := r.entries[key]
	if !exists || e.WorkspaceID == "" {
		return "", false
	}
	return e.WorkspaceID, true
}

// FixedIdentityInbox returns the durable inbox address for target when target
// resolves to a live fixed identity, so agent.send can deliver to the durable
// address instead of an ephemeral instance. ok is false otherwise (caller keeps
// its existing instance-addressed delivery).
func (r *SessionRoster) FixedIdentityInbox(target string) (domainagent.InstanceID, bool) {
	e, ok := r.ResolveEntry(target)
	if !ok || e.Kind != KindFixed || e.WorkspaceID == "" || e.Alias == "" {
		return "", false
	}
	return IdentityInboxAddr(e.WorkspaceID, e.Alias), true
}
