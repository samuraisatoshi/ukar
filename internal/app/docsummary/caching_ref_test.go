package docsummary

import (
	"context"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// cacheRefHandler answers with a summary of the source that it receives, so each answer holds its own ref.
type cacheRefHandler struct {
	t     *testing.T
	calls int
}

func (h *cacheRefHandler) Type() ds.SummaryType { return ds.TypeOverview }

func (h *cacheRefHandler) Handle(_ context.Context, src ds.Source, _ Request) (ds.Summary, error) {
	h.calls++
	return overviewSummary(h.t, src), nil
}

// Two files with the same text have the same key. An answer must never point at the other file.
func TestCachingHandlerSameTextUnderAnotherRefIsAMiss(t *testing.T) {
	a := cacheSource(t, "one text\n")
	b, err := ds.NewSource("ref:file:docs/b.md", "docs/b.md", ds.KindMarkdown, "one text\n")
	if err != nil {
		t.Fatal(err)
	}
	inner := &cacheRefHandler{t: t}
	ident := &cacheIdent{model: "m", prompt: "v1"}
	h, err := NewCachingHandler(inner, cacheMakeFake(), ident.fn)
	if err != nil {
		t.Fatal(err)
	}
	for i, step := range []struct {
		src       ds.Source
		wantCalls int
	}{{a, 1}, {b, 2}, {b, 2}, {a, 3}} {
		got, err := h.Handle(context.Background(), step.src, cacheRequest())
		if err != nil {
			t.Fatal(err)
		}
		if got.Meta().SourceRef != step.src.Ref() || inner.calls != step.wantCalls {
			t.Fatalf("step %d: answer ref %q, inner calls %d; want ref %q, calls %d", i, got.Meta().SourceRef, inner.calls, step.src.Ref(), step.wantCalls)
		}
	}
}
