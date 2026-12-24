package docsummary

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

func newHandler(t *testing.T, exts ...ds.SectionExtractor) *SectionsHandler {
	t.Helper()
	h, err := NewSectionsHandler(exts...)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func mdExtractor(secs ...ds.Section) *fakeExtractor {
	return &fakeExtractor{kinds: []ds.SourceKind{ds.KindMarkdown}, sections: secs}
}

func TestNewSectionsHandlerRejectsBadWiring(t *testing.T) {
	if _, err := NewSectionsHandler(); !errors.Is(err, ds.ErrInvalid) {
		t.Errorf("no extractor must fail with ErrInvalid, got %v", err)
	}
	if _, err := NewSectionsHandler(mdExtractor(), nil); !errors.Is(err, ds.ErrInvalid) || !strings.Contains(err.Error(), "extractor 2") {
		t.Errorf("a nil extractor must fail and name its place, got %v", err)
	}
}

func TestSectionsHandlerType(t *testing.T) {
	if got := newHandler(t, mdExtractor()).Type(); got != ds.TypeSections || got.UsesModel() {
		t.Fatalf("the handler answers sections and needs no model, got %q", got)
	}
}

// The handler has no model by construction: no field of it can call a SummaryModel.
func TestSectionsHandlerHoldsNoModel(t *testing.T) {
	model := reflect.TypeOf((*ds.SummaryModel)(nil)).Elem()
	typ := reflect.TypeOf(SectionsHandler{})
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i).Type
		if f.Implements(model) || (f.Kind() == reflect.Slice && f.Elem().Implements(model)) {
			t.Errorf("field %s can hold a model", typ.Field(i).Name)
		}
	}
}

func TestSectionsHandlerReturnsRefsThatRefReadCanOpen(t *testing.T) {
	src := mdSource(t, 30)
	h := newHandler(t, mdExtractor(mustSection(t, "Intro", 1, 9), mustSection(t, "Limits", 10, 30)))
	sum, err := h.Handle(context.Background(), src, Request{Target: "docs/a.md", Type: ds.TypeSections})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(sum)
	want := `"sections":[{"title":"Intro","range":{"start":1,"end":9},"ref":"` + docRef + `#L1-9"},{"title":"Limits","range":{"start":10,"end":30},"ref":"` + docRef + `#L10-30"}]`
	if !strings.Contains(string(raw), want) {
		t.Fatalf("sections changed.\n got: %s\nwant part: %s", raw, want)
	}
	if sum.Meta().SourceHash != src.Hash() || sum.Omitted() != 0 {
		t.Fatalf("the answer carries the source hash and omits nothing, got %v and %d", sum.Meta().SourceHash, sum.Omitted())
	}
}

func TestSectionsHandlerPicksTheExtractorByKind(t *testing.T) {
	md := mdExtractor(mustSection(t, "Intro", 1, 3))
	go1 := &fakeExtractor{kinds: []ds.SourceKind{ds.KindGo}, sections: []ds.Section{mustSection(t, "Run", 2, 4)}}
	h := newHandler(t, md, go1)
	src := mustSource(t, "ref:file:a.go", "a.go", ds.KindGo, 10)
	sum, err := h.Handle(context.Background(), src, Request{})
	if err != nil || md.calls != 0 || go1.calls != 1 || sum.Sections()[0].Title() != "Run" {
		t.Fatalf("a Go source uses the Go extractor only: md %d, go %d, %v", md.calls, go1.calls, err)
	}
}

func TestSectionsHandlerFirstSupportingExtractorWins(t *testing.T) {
	first, second := mdExtractor(mustSection(t, "First", 1, 3)), mdExtractor(mustSection(t, "Second", 1, 3))
	h := newHandler(t, first, second)
	sum, err := h.Handle(context.Background(), mdSource(t, 5), Request{})
	if err != nil || first.calls != 1 || second.calls != 0 || sum.Sections()[0].Title() != "First" {
		t.Fatalf("the first extractor that supports the kind wins: %d, %d, %v", first.calls, second.calls, err)
	}
}

func TestSectionsHandlerUnknownKindIsAnErrorWithContext(t *testing.T) {
	ext := mdExtractor()
	src := mustSource(t, "ref:file:notes.txt", "notes.txt", ds.KindText, 5)
	_, err := newHandler(t, ext).Handle(context.Background(), src, Request{})
	if !errors.Is(err, ErrUnsupportedKind) || !strings.Contains(err.Error(), "notes.txt") || !strings.Contains(err.Error(), "text") {
		t.Fatalf("want ErrUnsupportedKind that names the source and the kind, got %v", err)
	}
	if ext.calls != 0 {
		t.Fatal("no extractor runs for an unsupported kind")
	}
}

func TestSectionsHandlerExtractorErrorKeepsCause(t *testing.T) {
	cause := errors.New("parse failed")
	ext := &fakeExtractor{kinds: []ds.SourceKind{ds.KindMarkdown}, err: cause}
	_, err := newHandler(t, ext).Handle(context.Background(), mdSource(t, 5), Request{})
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), docRef) {
		t.Fatalf("want the cause and the source ref, got %v", err)
	}
}

func TestSectionsHandlerRejectsARangeOutsideTheSource(t *testing.T) {
	h := newHandler(t, mdExtractor(mustSection(t, "Tail", 8, 40)))
	_, err := h.Handle(context.Background(), mdSource(t, 10), Request{})
	if !errors.Is(err, ds.ErrInvalid) || !strings.Contains(err.Error(), "Tail") || !strings.Contains(err.Error(), "40") {
		t.Fatalf("want ErrInvalid that names the section and the line, got %v", err)
	}
}

func TestSectionsHandlerCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ext := mdExtractor()
	_, err := newHandler(t, ext).Handle(ctx, mdSource(t, 5), Request{})
	if !errors.Is(err, context.Canceled) || ext.calls != 0 {
		t.Fatalf("a canceled context stops the work, got %v, calls %d", err, ext.calls)
	}
}

func TestSectionsHandlerNoSectionIsAnEmptyAnswer(t *testing.T) {
	sum, err := newHandler(t, mdExtractor()).Handle(context.Background(), mdSource(t, 5), Request{})
	raw, _ := json.Marshal(sum)
	if err != nil || !strings.Contains(string(raw), `"sections":[]`) || strings.Contains(string(raw), "omitted") {
		t.Fatalf("a document with no heading gives an empty list, got %s, %v", raw, err)
	}
}

func tokens(t *testing.T, sum ds.Summary) int {
	t.Helper()
	raw, err := json.Marshal(sum)
	if err != nil {
		t.Fatal(err)
	}
	return tokensOf(raw)
}

// 10 parents with 19 children each: 200 sections. The cap keeps the parents and drops the children first.
func TestSectionsHandlerCapHoldsOn200NestedSections(t *testing.T) {
	var secs []ds.Section
	for p := 0; p < 10; p++ {
		base := p*40 + 1
		secs = append(secs, mustSection(t, fmt.Sprintf("Part %02d", p), base, base+39))
		for c := 0; c < 19; c++ {
			secs = append(secs, mustSection(t, fmt.Sprintf("Part %02d item %02d", p, c), base+1+c*2, base+2+c*2))
		}
	}
	if len(secs) != 200 {
		t.Fatalf("fixture has %d sections", len(secs))
	}
	sum, err := newHandler(t, mdExtractor(secs...)).Handle(context.Background(), mdSource(t, 400), Request{})
	if err != nil {
		t.Fatal(err)
	}
	if got := tokens(t, sum); got > SectionsMaxTokens {
		t.Fatalf("the answer has %d tokens, the cap is %d", got, SectionsMaxTokens)
	}
	kept := sum.Sections()
	if sum.Omitted() == 0 || sum.Omitted()+len(kept) != 200 {
		t.Fatalf("the answer says what it left out: omitted %d, kept %d", sum.Omitted(), len(kept))
	}
	parents := 0
	for _, s := range kept {
		if !strings.Contains(s.Title(), "item") {
			parents++
		}
	}
	if parents != 10 {
		t.Fatalf("all 10 top-level sections stay, got %d", parents)
	}
}

// 200 sections on one level: the cap drops from the end, so the answer keeps the start of the document.
func TestSectionsHandlerCapDropsTheLastFlatSectionsFirst(t *testing.T) {
	var secs []ds.Section
	for i := 0; i < 200; i++ {
		secs = append(secs, mustSection(t, fmt.Sprintf("Section %03d", i), i+1, i+1))
	}
	sum, err := newHandler(t, mdExtractor(secs...)).Handle(context.Background(), mdSource(t, 200), Request{})
	if err != nil {
		t.Fatal(err)
	}
	kept := sum.Sections()
	if tokens(t, sum) > SectionsMaxTokens || len(kept) == 0 || len(kept) == 200 || sum.Omitted() != 200-len(kept) {
		t.Fatalf("the cap holds and counts: kept %d, omitted %d, tokens %d", len(kept), sum.Omitted(), tokens(t, sum))
	}
	for i, s := range kept {
		if want := fmt.Sprintf("Section %03d", i); s.Title() != want {
			t.Fatalf("kept section %d is %q, want %q: the start of the document stays", i, s.Title(), want)
		}
	}
}

func TestSectionsHandlerSmallAnswerIsNotCut(t *testing.T) {
	sum, err := newHandler(t, mdExtractor(mustSection(t, "A", 1, 2), mustSection(t, "B", 3, 4))).Handle(context.Background(), mdSource(t, 5), Request{})
	if err != nil || len(sum.Sections()) != 2 || sum.Omitted() != 0 {
		t.Fatalf("a small answer keeps every section: %d, omitted %d, %v", len(sum.Sections()), sum.Omitted(), err)
	}
}

// A source ref so long that the answer is over the cap with no section at all: an error, not a silent cut.
func TestSectionsHandlerErrorsWhenNoCutCanFit(t *testing.T) {
	ref := "ref:file:" + strings.Repeat("d/", 1000) + "a.md"
	src := mustSource(t, ref, "a.md", ds.KindMarkdown, 5)
	_, err := newHandler(t, mdExtractor(mustSection(t, "A", 1, 2))).Handle(context.Background(), src, Request{})
	if err == nil || !strings.Contains(err.Error(), "over 400 tokens") {
		t.Fatalf("want an error that names the cap, got %v", err)
	}
}
