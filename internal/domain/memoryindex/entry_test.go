package memoryindex

import (
	"errors"
	"reflect"
	"testing"
)

func mustEntry(t *testing.T, file, name, desc string, kind Kind) Entry {
	t.Helper()
	e, err := NewEntry(file, name, desc, kind, "the opening")
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestParseKind(t *testing.T) {
	for in, want := range map[string]Kind{"user": KindUser, " Feedback ": KindFeedback, "REFERENCE": KindReference, "project": KindProject} {
		if got, err := ParseKind(in); err != nil || got != want {
			t.Errorf("ParseKind(%q) = %q, %v: want %q", in, got, err, want)
		}
	}
	if _, err := ParseKind("note"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("error = %v, want ErrInvalid for an unknown type", err)
	}
}

func TestKindsAreInTheOrderOfTheSections(t *testing.T) {
	want := []Kind{KindUser, KindFeedback, KindReference, KindProject}
	if got := Kinds(); !reflect.DeepEqual(got, want) {
		t.Fatalf("kinds = %v, want %v", got, want)
	}
}

func TestNewEntryRefusesBadInput(t *testing.T) {
	cases := []struct {
		name, file, n, d string
		kind             Kind
	}{
		{"not md", "a.txt", "a", "d", KindUser},
		{"has a folder", "dir/a.md", "a", "d", KindUser},
		{"windows folder", "dir\\a.md", "a", "d", KindUser},
		{"is the index", IndexFile, "a", "d", KindUser},
		{"no name", "a.md", "  ", "d", KindUser},
		{"no description", "a.md", "a", " \n ", KindUser},
		{"unknown kind", "a.md", "a", "d", Kind("note")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := NewEntry(c.file, c.n, c.d, c.kind, ""); !errors.Is(err, ErrInvalid) {
				t.Fatalf("error = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestEntryKeepsItsFieldsAndCleansTheDescription(t *testing.T) {
	e, err := NewEntry("feedback-x.md", " feedback-x ", "one   two\nthree", KindFeedback, "body start")
	if err != nil || e.File() != "feedback-x.md" || e.Name() != "feedback-x" || e.Description() != "one two three" || e.Kind() != KindFeedback || e.Opening() != "body start" {
		t.Fatalf("entry = %q %q %q %q %q, error = %v", e.File(), e.Name(), e.Description(), e.Kind(), e.Opening(), err)
	}
}

func TestLabelDropsOneTypePrefixAndTurnsHyphensIntoSpaces(t *testing.T) {
	cases := map[string]string{
		"feedback-use-ukar-tools": "use ukar tools",
		"reference-swarm-facts":  "swarm facts",
		"project-status":         "status",
		"user-profile":           "profile",
		"ukar-naming-platform":    "naming platform",
		"ref-code-execution-mcp": "ref code execution mcp",
		"feedback-ukar-both":      "ukar both",
		"feedback-":              "feedback ",
		"plain":                  "plain",
	}
	for name, want := range cases {
		e := mustEntry(t, "x.md", name, "d", KindFeedback)
		if got := e.Label(); got != want {
			t.Errorf("Label(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestLineInTheLinkShapeHasTheLinkAndTheCutDescription(t *testing.T) {
	e := mustEntry(t, "feedback-use-ukar-tools.md", "feedback-use-ukar-tools", "Use the MCP tools of the UKAR and not the native ones", KindFeedback)
	// 36 characters would end in the middle of "not": the cut goes back to the last whole word.
	want := "- [use ukar tools](feedback-use-ukar-tools.md) — Use the MCP tools of the UKAR and…"
	if got := e.Line(ShapeLink, 36); got != want {
		t.Fatalf("line = %q, want %q", got, want)
	}
}

func TestLineInThePlainShapeHasTheFileNameAndTheCutDescription(t *testing.T) {
	e := mustEntry(t, "feedback-use-ukar-tools.md", "feedback-use-ukar-tools", "Use the MCP tools of the UKAR and not the native ones", KindFeedback)
	want := "- feedback-use-ukar-tools.md — Use the MCP tools of the UKAR and…"
	if got := e.Line(ShapePlain, 36); got != want {
		t.Fatalf("line = %q, want %q", got, want)
	}
	if got := e.Line(Shape(""), 36); got != want {
		t.Fatalf("an empty shape is plain: line = %q, want %q", got, want)
	}
	if got := e.Line(Shape("other"), 36); got != want {
		t.Fatalf("an unknown shape is plain: line = %q, want %q", got, want)
	}
}

func TestLineWithNoRoomHasNoDescription(t *testing.T) {
	e := mustEntry(t, "a.md", "a", "Some description", KindUser)
	for _, n := range []int{0, -3} {
		if got := e.Line(ShapeLink, n); got != "- [a](a.md)" {
			t.Errorf("Line(link, %d) = %q, want a bare link", n, got)
		}
		if got := e.Line(ShapePlain, n); got != "- a.md" {
			t.Errorf("Line(plain, %d) = %q, want the bare file name", n, got)
		}
	}
}
