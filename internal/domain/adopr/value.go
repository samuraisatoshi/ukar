// Package adopr defines the domain model for Azure DevOps Pull Requests.
//
// Layering rule: stdlib-only; must not import internal/infra or internal/app.
// Timestamps are supplied by the application layer — the domain never calls time.Now.
// PAT credentials are never held here — only via ports backed by CredentialStore.
package adopr

// PRStatus is the lifecycle state of a pull request in Azure DevOps.
type PRStatus string

const (
	PRStatusDraft     PRStatus = "draft"
	PRStatusActive    PRStatus = "active"
	PRStatusAbandoned PRStatus = "abandoned"
	PRStatusCompleted PRStatus = "completed"
)

// Valid reports whether s is a recognised PRStatus.
func (s PRStatus) Valid() bool {
	switch s {
	case PRStatusDraft, PRStatusActive, PRStatusAbandoned, PRStatusCompleted:
		return true
	default:
		return false
	}
}

// ReviewVote is a reviewer's approval vote. Values mirror ADO's numeric vote field.
type ReviewVote int

const (
	ReviewVoteRejected               ReviewVote = -10
	ReviewVoteWaitingForAuthor       ReviewVote = -5
	ReviewVoteNoVote                 ReviewVote = 0
	ReviewVoteApprovedWithSuggestions ReviewVote = 5
	ReviewVoteApproved               ReviewVote = 10
)

// Label returns a human-readable description of the vote.
func (v ReviewVote) Label() string {
	switch v {
	case ReviewVoteApproved:
		return "approved"
	case ReviewVoteApprovedWithSuggestions:
		return "approved with suggestions"
	case ReviewVoteNoVote:
		return "no vote"
	case ReviewVoteWaitingForAuthor:
		return "waiting for author"
	case ReviewVoteRejected:
		return "rejected"
	default:
		return "unknown"
	}
}

// CommentStatus is the resolution state of a comment thread.
type CommentStatus string

const (
	CommentStatusActive   CommentStatus = "active"
	CommentStatusFixed    CommentStatus = "fixed"
	CommentStatusWontFix  CommentStatus = "wont_fix"
	CommentStatusClosed   CommentStatus = "closed"
	CommentStatusByDesign CommentStatus = "by_design"
	CommentStatusPending  CommentStatus = "pending"
)

// Valid reports whether s is a recognised CommentStatus.
func (s CommentStatus) Valid() bool {
	switch s {
	case CommentStatusActive, CommentStatusFixed, CommentStatusWontFix,
		CommentStatusClosed, CommentStatusByDesign, CommentStatusPending:
		return true
	default:
		return false
	}
}

// Identity identifies an Azure DevOps user.
type Identity struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	UniqueName  string `json:"unique_name"`
}

// Reviewer is an identity paired with their current review vote and required flag.
type Reviewer struct {
	Identity
	Vote       ReviewVote `json:"vote"`
	IsRequired bool       `json:"is_required"`
}
