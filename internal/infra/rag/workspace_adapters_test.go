package rag_test

import (
	"context"
	"errors"
	"math"
	"reflect"
	"sort"
	"testing"
	"time"

	tipdom "github.com/samuraisatoshi/ukar/internal/domain/tip"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
	"github.com/samuraisatoshi/ukar/internal/infra/rag"
)

const testWS = "ws"

// scriptedEmbedder maps known texts to vectors; any other text embeds as the query vector.
type scriptedEmbedder struct{ known map[string][]float32 }

var queryVec = []float32{1, 0}

func (e scriptedEmbedder) Embed(_ context.Context, text string) ([]float32, error) {
	if v, ok := e.known[text]; ok {
		return v, nil
	}
	return queryVec, nil
}

func (e scriptedEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, 0, len(texts))
	for _, t := range texts {
		v, _ := e.Embed(ctx, t)
		out = append(out, v)
	}
	return out, nil
}

func (e scriptedEmbedder) Dimensions() int { return len(queryVec) }

// memVectorStore mimics the SQL: Search filters on workspace only, SearchInWorkspace on workspace and namespace.
type memVectorStore struct {
	rows      []vector.Embedding
	searchErr error
}

func (s *memVectorStore) Upsert(_ context.Context, items ...vector.Embedding) error {
	for _, it := range items {
		replaced := false
		for i := range s.rows {
			if s.rows[i].ID == it.ID {
				s.rows[i], replaced = it, true
			}
		}
		if !replaced {
			s.rows = append(s.rows, it)
		}
	}
	return nil
}

func (s *memVectorStore) Search(_ context.Context, ws string, q []float32, k int) ([]vector.Match, error) {
	return s.rank(ws, nil, q, k)
}

func (s *memVectorStore) SearchInWorkspace(_ context.Context, ws, ns string, q []float32, k int) ([]vector.Match, error) {
	return s.rank(ws, &ns, q, k)
}

func (s *memVectorStore) LatestIndexedAt(context.Context, string, string, string) (time.Time, bool, error) {
	return time.Time{}, false, nil
}

func (s *memVectorStore) rank(ws string, ns *string, q []float32, k int) ([]vector.Match, error) {
	if s.searchErr != nil {
		return nil, s.searchErr
	}
	var out []vector.Match
	for _, r := range s.rows {
		if r.WorkspaceID != ws || (ns != nil && r.Namespace != *ns) {
			continue
		}
		out = append(out, vector.Match{ID: r.ID, Score: cosine(q, r.Vector), Metadata: r.Metadata})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > k {
		out = out[:k]
	}
	return out, nil
}

func cosine(a, b []float32) float32 {
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i] * b[i])
		na += float64(a[i] * a[i])
		nb += float64(b[i] * b[i])
	}
	return float32(dot / (math.Sqrt(na) * math.Sqrt(nb)))
}

// doc is an embedding written by the KB or tip adapters (carries its doc id).
func doc(id, ws, ns string, vec []float32) vector.Embedding {
	return vector.Embedding{ID: id, WorkspaceID: ws, Namespace: ns, Vector: vec, Metadata: map[string]string{"_docId": id}}
}

// crowd is the rest of a busy workspace: code and document embeddings closer to the query than any entry.
func crowd() []vector.Embedding {
	var rows []vector.Embedding
	for _, id := range []string{"code-1", "code-2", "code-3", "code-4", "code-5"} {
		rows = append(rows, vector.Embedding{ID: id, WorkspaceID: testWS, Namespace: "code", Vector: []float32{1, 0}})
	}
	for _, id := range []string{"vault-1", "vault-2"} {
		rows = append(rows, vector.Embedding{ID: id, WorkspaceID: testWS, Namespace: "vault", Vector: []float32{0.95, 0.31}})
	}
	return rows
}

// farVec is farther from the query than everything in crowd().
var farVec = []float32{0.6, 0.8}

func newKB(rows ...vector.Embedding) *rag.WorkspaceKBRAGAdapter {
	return rag.NewWorkspaceKBRAGAdapter(scriptedEmbedder{}, &memVectorStore{rows: rows})
}

func mustEqual(t *testing.T, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestKBSearch_FindsEntriesCrowdedOutByOtherNamespaces(t *testing.T) {
	rows := append(crowd(), doc("kb-1:problem", testWS, "kb", farVec), doc("kb-1:solution", testWS, "kb", []float32{0.5, 0.87}))
	got, err := newKB(rows...).Search(context.Background(), testWS, "q", 3)
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, got, []string{"kb-1"})
}

func TestKBSearch_FindsEntriesIndexedBeforeNamespaces(t *testing.T) {
	rows := append(crowd(), doc("kb-old:problem", testWS, "", farVec))
	got, err := newKB(rows...).Search(context.Background(), testWS, "q", 3)
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, got, []string{"kb-old"})
}

func TestKBSearch_NeverReturnsOtherNamespaces(t *testing.T) {
	intruder := doc("intruder:problem", testWS, "code", []float32{1, 0})
	rows := append([]vector.Embedding{intruder}, crowd()...)
	rows = append(rows, doc("kb-2:problem", testWS, "kb", farVec))
	got, err := newKB(rows...).Search(context.Background(), testWS, "q", 5)
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, got, []string{"kb-2"})
}

func TestKBSearch_WorkspaceHoldingOnlyEntriesIsUnchanged(t *testing.T) {
	kb := newKB(
		doc("kb-a:problem", testWS, "kb", []float32{1, 0}),
		doc("kb-a:solution", testWS, "kb", []float32{0.9, 0.436}),
		doc("kb-b:problem", testWS, "kb", farVec),
	)
	got, err := kb.Search(context.Background(), testWS, "q", 3)
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, got, []string{"kb-a", "kb-b"})
}

func TestKBSearch_StaysInsideTheWorkspace(t *testing.T) {
	kb := newKB(doc("kb-theirs:problem", "other", "kb", []float32{1, 0}), doc("kb-mine:problem", testWS, "kb", farVec))
	got, err := kb.Search(context.Background(), testWS, "q", 3)
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, got, []string{"kb-mine"})
}

func TestKBSearch_ReturnsTheStoreError(t *testing.T) {
	boom := errors.New("boom")
	kb := rag.NewWorkspaceKBRAGAdapter(scriptedEmbedder{}, &memVectorStore{searchErr: boom})
	if _, err := kb.Search(context.Background(), testWS, "q", 3); !errors.Is(err, boom) {
		t.Fatalf("want the store error, got %v", err)
	}
}

func TestKBIndexThenSearch_UseTheSameNamespace(t *testing.T) {
	store := &memVectorStore{rows: crowd()}
	kb := rag.NewWorkspaceKBRAGAdapter(scriptedEmbedder{known: map[string][]float32{"the entry text": farVec}}, store)
	if err := kb.Index(context.Background(), "kb-9:problem", testWS, "the entry text"); err != nil {
		t.Fatal(err)
	}
	got, err := kb.Search(context.Background(), testWS, "the query", 3)
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, got, []string{"kb-9"})
}

// fakeTipRepo serves a fixed tip list; the other repository methods are not used by Search.
type fakeTipRepo struct {
	tipdom.TipRepository
	tips []tipdom.Tip
}

func (r *fakeTipRepo) List(context.Context, string, tipdom.Category) ([]tipdom.Tip, error) {
	return r.tips, nil
}

func newTips(rows ...vector.Embedding) *rag.WorkspaceTipRAGAdapter {
	repo := &fakeTipRepo{tips: []tipdom.Tip{{ID: "t-1"}, {ID: "t-2"}}}
	return rag.NewWorkspaceTipRAGAdapter(scriptedEmbedder{}, &memVectorStore{rows: rows}, repo)
}

func tipIDs(tips []tipdom.Tip) []string {
	ids := make([]string, 0, len(tips))
	for _, t := range tips {
		ids = append(ids, t.ID)
	}
	return ids
}

func TestTipSearch_FindsTipsCrowdedOutByOtherNamespaces(t *testing.T) {
	rows := append(crowd(), doc("t-1", testWS, "tip", farVec))
	got, err := newTips(rows...).Search(context.Background(), testWS, "q", 3)
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, tipIDs(got), []string{"t-1"})
}

func TestTipSearch_FindsTipsIndexedBeforeNamespaces(t *testing.T) {
	rows := append(crowd(), doc("t-1", testWS, "", farVec))
	got, err := newTips(rows...).Search(context.Background(), testWS, "q", 3)
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, tipIDs(got), []string{"t-1"})
}

func TestTipSearch_NeverReturnsOtherNamespaces(t *testing.T) {
	intruder := doc("t-2", testWS, "code", []float32{1, 0})
	rows := append([]vector.Embedding{intruder}, crowd()...)
	rows = append(rows, doc("t-1", testWS, "tip", farVec))
	got, err := newTips(rows...).Search(context.Background(), testWS, "q", 5)
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, tipIDs(got), []string{"t-1"})
}

func TestTipSearch_ReturnsTheStoreError(t *testing.T) {
	boom := errors.New("boom")
	tips := rag.NewWorkspaceTipRAGAdapter(scriptedEmbedder{}, &memVectorStore{searchErr: boom}, &fakeTipRepo{})
	if _, err := tips.Search(context.Background(), testWS, "q", 3); !errors.Is(err, boom) {
		t.Fatalf("want the store error, got %v", err)
	}
}
