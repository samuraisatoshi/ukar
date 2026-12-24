// Package sidetask provides the domain model for operational decision logs
// and standalone system tasks.
//
// Two usage patterns:
//
//  1. Decision log (during card work): created AFTER an operational decision
//     is taken — captures why, what was decided, how it was executed, and what
//     actually happened. All fields including Decision are required.
//
//  2. System task (standalone operational): plans and tracks infra/ops work
//     that does not belong in kanban (e.g. RAG reindex, domain map reset).
//     Decision is optional for category=operational. FailureAnalysis captures
//     root cause when status=failed.
//
// Positioning: if a task has acceptance criteria or produces a product
// deliverable, it belongs in kanban. SideTasks record decisions and ops plans.
package sidetask

import (
	"context"
	"errors"
	"strings"
	"time"
)

// Category classifies the operational nature of a side task.
type Category string

const (
	CategoryGovernance  Category = "governance"
	CategoryMerge       Category = "merge"
	CategoryConfig      Category = "config"
	CategoryDebug       Category = "debug"
	CategoryMemory      Category = "memory"
	CategoryOperational Category = "operational"
)

// ValidCategory returns true when c is a recognised Category.
func ValidCategory(c Category) bool {
	switch c {
	case CategoryGovernance, CategoryMerge, CategoryConfig,
		CategoryDebug, CategoryMemory, CategoryOperational:
		return true
	}
	return false
}

// Status is the lifecycle state of a SideTask.
type Status string

const (
	StatusOpen      Status = "open"
	StatusDone      Status = "done"
	StatusAbandoned Status = "abandoned"
	StatusFailed    Status = "failed"
)

// SideTask records an operational decision or a standalone system task.
// Fields: why it arose (Reason), what was chosen (Decision — optional for
// operational), how it was carried out (Action), what was expected
// (ExpectedOutcome), what actually happened (ActualOutcome — required to
// close), and root-cause analysis on failure (FailureAnalysis — optional).
type SideTask struct {
	// Identity
	ID          string   `json:"id"`
	WorkspaceID string   `json:"workspace_id"`
	Title       string   `json:"title"`
	Category    Category `json:"category"`

	// Traceability — FK links to the active plan (all optional)
	ParentCard string `json:"parent_card,omitempty"`
	EpicID     string `json:"epic_id,omitempty"`
	SprintID   string `json:"sprint_id,omitempty"`
	SessionID  string `json:"session_id,omitempty"`

	// Knowledge-base core
	Reason          string `json:"reason"`
	Decision        string `json:"decision,omitempty"`        // optional for category=operational
	Action          string `json:"action"`
	ExpectedOutcome string `json:"expected_outcome"`
	ActualOutcome   string `json:"actual_outcome,omitempty"`  // required to close
	FailureAnalysis string `json:"failure_analysis,omitempty"` // root cause when status=failed

	// Lifecycle
	Status     Status     `json:"status"`
	CreatedAt  time.Time  `json:"created_at"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
}

// Sentinel errors
var (
	ErrEmptyTitle           = errors.New("sidetask: title is required")
	ErrEmptyReason          = errors.New("sidetask: reason is required")
	ErrEmptyDecision        = errors.New("sidetask: decision is required")
	ErrEmptyAction          = errors.New("sidetask: action is required")
	ErrEmptyExpectedOutcome = errors.New("sidetask: expected_outcome is required")
	ErrEmptyActualOutcome   = errors.New("sidetask: actual_outcome is required to close a side task")
	ErrProductDeliverable   = errors.New("sidetask: title suggests a product deliverable — use a kanban card instead")
	ErrNotFound             = errors.New("sidetask: not found")
	ErrAlreadyResolved      = errors.New("sidetask: already resolved")
	ErrInvalidCategory      = errors.New("sidetask: unrecognised category")
	ErrInvalidStatus        = errors.New("sidetask: unrecognised close status")
)

// productDeliverablePrefixes are title patterns that indicate a planned work
// item rather than an operational decision record. The guard is intentionally
// narrow — only clear imperative-feature patterns are blocked.
var productDeliverablePrefixes = []string{
	"implement ",
	"create feature",
	"add feature",
	"build feature",
	"develop ",
	"feature: ",
	"feat: ",
}

// IsProductDeliverable returns true when the title looks like a kanban card
// title rather than an operational decision description.
func IsProductDeliverable(title string) bool {
	lower := strings.ToLower(strings.TrimSpace(title))
	for _, p := range productDeliverablePrefixes {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}

// Validate checks that all required creation fields are present and valid.
// Decision is optional when category=operational (standalone system tasks).
func Validate(t *SideTask) error {
	if strings.TrimSpace(t.Title) == "" {
		return ErrEmptyTitle
	}
	if IsProductDeliverable(t.Title) {
		return ErrProductDeliverable
	}
	if !ValidCategory(t.Category) {
		return ErrInvalidCategory
	}
	if strings.TrimSpace(t.Reason) == "" {
		return ErrEmptyReason
	}
	if t.Category != CategoryOperational && strings.TrimSpace(t.Decision) == "" {
		return ErrEmptyDecision
	}
	if strings.TrimSpace(t.Action) == "" {
		return ErrEmptyAction
	}
	if strings.TrimSpace(t.ExpectedOutcome) == "" {
		return ErrEmptyExpectedOutcome
	}
	return nil
}

// ValidateClose checks that ActualOutcome is present before closing.
// closeStatus must be done, abandoned, or failed.
func ValidateClose(actualOutcome string, closeStatus Status) error {
	if strings.TrimSpace(actualOutcome) == "" {
		return ErrEmptyActualOutcome
	}
	switch closeStatus {
	case StatusDone, StatusAbandoned, StatusFailed:
	default:
		return ErrInvalidStatus
	}
	return nil
}

// Filter constrains a List query. Zero-value fields are ignored.
type Filter struct {
	WorkspaceID string
	Status      Status
	Category    Category
	ParentCard  string
	SprintID    string
	SessionID   string
}

// Repo is the persistence port for SideTasks.
type Repo interface {
	Save(ctx context.Context, t *SideTask) (*SideTask, error)
	// Get retrieves a SideTask scoped to workspaceID. Returns ErrNotFound when
	// absent or when the ID belongs to a different workspace (prevents IDOR via
	// sequential ST-NNNN identifiers).
	Get(ctx context.Context, id, workspaceID string) (*SideTask, error)
	List(ctx context.Context, f Filter) ([]*SideTask, error)
	// Close updates a task's outcome. workspaceID ensures the zero-rows
	// disambiguation (not-found vs already-resolved) is workspace-scoped.
	Close(ctx context.Context, id, workspaceID, actualOutcome, failureAnalysis string, status Status, resolvedAt time.Time) error
}
