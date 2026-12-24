package agentrules

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/agentrules"
)

func writeFile(t *testing.T, dir, name, text string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFileSourceReadsTheFilesInOrder(t *testing.T) {
	dir := t.TempDir()
	a := writeFile(t, dir, "a.md", "alpha")
	b := writeFile(t, dir, "b.md", "beta text")
	ls, err := NewFileSource(Spec{Name: "B", Path: b}, Spec{Name: "A", Path: a}).Layers(context.Background())
	if err != nil || len(ls) != 2 || ls[0].Name() != "B" || ls[0].Text() != "beta text" || ls[1].Name() != "A" {
		t.Fatalf("layers = %v, error = %v: want B then A with their text", ls, err)
	}
}

func TestFileSourceMissingFileIsAnErrorThatNamesTheFile(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.md")
	_, err := NewFileSource(Spec{Name: "Nope", Path: missing}).Layers(context.Background())
	if !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), "Nope") || !strings.Contains(err.Error(), missing) {
		t.Fatalf("error = %v, want not-exist with the layer name and the path", err)
	}
}

func TestFileSourceEmptyNameIsAnError(t *testing.T) {
	p := writeFile(t, t.TempDir(), "a.md", "x")
	if _, err := NewFileSource(Spec{Path: p}).Layers(context.Background()); !errors.Is(err, ds.ErrInvalid) {
		t.Fatalf("error = %v, want ErrInvalid", err)
	}
}

func TestFileSourceStopsOnACancelledContext(t *testing.T) {
	p := writeFile(t, t.TempDir(), "a.md", "x")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewFileSource(Spec{Name: "A", Path: p}).Layers(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestFileSourceDoesNotChangeTheFile(t *testing.T) {
	p := writeFile(t, t.TempDir(), "a.md", "alpha")
	before, _ := os.Stat(p)
	if _, err := NewFileSource(Spec{Name: "A", Path: p}).Layers(context.Background()); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(p)
	raw, _ := os.ReadFile(p)
	if string(raw) != "alpha" || !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("the read changed the file")
	}
}

func sampleReport() ds.Report {
	return ds.Report{
		Sizes:       []ds.LayerSize{{Name: "A.md", Chars: 8, Tokens: 2}, {Name: "B.md", Chars: 9, Tokens: 3}},
		TotalChars:  17,
		TotalTokens: 5,
		Duplicates:  []ds.Duplicate{{Sentence: "write all agent text in english", Layers: []string{"A.md", "B.md"}}},
		Conflicts:   []ds.Conflict{{Rule: "lines-per-file", Expected: "540", Values: []ds.ConflictValue{{Value: "540", Layers: []string{"B.md"}}, {Value: "550", Layers: []string{"A.md"}}}}},
	}
}

func TestWriteTableShowsSizesDuplicatesConflictsAndResult(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteTable(&buf, sampleReport()); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"LAYER", "A.md", "TOTAL", "17", "5",
		"DUPLICATE SENTENCES: 1", `"write all agent text in english" in A.md, B.md`,
		"CONFLICTING VALUES: 1", "lines-per-file (decided 540): 540 [B.md] | 550 [A.md]",
		"RESULT: 1 duplicates, 1 conflicts and 0 over budget",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("table does not hold %q:\n%s", want, out)
		}
	}
}

func TestWriteTableCleanReportSaysClean(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteTable(&buf, ds.Report{Sizes: []ds.LayerSize{{Name: "A.md", Chars: 4, Tokens: 1}}, TotalChars: 4, TotalTokens: 1}); err != nil {
		t.Fatal(err)
	}
	if out := buf.String(); !strings.Contains(out, "RESULT: clean") || !strings.Contains(out, "DUPLICATE SENTENCES: 0") {
		t.Fatalf("table = %s, want a clean result", out)
	}
}

func TestWriteJSONIsValidAndHoldsTheReport(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteJSON(&buf, sampleReport()); err != nil {
		t.Fatal(err)
	}
	var got reportJSON
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, buf.String())
	}
	if len(got.Layers) != 2 || got.TotalTokens != 5 || got.Clean || len(got.Duplicates) != 1 || got.Conflicts[0].Values[1].Value != "550" || got.Conflicts[0].Expected != "540" {
		t.Fatalf("decoded report = %+v", got)
	}
}

func TestWriteJSONListsAreNeverNull(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteJSON(&buf, ds.Report{}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"layers": []`, `"duplicates": []`, `"conflicts": []`, `"clean": true`} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("JSON does not hold %s:\n%s", want, buf.String())
		}
	}
}

func TestFileSourceMarksTheEagerFiles(t *testing.T) {
	dir := t.TempDir()
	a := writeFile(t, dir, "a.md", "alpha")
	b := writeFile(t, dir, "b.md", "beta")
	ls, err := NewFileSource(Spec{"A", a, true}, Spec{"B", b, false}).Layers(context.Background())
	if err != nil || len(ls) != 2 || !ls[0].Eager() || ls[1].Eager() {
		t.Fatalf("layers = %v, error = %v: want A eager and B on demand", ls, err)
	}
}

func TestWriteTableShowsWhichLayersLoadAtStart(t *testing.T) {
	r := ds.Report{
		Sizes:      []ds.LayerSize{{Name: "A.md", Chars: 8, Tokens: 2, Eager: true}, {Name: "B.md", Chars: 9, Tokens: 3}},
		TotalChars: 17, TotalTokens: 5, EagerChars: 8, EagerTokens: 2,
	}
	var buf bytes.Buffer
	if err := WriteTable(&buf, r); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"LOADED", "at start", "on demand", "LOADED AT START"} {
		if !strings.Contains(out, want) {
			t.Errorf("table does not hold %q:\n%s", want, out)
		}
	}
}

func TestWriteJSONHoldsTheEagerFields(t *testing.T) {
	r := ds.Report{Sizes: []ds.LayerSize{{Name: "A.md", Chars: 8, Tokens: 2, Eager: true}}, TotalChars: 8, TotalTokens: 2, EagerChars: 8, EagerTokens: 2}
	var buf bytes.Buffer
	if err := WriteJSON(&buf, r); err != nil {
		t.Fatal(err)
	}
	var got reportJSON
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil || !got.Layers[0].Eager || got.EagerChars != 8 || got.EagerTokens != 2 {
		t.Fatalf("decoded = %+v, error = %v: want the eager fields", got, err)
	}
}

func TestWriteTableShowsTheLayersOverBudget(t *testing.T) {
	r := ds.Report{Overruns: []ds.Overrun{{Layer: "guardrails.md", Tokens: 700, Max: 600}, {Layer: ds.EagerTotal, Tokens: 4100, Max: 4000}}}
	var buf bytes.Buffer
	if err := WriteTable(&buf, r); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"OVER BUDGET: 2", "guardrails.md: 700 tokens, the limit is 600", "loaded at start: 4100 tokens, the limit is 4000", "RESULT: 0 duplicates, 0 conflicts and 2 over budget"} {
		if !strings.Contains(out, want) {
			t.Errorf("table does not hold %q:\n%s", want, out)
		}
	}
}

func TestWriteTableNoOverrunSaysZero(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteTable(&buf, ds.Report{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "OVER BUDGET: 0") {
		t.Fatalf("table = %s, want OVER BUDGET: 0", buf.String())
	}
}

func TestWriteJSONHoldsTheOverruns(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteJSON(&buf, ds.Report{Overruns: []ds.Overrun{{Layer: "CLAUDE.md", Tokens: 500, Max: 400}}}); err != nil {
		t.Fatal(err)
	}
	var got reportJSON
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil || len(got.Overruns) != 1 || got.Overruns[0] != (overrunJSON{"CLAUDE.md", 500, 400}) || got.Clean {
		t.Fatalf("decoded = %+v, error = %v: want one overrun and not clean", got, err)
	}
	buf.Reset()
	if err := WriteJSON(&buf, ds.Report{}); err != nil || !strings.Contains(buf.String(), `"overruns": []`) {
		t.Fatalf("an empty report must show an empty list, got %s (%v)", buf.String(), err)
	}
}
