package docsummary

import (
	"encoding/json"
	"testing"
)

var (
	testHash   = HashOf("source text")
	testRef    = "ref:file:docs/a.md"
	modelMeta  = Meta{SourceRef: testRef, SourceHash: testHash, Model: "gemma4:12b-mlx", PromptVersion: "v1"}
	plainMeta  = Meta{SourceRef: testRef, SourceHash: testHash}
	styleOK    = Style{OK: true}
	groundedOK = Grounding{OK: true}
	three      = []string{"One.", "Two.", "Three."}
)

func mustRange(t *testing.T, a, b int) Range {
	t.Helper()
	r, err := NewRange(a, b)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestNewOverviewInvariants(t *testing.T) {
	cases := []struct {
		name      string
		meta      Meta
		sentences []string
		when      string
		style     Style
		ground    Grounding
		field     string
	}{
		{"valid", modelMeta, three, "Read it for the cache rules.", styleOK, groundedOK, ""},
		{"five sentences", modelMeta, []string{"a", "b", "c", "d", "e"}, "x", styleOK, groundedOK, ""},
		{"two sentences", modelMeta, []string{"a", "b"}, "x", styleOK, groundedOK, "sentences"},
		{"six sentences", modelMeta, []string{"a", "b", "c", "d", "e", "f"}, "x", styleOK, groundedOK, "sentences"},
		{"empty sentence", modelMeta, []string{"a", " ", "c"}, "x", styleOK, groundedOK, "sentence 2"},
		{"no when line", modelMeta, three, "  ", styleOK, groundedOK, "when to read"},
		{"no model", plainMeta, three, "x", styleOK, groundedOK, "model"},
		{"no prompt version", Meta{SourceRef: testRef, SourceHash: testHash, Model: "m"}, three, "x", styleOK, groundedOK, "prompt version"},
		{"no source hash", Meta{SourceRef: testRef, Model: "m", PromptVersion: "v1"}, three, "x", styleOK, groundedOK, "source hash"},
		{"no source ref", Meta{SourceHash: testHash, Model: "m", PromptVersion: "v1"}, three, "x", styleOK, groundedOK, "source ref"},
		{"style ok with violations", modelMeta, three, "x", Style{OK: true, Violations: 2}, groundedOK, "style"},
		{"style not ok with none", modelMeta, three, "x", Style{}, groundedOK, "style"},
		{"negative violations", modelMeta, three, "x", Style{Violations: -1}, groundedOK, "style"},
		{"grounding ok with missing", modelMeta, three, "x", styleOK, Grounding{OK: true, Missing: []string{"foo_bar"}}, "grounding"},
		{"grounding not ok with none", modelMeta, three, "x", styleOK, Grounding{}, "grounding"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, err := NewOverview(tc.meta, tc.sentences, tc.when, tc.style, tc.ground)
			if tc.field != "" {
				wantInvalid(t, err, tc.field)
				return
			}
			if err != nil || s.Type() != TypeOverview || len(s.Sentences()) != len(tc.sentences) {
				t.Fatalf("got %+v, %v", s, err)
			}
		})
	}
}

func TestNewSectionsInvariants(t *testing.T) {
	sec, _ := NewSection("Intro", mustRange(t, 1, 5))
	if s, err := NewSections(plainMeta, []Section{sec}); err != nil || len(s.Sections()) != 1 {
		t.Fatalf("valid: %+v %v", s, err)
	}
	if s, err := NewSections(plainMeta, nil); err != nil || len(s.Sections()) != 0 {
		t.Fatalf("a document with no heading gives an empty list: %+v %v", s, err)
	}
	_, err := NewSections(modelMeta, []Section{sec})
	wantInvalid(t, err, "no model")
	_, err = NewSections(plainMeta, []Section{{}})
	wantInvalid(t, err, "section 1")
}

func TestNewFitInvariants(t *testing.T) {
	need, _ := NewNeed("find the cache rules")
	r := mustRange(t, 3, 12)
	cases := []struct {
		name    string
		need    Need
		verdict Verdict
		reads   []Range
		field   string
	}{
		{"yes with a range", need, VerdictYes, []Range{r}, ""},
		{"partial with a range", need, VerdictPartial, []Range{r}, ""},
		{"no without a range", need, VerdictNo, nil, ""},
		{"yes without a range", need, VerdictYes, nil, "at least one range"},
		{"no with a range", need, VerdictNo, []Range{r}, "no range"},
		{"unknown verdict", need, Verdict("maybe"), []Range{r}, "verdict"},
		{"no need", Need{}, VerdictYes, []Range{r}, "need"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, err := NewFit(modelMeta, tc.need, tc.verdict, tc.reads, styleOK, groundedOK)
			if tc.field != "" {
				wantInvalid(t, err, tc.field)
				return
			}
			if err != nil || s.Verdict() != tc.verdict || s.Need() != tc.need {
				t.Fatalf("got %+v, %v", s, err)
			}
		})
	}
}

// A Summary does not change after construction: the getters return copies, and the caller's slices are copied in.
func TestSummaryIsImmutable(t *testing.T) {
	in := []string{"One.", "Two.", "Three."}
	missing := []string{"foo_bar"}
	s, err := NewOverview(modelMeta, in, "x", Style{Violations: 1}, Grounding{Missing: missing})
	if err != nil {
		t.Fatal(err)
	}
	in[0], missing[0] = "changed", "changed"
	out := s.Sentences()
	out[1] = "changed"
	s.Grounding().Missing[0] = "changed"
	if got := s.Sentences(); got[0] != "One." || got[1] != "Two." {
		t.Fatalf("sentences changed: %v", got)
	}
	if got := s.Grounding().Missing[0]; got != "foo_bar" {
		t.Fatalf("missing items changed: %v", got)
	}
	r := mustRange(t, 1, 2)
	f, _ := NewFit(modelMeta, mustNeed(t), VerdictYes, []Range{r}, styleOK, groundedOK)
	f.Reads()[0] = Range{}
	if f.Reads()[0] != r {
		t.Fatal("reads changed")
	}
}

func mustNeed(t *testing.T) Need {
	t.Helper()
	n, err := NewNeed("find the cache rules")
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestWithOmitted(t *testing.T) {
	sec, _ := NewSection("Intro", mustRange(t, 1, 5))
	s, err := NewSections(plainMeta, []Section{sec})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.WithOmitted(7)
	if err != nil || got.Omitted() != 7 || s.Omitted() != 0 {
		t.Fatalf("WithOmitted must return a copy: got %d, original %d, err %v", got.Omitted(), s.Omitted(), err)
	}
	_, err = s.WithOmitted(-1)
	wantInvalid(t, err, "omitted")
	ov, err := NewOverview(modelMeta, three, "x", styleOK, groundedOK)
	if err != nil {
		t.Fatal(err)
	}
	need, _ := NewNeed("find the cache rules")
	fit, err := NewFit(modelMeta, need, VerdictYes, []Range{mustRange(t, 1, 2)}, styleOK, groundedOK)
	if err != nil {
		t.Fatal(err)
	}
	for _, orig := range []Summary{ov, fit} {
		cut, err := orig.WithOmitted(2)
		if err != nil || cut.Omitted() != 2 || orig.Omitted() != 0 {
			t.Fatalf("%s: WithOmitted must return a copy with the count: got %d, original %d, err %v", orig.Type(), cut.Omitted(), orig.Omitted(), err)
		}
	}
	_, err = Summary{}.WithOmitted(1)
	wantInvalid(t, err, "no type")
}

func TestZeroSummaryCannotBeWritten(t *testing.T) {
	if _, err := json.Marshal(Summary{}); err == nil {
		t.Fatal("a summary with no type must not be written")
	}
}
