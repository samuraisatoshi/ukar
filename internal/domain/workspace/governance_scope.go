package workspace

// GovernanceScope returns the workspace that owns shared deployment governance
// for a given workspace (EP-117). A component's shared config lives at its parent
// orchestrator; a standalone or orchestrator workspace owns its own governance.
//
// The rule is pure so it can be unit-tested without a repository:
//   - component with a non-empty parent  → parent (the orchestrator)
//   - anything else (standalone, orchestrator, or a component with no parent) → self
func GovernanceScope(wsType WorkspaceType, parentID, selfID string) string {
	if wsType == TypeComponent && parentID != "" {
		return parentID
	}
	return selfID
}
