package adohttp

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/adopr"
)

// ── ADO REST API response shapes ──────────────────────────────────────────────

type adoPR struct {
	ID         int    `json:"pullRequestId"`
	Repository struct {
		ID      string `json:"id"`
		Project struct {
			Name string `json:"name"`
		} `json:"project"`
	} `json:"repository"`
	Title         string        `json:"title"`
	Description   string        `json:"description"`
	Status        string        `json:"status"`
	IsDraft       bool          `json:"isDraft"`
	SourceRefName string        `json:"sourceRefName"`
	TargetRefName string        `json:"targetRefName"`
	CreatedBy     adoIdentity   `json:"createdBy"`
	Reviewers     []adoReviewer `json:"reviewers"`
	CreationDate  string        `json:"creationDate"`
	ClosedDate    string        `json:"closedDate"`
	LastMergeCommit *struct {
		CommitID string `json:"commitId"`
	} `json:"lastMergeCommit"`
	LastMergeSourceCommit *struct {
		CommitID string `json:"commitId"`
	} `json:"lastMergeSourceCommit"`
	LastMergeTargetCommit *struct {
		CommitID string `json:"commitId"`
	} `json:"lastMergeTargetCommit"`
	Links struct {
		Web struct {
			Href string `json:"href"`
		} `json:"web"`
	} `json:"_links"`
}

type adoIdentity struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	UniqueName  string `json:"uniqueName"`
}

type adoReviewer struct {
	adoIdentity
	Vote       int  `json:"vote"`
	IsRequired bool `json:"isRequired"`
}

type adoThread struct {
	ID       int          `json:"id"`
	Status   string       `json:"status"`
	Comments []adoComment `json:"comments"`
	ThreadContext *struct {
		FilePath       string `json:"filePath"`
		RightFileStart *struct {
			Line int `json:"line"`
		} `json:"rightFileStart"`
	} `json:"threadContext"`
}

type adoComment struct {
	ID            int         `json:"id"`
	Content       string      `json:"content"`
	Author        adoIdentity `json:"author"`
	PublishedDate string      `json:"publishedDate"`
	LastUpdated   string      `json:"lastUpdatedDate"`
	IsDeleted     bool        `json:"isDeleted"`
}

// ── decoders ──────────────────────────────────────────────────────────────────

func decodeOnePR(r io.Reader) (adopr.PullRequest, error) {
	var raw adoPR
	if err := json.NewDecoder(r).Decode(&raw); err != nil {
		return adopr.PullRequest{}, fmt.Errorf("%w: decode PR response: %v", adopr.ErrADORequest, err)
	}
	return mapPR(raw)
}

func decodePRList(r io.Reader) ([]adopr.PullRequest, error) {
	var envelope struct {
		Value []adoPR `json:"value"`
	}
	if err := json.NewDecoder(r).Decode(&envelope); err != nil {
		return nil, fmt.Errorf("%w: decode PR list response: %v", adopr.ErrADORequest, err)
	}
	prs := make([]adopr.PullRequest, 0, len(envelope.Value))
	for _, raw := range envelope.Value {
		pr, err := mapPR(raw)
		if err != nil {
			return nil, err
		}
		prs = append(prs, pr)
	}
	return prs, nil
}

func decodeThread(r io.Reader) (adopr.CommentThread, error) {
	var raw adoThread
	if err := json.NewDecoder(r).Decode(&raw); err != nil {
		return adopr.CommentThread{}, fmt.Errorf("%w: decode thread response: %v", adopr.ErrADORequest, err)
	}
	return mapThread(raw), nil
}

func decodeThreadList(r io.Reader) ([]adopr.CommentThread, error) {
	var envelope struct {
		Value []adoThread `json:"value"`
	}
	if err := json.NewDecoder(r).Decode(&envelope); err != nil {
		return nil, fmt.Errorf("%w: decode thread list response: %v", adopr.ErrADORequest, err)
	}
	threads := make([]adopr.CommentThread, 0, len(envelope.Value))
	for _, raw := range envelope.Value {
		threads = append(threads, mapThread(raw))
	}
	return threads, nil
}

// ── mappers ───────────────────────────────────────────────────────────────────

func mapPR(raw adoPR) (adopr.PullRequest, error) {
	createdAt, _ := time.Parse(time.RFC3339, raw.CreationDate)

	reviewers := make([]adopr.Reviewer, len(raw.Reviewers))
	for i, r := range raw.Reviewers {
		reviewers[i] = adopr.Reviewer{
			Identity: adopr.Identity{
				ID:          r.ID,
				DisplayName: r.DisplayName,
				UniqueName:  r.UniqueName,
			},
			Vote:       adopr.ReviewVote(r.Vote),
			IsRequired: r.IsRequired,
		}
	}

	pr := adopr.PullRequest{
		ID:           raw.ID,
		RepositoryID: raw.Repository.ID,
		ProjectID:    raw.Repository.Project.Name,
		Title:        raw.Title,
		Description:  raw.Description,
		Status:       mapPRStatus(raw.Status),
		IsDraft:      raw.IsDraft,
		SourceBranch: stripRefPrefix(raw.SourceRefName),
		TargetBranch: stripRefPrefix(raw.TargetRefName),
		Author: adopr.Identity{
			ID:          raw.CreatedBy.ID,
			DisplayName: raw.CreatedBy.DisplayName,
			UniqueName:  raw.CreatedBy.UniqueName,
		},
		Reviewers: reviewers,
		CreatedAt: createdAt,
		UpdatedAt: createdAt,
		URL:       raw.Links.Web.Href,
	}

	if raw.ClosedDate != "" {
		t, _ := time.Parse(time.RFC3339, raw.ClosedDate)
		if !t.IsZero() {
			pr.ClosedAt = &t
		}
	}
	if raw.LastMergeCommit != nil {
		pr.MergeCommit = raw.LastMergeCommit.CommitID
	}

	return pr, nil
}

func mapThread(raw adoThread) adopr.CommentThread {
	comments := make([]adopr.Comment, 0, len(raw.Comments))
	for _, c := range raw.Comments {
		if c.IsDeleted {
			continue
		}
		pub, _ := time.Parse(time.RFC3339, c.PublishedDate)
		upd, _ := time.Parse(time.RFC3339, c.LastUpdated)
		comments = append(comments, adopr.Comment{
			ID:          c.ID,
			Content:     c.Content,
			AuthorID:    c.Author.ID,
			AuthorName:  c.Author.DisplayName,
			PublishedAt: pub,
			UpdatedAt:   upd,
		})
	}

	t := adopr.CommentThread{
		ID:       raw.ID,
		Status:   mapCommentStatus(raw.Status),
		Comments: comments,
	}
	if raw.ThreadContext != nil {
		t.FilePath = raw.ThreadContext.FilePath
		if raw.ThreadContext.RightFileStart != nil {
			t.Line = raw.ThreadContext.RightFileStart.Line
		}
	}
	return t
}

func mapPRStatus(s string) adopr.PRStatus {
	switch s {
	case "draft":
		return adopr.PRStatusDraft
	case "abandoned":
		return adopr.PRStatusAbandoned
	case "completed":
		return adopr.PRStatusCompleted
	default:
		return adopr.PRStatusActive
	}
}

func mapCommentStatus(s string) adopr.CommentStatus {
	switch s {
	case "byDesign":
		return adopr.CommentStatusByDesign
	case "fixed":
		return adopr.CommentStatusFixed
	case "wontFix":
		return adopr.CommentStatusWontFix
	case "closed":
		return adopr.CommentStatusClosed
	case "pending":
		return adopr.CommentStatusPending
	default:
		return adopr.CommentStatusActive
	}
}

func stripRefPrefix(ref string) string {
	return strings.TrimPrefix(ref, "refs/heads/")
}
