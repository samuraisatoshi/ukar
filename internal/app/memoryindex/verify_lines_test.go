package memoryindex

import (
	"context"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

type recordingEmbedder struct{ batches [][]string }

func (r *recordingEmbedder) Embed(_ context.Context, texts []string) ([][]float64, error) {
	r.batches = append(r.batches, append([]string(nil), texts...))
	out := make([][]float64, len(texts))
	for i := range texts {
		out[i] = []float64{1, 0}
	}
	return out, nil
}

// The retrieval check must measure the lines that the plan writes, with the hook length that the fit chose.
func TestVerifyEmbedsTheLinesThatThePlanWrites(t *testing.T) {
	r := newRebuilder(t, fakeSource{entries: manyEntries(t, 130)}, ds.DefaultBudget())
	p, err := r.Plan(context.Background())
	if err != nil || p.Options.HookChars >= ds.MaxHookChars {
		t.Fatalf("hook = %d, error = %v: the test needs a fit that cut the hooks", p.Options.HookChars, err)
	}
	rec := &recordingEmbedder{}
	if _, err := r.Verify(context.Background(), p, rec); err != nil || len(rec.batches) != 2 {
		t.Fatalf("error = %v, embed calls = %d", err, len(rec.batches))
	}
	lines := rec.batches[0] // the first call embeds the lines, the second the openings
	if len(lines) != 130 {
		t.Fatalf("embedded %d lines, want 130", len(lines))
	}
	for _, l := range lines {
		if !strings.Contains(p.Text, l+"\n") {
			t.Fatalf("the line %q is not a line of the index that the plan writes", l)
		}
	}
}
