package memoryindex

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCutTable(t *testing.T) {
	cases := []struct {
		name string
		in   string
		max  int
		want string
	}{
		{"fits exactly", "abcde", 5, "abcde"},
		{"one over cuts with an ellipsis", "abcdef", 5, "abcd…"},
		{"cuts at a word boundary", "one two three four", 12, "one two…"},
		{"the cut falls on a space", "one two three", 8, "one two…"},
		{"no space to cut at", "abcdefghijk", 5, "abcd…"},
		{"spaces are collapsed", "  one   two ", 20, "one two"},
		{"trailing punctuation is dropped", "one two, three four", 10, "one two…"},
		{"max of one", "abc", 1, "…"},
		{"max of zero", "abc", 0, ""},
		{"negative max", "abc", -1, ""},
		{"empty text", "", 5, ""},
		{"multi byte characters count once", "ação de teste longa", 9, "ação de…"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Cut(c.in, c.max)
			if got != c.want {
				t.Fatalf("Cut(%q, %d) = %q, want %q", c.in, c.max, got, c.want)
			}
			if utf8.RuneCountInString(got) > max(c.max, 0) {
				t.Fatalf("%q has more than %d characters", got, c.max)
			}
		})
	}
}

func renderFixture(t *testing.T) []Entry {
	t.Helper()
	return []Entry{
		mustEntry(t, "reference-b.md", "reference-b", "Reference B description", KindReference),
		mustEntry(t, "feedback-z.md", "feedback-z", "Feedback Z description", KindFeedback),
		mustEntry(t, "project-p.md", "project-p", "Project P description", KindProject),
		mustEntry(t, "feedback-a.md", "feedback-a", "Feedback A description", KindFeedback),
		mustEntry(t, "user-u.md", "user-u", "User description", KindUser),
		mustEntry(t, "reference-a.md", "reference-a", "Reference A description", KindReference),
	}
}

func TestRenderHasTheHeaderThenTheSectionsInOrder(t *testing.T) {
	out := Render(renderFixture(t), DefaultOptions())
	if !strings.HasPrefix(out, "# Memory index\n\n") || !strings.HasSuffix(out, "\n") {
		t.Fatalf("index = %q: want the header first and a final new line", out)
	}
	at := func(s string) int { return strings.Index(out, s) }
	if !(at("## About the user") < at("## Feedback") && at("## Feedback") < at("## Reference") && at("## Reference") < at("## Project")) {
		t.Fatalf("sections are not in the order user, feedback, reference, project:\n%s", out)
	}
}

func TestRenderSortsTheEntriesOfASectionByName(t *testing.T) {
	out := Render(renderFixture(t), DefaultOptions())
	if !(strings.Index(out, "feedback-a.md") < strings.Index(out, "feedback-z.md")) || !(strings.Index(out, "reference-a.md") < strings.Index(out, "reference-b.md")) {
		t.Fatalf("entries are not sorted by name:\n%s", out)
	}
}

func TestRenderIsTheSameForTheSameEntriesInAnyOrder(t *testing.T) {
	es := renderFixture(t)
	rev := make([]Entry, len(es))
	for i, e := range es {
		rev[len(es)-1-i] = e
	}
	if Render(es, DefaultOptions()) != Render(rev, DefaultOptions()) {
		t.Fatal("the order of the entries changes the index")
	}
}

func TestRenderSkipsAnEmptySectionAndListsEveryEntryOnce(t *testing.T) {
	es := []Entry{mustEntry(t, "feedback-a.md", "feedback-a", "d", KindFeedback)}
	out := Render(es, DefaultOptions())
	if strings.Contains(out, "## Project") || strings.Contains(out, "## Reference") || strings.Count(out, "feedback-a.md") != 1 {
		t.Fatalf("index:\n%s", out)
	}
}

func TestRenderSameNameSortsByFile(t *testing.T) {
	es := []Entry{mustEntry(t, "b.md", "same", "d", KindUser), mustEntry(t, "a.md", "same", "d", KindUser)}
	out := Render(es, DefaultOptions())
	if !(strings.Index(out, "a.md") < strings.Index(out, "b.md")) {
		t.Fatalf("a tie on the name must sort by file:\n%s", out)
	}
}

func TestRenderUsesTheOptions(t *testing.T) {
	es := []Entry{mustEntry(t, "feedback-a.md", "feedback-a", "A long description that is cut", KindFeedback)}
	out := Render(es, Options{HookChars: 10, Header: "# Own header\n\n\n"})
	if !strings.HasPrefix(out, "# Own header\n\n## Feedback\n") || !strings.Contains(out, "— A long…\n") {
		t.Fatalf("index:\n%s", out)
	}
}

func TestDefaultOptions(t *testing.T) {
	o := DefaultOptions()
	if o.HookChars != 40 || o.Header != DefaultHeader || DefaultHookChars != 40 {
		t.Fatalf("options = %+v", o)
	}
}
