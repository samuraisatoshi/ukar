package ragapp

import (
	"context"
	"testing"
	"time"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

type stubHybridStore struct {
	gotHybrid   vector.HybridQuery
	gotFiltered []string
	matches     []vector.HybridMatch
	filtMatches []vector.Match
}

func (s *stubHybridStore) Upsert(context.Context, ...vector.Embedding) error { return nil }
func (s *stubHybridStore) Search(context.Context, string, []float32, int) ([]vector.Match, error) {
	return nil, nil
}
func (s *stubHybridStore) SearchInWorkspace(context.Context, string, string, []float32, int) ([]vector.Match, error) {
	return nil, nil
}
func (s *stubHybridStore) LatestIndexedAt(context.Context, string, string, string) (time.Time, bool, error) {
	return time.Now(), true, nil
}
func (s *stubHybridStore) SearchHybrid(_ context.Context, q vector.HybridQuery) ([]vector.HybridMatch, error) {
	s.gotHybrid = q
	return s.matches, nil
}
func (s *stubHybridStore) SearchFiltered(_ context.Context, ws, ns, src string, _ []float32, _ int) ([]vector.Match, error) {
	s.gotFiltered = []string{ws, ns, src}
	return s.filtMatches, nil
}

type stubHybridEmbedder struct{}

func (stubHybridEmbedder) Dimensions() int                                  { return 2 }
func (stubHybridEmbedder) Embed(context.Context, string) ([]float32, error) { return []float32{1, 0}, nil }
func (stubHybridEmbedder) EmbedBatch(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i := range texts {
		out[i] = []float32{1, 0}
	}
	return out, nil
}

func TestSearchHybrid_TenantSafeAndSQLFiltered(t *testing.T) {
	store := &stubHybridStore{
		matches: []vector.HybridMatch{
			{ID: "e1", Score: 0.048, Metadata: map[string]string{"_text": "rule", "_docId": "d1", "_index": "0"}},
		},
		filtMatches: []vector.Match{
			{ID: "f1", Score: 0.91, Metadata: map[string]string{"_text": "line", "_docId": "d2", "_index": "0", "source": "a.go"}},
		},
	}
	svc := NewService(nil, stubHybridEmbedder{}, store)

	if _, err := svc.SearchHybrid(context.Background(), "", "code", "rule", nil, 5); err != vector.ErrEmptyWorkspace {
		t.Fatalf("empty workspace must fail closed, got %v", err)
	}
	if _, err := svc.SearchHybrid(context.Background(), "WS-1", "code", " ", nil, 5); err != domrag.ErrEmptyText {
		t.Fatalf("empty query must fail, got %v", err)
	}

	res, err := svc.SearchHybrid(context.Background(), "WS-1", "code", "BR-01", map[string]string{"capability": "CAP-A"}, 5)
	if err != nil || len(res) != 1 || res[0].Chunk.ID != "e1" {
		t.Fatalf("SearchHybrid unexpected: res=%+v err=%v", res, err)
	}
	if store.gotHybrid.WorkspaceID != "WS-1" || store.gotHybrid.MetadataFilter["capability"] != "CAP-A" {
		t.Fatalf("filters not forwarded to SQL: %+v", store.gotHybrid)
	}

	byFile, _, _, err := svc.SearchByFile(context.Background(), "WS-1", "a.go", "line", 3)
	if err != nil || len(byFile) != 1 || byFile[0].Chunk.ID != "f1" {
		t.Fatalf("SearchByFile unexpected: res=%+v err=%v", byFile, err)
	}
	if len(store.gotFiltered) != 3 || store.gotFiltered[0] != "WS-1" || store.gotFiltered[2] != "a.go" {
		t.Fatalf("expected SearchFiltered SQL call, got %+v", store.gotFiltered)
	}
}
