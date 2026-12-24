package domainmap

// Rules under test: 12-Scope-Docs/CD-DOMAINMAP-RAG-SEARCH-WORKSPACE-FILTER.md (Decisions 4 and 5).

import (
	"context"
	"errors"
	"reflect"
	"testing"

	domainmap "github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

type fakeEmbedder struct {
	vec    []float32
	err    error
	gotTxt string
}

func (f *fakeEmbedder) Embed(_ context.Context, text string) ([]float32, error) {
	f.gotTxt = text
	return f.vec, f.err
}

type fakeCorpus struct {
	hits   []domainmap.CorpusHit
	err    error
	calls  int
	gotWS  string
	gotVec []float32
	gotK   int
}

func (f *fakeCorpus) SearchCorpus(_ context.Context, ws string, vec []float32, k int) ([]domainmap.CorpusHit, error) {
	f.calls++
	f.gotWS, f.gotVec, f.gotK = ws, vec, k
	return f.hits, f.err
}

func TestQueryByWorkspace_EmbedsTheQueryAndMapsTheHitsOfTheAskingWorkspace(t *testing.T) {
	emb := &fakeEmbedder{vec: []float32{0.1, 0.2}}
	corpus := &fakeCorpus{hits: []domainmap.CorpusHit{
		{EntityID: "pkg.A", Content: "text a", Score: 0.9},
		{EntityID: "pkg.B", Content: "text b", Score: 0.5},
	}}

	got, err := NewRAGSearchAdapter(emb, corpus).QueryByWorkspace(context.Background(), "where is A", "ws-1", 7)
	if err != nil {
		t.Fatalf("QueryByWorkspace: %v", err)
	}

	if emb.gotTxt != "where is A" || !reflect.DeepEqual(corpus.gotVec, emb.vec) {
		t.Errorf("the corpus must be searched with the embedding of the query text, got text %q vec %v", emb.gotTxt, corpus.gotVec)
	}
	if corpus.gotWS != "ws-1" || corpus.gotK != 7 {
		t.Errorf("corpus got workspace %q k %d, want ws-1 and 7: no overfetch, no change of the workspace", corpus.gotWS, corpus.gotK)
	}
	want := []domainmap.DomainMapSearchResult{
		{EntityID: "pkg.A", WorkspaceID: "ws-1", Content: "text a", Score: 0.9},
		{EntityID: "pkg.B", WorkspaceID: "ws-1", Content: "text b", Score: 0.5},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("results = %+v, want %+v (shape: entity_id, workspace_id, content, score)", got, want)
	}
}

func TestQueryByWorkspace_NoHitsIsAnEmptyAnswerNotAnError(t *testing.T) {
	got, err := NewRAGSearchAdapter(&fakeEmbedder{vec: []float32{1}}, &fakeCorpus{}).QueryByWorkspace(context.Background(), "q", "ws", 5)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("got %v, %v; want an empty non-nil slice and no error", got, err)
	}
}

func TestQueryByWorkspace_AnEmptyWorkspaceIsRejectedBeforeAnyWork(t *testing.T) {
	emb, corpus := &fakeEmbedder{vec: []float32{1}}, &fakeCorpus{}
	for _, ws := range []string{"", "  "} {
		if _, err := NewRAGSearchAdapter(emb, corpus).QueryByWorkspace(context.Background(), "q", ws, 5); err == nil {
			t.Fatalf("workspace %q must be rejected, never read as 'every workspace'", ws)
		}
	}
	if emb.gotTxt != "" || corpus.calls != 0 {
		t.Fatal("nothing may be embedded or searched for a rejected request")
	}
}

func TestQueryByWorkspace_FailuresPropagateWithTheirCause(t *testing.T) {
	boom := errors.New("boom")

	corpus := &fakeCorpus{}
	if _, err := NewRAGSearchAdapter(&fakeEmbedder{err: boom}, corpus).QueryByWorkspace(context.Background(), "q", "ws", 5); !errors.Is(err, boom) {
		t.Fatalf("embedder error not propagated: %v", err)
	}
	if corpus.calls != 0 {
		t.Fatal("the corpus must not be searched when the query could not be embedded")
	}

	if _, err := NewRAGSearchAdapter(&fakeEmbedder{vec: []float32{1}}, &fakeCorpus{err: boom}).QueryByWorkspace(context.Background(), "q", "ws", 5); !errors.Is(err, boom) {
		t.Fatalf("corpus error not propagated: %v", err)
	}
}
