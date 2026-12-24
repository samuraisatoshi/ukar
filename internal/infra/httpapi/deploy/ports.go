package deployhttp

import "context"

// ConfigResolver is an optional dependency (EP-115 W5). When wired, preflight
// resolves infra-derived config keys against the ICG graph and blocks the
// deploy on any manifest key whose value cannot be derived from a declared
// resource (it would otherwise be hand-typed/stale — the "deploy burro" class).
// Returns primitives to avoid coupling the deploy HTTP layer to the ICG domain.
type ConfigResolver interface {
	// ResolveConfig derives config values for env from graph outputs.
	ResolveConfig(ctx context.Context, env string) (resolved map[string]string, unresolved []string, err error)
	// CatalogKeys returns the config keys known to be infra-derived.
	CatalogKeys() []string
}

// GovernanceScoper resolves the workspace that owns shared deployment governance
// for a request's workspace (EP-117): a component resolves to its parent
// orchestrator, everything else to itself. Defined locally to avoid coupling the
// HTTP layer to the workspace app package.
type GovernanceScoper interface {
	GovernanceScope(ctx context.Context, wsID string) string
}

// ConsumerNotifier delivers a change notification to the consumer workspaces of a
// shared config (EP-117 W4). Best-effort: implementations must not block or fail
// the originating write. Nil disables notifications.
type ConsumerNotifier interface {
	NotifyConsumers(ctx context.Context, consumers []string, service, env, change string)
}

// WorkspaceExistence validates that a workspace id is registered before
// deploy.manifest-set-write-delegation (Decision D, 2026-08-29) grants it
// delegated write access — a typo'd delegate_workspace_id must 404, not
// silently grant a dangling permission nobody can ever exercise. Nil skips
// the check (tests).
type WorkspaceExistence interface {
	Exists(ctx context.Context, id string) (bool, error)
}

// ContractGateFinding mirrors appcontract.WorkspaceGateFinding without
// importing that package's GateDecision type, so this HTTP layer stays
// decoupled from app/contract's concrete types (CD-CONTRACT-C2). Decision is
// the plain string form ("blocked" | "advisory").
type ContractGateFinding struct {
	ContractID       string
	Decision         string
	ConsumerCount    int
	SuggestedVersion string
	Plan             string
}

// ContractGateSvc reports canonical-contract evolution-gate findings (CD-
// CONTRACT-C1/C2) for every contract owned by a workspace. Optional: nil
// disables the deploy_preflight contract-evolution-gate check entirely
// (backward-compatible — see preflight.go).
type ContractGateSvc interface {
	CheckWorkspace(ctx context.Context, ownerWorkspaceID string) ([]ContractGateFinding, error)
}
