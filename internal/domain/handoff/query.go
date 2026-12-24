package handoff

import (
	"context"
	"fmt"
	"strings"
)

// QueryChunk is one addressable slice of a HandoffDocument's Content, returned
// by QueryService instead of the raw Content string.
type QueryChunk struct {
	Index int     `json:"index"`
	Text  string  `json:"text"`
	Score float32 `json:"score"`
}

// QueryResult is returned by QueryService.Query. It never carries the full
// Content — only the chunks most relevant to Question, plus provenance.
type QueryResult struct {
	HandoffID   string       `json:"handoff_id"`
	Question    string       `json:"question"`
	Chunks      []QueryChunk `json:"chunks"`
	TotalChunks int          `json:"total_chunks"`
	Truncated   bool         `json:"truncated"`
}

// ChunkSearcher ranks chunks of a single document against a question. It is
// the port through which QueryService reaches a chunking/embedding backend
// without this domain package importing infra.
type ChunkSearcher interface {
	// TopK splits text into chunks and returns the k highest-scoring against
	// question, alongside the total number of chunks text was split into.
	TopK(ctx context.Context, docID, text, question string, k int) ([]QueryChunk, int, error)
}

// QueryService answers targeted questions against a single handoff's Content
// without materialising it whole in the response — Content is treated as a
// variable to query, not a value to copy wholesale (RLM pattern: recursive
// context handling avoids the "dump everything" default of Resume).
type QueryService struct {
	repo   Repository
	search ChunkSearcher
	topK   int
}

// NewQueryService constructs a QueryService. topK <= 0 defaults to 5.
func NewQueryService(repo Repository, search ChunkSearcher, topK int) *QueryService {
	if topK <= 0 {
		topK = 5
	}
	return &QueryService{repo: repo, search: search, topK: topK}
}

// Query resolves handoffID (or, when handoffID is empty, the latest handoff
// for workspaceID) and returns only the chunks relevant to question.
func (s *QueryService) Query(ctx context.Context, handoffID, workspaceID, question string) (QueryResult, error) {
	if strings.TrimSpace(question) == "" {
		return QueryResult{}, fmt.Errorf("handoff.query: question is required")
	}
	doc, err := s.resolve(handoffID, workspaceID)
	if err != nil {
		return QueryResult{}, err
	}
	chunks, total, err := s.search.TopK(ctx, doc.ID, doc.Content, question, s.topK)
	if err != nil {
		return QueryResult{}, fmt.Errorf("handoff.query: search: %w", err)
	}
	return QueryResult{
		HandoffID:   doc.ID,
		Question:    question,
		Chunks:      chunks,
		TotalChunks: total,
		Truncated:   total > len(chunks),
	}, nil
}

func (s *QueryService) resolve(handoffID, workspaceID string) (HandoffDocument, error) {
	if handoffID != "" {
		return s.repo.FindByID(handoffID)
	}
	if workspaceID == "" {
		return HandoffDocument{}, fmt.Errorf("handoff.query: handoff_id or workspace_id required")
	}
	return s.repo.LatestByWorkspace(workspaceID)
}
