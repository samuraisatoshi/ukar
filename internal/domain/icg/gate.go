package icg

import "time"

// GateStatus controls whether IaC edits are permitted for an env.
type GateStatus string

const (
	GateOpen   GateStatus = "open"
	GateClosed GateStatus = "closed"
)

// RequiredChecks are the session-level steps that must be completed before IaC edits.
var RequiredChecks = []string{"graph-view", "compliance-report"}

// Gate tracks the compliance gate status for a single (workspace, env) pair.
type Gate struct {
	WorkspaceID   string     `json:"workspace_id"`
	Env           string     `json:"env"`
	Status        GateStatus `json:"status"`
	BlockedReason string     `json:"blocked_reason,omitempty"`
	UpdatedAt     time.Time  `json:"updated_at"`
	NextRunAt     time.Time  `json:"next_run_at"`
}

// SessionMarker records which checklist steps a session has completed for
// a (workspace, env) pair.
type SessionMarker struct {
	SessionID      string    `json:"session_id"`
	WorkspaceID    string    `json:"workspace_id"`
	Env            string    `json:"env"`
	Checks         []string  `json:"checks"`
	Override       bool      `json:"override"`
	OverrideReason string    `json:"override_reason,omitempty"`
	ExpiresAt      time.Time `json:"expires_at"`
}

// GateCheckResult is the outcome of icg_gate-check for a session+env pair.
type GateCheckResult struct {
	OK            bool       `json:"ok"`
	GateStatus    GateStatus `json:"gate_status"`
	MissingChecks []string   `json:"missing_checks,omitempty"`
	Violations    []string   `json:"violations,omitempty"`
}

// ComplianceRun records the result of evaluating one policy against one
// entity, scoped to the workspace that owns the entity's env.
type ComplianceRun struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspace_id"`
	Env         string    `json:"env"`
	PolicyID    string    `json:"policy_id"`
	EntityID    string    `json:"entity_id,omitempty"`
	Status      string    `json:"status"` // pass | fail | skipped
	Detail      string    `json:"detail,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// EnvWorkspace is one (env, workspace_id) link in the env→workspace mapping
// (CD-ICG-WORKSPACE-ID-MANDATORY) — multiple workspaces may link the same
// env name independently.
type EnvWorkspace struct {
	Env         string `json:"env"`
	WorkspaceID string `json:"workspace_id"`
}
