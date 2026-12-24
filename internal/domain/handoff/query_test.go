package handoff

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeRepo struct {
	byID   map[string]HandoffDocument
	latest map[string]HandoffDocument
}

func (f fakeRepo) Save(HandoffDocument) error { return nil }

func (f fakeRepo) FindByID(id string) (HandoffDocument, error) {
	if doc, ok := f.byID[id]; ok {
		return doc, nil
	}
	return HandoffDocument{}, ErrNotFound
}

func (f fakeRepo) List(string) ([]HandoffDocument, error) { return nil, nil }

func (f fakeRepo) LatestByWorkspace(workspaceID string) (HandoffDocument, error) {
	if doc, ok := f.latest[workspaceID]; ok {
		return doc, nil
	}
	return HandoffDocument{}, ErrNotFound
}

// fakeSearcher scripts TopK: it never inspects text, so tests choose totalChunks
// and returned chunks independently to prove the service never falls back to
// returning doc.Content itself.
type fakeSearcher struct {
	chunks      []QueryChunk
	totalChunks int
	err         error
}

func (f fakeSearcher) TopK(_ context.Context, _, _, _ string, _ int) ([]QueryChunk, int, error) {
	return f.chunks, f.totalChunks, f.err
}

func TestQuery_NeverReturnsFullContentWhenChunked(t *testing.T) {
	longContent := strings.Repeat("checkpoint line filler content. ", 500)
	repo := fakeRepo{byID: map[string]HandoffDocument{"H1": {ID: "H1", Content: longContent}}}
	searcher := fakeSearcher{
		chunks: []QueryChunk{
			{Index: 5, Text: "checkpoint line filler content.", Score: 0.9},
			{Index: 6, Text: "checkpoint line filler content.", Score: 0.8},
			{Index: 7, Text: "checkpoint line filler content.", Score: 0.7},
		},
		totalChunks: 20,
	}
	svc := NewQueryService(repo, searcher, 3)

	res, err := svc.Query(context.Background(), "H1", "", "o que mudou no checkpoint 5?")
	if err != nil {
		t.Fatalf("Query: %v", err)
	}

	var joined strings.Builder
	for _, c := range res.Chunks {
		joined.WriteString(c.Text)
	}
	if joined.Len() >= len(longContent) {
		t.Fatalf("handoff.query regressed to full-dump: joined chunks length %d >= raw Content length %d", joined.Len(), len(longContent))
	}
	if !res.Truncated {
		t.Errorf("expected Truncated=true when TotalChunks(20) > returned chunks(3)")
	}
	if len(res.Chunks) != 3 {
		t.Errorf("want 3 chunks, got %d", len(res.Chunks))
	}
	if res.HandoffID != "H1" {
		t.Errorf("want HandoffID=H1, got %s", res.HandoffID)
	}
}

func TestQuery_ResolvesLatestByWorkspaceWhenIDEmpty(t *testing.T) {
	repo := fakeRepo{latest: map[string]HandoffDocument{"WS1": {ID: "H-latest", Content: "small content"}}}
	searcher := fakeSearcher{chunks: []QueryChunk{{Index: 0, Text: "small content", Score: 1}}, totalChunks: 1}
	svc := NewQueryService(repo, searcher, 5)

	res, err := svc.Query(context.Background(), "", "WS1", "o que aconteceu?")
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if res.HandoffID != "H-latest" {
		t.Errorf("want HandoffID=H-latest, got %s", res.HandoffID)
	}
	if res.Truncated {
		t.Errorf("expected Truncated=false when TotalChunks == len(Chunks)")
	}
}

func TestQuery_EmptyQuestionRejected(t *testing.T) {
	svc := NewQueryService(fakeRepo{}, fakeSearcher{}, 5)
	if _, err := svc.Query(context.Background(), "H1", "", "   "); err == nil {
		t.Fatal("expected error for empty question")
	}
}

func TestQuery_UnknownHandoffPropagatesNotFound(t *testing.T) {
	svc := NewQueryService(fakeRepo{}, fakeSearcher{}, 5)
	_, err := svc.Query(context.Background(), "missing", "", "pergunta")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestQuery_MissingHandoffIDAndWorkspaceID(t *testing.T) {
	svc := NewQueryService(fakeRepo{}, fakeSearcher{}, 5)
	if _, err := svc.Query(context.Background(), "", "", "pergunta"); err == nil {
		t.Fatal("expected error when both handoff_id and workspace_id are empty")
	}
}
