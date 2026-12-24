package kb

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// ── Sentinel errors ───────────────────────────────────────────────────────────

var (
	ErrInvalidTransition      = errors.New("kb: invalid status transition")
	ErrProblemTooLong         = errors.New("kb: problem exceeds 2000 characters")
	ErrSolutionTooLong        = errors.New("kb: solution exceeds 3000 characters")
	ErrCannotUpdatePublished  = errors.New("kb: cannot update a published entry")
	ErrCannotUpdateDeprecated = errors.New("kb: cannot update a deprecated entry")
	ErrNotFound               = errors.New("kb: entry not found")
)

// ── Enumerations ──────────────────────────────────────────────────────────────

// KBStatus is the lifecycle state of a knowledge-base entry.
type KBStatus string

const (
	KBDraft      KBStatus = "draft"
	KBPublished  KBStatus = "published"
	KBDeprecated KBStatus = "deprecated"
)

// OracleEscalationMinConfidence / OracleEscalationMinSuccessCount are the
// workspace.kb-oracle-escalate gate thresholds (CD-KB-ORACLE-AUTOESCALATE):
// defined once here so the HTTP handler and the escalation-candidate scanner
// can never drift onto two different numbers.
const (
	OracleEscalationMinConfidence   float32 = 0.80
	OracleEscalationMinSuccessCount int     = 2
)

// ── Value Objects ─────────────────────────────────────────────────────────────

// Approach records one failed attempt and the reason it did not work.
type Approach struct {
	Description string `json:"description"`
	Reason      string `json:"reason"`
}

// FailedAttempt captures a richer experiential record of a failed approach.
// It supersedes Approach with structured why/what-we-learned fields.
type FailedAttempt struct {
	Attempt     string `json:"attempt"`
	ReasonTried string `json:"reason_tried"`
	WhyFailed   string `json:"why_failed"`
	TaughtUs    string `json:"taught_us"`
}

// ── Aggregate ─────────────────────────────────────────────────────────────────

// KBEntry is the aggregate root for a workspace knowledge-base item.
// It captures a problem, the approaches that failed, and the solution that
// eventually worked, together with FSM-guarded lifecycle transitions.
type KBEntry struct {
	ID               string         `json:"id"`
	WorkspaceID      string         `json:"workspace_id"`
	Problem          string         `json:"problem"`
	FailedApproaches []Approach     `json:"failed_approaches"`
	FailedAttempts   []FailedAttempt `json:"failed_attempts,omitempty"`
	Solution         string         `json:"solution"`
	SolutionContext  string         `json:"solution_context,omitempty"`
	Rationale        string         `json:"rationale,omitempty"`
	Tags             []string       `json:"tags"`
	Status           KBStatus       `json:"status"`
	RAGIndexedAt     *time.Time     `json:"rag_indexed_at,omitempty"`
	CreatedAt        time.Time      `json:"created_at"`
	UpdatedAt        time.Time      `json:"updated_at"`
	// OracleGuidePath is vault-relative path of the escalated oracle guide (CD-934).
	OracleGuidePath   string  `json:"oracle_guide_path,omitempty"`
	// Contextual fields added in CD-925 (EP-098)
	Context           string  `json:"context,omitempty"`
	CounterConditions string  `json:"counter_conditions,omitempty"`
	Confidence        float32 `json:"confidence,omitempty"`
	RetrievalCount    int     `json:"retrieval_count,omitempty"`
	SuccessCount      int     `json:"success_count,omitempty"`
	NeedsReview       bool    `json:"needs_review,omitempty"`
	CardID            string  `json:"card_id,omitempty"`
	SprintID          string  `json:"sprint_id,omitempty"`
	SessionID         string  `json:"session_id,omitempty"`
}

// ── Constructor ───────────────────────────────────────────────────────────────

// NewKBEntry creates a new draft KBEntry after validating field lengths.
func NewKBEntry(
	workspaceID, problem string,
	failedApproaches []Approach,
	solution, solutionContext, rationale string,
	tags []string,
) (KBEntry, error) {
	if len(problem) > 2000 {
		return KBEntry{}, ErrProblemTooLong
	}
	if len(solution) > 3000 {
		return KBEntry{}, ErrSolutionTooLong
	}
	if failedApproaches == nil {
		failedApproaches = []Approach{}
	}
	if tags == nil {
		tags = []string{}
	}
	now := time.Now().UTC()
	return KBEntry{
		ID:               uuid.NewString(),
		WorkspaceID:      workspaceID,
		Problem:          problem,
		FailedApproaches: failedApproaches,
		Solution:         solution,
		SolutionContext:  solutionContext,
		Rationale:        rationale,
		Tags:             tags,
		Status:           KBDraft,
		CreatedAt:        now,
		UpdatedAt:        now,
	}, nil
}

// ── FSM methods ───────────────────────────────────────────────────────────────

// Publish transitions the entry from draft to published.
// Returns ErrInvalidTransition when the current status is not draft.
func (e *KBEntry) Publish() error {
	if e.Status != KBDraft {
		return ErrInvalidTransition
	}
	e.Status = KBPublished
	e.UpdatedAt = time.Now().UTC()
	return nil
}

// Deprecate transitions the entry from published to deprecated.
// Returns ErrInvalidTransition when the current status is not published.
func (e *KBEntry) Deprecate() error {
	if e.Status != KBPublished {
		return ErrInvalidTransition
	}
	e.Status = KBDeprecated
	e.UpdatedAt = time.Now().UTC()
	return nil
}

// PassesOracleEscalationGate reports whether e qualifies for promotion to an
// oracle guide (workspace.kb-oracle-escalate / CD-KB-ORACLE-AUTOESCALATE's
// candidate scan). Both consumers call this single predicate so the
// thresholds can never diverge between the explicit-escalation handler and
// the automatic-detection scanner.
func (e KBEntry) PassesOracleEscalationGate() bool {
	return e.Status == KBPublished &&
		e.Confidence >= OracleEscalationMinConfidence &&
		e.SuccessCount >= OracleEscalationMinSuccessCount &&
		!e.NeedsReview
}

// ── Mutation ──────────────────────────────────────────────────────────────────

// Update replaces mutable fields on a draft or published entry, so knowledge can be
// corrected in place instead of the destructive deprecate-and-re-add workaround
// (CD-KB-TIP-CRUD). A deprecated entry is terminal and cannot be edited. The caller
// (KBService) re-indexes the RAG documents when the edited entry is published.
func (e *KBEntry) Update(
	problem string,
	failedApproaches []Approach,
	solution, solutionContext, rationale string,
	tags []string,
) error {
	if e.Status == KBDeprecated {
		return ErrCannotUpdateDeprecated
	}
	if len(problem) > 2000 {
		return ErrProblemTooLong
	}
	if len(solution) > 3000 {
		return ErrSolutionTooLong
	}
	if failedApproaches == nil {
		failedApproaches = []Approach{}
	}
	if tags == nil {
		tags = []string{}
	}
	e.Problem = problem
	e.FailedApproaches = failedApproaches
	e.Solution = solution
	e.SolutionContext = solutionContext
	e.Rationale = rationale
	e.Tags = tags
	e.UpdatedAt = time.Now().UTC()
	return nil
}
