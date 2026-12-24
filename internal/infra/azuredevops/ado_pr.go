package azuredevops

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// ── DTOs ─────────────────────────────────────────────────────────────────────

// PullRequest represents an ADO pull request (subset of API response fields).
type PullRequest struct {
	PullRequestID int    `json:"pullRequestId"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	Status        string `json:"status"`
	SourceRefName string `json:"sourceRefName"`
	TargetRefName string `json:"targetRefName"`
	MergeStatus   string `json:"mergeStatus"`
	URL           string `json:"url"`
	CreatedBy     struct {
		DisplayName string `json:"displayName"`
		UniqueName  string `json:"uniqueName"`
	} `json:"createdBy"`
	Reviewers []PRReviewer `json:"reviewers"`
}

// PRReviewer is a single reviewer entry on a PR.
type PRReviewer struct {
	DisplayName string `json:"displayName"`
	UniqueName  string `json:"uniqueName"`
	Vote        int    `json:"vote"` // 10=approved, 5=approved w/suggestions, 0=none, -5=waiting, -10=rejected
}

// PRCreateReq is the input for azure-pr-create.
type PRCreateReq struct {
	Org          string   `json:"org"`
	Project      string   `json:"project"`
	Repository   string   `json:"repository"`
	Title        string   `json:"title"`
	Description  string   `json:"description"`
	SourceBranch string   `json:"source_branch"`
	TargetBranch string   `json:"target_branch"`
	WorkItemIDs  []int    `json:"work_item_ids"`
	Reviewers    []string `json:"reviewers"` // email addresses
}

// PRListReq is the input for azure-pr-list.
type PRListReq struct {
	Org           string `json:"org"`
	Project       string `json:"project"`
	Repository    string `json:"repository"`
	Status        string `json:"status"`         // active | abandoned | completed | all
	PullRequestID int    `json:"pull_request_id"` // fetch single when > 0
	Top           int    `json:"top"`
}

// PRMergeReq is the input for azure-pr-merge.
type PRMergeReq struct {
	Org             string `json:"org"`
	Project         string `json:"project"`
	Repository      string `json:"repository"`
	PullRequestID   int    `json:"pull_request_id"`
	MergeStrategy   string `json:"merge_strategy"`    // squash | rebase | rebaseMerge | noFastForward
	CommitMessage   string `json:"commit_message"`
	DeleteSrcBranch bool   `json:"delete_source_branch"`
}

// PRVoteReq is the input for azure-pr-approve.
type PRVoteReq struct {
	Org           string `json:"org"`
	Project       string `json:"project"`
	Repository    string `json:"repository"`
	PullRequestID int    `json:"pull_request_id"`
	ReviewerEmail string `json:"reviewer_email"`
	Vote          int    `json:"vote"` // 10=approve, -10=reject, 0=reset
}

// ── PRService ─────────────────────────────────────────────────────────────────

// PRService implements Pull Request operations against the ADO REST API.
type PRService struct {
	c *ADOClient
}

// NewPRService constructs a PRService.
func NewPRService(c *ADOClient) *PRService { return &PRService{c: c} }

// CreatePR creates a pull request in the given repository.
func (s *PRService) CreatePR(ctx context.Context, req PRCreateReq) (*PullRequest, error) {
	if req.Title == "" {
		return nil, fmt.Errorf("ado.pr-create: title is required")
	}
	if req.SourceBranch == "" || req.TargetBranch == "" {
		return nil, fmt.Errorf("ado.pr-create: source_branch and target_branch are required")
	}

	src := normaliseRef(req.SourceBranch)
	tgt := normaliseRef(req.TargetBranch)

	body := map[string]any{
		"title":         req.Title,
		"description":   req.Description,
		"sourceRefName": src,
		"targetRefName": tgt,
	}
	if len(req.WorkItemIDs) > 0 {
		refs := make([]map[string]any, len(req.WorkItemIDs))
		for i, id := range req.WorkItemIDs {
			refs[i] = map[string]any{"id": id}
		}
		body["workItemRefs"] = refs
	}
	if len(req.Reviewers) > 0 {
		reviewers := make([]map[string]any, len(req.Reviewers))
		for i, email := range req.Reviewers {
			reviewers[i] = map[string]any{"uniqueName": email}
		}
		body["reviewers"] = reviewers
	}

	path := fmt.Sprintf("git/repositories/%s/pullrequests", req.Repository)
	raw, err := s.c.Post(ctx, req.Project, path, body)
	if err != nil {
		return nil, err
	}
	return decodePR(raw)
}

// ListPRs returns PRs filtered by status, or a single PR when PullRequestID > 0.
func (s *PRService) ListPRs(ctx context.Context, req PRListReq) ([]PullRequest, error) {
	if req.PullRequestID > 0 {
		path := fmt.Sprintf("git/repositories/%s/pullrequests/%d", req.Repository, req.PullRequestID)
		raw, err := s.c.Get(ctx, req.Project, path, nil)
		if err != nil {
			return nil, err
		}
		pr, err := decodePR(raw)
		if err != nil {
			return nil, err
		}
		return []PullRequest{*pr}, nil
	}

	status := req.Status
	if status == "" {
		status = "active"
	}
	params := map[string]string{"searchCriteria.status": status}
	if req.Top > 0 {
		params["$top"] = fmt.Sprintf("%d", req.Top)
	}
	path := fmt.Sprintf("git/repositories/%s/pullrequests", req.Repository)
	raw, err := s.c.Get(ctx, req.Project, path, params)
	if err != nil {
		return nil, err
	}

	var page struct {
		Value []PullRequest `json:"value"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, fmt.Errorf("ado.pr-list: decode response: %w", err)
	}
	return page.Value, nil
}

// AbandonPR sets the PR status to abandoned.
func (s *PRService) AbandonPR(ctx context.Context, org, project, repo string, prID int) (*PullRequest, error) {
	path := fmt.Sprintf("git/repositories/%s/pullrequests/%d", repo, prID)
	body := map[string]string{"status": "abandoned"}
	raw, err := s.c.PatchJSON(ctx, project, path, body)
	if err != nil {
		return nil, err
	}
	return decodePR(raw)
}

// MergePR completes (merges) a PR.
// ADO requires lastMergeSourceCommit.commitId in the PATCH body — we GET the PR
// first to retrieve it, then complete.
func (s *PRService) MergePR(ctx context.Context, req PRMergeReq) (*PullRequest, error) {
	if req.PullRequestID == 0 {
		return nil, fmt.Errorf("ado.pr-merge: pull_request_id is required")
	}

	path := fmt.Sprintf("git/repositories/%s/pullrequests/%d", req.Repository, req.PullRequestID)

	// Step 1: fetch current PR to get the required lastMergeSourceCommit SHA.
	getRaw, err := s.c.Get(ctx, req.Project, path, nil)
	if err != nil {
		return nil, fmt.Errorf("ado.pr-merge: get PR: %w", err)
	}
	var prState struct {
		LastMergeSourceCommit struct {
			CommitID string `json:"commitId"`
		} `json:"lastMergeSourceCommit"`
	}
	if err := json.Unmarshal(getRaw, &prState); err != nil {
		return nil, fmt.Errorf("ado.pr-merge: decode PR state: %w", err)
	}

	// Step 2: complete the PR.
	strategy := req.MergeStrategy
	if strategy == "" {
		strategy = "squash"
	}
	opts := map[string]any{
		"mergeStrategy":      strategy,
		"deleteSourceBranch": req.DeleteSrcBranch,
	}
	if req.CommitMessage != "" {
		opts["mergeCommitMessage"] = req.CommitMessage
	}
	body := map[string]any{
		"status":            "completed",
		"completionOptions": opts,
	}
	if prState.LastMergeSourceCommit.CommitID != "" {
		body["lastMergeSourceCommit"] = map[string]string{
			"commitId": prState.LastMergeSourceCommit.CommitID,
		}
	}

	raw, err := s.c.PatchJSON(ctx, req.Project, path, body)
	if err != nil {
		return nil, err
	}
	return decodePR(raw)
}

// SetReviewerVote sets a reviewer's vote on a PR.
// vote: 10=approved, 5=approved w/ suggestions, 0=no vote, -5=waiting, -10=rejected.
func (s *PRService) SetReviewerVote(ctx context.Context, req PRVoteReq) (string, error) {
	if req.PullRequestID == 0 || req.ReviewerEmail == "" {
		return "", fmt.Errorf("ado.pr-approve: pull_request_id and reviewer_email are required")
	}

	path := fmt.Sprintf("git/repositories/%s/pullrequests/%d/reviewers/%s",
		req.Repository, req.PullRequestID, req.ReviewerEmail)
	body := map[string]int{"vote": req.Vote}
	_, err := s.c.PatchJSON(ctx, req.Project, path, body)
	if err != nil {
		return "", err
	}

	label := voteLabel(req.Vote)
	return fmt.Sprintf("Reviewer vote set: %s for %s on PR #%d", label, req.ReviewerEmail, req.PullRequestID), nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

func normaliseRef(ref string) string {
	if strings.HasPrefix(ref, "refs/") {
		return ref
	}
	return "refs/heads/" + ref
}

func decodePR(raw json.RawMessage) (*PullRequest, error) {
	var pr PullRequest
	if err := json.Unmarshal(raw, &pr); err != nil {
		return nil, fmt.Errorf("ado decode PR: %w", err)
	}
	return &pr, nil
}

func voteLabel(v int) string {
	switch v {
	case 10:
		return "Approved"
	case 5:
		return "Approved with suggestions"
	case 0:
		return "No vote"
	case -5:
		return "Waiting for author"
	case -10:
		return "Rejected"
	default:
		return fmt.Sprintf("Vote %d", v)
	}
}
