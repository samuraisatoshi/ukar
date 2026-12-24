package memoryindex

import (
	"context"
	"errors"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

type fakeSource struct {
	entries []ds.Entry
	err     error
}

func (f fakeSource) Entries(context.Context) ([]ds.Entry, error) { return f.entries, f.err }

type fakeEmbedder struct {
	vec   func(text string) []float64
	errAt int // the call that fails, from 1; 0 means none
	calls int
}

func (f *fakeEmbedder) Embed(_ context.Context, texts []string) ([][]float64, error) {
	f.calls++
	if f.errAt == f.calls {
		return nil, errors.New("ollama down")
	}
	out := make([][]float64, len(texts))
	for i, t := range texts {
		out[i] = f.vec(t)
	}
	return out, nil
}

func entry(t *testing.T, name, desc, opening string) ds.Entry {
	t.Helper()
	e, err := ds.NewEntry(name+".md", name, desc, ds.KindFeedback, opening)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// wordVec puts each word of a text on its own axis, so two texts with the same words are close.
func wordVec(text string) []float64 {
	v := make([]float64, 64)
	for _, w := range strings.Fields(strings.ToLower(text)) {
		var h uint32 = 2166136261
		for _, c := range w {
			h = (h ^ uint32(c)) * 16777619
		}
		v[h%64]++
	}
	return v
}

func fiveEntries(t *testing.T) []ds.Entry {
	t.Helper()
	return []ds.Entry{
		entry(t, "feedback-alpha", "alpha topic about trains", "trains run on rails and carry freight"),
		entry(t, "feedback-bravo", "bravo topic about boats", "boats float on water and carry people"),
		entry(t, "feedback-charlie", "charlie topic about planes", "planes fly in the air and carry cargo"),
		entry(t, "feedback-delta", "delta topic about cars", "cars drive on roads and carry drivers"),
		entry(t, "feedback-echo", "echo topic about bikes", "bikes roll on paths and carry riders"),
	}
}

func newRebuilder(t *testing.T, src ds.EntrySource, b ds.Budget) *Rebuilder {
	t.Helper()
	r, err := NewRebuilder(src, ds.DefaultOptions(), b)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestNewRebuilderRefusesANilSource(t *testing.T) {
	if _, err := NewRebuilder(nil, ds.DefaultOptions(), ds.Budget{}); !errors.Is(err, ds.ErrInvalid) {
		t.Fatalf("error = %v, want ErrInvalid", err)
	}
}

func TestPlanRendersAndMeasuresTheIndex(t *testing.T) {
	r := newRebuilder(t, fakeSource{entries: fiveEntries(t)}, ds.DefaultBudget())
	p, err := r.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if p.Text != ds.Render(fiveEntries(t), ds.DefaultOptions()) || len(p.Entries) != 5 || p.Lines != strings.Count(p.Text, "\n") || p.Tokens != ds.Tokens(p.Text) || p.Chars == 0 || !p.WithinBudget() {
		t.Fatalf("plan = %+v", p)
	}
}

func TestPlanReportsTheBudgetItBreaks(t *testing.T) {
	r := newRebuilder(t, fakeSource{entries: fiveEntries(t)}, ds.Budget{MaxTokens: 5})
	p, err := r.Plan(context.Background())
	if err != nil || p.WithinBudget() || len(p.Overruns) != 1 || p.Overruns[0].What != "tokens" {
		t.Fatalf("plan overruns = %v, error = %v: want one on the tokens", p.Overruns, err)
	}
}

func TestPlanSourceErrorIsAnErrorWithContext(t *testing.T) {
	cause := errors.New("disk gone")
	_, err := newRebuilder(t, fakeSource{err: cause}, ds.Budget{}).Plan(context.Background())
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "read the topic files") {
		t.Fatalf("error = %v, want the cause wrapped with context", err)
	}
}

func TestPlanNoTopicFileIsAnError(t *testing.T) {
	if _, err := newRebuilder(t, fakeSource{}, ds.Budget{}).Plan(context.Background()); err == nil || !strings.Contains(err.Error(), "no topic file") {
		t.Fatalf("error = %v, want an error that says no topic file", err)
	}
}

func plan(t *testing.T) (*Rebuilder, Plan) {
	t.Helper()
	r := newRebuilder(t, fakeSource{entries: fiveEntries(t)}, ds.DefaultBudget())
	p, err := r.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return r, p
}

func keywordVec(s string) []float64 {
	for _, k := range []string{"trains", "boats", "planes", "cars", "bikes"} {
		if strings.Contains(s, k) {
			return wordVec(k)
		}
	}
	return wordVec(s)
}

func TestVerifyFindsEveryEntryWhenTheLinesSayWhatTheBodiesSay(t *testing.T) {
	r, p := plan(t)
	emb := &fakeEmbedder{vec: keywordVec}
	rt, err := r.Verify(context.Background(), p, emb)
	if err != nil || rt.Top3 != 1 || rt.Checked != 5 || rt.Skipped != 0 {
		t.Fatalf("retrieval = %+v, error = %v, want 1, 5 checked and 0 skipped", rt, err)
	}
	if emb.calls != 2 {
		t.Fatalf("embed calls = %d, want 2 (the lines, then the openings)", emb.calls)
	}
}

func TestVerifyAFullTieIsAHitForEachEntry(t *testing.T) {
	r, p := plan(t)
	rt, err := r.Verify(context.Background(), p, &fakeEmbedder{vec: func(string) []float64 { return []float64{1, 0} }})
	if err != nil || rt.Checked != 5 || rt.Top3 != 1 {
		t.Fatalf("retrieval = %+v, error = %v: a full tie is a hit for each entry", rt, err)
	}
}

func TestVerifyCountsAMissWhenTheOwnLineIsFarFromItsMemory(t *testing.T) {
	entries := []ds.Entry{}
	for _, n := range []string{"a", "b", "c", "d", "e", "f"} {
		entries = append(entries, entry(t, "feedback-"+n, n+" description", "opening of "+n))
	}
	r := newRebuilder(t, fakeSource{entries: entries}, ds.Budget{})
	p, _ := r.Plan(context.Background())
	// The opening of the entry f points to the line of a. The lines a, b, c, d and e score higher than the line of f.
	emb := &fakeEmbedder{vec: func(s string) []float64 {
		switch {
		case strings.Contains(s, "opening of f"):
			return []float64{1, 0}
		case strings.Contains(s, "feedback-f.md"):
			return []float64{0, 1}
		case strings.Contains(s, "opening of"):
			return []float64{0, 1}
		}
		return []float64{1, 0}
	}}
	rt, err := r.Verify(context.Background(), p, emb)
	if err != nil || rt.Top3 >= 1 || rt.Checked != 6 {
		t.Fatalf("retrieval = %+v, error = %v, want a rate under 1", rt, err)
	}
}

func TestVerifySkipsAnEntryWithNoOpening(t *testing.T) {
	entries := append(fiveEntries(t), entry(t, "feedback-foxtrot", "foxtrot topic about ships", ""))
	r := newRebuilder(t, fakeSource{entries: entries}, ds.Budget{})
	p, _ := r.Plan(context.Background())
	rt, err := r.Verify(context.Background(), p, &fakeEmbedder{vec: wordVec})
	if err != nil || rt.Checked != 5 || rt.Skipped != 1 {
		t.Fatalf("retrieval = %+v, error = %v, want 5 checked and 1 skipped", rt, err)
	}
}

func TestVerifyNeedsAnEmbedderAndAnOpening(t *testing.T) {
	r, p := plan(t)
	if _, err := r.Verify(context.Background(), p, nil); !errors.Is(err, ds.ErrInvalid) {
		t.Fatalf("no embedder: error = %v, want ErrInvalid", err)
	}
	none := Plan{Entries: []ds.Entry{entry(t, "feedback-x", "x", "")}}
	if _, err := r.Verify(context.Background(), none, &fakeEmbedder{vec: wordVec}); err == nil || !strings.Contains(err.Error(), "no entry has an opening") {
		t.Fatalf("no opening: error = %v", err)
	}
}

func TestVerifyEmbedErrorsWrapTheModelFailureAndTheCause(t *testing.T) {
	r, p := plan(t)
	for call, want := range map[int]string{1: "embed the index lines", 2: "embed the openings"} {
		_, err := r.Verify(context.Background(), p, &fakeEmbedder{vec: wordVec, errAt: call})
		if !errors.Is(err, ds.ErrModelFailed) || err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "ollama down") {
			t.Errorf("call %d: error = %v, want ErrModelFailed, %q and the cause", call, err, want)
		}
	}
}

type embedderFunc func(context.Context, []string) ([][]float64, error)

func (f embedderFunc) Embed(ctx context.Context, texts []string) ([][]float64, error) {
	return f(ctx, texts)
}

func TestVerifyMismatchedVectorsAreAModelFailure(t *testing.T) {
	r, p := plan(t)
	short := &fakeEmbedder{vec: wordVec}
	call := 0
	bad := embedderFunc(func(ctx context.Context, texts []string) ([][]float64, error) {
		out, _ := short.Embed(ctx, texts)
		call++
		if call == 2 { // the second call is the one for the openings: one vector is missing
			return out[:len(out)-1], nil
		}
		return out, nil
	})
	if _, err := r.Verify(context.Background(), p, bad); !errors.Is(err, ds.ErrModelFailed) || !errors.Is(err, ds.ErrInvalid) {
		t.Fatalf("error = %v, want ErrModelFailed and ErrInvalid when the embedder gives too few vectors", err)
	}
}
