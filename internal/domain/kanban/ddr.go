package kanban

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// DDRStatus represents the single lifecycle state of a Design Decision Record.
type DDRStatus string

const (
	DDRStatusProposed   DDRStatus = "proposed"
	DDRStatusApproved   DDRStatus = "approved"
	DDRStatusLive       DDRStatus = "live"
	DDRStatusSuperseded DDRStatus = "superseded"
	DDRStatusRejected   DDRStatus = "rejected"
)

// DDRReversibility classifies how easy it is to reverse a decision.
type DDRReversibility string

const (
	DDRReversible DDRReversibility = "reversible"
	DDROneWayDoor DDRReversibility = "one_way_door"
)

// DDRBlastRadius classifies the architectural scope affected by a decision.
type DDRBlastRadius string

const (
	DDRBlastLocal       DDRBlastRadius = "local"
	DDRBlastModule      DDRBlastRadius = "module"
	DDRBlastCrossDomain DDRBlastRadius = "cross_domain"
	DDRBlastInfra       DDRBlastRadius = "infra"
)

// DDRReviewTier specifies the minimum approval authority required before activation.
type DDRReviewTier string

const (
	DDRTierAuto          DDRReviewTier = "auto"
	DDRTierPeerAgent     DDRReviewTier = "peer_agent"
	DDRTierHumanRequired DDRReviewTier = "human_required"
)

var (
	// ErrDDRSelfReviewForbidden prevents an author from approving their own DDR.
	ErrDDRSelfReviewForbidden = errors.New("ddr: author cannot review own decision")
	// ErrDDRContentTampered reports a mismatch between current and reviewed content hashes.
	ErrDDRContentTampered = errors.New("ddr: content hash does not match reviewed hash")
	// ErrDDRInvalidTransition reports an illegal lifecycle state transition.
	ErrDDRInvalidTransition = errors.New("ddr: invalid status transition")
	// ErrDDRHumanReviewRequired blocks non-human approval for human_required DDRs.
	ErrDDRHumanReviewRequired = errors.New("ddr: human review is required")
	// ErrDDRPolicyAdminOnly blocks non-admin mutation of executable review policies.
	ErrDDRPolicyAdminOnly = errors.New("ddr: review policy changes require admin authority")
)

// DDR is a Design Decision Record — a first-class reviewable domain entity
// that captures architectural decisions, rejected alternatives, rationale,
// review provenance, and TOCTOU content hashes.
type DDR struct {
	ID                   string           `json:"id"`
	WorkspaceID          string           `json:"workspace_id"`
	CardID               string           `json:"card_id,omitempty"`
	Title                string           `json:"title"`
	Decision             string           `json:"decision"`
	AlternativesRejected []string         `json:"alternatives_rejected"`
	Rationale            string           `json:"rationale"`
	Confidence           float64          `json:"confidence"`
	Status               DDRStatus        `json:"status"`
	Reversibility        DDRReversibility `json:"reversibility"`
	BlastRadius          DDRBlastRadius   `json:"blast_radius"`
	RequiredReviewTier   DDRReviewTier    `json:"required_review_tier"`
	AuthorID             string           `json:"author_id,omitempty"`
	ReviewerID           string           `json:"reviewer_id,omitempty"`
	ReviewNote           string           `json:"review_note,omitempty"`
	ContentHash          string           `json:"content_hash"`
	ReviewedContentHash  string           `json:"reviewed_content_hash,omitempty"`
	SupersededBy         string           `json:"superseded_by,omitempty"`
	EvidenceRef          string           `json:"evidence_ref,omitempty"`
	ForcedOverride       bool             `json:"forced_override"`
	ReviewedAt           *time.Time       `json:"reviewed_at,omitempty"`
	ActivatedAt          *time.Time       `json:"activated_at,omitempty"`
	CreatedAt            time.Time        `json:"created_at"`
	UpdatedAt            time.Time        `json:"updated_at"`
}

// ComputeContentHash returns the deterministic SHA-256 hex digest of the
// decision fields covered by review approval.
func (d DDR) ComputeContentHash() string {
	alts := d.AlternativesRejected
	if alts == nil {
		alts = []string{}
	}
	payload := struct {
		Title                string           `json:"title"`
		Decision             string           `json:"decision"`
		AlternativesRejected []string         `json:"alternatives_rejected"`
		Rationale            string           `json:"rationale"`
		Reversibility        DDRReversibility `json:"reversibility"`
		BlastRadius          DDRBlastRadius   `json:"blast_radius"`
		EvidenceRef          string           `json:"evidence_ref"`
		ForcedOverride       bool             `json:"forced_override"`
	}{
		Title:                strings.TrimSpace(d.Title),
		Decision:             strings.TrimSpace(d.Decision),
		AlternativesRejected: alts,
		Rationale:            strings.TrimSpace(d.Rationale),
		Reversibility:        d.Reversibility,
		BlastRadius:          d.BlastRadius,
		EvidenceRef:          strings.TrimSpace(d.EvidenceRef),
		ForcedOverride:       d.ForcedOverride,
	}
	raw, _ := json.Marshal(payload)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// IsValidDDRStatus reports whether s is a supported DDR lifecycle status.
func IsValidDDRStatus(s DDRStatus) bool {
	switch s {
	case DDRStatusProposed, DDRStatusApproved, DDRStatusLive, DDRStatusSuperseded, DDRStatusRejected:
		return true
	}
	return false
}

// NormalizeDDRDefaults fills empty enum fields with safe defaults.
func NormalizeDDRDefaults(d *DDR) {
	if d.Reversibility == "" {
		d.Reversibility = DDRReversible
	}
	if d.BlastRadius == "" {
		d.BlastRadius = DDRBlastLocal
	}
	if d.AlternativesRejected == nil {
		d.AlternativesRejected = []string{}
	}
	if d.Status == "" {
		d.Status = DDRStatusProposed
	}
	if d.RequiredReviewTier == "" {
		d.RequiredReviewTier = DDRTierAuto
	}
}

// DDRRepo is the persistence port for DDR entities.
type DDRRepo interface {
	Save(ctx context.Context, d DDR) error
	Get(ctx context.Context, id, workspaceID string) (DDR, error)
	List(ctx context.Context, workspaceID string) ([]DDR, error)
	ListByCard(ctx context.Context, workspaceID, cardID string) ([]DDR, error)
}
