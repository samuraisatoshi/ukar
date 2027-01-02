package swarm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Sentinel errors for org-chart roles, claim-first ownership, and the serialized Lander queue.
var (
	ErrInvalidOrgRole           = errors.New("swarm: invalid org role")
	ErrCardAlreadyClaimed       = errors.New("swarm: card already claimed by another actor")
	ErrClaimNotOwned            = errors.New("swarm: claim owned by another actor")
	ErrLanderRoleRequired       = errors.New("swarm: only lander role may acquire or finish landings to main")
	ErrLandingSlotBusy          = errors.New("swarm: another landing is already verifying for target branch")
	ErrLandingGatesFailed       = errors.New("swarm: required landing gates did not all pass")
	ErrPerfBenchmarkRequired    = errors.New("swarm: perf_demon landing requires measured_benchmark=true")
	ErrLandingNotFound          = errors.New("swarm: landing request not found")
	ErrInvalidLandingTransition = errors.New("swarm: invalid landing state transition")
)

// CardClaim records exclusive claim-first ownership of a card before edits begin.
type CardClaim struct {
	WorkspaceID string    `json:"workspace_id"`
	CardID      string    `json:"card_id"`
	ClaimedBy   string    `json:"claimed_by"`
	OrgRole     OrgRole   `json:"org_role"`
	ClaimedAt   time.Time `json:"claimed_at"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// IsExpired reports whether the claim TTL has elapsed at now.
func (c CardClaim) IsExpired(now time.Time) bool {
	return !c.ExpiresAt.IsZero() && !now.Before(c.ExpiresAt)
}

// LandingStatus enumerates lifecycle states for a serialized landing request.
type LandingStatus string

const (
	LandingQueued    LandingStatus = "queued"
	LandingVerifying LandingStatus = "verifying"
	LandingLanded    LandingStatus = "landed"
	LandingRejected  LandingStatus = "rejected"
)

// Valid reports whether s is a known LandingStatus.
func (s LandingStatus) Valid() bool {
	switch s {
	case LandingQueued, LandingVerifying, LandingLanded, LandingRejected:
		return true
	}
	return false
}

// LandingGateSummary records the automated gate results checked before landing to main.
type LandingGateSummary struct {
	Integrated        bool   `json:"integrated"`
	ReviewPass        bool   `json:"review_pass"`
	EdgesClean        bool   `json:"edges_clean"`
	FormalClean       bool   `json:"formal_clean"`
	MeasuredBenchmark bool   `json:"measured_benchmark,omitempty"`
	EvidenceRef       string `json:"evidence_ref,omitempty"`
}

// ValidateLandingGates fails closed if any required landing gate is false.
// Cards claimed by perf_demon must also provide measured benchmark evidence.
func ValidateLandingGates(claimedRole OrgRole, g LandingGateSummary) error {
	var missing []string
	if !g.Integrated {
		missing = append(missing, "integrated")
	}
	if !g.ReviewPass {
		missing = append(missing, "review_pass")
	}
	if !g.EdgesClean {
		missing = append(missing, "edges_clean")
	}
	if !g.FormalClean {
		missing = append(missing, "formal_clean")
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: missing %s", ErrLandingGatesFailed, strings.Join(missing, ", "))
	}
	if claimedRole.RequiresMeasuredBenchmark() && !g.MeasuredBenchmark {
		return ErrPerfBenchmarkRequired
	}
	return nil
}

// LandingRequest represents one card queued for serialized landing onto a target branch (default "main").
type LandingRequest struct {
	WorkspaceID  string             `json:"workspace_id"`
	ID           string             `json:"id"`
	CardID       string             `json:"card_id"`
	SourceBranch string             `json:"source_branch"`
	TargetBranch string             `json:"target_branch"`
	RequestedBy  string             `json:"requested_by"`
	ClaimedRole  OrgRole            `json:"claimed_role"`
	LanderID     string             `json:"lander_id,omitempty"`
	Status       LandingStatus      `json:"status"`
	GateSummary  LandingGateSummary `json:"gate_summary"`
	ErrorReason  string             `json:"error_reason,omitempty"`
	CreatedAt    time.Time          `json:"created_at"`
	StartedAt    *time.Time         `json:"started_at,omitempty"`
	FinishedAt   *time.Time         `json:"finished_at,omitempty"`
}

// ClaimRepository persists exclusive claim-first ownership records per (workspace, card).
type ClaimRepository interface {
	Claim(ctx context.Context, claim CardClaim, now time.Time) (CardClaim, error)
	Release(ctx context.Context, wsID, cardID, actor string, force bool) error
	Get(ctx context.Context, wsID, cardID string) (CardClaim, bool, error)
	ListActive(ctx context.Context, wsID string, now time.Time) ([]CardClaim, error)
}

// LandingQueueRepository persists the serialized landing queue with a single-writer verifying lock.
type LandingQueueRepository interface {
	Enqueue(ctx context.Context, req LandingRequest) (LandingRequest, error)
	AcquireNext(ctx context.Context, wsID, targetBranch, landerID string, now time.Time) (LandingRequest, error)
	Finish(ctx context.Context, wsID, id, landerID string, nextStatus LandingStatus, gates LandingGateSummary, reason string, now time.Time) (LandingRequest, error)
	GetByID(ctx context.Context, wsID, id string) (LandingRequest, bool, error)
	List(ctx context.Context, wsID, targetBranch, status string) ([]LandingRequest, error)
}
