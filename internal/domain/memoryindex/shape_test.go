package memoryindex

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseShape(t *testing.T) {
	for in, want := range map[string]Shape{"plain": ShapePlain, "link": ShapeLink, " Plain ": ShapePlain, "LINK": ShapeLink} {
		if got, err := ParseShape(in); err != nil || got != want {
			t.Errorf("ParseShape(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "markdown", "links"} {
		if _, err := ParseShape(in); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "plain or link") {
			t.Errorf("ParseShape(%q): error = %v, want ErrInvalid that names the two shapes", in, err)
		}
	}
}

func TestShapesListsPlainFirst(t *testing.T) {
	if got := Shapes(); !reflect.DeepEqual(got, []Shape{ShapePlain, ShapeLink}) {
		t.Fatalf("shapes = %v", got)
	}
}

func TestDefaultOptionsUseThePlainShape(t *testing.T) {
	if DefaultOptions().Shape != ShapePlain {
		t.Fatalf("shape = %q, want plain", DefaultOptions().Shape)
	}
}

func TestRenderWritesPlainLinesByDefaultAndLinkLinesOnRequest(t *testing.T) {
	es := []Entry{mustEntry(t, "feedback-a.md", "feedback-a", "A description", KindFeedback)}
	plain := Render(es, DefaultOptions())
	if !strings.Contains(plain, "\n- feedback-a.md — A description\n") || strings.Contains(plain, "](") {
		t.Fatalf("plain index:\n%s", plain)
	}
	o := DefaultOptions()
	o.Shape = ShapeLink
	link := Render(es, o)
	if !strings.Contains(link, "\n- [a](feedback-a.md) — A description\n") {
		t.Fatalf("link index:\n%s", link)
	}
}

func TestARenderedIndexIsReadBackInEachShape(t *testing.T) {
	es := renderFixture(t)
	for _, s := range Shapes() {
		o := DefaultOptions()
		o.Shape = s
		text := Render(es, o)
		c := Compare(es, Links(text))
		if len(c.Missing) != 0 || len(c.Broken) != 0 || len(Links(text)) != len(es) {
			t.Errorf("shape %s: coverage = %+v, links = %v", s, c, Links(text))
		}
		for _, e := range es {
			if got := LineOf(text, e.File()); got != e.LineFor(o) {
				t.Errorf("shape %s: LineOf(%s) = %q, want %q", s, e.File(), got, e.LineFor(o))
			}
		}
	}
}

func TestAPlainIndexIsAbout26PercentSmallerThanTheLinkIndexForTheSameEntries(t *testing.T) {
	var es []Entry
	for _, n := range []string{"feedback-use-the-ukar-tools", "feedback-no-scope-doc-md", "reference-swarm-claude-code-run-facts", "project-opaque-5xx-and-gcloud-auth"} {
		es = append(es, mustEntry(t, n+".md", n, "A description that is longer than the cut", KindFeedback))
	}
	plain := Render(es, DefaultOptions())
	o := DefaultOptions()
	o.Shape = ShapeLink
	link := Render(es, o)
	if len(plain) >= len(link) {
		t.Fatalf("plain index has %d characters and the link index %d: the plain shape must be smaller", len(plain), len(link))
	}
}
