package kanban

import "context"

// Policy describes a governance rule enforced by the system.
type Policy struct {
	// Name is a short machine-readable identifier (e.g. "wip-limit").
	Name string `json:"name" yaml:"name"`
	// Description is a human-readable summary of what the policy enforces.
	Description string `json:"description" yaml:"description"`
	// Rule is the formal constraint or condition expressed concisely.
	Rule string `json:"rule" yaml:"rule"`
}

// PolicyReader loads the active set of governance policies.
// Implementations source policies from YAML files, a database, or a remote
// config service — the domain depends only on this abstraction (DIP).
type PolicyReader interface {
	Policies(ctx context.Context) ([]Policy, error)
}
