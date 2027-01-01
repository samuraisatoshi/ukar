package kbapp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// ReviewDDRInput carries a review lifecycle action for an existing DDR.
type ReviewDDRInput struct {
	WorkspaceID  string
	ID           string
	Action       string // approve | activate | reject | supersede
	ReviewerID   string
	ReviewerKind string // human | agent
	Note         string
	SupersededBy string
}

// DDRService implements DDR lifecycle, TOCTOU content-hash verification,
// workspace review policies, and card decision gating.
type DDRService struct {
	repo        kanban.DDRRepo
	policyRepo  kanban.DDRPolicyRepo
	onFinalized func(ctx context.Context, wsID string, d kanban.DDR)
}

// NewDDRService wires a DDRService.
func NewDDRService(repo kanban.DDRRepo) *DDRService {
	return &DDRService{repo: repo}
}

// WithPolicyRepo attaches a PostgreSQL-backed review policy repository.
func (s *DDRService) WithPolicyRepo(repo kanban.DDRPolicyRepo) *DDRService {
	s.policyRepo = repo
	return s
}

// WithOnFinalized attaches a callback fired when a DDR reaches live, rejected, or superseded.
func (s *DDRService) WithOnFinalized(fn func(ctx context.Context, wsID string, d kanban.DDR)) *DDRService {
	s.onFinalized = fn
	return s
}

// Record creates or updates a DDR. Any content edit on an approved or live DDR
// automatically reverts it to proposed and clears prior approval metadata.
func (s *DDRService) Record(ctx context.Context, d kanban.DDR) (kanban.DDR, error) {
	if strings.TrimSpace(d.ID) == "" {
		return kanban.DDR{}, fmt.Errorf("ddr: id is required")
	}
	if strings.TrimSpace(d.WorkspaceID) == "" {
		return kanban.DDR{}, fmt.Errorf("ddr: workspace_id is required")
	}
	kanban.NormalizeDDRDefaults(&d)
	d.ContentHash = d.ComputeContentHash()

	policy, err := s.GetPolicy(ctx, d.WorkspaceID)
	if err != nil {
		return kanban.DDR{}, err
	}
	d.RequiredReviewTier = policy.EvaluateTier(d)

	now := time.Now().UTC()
	existing, getErr := s.repo.Get(ctx, d.ID, d.WorkspaceID)
	hasExisting := getErr == nil
	if getErr != nil && !errors.Is(getErr, kanban.ErrNotFound) {
		return kanban.DDR{}, getErr
	}

	if hasExisting {
		d.CreatedAt = existing.CreatedAt
		if d.AuthorID == "" {
			d.AuthorID = existing.AuthorID
		}
		if (existing.Status == kanban.DDRStatusApproved || existing.Status == kanban.DDRStatusLive) && existing.ContentHash != d.ContentHash {
			// TOCTOU protection: post-approval edits invalidate prior review.
			d.Status = kanban.DDRStatusProposed
			d.ReviewedContentHash = ""
			d.ReviewerID = ""
			d.ReviewNote = ""
			d.ReviewedAt = nil
			d.ActivatedAt = nil
		} else {
			d.Status = existing.Status
			d.ReviewedContentHash = existing.ReviewedContentHash
			d.ReviewerID = existing.ReviewerID
			d.ReviewNote = existing.ReviewNote
			d.ReviewedAt = existing.ReviewedAt
			d.ActivatedAt = existing.ActivatedAt
			d.SupersededBy = existing.SupersededBy
		}
	} else {
		d.CreatedAt = now
		if d.RequiredReviewTier == kanban.DDRTierAuto {
			d.Status = kanban.DDRStatusLive
			d.ReviewedContentHash = d.ContentHash
			d.ActivatedAt = &now
		} else {
			d.Status = kanban.DDRStatusProposed
			d.ReviewedContentHash = ""
			d.ReviewerID = ""
			d.ReviewedAt = nil
			d.ActivatedAt = nil
		}
	}
	d.UpdatedAt = now
	if err := s.repo.Save(ctx, d); err != nil {
		return kanban.DDR{}, err
	}
	if !hasExisting && d.Status == kanban.DDRStatusLive && s.onFinalized != nil {
		s.onFinalized(ctx, d.WorkspaceID, d)
	}
	return d, nil
}

// Review applies one lifecycle action (approve, activate, reject, supersede).
func (s *DDRService) Review(ctx context.Context, in ReviewDDRInput) (kanban.DDR, error) {
	if strings.TrimSpace(in.ID) == "" || strings.TrimSpace(in.WorkspaceID) == "" {
		return kanban.DDR{}, fmt.Errorf("ddr: id and workspace_id are required")
	}
	d, err := s.repo.Get(ctx, in.ID, in.WorkspaceID)
	if err != nil {
		return kanban.DDR{}, err
	}
	kanban.NormalizeDDRDefaults(&d)
	curHash := d.ComputeContentHash()
	reviewer := strings.TrimSpace(in.ReviewerID)
	now := time.Now().UTC()
	finalized := false

	switch strings.ToLower(strings.TrimSpace(in.Action)) {
	case "approve":
		if d.Status != kanban.DDRStatusProposed {
			return kanban.DDR{}, fmt.Errorf("%w: cannot approve from %s", kanban.ErrDDRInvalidTransition, d.Status)
		}
		if reviewer == "" {
			return kanban.DDR{}, fmt.Errorf("%w: verified reviewer_id required", kanban.ErrDDRSelfReviewForbidden)
		}
		if d.AuthorID != "" && strings.EqualFold(reviewer, d.AuthorID) {
			return kanban.DDR{}, kanban.ErrDDRSelfReviewForbidden
		}
		if d.RequiredReviewTier == kanban.DDRTierHumanRequired && !strings.EqualFold(in.ReviewerKind, "human") {
			return kanban.DDR{}, kanban.ErrDDRHumanReviewRequired
		}
		d.Status = kanban.DDRStatusApproved
		d.ContentHash = curHash
		d.ReviewedContentHash = curHash
		d.ReviewerID = reviewer
		d.ReviewNote = strings.TrimSpace(in.Note)
		d.ReviewedAt = &now
	case "activate":
		if d.Status == kanban.DDRStatusProposed && d.RequiredReviewTier == kanban.DDRTierAuto {
			d.ReviewedContentHash = curHash
		} else if d.Status != kanban.DDRStatusApproved {
			return kanban.DDR{}, fmt.Errorf("%w: cannot activate from %s", kanban.ErrDDRInvalidTransition, d.Status)
		}
		if d.ReviewedContentHash == "" || curHash != d.ReviewedContentHash {
			return kanban.DDR{}, kanban.ErrDDRContentTampered
		}
		d.Status = kanban.DDRStatusLive
		d.ContentHash = curHash
		d.ActivatedAt = &now
		finalized = true
	case "reject":
		if d.Status != kanban.DDRStatusProposed && d.Status != kanban.DDRStatusApproved {
			return kanban.DDR{}, fmt.Errorf("%w: cannot reject from %s", kanban.ErrDDRInvalidTransition, d.Status)
		}
		if reviewer == "" {
			return kanban.DDR{}, fmt.Errorf("%w: verified reviewer_id required", kanban.ErrDDRSelfReviewForbidden)
		}
		d.Status = kanban.DDRStatusRejected
		d.ReviewerID = reviewer
		d.ReviewNote = strings.TrimSpace(in.Note)
		d.ReviewedAt = &now
		finalized = true
	case "supersede":
		if d.Status != kanban.DDRStatusLive {
			return kanban.DDR{}, fmt.Errorf("%w: cannot supersede from %s", kanban.ErrDDRInvalidTransition, d.Status)
		}
		sup := strings.TrimSpace(in.SupersededBy)
		if sup == "" || sup == d.ID {
			return kanban.DDR{}, fmt.Errorf("%w: valid superseded_by id is required", kanban.ErrDDRInvalidTransition)
		}
		if _, serr := s.repo.Get(ctx, sup, in.WorkspaceID); serr != nil {
			return kanban.DDR{}, fmt.Errorf("ddr: superseded_by %q not found: %w", sup, serr)
		}
		d.Status = kanban.DDRStatusSuperseded
		d.SupersededBy = sup
		finalized = true
	default:
		return kanban.DDR{}, fmt.Errorf("%w: unknown action %q", kanban.ErrDDRInvalidTransition, in.Action)
	}

	d.UpdatedAt = now
	if err := s.repo.Save(ctx, d); err != nil {
		return kanban.DDR{}, err
	}
	if finalized && s.onFinalized != nil {
		s.onFinalized(ctx, d.WorkspaceID, d)
	}
	return d, nil
}

// Get returns a DDR by ID within the workspace.
func (s *DDRService) Get(ctx context.Context, id, workspaceID string) (kanban.DDR, error) {
	return s.repo.Get(ctx, id, workspaceID)
}

// List returns all DDRs for the workspace.
func (s *DDRService) List(ctx context.Context, workspaceID string) ([]kanban.DDR, error) {
	return s.repo.List(ctx, workspaceID)
}

// ListFiltered returns workspace DDRs filtered optionally by cardID and status.
func (s *DDRService) ListFiltered(ctx context.Context, workspaceID, cardID, status string) ([]kanban.DDR, error) {
	var (
		items []kanban.DDR
		err   error
	)
	if strings.TrimSpace(cardID) != "" {
		items, err = s.repo.ListByCard(ctx, workspaceID, strings.TrimSpace(cardID))
	} else {
		items, err = s.repo.List(ctx, workspaceID)
	}
	if err != nil {
		return nil, err
	}
	want := strings.ToLower(strings.TrimSpace(status))
	if want == "" {
		return items, nil
	}
	out := make([]kanban.DDR, 0, len(items))
	for _, d := range items {
		if strings.EqualFold(string(d.Status), want) {
			out = append(out, d)
		}
	}
	return out, nil
}

// GetPolicy returns the executable review policy for workspaceID (or the default).
func (s *DDRService) GetPolicy(ctx context.Context, workspaceID string) (kanban.ReviewPolicy, error) {
	if s.policyRepo != nil {
		p, found, err := s.policyRepo.GetPolicy(ctx, workspaceID)
		if err != nil {
			return kanban.ReviewPolicy{}, err
		}
		if found {
			p.PolicyHash = p.ComputeHash()
			return p, nil
		}
	}
	return kanban.DefaultReviewPolicy(workspaceID), nil
}

// SetPolicy updates the executable review policy for workspaceID.
// Non-admin actors (including agent MCP calls) are rejected with ErrDDRPolicyAdminOnly.
func (s *DDRService) SetPolicy(ctx context.Context, workspaceID, actorID string, isAdmin bool, rules []kanban.ReviewPolicyRule) (kanban.ReviewPolicy, error) {
	if !isAdmin {
		return kanban.ReviewPolicy{}, kanban.ErrDDRPolicyAdminOnly
	}
	if s.policyRepo == nil {
		return kanban.ReviewPolicy{}, fmt.Errorf("ddr: policy repo not configured")
	}
	p := kanban.ReviewPolicy{
		WorkspaceID: workspaceID,
		Rules:       rules,
		UpdatedBy:   strings.TrimSpace(actorID),
		UpdatedAt:   time.Now().UTC(),
	}
	p.PolicyHash = p.ComputeHash()
	if err := s.policyRepo.SavePolicy(ctx, p); err != nil {
		return kanban.ReviewPolicy{}, err
	}
	return p, nil
}

// CheckCardDecisions blocks card review/done transitions while any linked DDR
// is unreviewed, unactivated, or tampered after approval.
func (s *DDRService) CheckCardDecisions(ctx context.Context, workspaceID, cardID string) ([]string, error) {
	items, err := s.repo.ListByCard(ctx, workspaceID, cardID)
	if err != nil {
		return nil, err
	}
	var issues []string
	for _, d := range items {
		switch d.Status {
		case kanban.DDRStatusProposed:
			issues = append(issues, fmt.Sprintf("DDR %s is proposed (requires %s review)", d.ID, d.RequiredReviewTier))
		case kanban.DDRStatusApproved:
			if d.ComputeContentHash() != d.ReviewedContentHash {
				issues = append(issues, fmt.Sprintf("DDR %s content tampered after approval", d.ID))
			} else {
				issues = append(issues, fmt.Sprintf("DDR %s is approved but not yet activated", d.ID))
			}
		case kanban.DDRStatusLive:
			if d.ReviewedContentHash != "" && d.ComputeContentHash() != d.ReviewedContentHash {
				issues = append(issues, fmt.Sprintf("DDR %s content tampered while live", d.ID))
			}
		}
	}
	return issues, nil
}
