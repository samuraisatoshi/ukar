package ste

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

type strictVector struct {
	Name       string            `json:"name"`
	Text       string            `json:"text"`
	Limit      int               `json:"limit"`
	Violations []vectorViolation `json:"violations"`
	Notes      []vectorViolation `json:"notes"`
}

func toVectorViolations(vs []Violation) []vectorViolation {
	out := []vectorViolation{}
	for _, v := range vs {
		out = append(out, vectorViolation{Index: v.Index, Reason: v.Reason})
	}
	return out
}

// TestStrictVectors runs the vector file that the TypeScript twin (ukar-mcp/src/ste/strict.ts) also passes.
func TestStrictVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/strict_vectors.json")
	if err != nil {
		t.Fatalf("read vectors: %v", err)
	}
	var vs []strictVector
	if err := json.Unmarshal(raw, &vs); err != nil {
		t.Fatalf("parse vectors: %v", err)
	}
	if len(vs) < 40 {
		t.Fatalf("expected at least 40 vectors, got %d", len(vs))
	}
	for _, v := range vs {
		t.Run(v.Name, func(t *testing.T) {
			r := LintStrict(v.Text, v.Limit)
			if got := toVectorViolations(r.Violations); !reflect.DeepEqual(got, nonNilViol(v.Violations)) {
				t.Errorf("violations got %v want %v", got, v.Violations)
			}
			if got := toVectorViolations(r.Notes); !reflect.DeepEqual(got, nonNilViol(v.Notes)) {
				t.Errorf("notes got %v want %v", got, v.Notes)
			}
		})
	}
}

// The strict mode extends Lint: for the text of each old vector, the rules of Lint give the same answer.
func TestStrictKeepsTheRulesOfLint(t *testing.T) {
	raw, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatalf("read vectors: %v", err)
	}
	var vs []vector
	if err := json.Unmarshal(raw, &vs); err != nil {
		t.Fatalf("parse vectors: %v", err)
	}
	for _, v := range vs {
		t.Run(v.Name, func(t *testing.T) {
			base := toVectorViolations(Lint(v.Text).Violations)
			got := []vectorViolation{}
			for _, x := range toVectorViolations(LintStrict(v.Text, 0).Violations) {
				if x.Reason == ReasonTooLong || x.Reason == ReasonPortuguese {
					got = append(got, x)
				}
			}
			if !reflect.DeepEqual(got, base) {
				t.Errorf("strict got %v, Lint got %v", got, base)
			}
		})
	}
}

// Lint does not check the new rules, so an old caller gets the answer of before.
func TestLintIgnoresTheNewRules(t *testing.T) {
	for _, text := range []string{"Don't use it.", "Use files, etc.", "Read the file and/or the log.", "One. Two. Three. Four. Five. Six. Seven."} {
		if r := Lint(text); !r.OK() {
			t.Errorf("Lint(%q) has violations %v", text, r.Violations)
		}
	}
}

// A note is advice: it never makes the report not OK.
func TestNotesNeverBlock(t *testing.T) {
	r := LintStrict("The file is written by the tool.", 0)
	if len(r.Notes) != 1 {
		t.Fatalf("expected one note, got %v", r.Notes)
	}
	if !r.OK() {
		t.Errorf("a note must not block: %v", r.Violations)
	}
}

func TestParagraphLimit(t *testing.T) {
	if ParagraphLimit != 6 {
		t.Errorf("ParagraphLimit is %d, want 6", ParagraphLimit)
	}
}

// ParagraphCounts gives the size of each paragraph at the index of its first sentence. A list item is not a paragraph.
func TestParagraphCounts(t *testing.T) {
	text := "One alpha. Two beta. Three gamma.\n\nFour delta.\n\n- item one.\n- item two.\n\nFive eta. Six zeta."
	want := map[int]int{0: 3, 3: 1, 6: 2}
	if got := ParagraphCounts(text); !reflect.DeepEqual(got, want) {
		t.Fatalf("ParagraphCounts = %v, want %v", got, want)
	}
	if got := ParagraphCounts(""); len(got) != 0 {
		t.Fatalf("an empty text has paragraphs: %v", got)
	}
}
