package docsummary

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

const docRef = "ref:file:docs/a.md"

func mdSource(t *testing.T, lines int) ds.Source {
	return mustSource(t, docRef, "docs/a.md", ds.KindMarkdown, lines)
}

func TestRequestValidate(t *testing.T) {
	cases := []struct {
		name string
		req  Request
		want string
	}{
		{"sections ok", Request{Target: "a.md", Type: ds.TypeSections}, ""},
		{"overview needs no need", Request{Target: "a.md", Type: ds.TypeOverview, Lang: "en", ModelRole: "summary"}, ""},
		{"fit with a need", Request{Target: "a.md", Type: ds.TypeFit, Need: "find the cache rules"}, ""},
		{"empty target", Request{Target: "  ", Type: ds.TypeSections}, "target"},
		{"bad type", Request{Target: "a.md", Type: "topics"}, "type"},
		{"fit without a need", Request{Target: "a.md", Type: ds.TypeFit}, "need"},
	}
	for _, c := range cases {
		err := c.req.Validate()
		if c.want == "" {
			if err != nil {
				t.Errorf("%s: unexpected error %v", c.name, err)
			}
			continue
		}
		if !errors.Is(err, ds.ErrInvalid) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want an ErrInvalid that names %q, got %v", c.name, c.want, err)
		}
	}
}

func TestNewServiceRejectsBadWiring(t *testing.T) {
	reader := &fakeReader{}
	sections := &fakeHandler{typ: ds.TypeSections}
	cases := []struct {
		name     string
		reader   ds.SourceReader
		handlers []Handler
		want     string
	}{
		{"nil reader", nil, []Handler{sections}, "reader"},
		{"no handler", reader, nil, "no handler"},
		{"nil handler", reader, []Handler{nil}, "handler 1"},
		{"two handlers for one type", reader, []Handler{sections, &fakeHandler{typ: ds.TypeSections}}, "two handlers"},
	}
	for _, c := range cases {
		_, err := NewService(c.reader, c.handlers...)
		if !errors.Is(err, ds.ErrInvalid) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want an ErrInvalid that names %q, got %v", c.name, c.want, err)
		}
	}
}

func TestServiceDispatchesByType(t *testing.T) {
	src := mdSource(t, 10)
	reader := &fakeReader{sources: map[string]ds.Source{"docs/a.md": src}}
	sections := &fakeHandler{typ: ds.TypeSections, sum: sectionsSummary(t, src)}
	overview := &fakeHandler{typ: ds.TypeOverview, sum: overviewSummary(t, src)}
	svc, err := NewService(reader, sections, overview)
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.Summarize(context.Background(), Request{Target: "docs/a.md", Type: ds.TypeOverview, Lang: "en"})
	if err != nil || got.Type() != ds.TypeOverview {
		t.Fatalf("want an overview, got %v, %v", got.Type(), err)
	}
	if len(overview.got) != 1 || len(sections.got) != 0 {
		t.Fatalf("only the overview handler runs: overview %d, sections %d", len(overview.got), len(sections.got))
	}
	if overview.got[0].Ref() != docRef || overview.reqs[0].Lang != "en" {
		t.Fatalf("the handler gets the source and the request, got %s and %+v", overview.got[0].Ref(), overview.reqs[0])
	}
	if _, err := svc.Summarize(context.Background(), Request{Target: "docs/a.md", Type: ds.TypeSections}); err != nil || len(sections.got) != 1 {
		t.Fatalf("the sections handler runs once, got %d, %v", len(sections.got), err)
	}
}

func TestServiceUnknownTypeFailsBeforeTheRead(t *testing.T) {
	reader := &fakeReader{}
	svc, _ := NewService(reader, &fakeHandler{typ: ds.TypeSections})
	_, err := svc.Summarize(context.Background(), Request{Target: "docs/a.md", Type: ds.TypeOverview})
	if !errors.Is(err, ErrUnsupportedType) || !strings.Contains(err.Error(), "overview") {
		t.Fatalf("want ErrUnsupportedType that names the type, got %v", err)
	}
	if len(reader.calls) != 0 {
		t.Fatalf("the source is not read for an unknown type, got %v", reader.calls)
	}
}

func TestServiceInvalidRequestFailsBeforeTheRead(t *testing.T) {
	reader := &fakeReader{}
	svc, _ := NewService(reader, &fakeHandler{typ: ds.TypeFit})
	_, err := svc.Summarize(context.Background(), Request{Target: "docs/a.md", Type: ds.TypeFit})
	if !errors.Is(err, ds.ErrInvalid) || len(reader.calls) != 0 {
		t.Fatalf("a fit with no need is invalid and reads nothing, got %v, reads %v", err, reader.calls)
	}
}

func TestServiceReaderErrorKeepsCauseAndTarget(t *testing.T) {
	svc, _ := NewService(&fakeReader{}, &fakeHandler{typ: ds.TypeSections})
	_, err := svc.Summarize(context.Background(), Request{Target: "docs/missing.md", Type: ds.TypeSections})
	if !errors.Is(err, ds.ErrSourceNotFound) || !strings.Contains(err.Error(), "docs/missing.md") {
		t.Fatalf("want ErrSourceNotFound that names the target, got %v", err)
	}
}

func TestServiceHandlerErrorKeepsCauseAndSource(t *testing.T) {
	cause := errors.New("boom")
	src := mdSource(t, 5)
	reader := &fakeReader{sources: map[string]ds.Source{"docs/a.md": src}}
	svc, _ := NewService(reader, &fakeHandler{typ: ds.TypeSections, err: cause})
	_, err := svc.Summarize(context.Background(), Request{Target: "docs/a.md", Type: ds.TypeSections})
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), docRef) || !strings.Contains(err.Error(), "sections") {
		t.Fatalf("want the cause with the type and the source ref, got %v", err)
	}
}

// The whole path of the sections type with fakes: reader, extractor and handler. No model exists in it.
func TestServiceSectionsEndToEnd(t *testing.T) {
	src := mdSource(t, 30)
	reader := &fakeReader{sources: map[string]ds.Source{"docs/a.md": src}}
	ext := &fakeExtractor{kinds: []ds.SourceKind{ds.KindMarkdown}, sections: []ds.Section{mustSection(t, "Intro", 1, 9), mustSection(t, "Limits", 10, 30)}}
	h, err := NewSectionsHandler(ext)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(reader, h)
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.Summarize(context.Background(), Request{Target: "docs/a.md", Type: ds.TypeSections})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(got)
	for _, want := range []string{`"type":"sections"`, docRef + `#L1-9`, docRef + `#L10-30`, `"notice"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("answer lacks %s: %s", want, raw)
		}
	}
	if strings.Contains(string(raw), `"model"`) {
		t.Errorf("a sections answer carries no model: %s", raw)
	}
}
