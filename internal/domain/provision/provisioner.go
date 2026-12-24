// Package provision abstracts how an isolated per-worker/per-card environment
// is materialized, so callers (cardtask.dispatch, swarm) depend on one Port
// instead of a concrete mechanism. Currently backed by git worktrees
// (checkout isolation; RunCmd executes on the host in that path).
package provision

// Kind identifies which isolation mechanism backs a Handle.
type Kind string

const (
	// KindWorktree is git-worktree provisioning (checkout isolation).
	KindWorktree Kind = "worktree"
)

// Handle identifies one provisioned environment. ID is the caller's logical
// key (cardID or workerID). Path is the host filesystem path callers can
// inspect/operate on; Branch is the git branch the work lands on.
type Handle struct {
	Kind   Kind
	ID     string
	Branch string
	Path   string
}

// Provisioner materializes, runs commands in, and tears down isolated
// environments. Implementations must be safe for concurrent use.
type Provisioner interface {
	// Kind reports which mechanism this provisioner backs.
	Kind() Kind
	// Healthy reports whether this provisioner can currently provision.
	Healthy() bool
	// Provision allocates an environment identified by id, on branch (an empty
	// branch lets the implementation derive its default), with a human title.
	// Returns the handle to operate on.
	Provision(id, branch, title string) (Handle, error)
	// RunCmd executes command in the environment named by h and returns its
	// combined output.
	RunCmd(h Handle, command string) (string, error)
	// Release tears down the environment named by h. Idempotent.
	Release(h Handle) error
}
