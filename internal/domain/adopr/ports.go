package adopr

import "context"

// PRFilter narrows a pull request listing query. Zero-value fields are ignored.
type PRFilter struct {
	Status       PRStatus
	SourceBranch string
	TargetBranch string
	AuthorID     string
	ReviewerID   string
	Top          int // max results (0 = server default)
	Skip         int // pagination offset
}

// CreatePRRequest is the input required to open a new pull request.
type CreatePRRequest struct {
	RepositoryID string
	ProjectID    string
	Title        string
	Description  string
	SourceBranch string
	TargetBranch string
	IsDraft      bool
	ReviewerIDs  []string
}

// UpdatePRRequest carries mutable pull request fields. Pointer fields left nil
// are not modified; a non-empty Status transitions the PR lifecycle.
type UpdatePRRequest struct {
	RepositoryID string
	ProjectID    string
	PRID         int
	Title        *string
	Description  *string
	IsDraft      *bool
	Status       PRStatus
}

// MergeStrategy selects how Azure DevOps completes (merges) a pull request.
type MergeStrategy string

const (
	MergeStrategyNoFastForward MergeStrategy = "noFastForward"
	MergeStrategySquash        MergeStrategy = "squash"
	MergeStrategyRebase        MergeStrategy = "rebase"
	MergeStrategyRebaseMerge   MergeStrategy = "rebaseMerge"
)

// Valid reports whether m is a recognised MergeStrategy.
func (m MergeStrategy) Valid() bool {
	switch m {
	case MergeStrategyNoFastForward, MergeStrategySquash,
		MergeStrategyRebase, MergeStrategyRebaseMerge:
		return true
	default:
		return false
	}
}

// MergeOptions controls how a pull request is completed.
type MergeOptions struct {
	Strategy           MergeStrategy
	CommitMessage      string
	DeleteSourceBranch bool
	// SourceCommit, when set, is the source commit the merge must complete; a newer push makes ADO refuse it (CD-SECSURF-FIREBASE-PR-GATE).
	SourceCommit string
}

// PullRequestRepository is the persistence port for the adopr domain.
// Implementations live in internal/infra/postgres/.
type PullRequestRepository interface {
	// GetPR returns the pull request by numeric ID or ErrNotFound.
	GetPR(ctx context.Context, id int) (PullRequest, error)
	// ListPRs returns pull requests matching the filter.
	ListPRs(ctx context.Context, f PRFilter) ([]PullRequest, error)
	// SavePR upserts a pull request by ID (idempotent).
	SavePR(ctx context.Context, pr PullRequest) error
	// DeletePR removes a stored pull request by ID.
	DeletePR(ctx context.Context, id int) error
}

// ADOClient is the port for the Azure DevOps REST API.
// Implementations live in internal/infra/adohttp/.
// The PAT is always obtained from CredentialStore — never passed as a parameter.
type ADOClient interface {
	// GetPR fetches a single pull request from ADO.
	GetPR(ctx context.Context, projectID, repoID string, prID int) (PullRequest, error)
	// ListPRs fetches pull requests matching the filter from ADO.
	ListPRs(ctx context.Context, projectID, repoID string, f PRFilter) ([]PullRequest, error)
	// CreatePR opens a new pull request in ADO.
	CreatePR(ctx context.Context, req CreatePRRequest) (PullRequest, error)
	// UpdatePR updates mutable fields (title, description, draft, status) of a PR.
	UpdatePR(ctx context.Context, req UpdatePRRequest) (PullRequest, error)
	// SetVote records a reviewer's vote on a pull request.
	SetVote(ctx context.Context, projectID, repoID string, prID int, reviewerID string, vote ReviewVote) error
	// AddThread adds a new comment thread to a pull request.
	AddThread(ctx context.Context, projectID, repoID string, prID int, content string) (CommentThread, error)
	// ListThreads returns all comment threads on a pull request.
	ListThreads(ctx context.Context, projectID, repoID string, prID int) ([]CommentThread, error)
	// SetThreadStatus updates the resolution status of a comment thread.
	SetThreadStatus(ctx context.Context, projectID, repoID string, prID, threadID int, status CommentStatus) (CommentThread, error)
	// DeleteComment removes a single comment from a thread.
	DeleteComment(ctx context.Context, projectID, repoID string, prID, threadID, commentID int) error
	// CompletePR merges a pull request according to opts.
	CompletePR(ctx context.Context, projectID, repoID string, prID int, opts MergeOptions) (PullRequest, error)
	// AbandonPR closes a pull request without merging.
	AbandonPR(ctx context.Context, projectID, repoID string, prID int) (PullRequest, error)
}
