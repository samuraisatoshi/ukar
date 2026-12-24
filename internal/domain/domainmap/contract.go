package domainmap

// Contract represents a formal interface agreement that types within a
// workspace are expected to satisfy. The InterfaceFQN field links the contract
// to the concrete interface entity in the code graph, allowing the
// ConformanceChecker to enumerate implementors and verify their signatures.
//
// Contracts are workspace-scoped: the same interface may be registered as
// different contracts in different workspaces with different rule names.
type Contract struct {
	// ID is the unique identifier of this contract record (e.g. a UUID).
	ID string

	// Name is a human-readable label for this contract (e.g. "Repository
	// interface contract" or "Handler compliance rule").
	Name string

	// InterfaceFQN is the fully-qualified name of the interface that defines
	// the contract's requirements (e.g. "github.com/samuraisatoshi/ukar/internal/domain/rag.Chunker").
	InterfaceFQN string

	// WorkspaceID scopes this contract to a specific analysis workspace.
	WorkspaceID string

	// Metadata carries arbitrary key-value annotations (e.g. "severity",
	// "owner", "docs-url").
	Metadata map[string]string
}

// Violation records a single non-compliance finding for a specific code entity
// within a conformance check run.
type Violation struct {
	// FQN is the fully-qualified name of the code entity that failed the rule.
	FQN string

	// Message is a human-readable description of the violation, suitable for
	// display in reports and CLI output.
	Message string
}

// ConformanceResult aggregates the outcome of evaluating one contract rule
// against the entire workspace. A result is produced per rule, not per entity,
// so the Violations slice may be empty (Passed == true) or non-empty.
type ConformanceResult struct {
	// Rule is the name or identifier of the contract rule that was evaluated.
	Rule string

	// Passed is true when no violations were found for this rule.
	Passed bool

	// Violations holds the individual non-compliance findings. It is nil (or
	// empty) when Passed is true.
	Violations []Violation

	// Error is set when the rule could not run. Passed is then false and
	// Violations is empty: the rule state is unknown, not clean.
	Error string
}
