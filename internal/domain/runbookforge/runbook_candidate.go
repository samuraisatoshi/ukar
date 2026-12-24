// Package runbookforge implements the bounded context for detecting repeated
// ad-hoc shell operations and tracking them as promotable "runbook candidates"
// (EP-RUNBOOK-AUTOCAPTURE). It is the runbook-side twin of the skillforge
// closed loop: skillforge promotes a repeated KB procedure into an executable
// command; runbookforge promotes a repeated ad-hoc op into a workspace-reusable
// UKAR runbook. This is the domain layer: pure types and rules, no infra imports.
//
// Artifact difference from skillforge (why not reuse SkillCandidate): a runbook
// candidate's payload is a normalized, secret-free op skeleton scoped to a
// workspace, not a command template with $ARGUMENTS. Promotion builds a real
// runbook via runbook.register (workspace-reusable type) — see the promotion
// slice; this slice is domain only.
package runbookforge

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ── Sentinel errors ───────────────────────────────────────────────────────────

var (
	ErrEmptyTitle             = errors.New("runbookforge: title is required")
	ErrEmptySkeleton          = errors.New("runbookforge: op skeleton is required")
	ErrEmptyWorkspace         = errors.New("runbookforge: workspace_id is required")
	ErrInvalidTransition      = errors.New("runbookforge: invalid status transition")
	ErrCandidateNotFound      = errors.New("runbookforge: candidate not found")
	ErrCandidateAlreadyExists = errors.New("runbookforge: candidate already exists for this op signature")
	ErrCandidateNotReady      = errors.New("runbookforge: candidate not ready for promotion (requires reuse_count>=2 and status=draft)")
)

// ── Enumeration ─────────────────────────────────────────────────────────────────

// CandidateStatus is the lifecycle state of a RunbookCandidate. The promotion
// transition (draft->promoted, which registers a real runbook) is enforced here
// but performed by the promotion slice against a freshly-reread store row.
type CandidateStatus string

const (
	CandidateDraft    CandidateStatus = "draft"
	CandidatePromoted CandidateStatus = "promoted"
	CandidateRejected CandidateStatus = "rejected"
)

// ── Aggregate ─────────────────────────────────────────────────────────────────

// RunbookCandidate is the aggregate root for a detected repeatable ad-hoc op.
// It is created only once the detection slice has confirmed (embedding search +
// LLM judgment, mirroring skillforge) at least TWO ad-hoc commands describe the
// same repeatable operation; a third+ confirmed occurrence bumps ReuseCount
// rather than creating a new row. Identity is anchored on the op SIGNATURE
// (a normalized command skeleton hash), not on whichever command most recently
// triggered detection — same reasoning as skillforge's trigger-phrase anchor.
//
// OpSkeleton holds the normalized, secret-free command skeleton — the basis the
// promotion slice uses to draft the runbook's steps. The raw command is never
// stored; SampleMasked keeps only one secret-masked example for reviewer
// context. The candidate itself never registers a runbook (promotion is always
// human-gated).
type RunbookCandidate struct {
	ID                  string          `json:"id"`
	WorkspaceID         string          `json:"workspace_id"`
	Title               string          `json:"title"`
	OpSkeleton          string          `json:"op_skeleton"`
	OpSignatureHash     string          `json:"op_signature_hash"`
	SampleMasked        string          `json:"sample_masked"`
	SourceOccurrenceIDs []string        `json:"source_occurrence_ids"`
	ReuseCount          int             `json:"reuse_count"`
	Status              CandidateStatus `json:"status"`
	PromotedRunbookID   string          `json:"promoted_runbook_id,omitempty"`
	CreatedAt           time.Time       `json:"created_at"`
	UpdatedAt           time.Time       `json:"updated_at"`
}

// ── Constructor ─────────────────────────────────────────────────────────────────

// NewRunbookCandidate creates a new draft RunbookCandidate. reuseCount is the
// occurrence count at creation time — the detection slice always passes 2 (the
// first sighting it matched against, plus the repeat that confirmed detection:
// a candidate is never created for a single, unconfirmed op). Values below 1 are
// clamped to 1 defensively. OpSignatureHash is derived deterministically from
// opSkeleton (trimmed, case-folded) so the store's Create/Increment pair can
// recognize repeated detections of the identical op signature.
//
// sampleMasked is ONE secret-masked example command, kept purely as reviewer
// context — the raw command is never persisted (it can carry secrets no regex
// reliably catches). sourceOccurrenceIDs are the per-execution identities that
// back ReuseCount and the increment idempotency guard (mirrors skillforge's
// SourceKBIDs): a retry of the same execution must not double-count.
func NewRunbookCandidate(
	workspaceID, title, opSkeleton, sampleMasked string,
	reuseCount int,
	sourceOccurrenceIDs []string,
) (RunbookCandidate, error) {
	if strings.TrimSpace(workspaceID) == "" {
		return RunbookCandidate{}, ErrEmptyWorkspace
	}
	if strings.TrimSpace(title) == "" {
		return RunbookCandidate{}, ErrEmptyTitle
	}
	if strings.TrimSpace(opSkeleton) == "" {
		return RunbookCandidate{}, ErrEmptySkeleton
	}
	if reuseCount < 1 {
		reuseCount = 1
	}
	now := time.Now().UTC()
	return RunbookCandidate{
		ID:                  uuid.NewString(),
		WorkspaceID:         workspaceID,
		Title:               title,
		OpSkeleton:          opSkeleton,
		OpSignatureHash:     OpSignatureHash(opSkeleton),
		SampleMasked:        strings.TrimSpace(sampleMasked),
		SourceOccurrenceIDs: nonEmpty(sourceOccurrenceIDs),
		ReuseCount:          reuseCount,
		Status:              CandidateDraft,
		CreatedAt:           now,
		UpdatedAt:           now,
	}, nil
}

// OpSignatureHash normalizes skeleton (trim + case-fold) and returns its
// hex-encoded SHA-256 digest. Exported so the detection slice can look up an
// existing candidate by signature without duplicating the normalization rule.
func OpSignatureHash(skeleton string) string {
	normalized := strings.ToLower(strings.TrimSpace(skeleton))
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}

func nonEmpty(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

// ── FSM methods ───────────────────────────────────────────────────────────────

// Promote transitions the candidate from draft to promoted, recording the id of
// the registered runbook. Returns ErrInvalidTransition when not in draft.
func (c *RunbookCandidate) Promote(promotedRunbookID string) error {
	if c.Status != CandidateDraft {
		return ErrInvalidTransition
	}
	c.Status = CandidatePromoted
	c.PromotedRunbookID = promotedRunbookID
	c.UpdatedAt = time.Now().UTC()
	return nil
}

// Reject transitions the candidate from draft to rejected.
// Returns ErrInvalidTransition when the current status is not draft.
func (c *RunbookCandidate) Reject() error {
	if c.Status != CandidateDraft {
		return ErrInvalidTransition
	}
	c.Status = CandidateRejected
	c.UpdatedAt = time.Now().UTC()
	return nil
}

// ReadyForPromotion reports whether c satisfies the structural precondition for
// promotion: at least two confirmed occurrences, still in draft. The promotion
// slice always re-checks both against a freshly-reread store row rather than
// trusting a caller-supplied value.
func (c RunbookCandidate) ReadyForPromotion() bool {
	return c.ReuseCount >= 2 && c.Status == CandidateDraft
}
