package docsummary

import (
	"context"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// cacheFake is a SummaryCache over a map. It counts the calls and can fail on demand.
type cacheFake struct {
	store  map[string]ds.Summary
	getErr error
	putErr error
	gets   int
	puts   int
}

func cacheMakeFake() *cacheFake { return &cacheFake{store: map[string]ds.Summary{}} }

func (f *cacheFake) Get(_ context.Context, key ds.CacheKey) (ds.Summary, bool, error) {
	f.gets++
	if f.getErr != nil {
		return ds.Summary{}, false, f.getErr
	}
	s, ok := f.store[key.String()]
	return s, ok, nil
}

func (f *cacheFake) Put(_ context.Context, key ds.CacheKey, s ds.Summary) error {
	f.puts++
	if f.putErr != nil {
		return f.putErr
	}
	f.store[key.String()] = s
	return nil
}

// cacheIdent is a model identity that a test can change between two calls.
type cacheIdent struct{ model, prompt string }

func (i *cacheIdent) fn(Request) (string, string) { return i.model, i.prompt }

// cacheSource builds a source with the given text. The ref is the same for every text.
func cacheSource(t *testing.T, text string) ds.Source {
	t.Helper()
	src, err := ds.NewSource("ref:file:docs/a.md", "docs/a.md", ds.KindMarkdown, text)
	if err != nil {
		t.Fatal(err)
	}
	return src
}

// cacheRequest is an overview request with a need and a language.
func cacheRequest() Request {
	return Request{Target: "docs/a.md", Type: ds.TypeOverview, Need: "cache rules", Lang: "en"}
}

// cacheStack is a caching handler over a fake inner handler and a fake cache.
type cacheStack struct {
	inner *fakeHandler
	cache *cacheFake
	ident *cacheIdent
	hand  *CachingHandler
}

func cacheMakeStack(t *testing.T, src ds.Source) *cacheStack {
	t.Helper()
	inner := &fakeHandler{typ: ds.TypeOverview, sum: overviewSummary(t, src)}
	st := &cacheStack{inner: inner, cache: cacheMakeFake(), ident: &cacheIdent{model: "m", prompt: "v1"}}
	h, err := NewCachingHandler(inner, st.cache, st.ident.fn)
	if err != nil {
		t.Fatal(err)
	}
	st.hand = h
	return st
}
