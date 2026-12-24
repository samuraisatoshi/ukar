package kanban

import (
	"context"
	"time"
)

// Clock is the port through which the application layer supplies wall-clock
// time. The domain never reads the system clock directly; adapters inject a
// real clock at the composition root (and a fixed clock in tests).
type Clock interface {
	// Now returns the current time.
	Now() time.Time
}

// CardFilter narrows a card listing. Zero-value fields are ignored, so an empty
// filter lists every card except, by default, those in terminal states unless
// IncludeDone is set.
type CardFilter struct {
	// Status, when non-empty, restricts results to a single column.
	Status CardStatus
	// SprintID, when non-empty, restricts results to one sprint.
	SprintID string
	// EpicID, when non-empty, restricts results to one epic.
	EpicID string
	// IncludeDone includes done/discarded cards when true.
	IncludeDone bool
	// WorkspaceID, when non-empty, restricts results to a single workspace.
	// Overrides the repo-level workspace binding when set.
	WorkspaceID string
	// Limit, when > 0, caps the number of results returned.
	Limit int
}

// CardReaderFactory returns a CardReader scoped to the given workspaceID.
// The composition root supplies a closure that creates workspace-scoped repo instances.
type CardReaderFactory func(workspaceID string) CardReader

// CardReader reads individual cards and card listings.
type CardReader interface {
	// GetCard returns the card by ID or ErrNotFound.
	GetCard(ctx context.Context, id string) (Card, error)
	// ListCards returns cards matching the filter.
	ListCards(ctx context.Context, f CardFilter) ([]Card, error)
}

// CardQuerier answers aggregate and grouped questions about cards.
type CardQuerier interface {
	// CountByStatus returns the number of cards currently in the given status.
	CountByStatus(ctx context.Context, status CardStatus) (int, error)
	// ByStatus returns cards in the given status.
	ByStatus(ctx context.Context, status CardStatus) ([]Card, error)
	// BySprint returns cards assigned to the given sprint.
	BySprint(ctx context.Context, sprintID string) ([]Card, error)
	// ByEpic returns cards assigned to the given epic.
	ByEpic(ctx context.Context, epicID string) ([]Card, error)
}

// CardWriter persists card identity, lifecycle, and git state.
type CardWriter interface {
	// SaveCard upserts the card by ID (idempotent).
	SaveCard(ctx context.Context, c Card) error
	// MoveCard persists a status transition for the card.
	MoveCard(ctx context.Context, id string, to CardStatus) error
	// DeleteCard removes the card and its dependent rows.
	DeleteCard(ctx context.Context, id string) error
	// SetGitState records the git phase and branch for the card.
	SetGitState(ctx context.Context, id string, phase GitPhase, branch string) error
	// GenerateCardID atomically increments the workspace sequence and returns
	// the next card ID in PREFIX-NNN format. Used by Create when the caller
	// does not supply an explicit ID (CD-632).
	GenerateCardID(ctx context.Context) (string, error)
}

// CardCriteriaWriter manages a card's acceptance criteria.
type CardCriteriaWriter interface {
	// AddCriterion appends an unmet criterion to the card.
	AddCriterion(ctx context.Context, id, description string) error
	// MeetCriterion marks the criterion at the 0-based index as met.
	MeetCriterion(ctx context.Context, id string, index int) error
}

// CardMetadataWriter manages the extensible metadata JSONB column on cards.
type CardMetadataWriter interface {
	// SetMetadata writes a single key-value pair into the card's metadata JSONB.
	SetMetadata(ctx context.Context, cardID, key, value string) error
	// GetMetadata reads a single value from the card's metadata JSONB by key.
	GetMetadata(ctx context.Context, cardID, key string) (string, error)
}

// CardLinkWriter manages dependency and blocking relationships between cards.
type CardLinkWriter interface {
	// AddDependency records that `id` depends on `dependsOn`.
	AddDependency(ctx context.Context, id, dependsOn string) error
	// RemoveDependency removes a previously recorded dependency.
	RemoveDependency(ctx context.Context, id, dependsOn string) error
	// AddBlock records that `id` blocks `blocked`.
	AddBlock(ctx context.Context, id, blocked string) error
	// RemoveBlock removes a previously recorded block.
	RemoveBlock(ctx context.Context, id, blocked string) error
}

// SprintRepo persists sprints.
type SprintRepo interface {
	// GetSprint returns the sprint by ID or ErrNotFound.
	GetSprint(ctx context.Context, id string) (Sprint, error)
	// ListSprints returns all sprints for the workspace.
	ListSprints(ctx context.Context) ([]Sprint, error)
	// ListSprintsFiltered returns one page of sprints (newest-created first),
	// optionally restricted to a single status and/or a name/ID substring
	// (case-insensitive), plus the total count matching those filters (before
	// pagination) — lets API clients request a page instead of pulling the
	// whole table. status == "" means no status filter; q == "" means no text
	// filter; limit <= 0 means no limit (returns every match from offset
	// onward).
	ListSprintsFiltered(ctx context.Context, status SprintStatus, q string, limit, offset int) (sprints []Sprint, total int, err error)
	// SaveSprint upserts the sprint by ID (idempotent).
	SaveSprint(ctx context.Context, s Sprint) error
	// AddDependency records that sprintID depends on dependsOn.
	AddDependency(ctx context.Context, sprintID, dependsOn string) error
	// RemoveDependency removes a previously recorded sprint dependency.
	RemoveDependency(ctx context.Context, sprintID, dependsOn string) error
	// AddInvariant appends a business/operational constraint to the sprint.
	AddInvariant(ctx context.Context, sprintID, invariant string) error
	// RemoveInvariant removes a previously recorded invariant (idempotent).
	RemoveInvariant(ctx context.Context, sprintID, invariant string) error
}

// EpicRepo persists epics.
type EpicRepo interface {
	// GetEpic returns the epic by ID or ErrNotFound.
	GetEpic(ctx context.Context, id string) (Epic, error)
	// ListEpics returns all epics for the workspace.
	ListEpics(ctx context.Context) ([]Epic, error)
	// SaveEpic upserts the epic by ID (idempotent).
	SaveEpic(ctx context.Context, e Epic) error
	// CountByStatus counts epics in the given status (used to enforce G-1).
	CountByStatus(ctx context.Context, status EpicStatus) (int, error)
	// DeleteEpic removes the epic and its dependent rows by ID.
	DeleteEpic(ctx context.Context, id string) error
}

// GateRepo persists quality gates.
type GateRepo interface {
	// SaveGate upserts a gate keyed by (CardID, Phase, Name).
	SaveGate(ctx context.Context, g Gate) error
	// ListGates returns all gates for a card.
	ListGates(ctx context.Context, cardID string) ([]Gate, error)
	// ListGatesByPhase returns gates for a card in a specific phase.
	ListGatesByPhase(ctx context.Context, cardID, phase string) ([]Gate, error)
}

// BoardRepo reads board structure and column occupancy.
type BoardRepo interface {
	// GetBoard returns the board (columns and WIP limits) for a workspace.
	GetBoard(ctx context.Context, workspace string) (Board, error)
	// CountInColumn returns how many cards currently occupy the given status.
	CountInColumn(ctx context.Context, status CardStatus) (int, error)
}

// ReassignResult reports how many rows of each entity kind a WorkspaceReassigner
// re-stamped onto the target workspace.
type ReassignResult struct {
	Epics   int
	Sprints int
	Cards   int
}

// WorkspaceReassigner atomically re-stamps the workspace_id of a tree of kanban
// entities (epics, sprints, cards) from a source workspace to a target workspace
// in a single transaction. It remediates cross-workspace data leaks where items
// were created under the wrong workspace before multi-tenant scoping was enforced
// (EP-066 W2 / CD-685). Only rows currently in the source workspace are moved, so
// re-running the same reassignment is a no-op (idempotent).
type WorkspaceReassigner interface {
	ReassignTree(ctx context.Context, sourceWorkspaceID, targetWorkspaceID string, epicIDs, sprintIDs, cardIDs []string) (ReassignResult, error)
}
