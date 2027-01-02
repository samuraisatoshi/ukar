package swarmapp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

const (
	defaultClaimTTL   = 30 * time.Minute
	maxClaimTTL       = 24 * time.Hour
	defaultMainBranch = "main"
)

// ClaimInput carries parameters for claim-first card ownership.
type ClaimInput struct {
	WorkspaceID string
	CardID      string
	Actor       string
	OrgRole     string
	TTL         time.Duration
}

// SubmitLandingInput carries parameters to enqueue a card branch for serialized landing.
type SubmitLandingInput struct {
	WorkspaceID  string
	CardID       string
	SourceBranch string
	TargetBranch string
	RequestedBy  string
	ClaimedRole  string
}

// FinishLandingInput carries parameters for a Lander to finalize a verifying landing request.
type FinishLandingInput struct {
	WorkspaceID string
	LandingID   string
	LanderID    string
	ActorRole   string
	Action      string // "land" | "reject"
	Gates       swarm.LandingGateSummary
	Reason      string
}

// OrgLanderService enforces claim-first card ownership and the single-writer serialized Lander queue.
type OrgLanderService struct {
	claims swarm.ClaimRepository
	queue  swarm.LandingQueueRepository
	clock  Clock
}

// NewOrgLanderService constructs an OrgLanderService with the given repositories.
func NewOrgLanderService(claims swarm.ClaimRepository, queue swarm.LandingQueueRepository) *OrgLanderService {
	return &OrgLanderService{claims: claims, queue: queue, clock: systemClock{}}
}

// WithClock overrides the wall-clock source for deterministic unit tests.
func (s *OrgLanderService) WithClock(c Clock) *OrgLanderService {
	if c != nil {
		s.clock = c
	}
	return s
}

// Claim reserves exclusive ownership of cardID for Actor within WorkspaceID.
func (s *OrgLanderService) Claim(ctx context.Context, in ClaimInput) (swarm.CardClaim, error) {
	wsID := strings.TrimSpace(in.WorkspaceID)
	cardID := strings.TrimSpace(in.CardID)
	actor := strings.TrimSpace(in.Actor)
	if wsID == "" || cardID == "" || actor == "" {
		return swarm.CardClaim{}, fmt.Errorf("swarm claim: workspace_id, card_id, and actor are required")
	}
	role, err := swarm.NormalizeOrgRole(in.OrgRole)
	if err != nil {
		return swarm.CardClaim{}, err
	}
	ttl := in.TTL
	if ttl <= 0 {
		ttl = defaultClaimTTL
	}
	if ttl > maxClaimTTL {
		ttl = maxClaimTTL
	}
	now := s.clock.Now()
	claim := swarm.CardClaim{
		WorkspaceID: wsID,
		CardID:      cardID,
		ClaimedBy:   actor,
		OrgRole:     role,
		ClaimedAt:   now,
		ExpiresAt:   now.Add(ttl),
	}
	return s.claims.Claim(ctx, claim, now)
}

// Release releases a card claim. Non-admin actors may only release their own claim.
func (s *OrgLanderService) Release(ctx context.Context, wsID, cardID, actor string, forceAdmin bool) error {
	wsID = strings.TrimSpace(wsID)
	cardID = strings.TrimSpace(cardID)
	actor = strings.TrimSpace(actor)
	if wsID == "" || cardID == "" || actor == "" {
		return fmt.Errorf("swarm release: workspace_id, card_id, and actor are required")
	}
	return s.claims.Release(ctx, wsID, cardID, actor, forceAdmin)
}

// GetClaim returns the active (non-expired) claim for (wsID, cardID), if any.
func (s *OrgLanderService) GetClaim(ctx context.Context, wsID, cardID string) (swarm.CardClaim, bool, error) {
	c, ok, err := s.claims.Get(ctx, strings.TrimSpace(wsID), strings.TrimSpace(cardID))
	if err != nil || !ok || c.IsExpired(s.clock.Now()) {
		return swarm.CardClaim{}, false, err
	}
	return c, true, nil
}

// SubmitLanding adds a card branch to the serialized landing queue in status queued.
func (s *OrgLanderService) SubmitLanding(ctx context.Context, in SubmitLandingInput) (swarm.LandingRequest, error) {
	wsID := strings.TrimSpace(in.WorkspaceID)
	cardID := strings.TrimSpace(in.CardID)
	srcBranch := strings.TrimSpace(in.SourceBranch)
	reqBy := strings.TrimSpace(in.RequestedBy)
	if wsID == "" || cardID == "" || srcBranch == "" || reqBy == "" {
		return swarm.LandingRequest{}, fmt.Errorf("swarm land-submit: workspace_id, card_id, source_branch, and requested_by are required")
	}
	target := strings.TrimSpace(in.TargetBranch)
	if target == "" {
		target = defaultMainBranch
	}
	var role swarm.OrgRole
	var err error
	if strings.TrimSpace(in.ClaimedRole) != "" {
		role, err = swarm.NormalizeOrgRole(in.ClaimedRole)
		if err != nil {
			return swarm.LandingRequest{}, err
		}
	} else if c, ok, cerr := s.GetClaim(ctx, wsID, cardID); cerr == nil && ok {
		role = c.OrgRole
	} else {
		role = swarm.OrgRoleExecutor
	}
	req := swarm.LandingRequest{
		WorkspaceID:  wsID,
		ID:           newLandingID(),
		CardID:       cardID,
		SourceBranch: srcBranch,
		TargetBranch: target,
		RequestedBy:  reqBy,
		ClaimedRole:  role,
		Status:       swarm.LandingQueued,
		CreatedAt:    s.clock.Now(),
	}
	return s.queue.Enqueue(ctx, req)
}

// ClaimNextLanding acquires the oldest queued landing for targetBranch under the single-writer lock.
// Fails closed with ErrLanderRoleRequired when actorRole is not OrgRoleLander.
func (s *OrgLanderService) ClaimNextLanding(ctx context.Context, wsID, targetBranch, landerID, actorRole string) (swarm.LandingRequest, error) {
	role, err := swarm.NormalizeOrgRole(actorRole)
	if err != nil {
		return swarm.LandingRequest{}, err
	}
	if !role.CanLandToMain() {
		return swarm.LandingRequest{}, swarm.ErrLanderRoleRequired
	}
	wsID = strings.TrimSpace(wsID)
	landerID = strings.TrimSpace(landerID)
	if wsID == "" || landerID == "" {
		return swarm.LandingRequest{}, fmt.Errorf("swarm land-claim: workspace_id and lander_id are required")
	}
	target := strings.TrimSpace(targetBranch)
	if target == "" {
		target = defaultMainBranch
	}
	return s.queue.AcquireNext(ctx, wsID, target, landerID, s.clock.Now())
}

// FinishLanding marks a verifying landing request as landed or rejected.
// Fails closed unless actorRole is OrgRoleLander and all required gates pass (for action="land").
func (s *OrgLanderService) FinishLanding(ctx context.Context, in FinishLandingInput) (swarm.LandingRequest, error) {
	role, err := swarm.NormalizeOrgRole(in.ActorRole)
	if err != nil {
		return swarm.LandingRequest{}, err
	}
	if !role.CanLandToMain() {
		return swarm.LandingRequest{}, swarm.ErrLanderRoleRequired
	}
	wsID := strings.TrimSpace(in.WorkspaceID)
	id := strings.TrimSpace(in.LandingID)
	landerID := strings.TrimSpace(in.LanderID)
	action := strings.ToLower(strings.TrimSpace(in.Action))
	if wsID == "" || id == "" || landerID == "" {
		return swarm.LandingRequest{}, fmt.Errorf("swarm land-finish: workspace_id, landing_id, and lander_id are required")
	}
	cur, ok, err := s.queue.GetByID(ctx, wsID, id)
	if err != nil {
		return swarm.LandingRequest{}, err
	}
	if !ok {
		return swarm.LandingRequest{}, swarm.ErrLandingNotFound
	}
	if cur.Status != swarm.LandingVerifying || cur.LanderID != landerID {
		return swarm.LandingRequest{}, swarm.ErrInvalidLandingTransition
	}
	now := s.clock.Now()
	switch action {
	case "land":
		if err := swarm.ValidateLandingGates(cur.ClaimedRole, in.Gates); err != nil {
			return swarm.LandingRequest{}, err
		}
		done, err := s.queue.Finish(ctx, wsID, id, landerID, swarm.LandingLanded, in.Gates, "", now)
		if err != nil {
			return swarm.LandingRequest{}, err
		}
		// Best-effort release of any active claim once the card is safely landed.
		_ = s.claims.Release(ctx, wsID, cur.CardID, landerID, true)
		return done, nil
	case "reject":
		reason := strings.TrimSpace(in.Reason)
		if reason == "" {
			return swarm.LandingRequest{}, fmt.Errorf("swarm land-finish: reason is required when action=reject")
		}
		return s.queue.Finish(ctx, wsID, id, landerID, swarm.LandingRejected, in.Gates, reason, now)
	default:
		return swarm.LandingRequest{}, fmt.Errorf("swarm land-finish: unsupported action %q (expected land or reject)", in.Action)
	}
}

// ListLandings lists landing requests for wsID with optional targetBranch and status filters.
func (s *OrgLanderService) ListLandings(ctx context.Context, wsID, targetBranch, status string) ([]swarm.LandingRequest, error) {
	return s.queue.List(ctx, strings.TrimSpace(wsID), strings.TrimSpace(targetBranch), strings.TrimSpace(status))
}

// ListClaims returns all unexpired card claims for wsID.
func (s *OrgLanderService) ListClaims(ctx context.Context, wsID string) ([]swarm.CardClaim, error) {
	return s.claims.ListActive(ctx, strings.TrimSpace(wsID), s.clock.Now())
}

func newLandingID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "LND-" + strings.ToUpper(hex.EncodeToString(b[:]))
}
