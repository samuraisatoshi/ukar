package docsummary

import (
	"context"
	"fmt"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// fakeReader is a SourceReader over a map. It records each target that it reads.
type fakeReader struct {
	sources map[string]ds.Source
	err     error
	calls   []string
}

func (f *fakeReader) Read(_ context.Context, target string) (ds.Source, error) {
	f.calls = append(f.calls, target)
	if f.err != nil {
		return ds.Source{}, f.err
	}
	src, ok := f.sources[target]
	if !ok {
		return ds.Source{}, fmt.Errorf("%w: %s", ds.ErrSourceNotFound, target)
	}
	return src, nil
}

// fakeExtractor supports the listed kinds and returns the listed sections.
type fakeExtractor struct {
	kinds    []ds.SourceKind
	sections []ds.Section
	err      error
	calls    int
}

func (f *fakeExtractor) Supports(k ds.SourceKind) bool {
	for _, have := range f.kinds {
		if have == k {
			return true
		}
	}
	return false
}

func (f *fakeExtractor) Extract(string) ([]ds.Section, error) {
	f.calls++
	return f.sections, f.err
}

// fakeHandler answers a fixed type and records the sources that it receives.
type fakeHandler struct {
	typ  ds.SummaryType
	sum  ds.Summary
	err  error
	got  []ds.Source
	reqs []Request
}

func (f *fakeHandler) Type() ds.SummaryType { return f.typ }

func (f *fakeHandler) Handle(_ context.Context, src ds.Source, req Request) (ds.Summary, error) {
	f.got = append(f.got, src)
	f.reqs = append(f.reqs, req)
	return f.sum, f.err
}

// mustSource builds a source of n numbered lines.
func mustSource(t *testing.T, ref, path string, kind ds.SourceKind, n int) ds.Source {
	t.Helper()
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	src, err := ds.NewSource(ref, path, kind, b.String())
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func mustSection(t *testing.T, title string, start, end int) ds.Section {
	t.Helper()
	r, err := ds.NewRange(start, end)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ds.NewSection(title, r)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// sectionsSummary is a valid sections answer for a fake handler.
func sectionsSummary(t *testing.T, src ds.Source) ds.Summary {
	t.Helper()
	s, err := ds.NewSections(ds.Meta{SourceRef: src.Ref(), SourceHash: src.Hash()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// overviewSummary is a valid overview answer for a fake handler.
func overviewSummary(t *testing.T, src ds.Source) ds.Summary {
	t.Helper()
	meta := ds.Meta{SourceRef: src.Ref(), SourceHash: src.Hash(), Model: "m", PromptVersion: "v1"}
	s, err := ds.NewOverview(meta, []string{"a", "b", "c"}, "w", ds.Style{OK: true}, ds.Grounding{OK: true})
	if err != nil {
		t.Fatal(err)
	}
	return s
}
