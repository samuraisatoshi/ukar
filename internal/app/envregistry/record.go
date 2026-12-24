// Package envregistry is the durable control plane for provisioned environments
// (EP-121 W7). The provision paths (swarm SelectorProvisioner, cardtask.dispatch,
// worktree.manage) track their environments only in memory, so an ukar-core restart
// erases which worktree environments exist, who owns them, and why —
// leaving orphaned environments no one can account for.
//
// This package is the durable counterpart, mirroring agentregistry's session roster
// (EP-120): a PG-backed Store keeps the UKAR-semantic registry across restarts, while a
// Registry service holds the hot in-memory view and reconciles it against the runtime
// truth (worktree ListActive). It is additive — a nil Store leaves
// the registry in-memory only and provisioning behavior unchanged.
package envregistry

import "time"

// Kind identifies the isolation mechanism backing an environment. It mirrors
// provision.Kind by value but is redeclared here so this package carries no
// dependency on the provision domain.
type Kind string

const (
	// KindWorktree is a git worktree (checkout isolation).
	KindWorktree Kind = "worktree"
	// KindSwarmTeammate is a tmux/TeamCreate swarm teammate fleet (CD-SWARM-TEAMMATE-REAP):
	// the resource IS the OS process tree, not a filesystem checkout or container, so two
	// fields are repurposed for this Kind only — EnvID holds the tmux session name (the
	// durable, killable key) and Path holds a comma-separated list of the top-level
	// teammate PIDs captured at registration time (a tmux kill-server alone was observed
	// NOT to always reap Claude Code's own processes, so a PID-level fallback is required).
	KindSwarmTeammate Kind = "swarm-teammate"
)

// State is the lifecycle status of a registry row.
type State string

const (
	// StateActive: provisioned and touched within the idle window.
	StateActive State = "active"
	// StateIdle: provisioned but not touched within the idle window. Derived on
	// read from last_seen — never the stored value of a live row.
	StateIdle State = "idle"
	// StateOrphan: a registry row whose runtime environment no longer exists
	// (set by Reconcile against the runtime truth).
	StateOrphan State = "orphan"
	// StateReleased: explicitly torn down; retained only until reaped.
	StateReleased State = "released"
)

// EnvRecord is one provisioned environment tracked by the registry. EnvID is the
// durable key: a worktree's logical id
// (workerID/taskID). Owner is the session/alias that provisioned it; OwnerKind
// records the provision path (dispatch|swarm|manual).
type EnvRecord struct {
	EnvID       string    `json:"env_id"`
	WorkspaceID string    `json:"workspace_id"`
	Kind        Kind      `json:"kind"`
	Branch      string    `json:"branch,omitempty"`
	Path        string    `json:"path,omitempty"`
	RepoRoot    string    `json:"repo_root,omitempty"`
	Owner       string    `json:"owner,omitempty"`
	OwnerKind   string    `json:"owner_kind,omitempty"`
	Purpose     string    `json:"purpose,omitempty"`
	CardID      string    `json:"card_id,omitempty"`
	TaskID      string    `json:"task_id,omitempty"`
	State       State     `json:"state"`
	CreatedAt   time.Time `json:"created_at"`
	LastSeen    time.Time `json:"last_seen"`
}
