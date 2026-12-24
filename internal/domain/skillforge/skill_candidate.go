// Package skillforge implements the bounded context for detecting repeatable
// procedures across published KB entries and tracking them as promotable
// "skill candidates" (EP-SKILL-AUTOCREATE). This is the domain layer: pure
// types and rules, no infra imports.
package skillforge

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
	ErrEmptyTitle             = errors.New("skillforge: title is required")
	ErrEmptyBodyTemplate      = errors.New("skillforge: body_template is required")
	ErrEmptyTriggerPhrase     = errors.New("skillforge: trigger_phrase is required")
	ErrInvalidTransition      = errors.New("skillforge: invalid status transition")
	ErrCandidateNotFound      = errors.New("skillforge: candidate not found")
	ErrCandidateAlreadyExists = errors.New("skillforge: candidate already exists for this trigger phrase")
	ErrCandidateNotReady      = errors.New("skillforge: candidate not ready for promotion (requires reuse_count>=2 and status=draft)")
)

// ── Enumerations ─────────────────────────────────────────────────────────────────

// CandidateStatus is the lifecycle state of a SkillCandidate. Promotion (the
// draft->promoted transition that writes a real skill file) is out of scope
// for this bounded context slice — see CD-SKILLFORGE-PROMOTION-MCP.
type CandidateStatus string

const (
	CandidateDraft    CandidateStatus = "draft"
	CandidatePromoted CandidateStatus = "promoted"
	CandidateRejected CandidateStatus = "rejected"
)

// ── Aggregate ─────────────────────────────────────────────────────────────────

// SkillCandidate is the aggregate root for a detected repeatable procedure.
// It is created only once CandidateDetectionService has confirmed (via
// embedding search + LLM judgment) at least TWO published KBEntries describe
// the same repeatable procedure; a third+ confirmed occurrence bumps
// ReuseCount rather than creating a new row (see Store, and
// CandidateDetectionService.recordConfirmedMatch for why the candidate's
// identity is anchored on the historical/matched entry, not on whichever
// entry most recently triggered detection).
type SkillCandidate struct {
	ID                string          `json:"id"`
	Title             string          `json:"title"`
	BodyTemplate      string          `json:"body_template"`
	TriggerPhrase     string          `json:"trigger_phrase"`
	TriggerPhraseHash string          `json:"trigger_phrase_hash"`
	SourceKBIDs       []string        `json:"source_kb_ids"`
	SourceCardIDs     []string        `json:"source_card_ids"`
	ReuseCount        int             `json:"reuse_count"`
	Status            CandidateStatus `json:"status"`
	PromotedPath      string          `json:"promoted_path,omitempty"`
	CreatedAt         time.Time       `json:"created_at"`
	UpdatedAt         time.Time       `json:"updated_at"`
}

// ── Constructor ─────────────────────────────────────────────────────────────────

// NewSkillCandidate creates a new draft SkillCandidate. reuseCount is the
// caller-supplied occurrence count at creation time — CandidateDetectionService
// always passes 2 here (the historical entry it matched against, plus the new
// publish that triggered detection: a candidate is never created for a
// single, unconfirmed publish). Values below 1 are clamped to 1 defensively.
// TriggerPhraseHash is derived deterministically from triggerPhrase (trimmed,
// case-folded) so the store's Create/Increment pair can recognize repeated
// detections of the identical anchor phrase.
func NewSkillCandidate(
	title, bodyTemplate, triggerPhrase string,
	reuseCount int,
	sourceKBIDs, sourceCardIDs []string,
) (SkillCandidate, error) {
	if strings.TrimSpace(title) == "" {
		return SkillCandidate{}, ErrEmptyTitle
	}
	if strings.TrimSpace(bodyTemplate) == "" {
		return SkillCandidate{}, ErrEmptyBodyTemplate
	}
	if strings.TrimSpace(triggerPhrase) == "" {
		return SkillCandidate{}, ErrEmptyTriggerPhrase
	}
	if reuseCount < 1 {
		reuseCount = 1
	}
	if sourceKBIDs == nil {
		sourceKBIDs = []string{}
	}
	if sourceCardIDs == nil {
		sourceCardIDs = []string{}
	}
	now := time.Now().UTC()
	return SkillCandidate{
		ID:                uuid.NewString(),
		Title:             title,
		BodyTemplate:      bodyTemplate,
		TriggerPhrase:     triggerPhrase,
		TriggerPhraseHash: TriggerPhraseHash(triggerPhrase),
		SourceKBIDs:       sourceKBIDs,
		SourceCardIDs:     sourceCardIDs,
		ReuseCount:        reuseCount,
		Status:            CandidateDraft,
		CreatedAt:         now,
		UpdatedAt:         now,
	}, nil
}

// TriggerPhraseHash normalizes phrase (trim + case-fold) and returns its
// hex-encoded SHA-256 digest. Exported so callers (e.g. CandidateDetectionService)
// can look up an existing candidate by hash without duplicating the exact
// normalization rule the constructor uses.
func TriggerPhraseHash(phrase string) string {
	normalized := strings.ToLower(strings.TrimSpace(phrase))
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}

// ── FSM methods ───────────────────────────────────────────────────────────────

// Promote transitions the candidate from draft to promoted, recording the
// vault-relative path of the written skill file. Returns ErrInvalidTransition
// when the current status is not draft.
func (c *SkillCandidate) Promote(promotedPath string) error {
	if c.Status != CandidateDraft {
		return ErrInvalidTransition
	}
	c.Status = CandidatePromoted
	c.PromotedPath = promotedPath
	c.UpdatedAt = time.Now().UTC()
	return nil
}

// Reject transitions the candidate from draft to rejected.
// Returns ErrInvalidTransition when the current status is not draft.
func (c *SkillCandidate) Reject() error {
	if c.Status != CandidateDraft {
		return ErrInvalidTransition
	}
	c.Status = CandidateRejected
	c.UpdatedAt = time.Now().UTC()
	return nil
}

// ReadyForPromotion reports whether c satisfies the structural precondition
// for promotion: at least two confirmed occurrences, still in draft status.
// CandidateDetectionService.recordConfirmedMatch guarantees ReuseCount never
// starts below 2 (see NewSkillCandidate), so this is equivalent to
// "not yet promoted or rejected" in practice — but PromotionService.Promote
// always re-checks both conditions explicitly against a freshly-reread Store
// row rather than trusting a caller-supplied candidate value.
func (c SkillCandidate) ReadyForPromotion() bool {
	return c.ReuseCount >= 2 && c.Status == CandidateDraft
}
