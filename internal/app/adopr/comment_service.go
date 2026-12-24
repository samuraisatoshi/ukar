package adopr

import (
	"context"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/adopr"
)

// CommentService orchestrates pull request comment thread operations over the
// ADOClient port. Like PRService it depends only on the domain layer.
type CommentService struct {
	client domain.ADOClient
}

// NewCommentService constructs a CommentService. A nil client is a programming error.
func NewCommentService(client domain.ADOClient) *CommentService {
	if client == nil {
		panic("adopr: CommentService requires a non-nil ADOClient")
	}
	return &CommentService{client: client}
}

// Add posts a new comment thread to a pull request.
func (s *CommentService) Add(ctx context.Context, projectID, repoID string, prID int, content string) (domain.CommentThread, error) {
	if err := requireRepo(projectID, repoID); err != nil {
		return domain.CommentThread{}, err
	}
	if prID <= 0 {
		return domain.CommentThread{}, domain.ErrInvalidPRID
	}
	if strings.TrimSpace(content) == "" {
		return domain.CommentThread{}, ErrEmptyContent
	}
	return s.client.AddThread(ctx, projectID, repoID, prID, content)
}

// List returns all comment threads on a pull request.
func (s *CommentService) List(ctx context.Context, projectID, repoID string, prID int) ([]domain.CommentThread, error) {
	if err := requireRepo(projectID, repoID); err != nil {
		return nil, err
	}
	if prID <= 0 {
		return nil, domain.ErrInvalidPRID
	}
	return s.client.ListThreads(ctx, projectID, repoID, prID)
}

// Resolve updates the resolution status of a comment thread.
func (s *CommentService) Resolve(ctx context.Context, projectID, repoID string, prID, threadID int, status domain.CommentStatus) (domain.CommentThread, error) {
	if err := requireRepo(projectID, repoID); err != nil {
		return domain.CommentThread{}, err
	}
	if prID <= 0 {
		return domain.CommentThread{}, domain.ErrInvalidPRID
	}
	if threadID <= 0 {
		return domain.CommentThread{}, ErrInvalidThreadID
	}
	if !status.Valid() {
		return domain.CommentThread{}, ErrInvalidCommentStatus
	}
	return s.client.SetThreadStatus(ctx, projectID, repoID, prID, threadID, status)
}

// Delete removes a single comment from a thread.
func (s *CommentService) Delete(ctx context.Context, projectID, repoID string, prID, threadID, commentID int) error {
	if err := requireRepo(projectID, repoID); err != nil {
		return err
	}
	if prID <= 0 {
		return domain.ErrInvalidPRID
	}
	if threadID <= 0 {
		return ErrInvalidThreadID
	}
	if commentID <= 0 {
		return ErrInvalidCommentID
	}
	return s.client.DeleteComment(ctx, projectID, repoID, prID, threadID, commentID)
}
