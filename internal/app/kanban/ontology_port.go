package kbapp

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// EpicOntologyHints carries optional explicit ontology IDs passed at epic
// creation or update time.
type EpicOntologyHints struct {
	ObjectiveID  string
	CapabilityID string
	ProblemID    string
	ProblemTitle string
}

// OntologyEmitter publishes board-level and grooming-level ontology nodes and
// edges. Implementations must fail open so board mutations never block when the
// ontology service is unwired or degraded.
type OntologyEmitter interface {
	EmitEpicOntology(ctx context.Context, workspaceID, epicID, title, description, status string, hints EpicOntologyHints)
	EmitCardOntology(ctx context.Context, workspaceID string, card kanban.Card)
	EmitCriterionRule(ctx context.Context, workspaceID, cardID, ruleID string)
}

// OntologyContextPort retrieves compact ontology summaries relevant to a card
// during backlog and grooming governance checks.
type OntologyContextPort interface {
	QueryBrief(ctx context.Context, workspaceID, title, description string, limit int) (string, error)
}

// OntologyGatePort enforces ontological completeness at review/done, feeds
// active rules into AntagonistService, and clears drifted edges after passing checks.
type OntologyGatePort interface {
	CheckCardCompleteness(ctx context.Context, workspaceID string, card kanban.Card) ([]string, error)
	ClearCardDrift(ctx context.Context, workspaceID string, card kanban.Card) (int, error)
	AntagonistContext(ctx context.Context, workspaceID string, symbols []string) (string, error)
}

// DerivedOntologyImpact summarizes ontology rules, invariants, drift, and
// high-precision conformance findings derived automatically from card scope or diff.
type DerivedOntologyImpact struct {
	RuleIDs             []string
	InvariantIDs        []string
	CriticalRuleIDs     []string
	VerificationTargets []string
	DriftedIDs          []string
	ConformanceErrors   []string
	HighRisk            bool
}

// OntologyWorkflowPort runs automatic scope and diff ontology analysis without
// requiring agents to opt in with manual rule metadata or criterion tags (ADR-018).
type OntologyWorkflowPort interface {
	AnalyzeScopeImpact(ctx context.Context, workspaceID string, card kanban.Card) (DerivedOntologyImpact, error)
	AnalyzeDiffGate(ctx context.Context, workspaceID string, card kanban.Card) (DerivedOntologyImpact, error)
}

// VerdictChecker verifies whether an independent judge (not author) has cleared a card.
type VerdictChecker interface {
	HasIndependentVerdict(ctx context.Context, workspaceID, cardID, author string) (bool, error)
}
