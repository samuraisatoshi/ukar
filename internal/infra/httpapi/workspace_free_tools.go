package httpapi

// workspaceFreeTools: exact /tools/<name> routes that need no workspace; default deny, no prefixes, mirrored in
// ukar-mcp/src/workspaceGuard.ts. Spec: vault 12-Scope-Docs/CD-CORE-WORKSPACE-FAIL-CLOSED.md (Free tools).
var workspaceFreeTools = map[string]struct{}{
	// Server state and workspace discovery.
	"healthcheck": {}, "bootstrap": {},
	"workspace.list": {}, "workspace.register": {}, "workspace.resolve": {}, "workspace.resolve-path": {},
	"workspace.info": {}, "workspace.import": {},
	// A2A identity and messaging: scoped by the session identity, not by a workspace.
	"agent.roster": {}, "agent.roster-announce": {}, "agent.roster-deregister": {}, "agent.iam": {},
	"agent.send": {}, "agent.receive": {}, "agent.broadcast": {}, "agent.inbox-drain": {},
	"agent.inbox-status": {}, "agent.credential-bootstrap": {}, "agent.health": {}, "agent.list": {},
	"agent.status": {},
	// Global oracle: the guides are the same for every workspace.
	"oracle.audit": {}, "oracle.consult": {}, "oracle.coverage-audit": {}, "oracle.digest-backfill": {},
	"oracle.digest-generate": {}, "oracle.gaps-report": {}, "oracle.guide-factory-approve": {},
	"oracle.guide-factory-batch": {}, "oracle.guide-factory-list": {}, "oracle.guide-factory-reject": {},
	"oracle.guide-factory-run": {}, "oracle.health": {}, "oracle.reindex": {}, "oracle.reindex-status": {},
	"oracle.scaffold": {}, "oracle.search-tools": {}, "oracle.stale-mark": {}, "oracle.stale-report": {},
	"oracle.stale-resolve": {}, "oracle.tool-error-report": {},
	"rag.oracle-index": {}, "rag.oracle-search": {},
	// Global config and artifact refs.
	"config.get": {}, "config.list": {}, "config.set": {}, "config.reset": {},
	"ai-config.get": {}, "ai-config.set-role": {}, "ai-config.set-provider": {}, "ai-config.validate": {},
	"ref.put": {}, "ref.read": {},
	// Persistent MCP API keys are server-scoped rather than workspace-scoped.
	"security.api-key-create": {}, "security.api-key-list": {}, "security.api-key-revoke": {},
	// Worker factory probes and OS keyring keys are host-scoped; routing writes enforce workspace_id inside the handler (ADR-016).
	"provider.list": {}, "provider.configure": {}, "provider.test": {}, "provider.revoke": {},
	// Terminal sessions (PTY sessions require a workspace — CD-WSISO-03).
	"terminal.capabilities": {}, "terminal.session-close": {}, "terminal.session-input": {},
	"terminal.session-list": {}, "terminal.session-resize": {}, "terminal.session-start": {},
	"terminal.session-stream": {},
	// The handler finds the workspace from the cwd in the body.
	"runbookforge.observe": {},
}

// IsWorkspaceFreeTool reports whether the tool name is on the exact free list.
func IsWorkspaceFreeTool(name string) bool {
	_, ok := workspaceFreeTools[name]
	return ok
}

// WorkspaceFreeToolNames returns the free list, for the cross-check tests.
func WorkspaceFreeToolNames() []string {
	names := make([]string, 0, len(workspaceFreeTools))
	for n := range workspaceFreeTools {
		names = append(names, n)
	}
	return names
}
