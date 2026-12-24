// Package adopr provides the application services for Azure DevOps pull requests.
//
// Layering (DDD): this package depends only on the adopr domain (model + ports);
// it never imports internal/infra. All ADO I/O happens through the ADOClient
// port, so the services are unit-testable with a port stub.
package adopr

import (
	"context"
	"errors"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/adopr"
)

// Application-layer validation errors. Domain invariants reuse domain sentinels.
var (
	// ErrNoUpdateFields is returned when an update carries no mutable fields.
	ErrNoUpdateFields = errors.New("adopr: update requires at least one field")
	// ErrEmptyContent is returned when a comment body is blank.
	ErrEmptyContent = errors.New("adopr: comment content must not be empty")
	// ErrInvalidThreadID is returned for a non-positive thread ID.
	ErrInvalidThreadID = errors.New("adopr: thread ID must be a positive integer")
	// ErrInvalidCommentID is returned for a non-positive comment ID.
	ErrInvalidCommentID = errors.New("adopr: comment ID must be a positive integer")
	// ErrInvalidCommentStatus is returned for an unrecognised comment status.
	ErrInvalidCommentStatus = errors.New("adopr: unrecognised comment status")
	// ErrInvalidMergeStrategy is returned for an unrecognised merge strategy.
	ErrInvalidMergeStrategy = errors.New("adopr: unrecognised merge strategy")
	// ErrEmptyReviewerID is returned when reviewer_id is blank.
	ErrEmptyReviewerID = errors.New("adopr: reviewer_id must not be empty")
	// ErrInvalidVoteLabel is returned for an unrecognised vote string.
	ErrInvalidVoteLabel = errors.New("adopr: unrecognised vote; valid: approved | approved-with-suggestions | waiting | rejected | reset")
)

// PRService orchestrates pull request operations over the ADOClient port.
type PRService struct {
	client  domain.ADOClient
	gate    SecurityGate // optional: security_gate.go
	commits CommitReader
}

// NewPRService constructs a PRService. A nil client is a programming error.
func NewPRService(client domain.ADOClient) *PRService {
	if client == nil {
		panic("adopr: PRService requires a non-nil ADOClient")
	}
	return &PRService{client: client}
}

// Create opens a new pull request after validating required fields.
func (s *PRService) Create(ctx context.Context, req domain.CreatePRRequest) (domain.PullRequest, error) {
	if err := validateCreate(req); err != nil {
		return domain.PullRequest{}, err
	}
	if err := s.gateCreate(ctx, req); err != nil {
		return domain.PullRequest{}, err
	}
	return s.client.CreatePR(ctx, req)
}

// Get fetches a single pull request by ID.
func (s *PRService) Get(ctx context.Context, projectID, repoID string, prID int) (domain.PullRequest, error) {
	if err := requireRepo(projectID, repoID); err != nil {
		return domain.PullRequest{}, err
	}
	if prID <= 0 {
		return domain.PullRequest{}, domain.ErrInvalidPRID
	}
	return s.client.GetPR(ctx, projectID, repoID, prID)
}

// List returns pull requests matching the filter.
func (s *PRService) List(ctx context.Context, projectID, repoID string, f domain.PRFilter) ([]domain.PullRequest, error) {
	if err := requireRepo(projectID, repoID); err != nil {
		return nil, err
	}
	if f.Status != "" && !f.Status.Valid() {
		return nil, domain.ErrInvalidStatus
	}
	return s.client.ListPRs(ctx, projectID, repoID, f)
}

// Update modifies mutable fields of an existing pull request.
func (s *PRService) Update(ctx context.Context, req domain.UpdatePRRequest) (domain.PullRequest, error) {
	if err := requireRepo(req.ProjectID, req.RepositoryID); err != nil {
		return domain.PullRequest{}, err
	}
	if req.PRID <= 0 {
		return domain.PullRequest{}, domain.ErrInvalidPRID
	}
	if req.Status != "" && !req.Status.Valid() {
		return domain.PullRequest{}, domain.ErrInvalidStatus
	}
	if req.Title == nil && req.Description == nil && req.IsDraft == nil && req.Status == "" {
		return domain.PullRequest{}, ErrNoUpdateFields
	}
	return s.client.UpdatePR(ctx, req)
}

// Merge completes a pull request using the given merge options.
func (s *PRService) Merge(ctx context.Context, projectID, repoID string, prID int, opts domain.MergeOptions) (domain.PullRequest, error) {
	if err := requireRepo(projectID, repoID); err != nil {
		return domain.PullRequest{}, err
	}
	if prID <= 0 {
		return domain.PullRequest{}, domain.ErrInvalidPRID
	}
	if opts.Strategy != "" && !opts.Strategy.Valid() {
		return domain.PullRequest{}, ErrInvalidMergeStrategy
	}
	if err := s.gateMerge(ctx, projectID, repoID, prID, &opts); err != nil {
		return domain.PullRequest{}, err
	}
	return s.client.CompletePR(ctx, projectID, repoID, prID, opts)
}

// Abandon closes a pull request without merging.
func (s *PRService) Abandon(ctx context.Context, projectID, repoID string, prID int) (domain.PullRequest, error) {
	if err := requireRepo(projectID, repoID); err != nil {
		return domain.PullRequest{}, err
	}
	if prID <= 0 {
		return domain.PullRequest{}, domain.ErrInvalidPRID
	}
	return s.client.AbandonPR(ctx, projectID, repoID, prID)
}

// Approve records a reviewer's vote on a pull request.
// voteLabel is one of: approved, approved-with-suggestions, waiting, rejected, reset.
func (s *PRService) Approve(ctx context.Context, projectID, repoID string, prID int, reviewerID, voteLabel string) (domain.ReviewVote, error) {
	if err := requireRepo(projectID, repoID); err != nil {
		return 0, err
	}
	if prID <= 0 {
		return 0, domain.ErrInvalidPRID
	}
	if strings.TrimSpace(reviewerID) == "" {
		return 0, ErrEmptyReviewerID
	}
	vote, err := parseVoteLabel(voteLabel)
	if err != nil {
		return 0, err
	}
	if err := s.client.SetVote(ctx, projectID, repoID, prID, reviewerID, vote); err != nil {
		return 0, err
	}
	return vote, nil
}

// ── shared validation helpers ───────────────────────────────────────────────

func requireRepo(projectID, repoID string) error {
	if strings.TrimSpace(projectID) == "" {
		return domain.ErrEmptyProjectID
	}
	if strings.TrimSpace(repoID) == "" {
		return domain.ErrEmptyRepositoryID
	}
	return nil
}

func parseVoteLabel(label string) (domain.ReviewVote, error) {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "approved", "approve":
		return domain.ReviewVoteApproved, nil
	case "approved-with-suggestions", "approved_with_suggestions":
		return domain.ReviewVoteApprovedWithSuggestions, nil
	case "waiting", "waiting-for-author":
		return domain.ReviewVoteWaitingForAuthor, nil
	case "rejected", "reject":
		return domain.ReviewVoteRejected, nil
	case "reset", "no-vote", "none", "":
		return domain.ReviewVoteNoVote, nil
	default:
		return 0, ErrInvalidVoteLabel
	}
}

func validateCreate(req domain.CreatePRRequest) error {
	if err := requireRepo(req.ProjectID, req.RepositoryID); err != nil {
		return err
	}
	if strings.TrimSpace(req.Title) == "" {
		return domain.ErrEmptyTitle
	}
	if strings.TrimSpace(req.SourceBranch) == "" || strings.TrimSpace(req.TargetBranch) == "" {
		return domain.ErrEmptyBranch
	}
	return nil
}
