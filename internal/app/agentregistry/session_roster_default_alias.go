package agentregistry

// Read-only questions about the default alias of a workspace, asked by the announce
// handler before it decides what an announce with no alias may take
// (CD-A2A-ANNOUNCE-IMPLICIT-ALIAS).

// SessionAlias returns the alias a session already holds, or "" when it holds none or
// is not in the roster.
func (r *SessionRoster) SessionAlias(sessionID string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	key, ok := r.bySession[sessionID]
	if !ok {
		return ""
	}
	return r.entries[key].Alias
}

// FallbackClaimable reports whether sessionID may take the workspace default alias
// through an announce that named no alias: the (workspace, alias) row is free, expired
// or already its own. A row held by another live session is never claimable (CD-1271),
// so a taken alias can be told apart from a credential denial before the identity gate
// is consulted.
func (r *SessionRoster) FallbackClaimable(workspaceID, alias, sessionID string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.aliasRowClaimableLocked(NormalizeWorkspace(workspaceID), alias, KindFixed, sessionID, r.now())
}
