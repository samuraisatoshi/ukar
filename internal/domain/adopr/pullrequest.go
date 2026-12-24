package adopr

import "time"

// Comment is a single comment within a review thread.
type Comment struct {
	ID          int       `json:"id"`
	Content     string    `json:"content"`
	AuthorID    string    `json:"author_id"`
	AuthorName  string    `json:"author_name"`
	PublishedAt time.Time `json:"published_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	IsDeleted   bool      `json:"is_deleted"`
}

// CommentThread is a review thread anchored to a pull request.
// FilePath and Line are empty/zero for top-level (non-file) threads.
type CommentThread struct {
	ID       int           `json:"id"`
	Status   CommentStatus `json:"status"`
	Comments []Comment     `json:"comments"`
	FilePath string        `json:"file_path"`
	Line     int           `json:"line"`
}

// PullRequest is the aggregate root for the adopr bounded context.
// It models a single Azure DevOps pull request together with its review
// threads and reviewer votes.
type PullRequest struct {
	ID           int              `json:"id"`
	RepositoryID string           `json:"repository_id"`
	ProjectID    string           `json:"project_id"`
	Title        string           `json:"title"`
	Description  string           `json:"description"`
	Status       PRStatus         `json:"status"`
	IsDraft      bool             `json:"is_draft"`
	SourceBranch string           `json:"source_branch"`
	TargetBranch string           `json:"target_branch"`
	Author       Identity         `json:"author"`
	Reviewers    []Reviewer       `json:"reviewers"`
	Threads      []CommentThread  `json:"threads"`
	CreatedAt    time.Time        `json:"created_at"`
	UpdatedAt    time.Time        `json:"updated_at"`
	ClosedAt     *time.Time       `json:"closed_at"`
	MergeCommit  string           `json:"merge_commit"`
	URL          string           `json:"url"`
}

// NewPullRequest constructs a validated PullRequest.
// The caller (application layer) provides all timestamps.
func NewPullRequest(
	id int,
	repositoryID, projectID string,
	title, description string,
	status PRStatus,
	sourceBranch, targetBranch string,
	author Identity,
	createdAt time.Time,
) (PullRequest, error) {
	if id <= 0 {
		return PullRequest{}, ErrInvalidPRID
	}
	if repositoryID == "" {
		return PullRequest{}, ErrEmptyRepositoryID
	}
	if projectID == "" {
		return PullRequest{}, ErrEmptyProjectID
	}
	if title == "" {
		return PullRequest{}, ErrEmptyTitle
	}
	if sourceBranch == "" || targetBranch == "" {
		return PullRequest{}, ErrEmptyBranch
	}
	if !status.Valid() {
		return PullRequest{}, ErrInvalidStatus
	}
	return PullRequest{
		ID:           id,
		RepositoryID: repositoryID,
		ProjectID:    projectID,
		Title:        title,
		Description:  description,
		Status:       status,
		SourceBranch: sourceBranch,
		TargetBranch: targetBranch,
		Author:       author,
		CreatedAt:    createdAt,
		UpdatedAt:    createdAt,
	}, nil
}

// IsOpen reports whether the PR is still accepting review (draft or active).
func (pr PullRequest) IsOpen() bool {
	return pr.Status == PRStatusDraft || pr.Status == PRStatusActive
}

// IsApproved reports whether every required reviewer has voted approved or
// approved-with-suggestions. Returns true when there are no required reviewers.
func (pr PullRequest) IsApproved() bool {
	for _, r := range pr.Reviewers {
		if r.IsRequired &&
			r.Vote != ReviewVoteApproved &&
			r.Vote != ReviewVoteApprovedWithSuggestions {
			return false
		}
	}
	return true
}

// HukarlockingThreads reports whether any comment thread is unresolved (active or pending).
func (pr PullRequest) HukarlockingThreads() bool {
	for _, t := range pr.Threads {
		if t.Status == CommentStatusActive || t.Status == CommentStatusPending {
			return true
		}
	}
	return false
}
