package worktree

// WorktreeAction is the operation requested on the worktree service.
type WorktreeAction string

const (
	ActionProvision   WorktreeAction = "provision"
	ActionRelease     WorktreeAction = "release"
	ActionPruneAll    WorktreeAction = "pruneAll"
	ActionListActive  WorktreeAction = "listActive"
)

// WorktreeRecord tracks a provisioned worktree keyed by card ID.
type WorktreeRecord struct {
	CardID string `json:"card_id"`
	Path   string `json:"path"`
	Branch string `json:"branch"`
}

// ProvisionResult is returned by a successful Provision call.
type ProvisionResult struct {
	CardID  string `json:"card_id"`
	Path    string `json:"path"`
	Branch  string `json:"branch"`
	Created bool   `json:"created"`
}

// ManageResult is the generic response for worktree.manage calls.
type ManageResult struct {
	Action  WorktreeAction   `json:"action"`
	CardID  string           `json:"card_id,omitempty"`
	Records []WorktreeRecord `json:"records,omitempty"`
	Created bool             `json:"created,omitempty"`
	Path    string           `json:"path,omitempty"`
	Branch  string           `json:"branch,omitempty"`
	Pruned  int              `json:"pruned,omitempty"`
}
