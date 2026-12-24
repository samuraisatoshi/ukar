package agentrules

import (
	"context"
	"errors"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/agentrules"
)

type fakeSource struct {
	layers []ds.Layer
	err    error
	calls  int
}

func (f *fakeSource) Layers(context.Context) ([]ds.Layer, error) {
	f.calls++
	return f.layers, f.err
}

func layer(t *testing.T, name, text string) ds.Layer {
	t.Helper()
	l, err := ds.NewLayer(name, text)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestNewAuditorRefusesANilSource(t *testing.T) {
	if _, err := NewAuditor(nil, nil, ds.Budget{}); !errors.Is(err, ds.ErrInvalid) {
		t.Fatalf("error = %v, want ErrInvalid", err)
	}
}

func TestRunAuditsTheLayersOfTheSource(t *testing.T) {
	src := &fakeSource{layers: []ds.Layer{
		layer(t, "A.md", "Write all agent text in English please."),
		layer(t, "B.md", "Write all agent text in English please."),
	}}
	a, err := NewAuditor(src, ds.DefaultValueRules(), ds.Budget{})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := a.Run(context.Background())
	if err != nil || src.calls != 1 || len(rep.Sizes) != 2 || len(rep.Duplicates) != 1 || rep.Clean() {
		t.Fatalf("report = %+v, error = %v, source calls %d: want 2 sizes, 1 duplicate, not clean, 1 call", rep, err, src.calls)
	}
}

func TestRunUsesTheGivenRules(t *testing.T) {
	src := &fakeSource{layers: []ds.Layer{layer(t, "A.md", "LOC ≤ 550 / file."), layer(t, "B.md", "LOC ≤ 540 / file.")}}
	with, _ := NewAuditor(src, ds.DefaultValueRules(), ds.Budget{})
	without, _ := NewAuditor(src, nil, ds.Budget{})
	if rep, _ := with.Run(context.Background()); len(rep.Conflicts) != 1 {
		t.Fatalf("with the default rules: conflicts = %v, want 1", rep.Conflicts)
	}
	if rep, _ := without.Run(context.Background()); len(rep.Conflicts) != 0 {
		t.Fatalf("with no rule: conflicts = %v, want none", rep.Conflicts)
	}
}

func TestRunSourceErrorIsAnErrorWithContext(t *testing.T) {
	cause := errors.New("disk gone")
	a, _ := NewAuditor(&fakeSource{err: cause}, nil, ds.Budget{})
	_, err := a.Run(context.Background())
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "read the layers") {
		t.Fatalf("error = %v, want the cause wrapped with context", err)
	}
}

func TestRunNoLayerIsAnError(t *testing.T) {
	a, _ := NewAuditor(&fakeSource{}, nil, ds.Budget{})
	if _, err := a.Run(context.Background()); err == nil || !strings.Contains(err.Error(), "no layer") {
		t.Fatalf("error = %v, want an error that says no layer", err)
	}
}

func TestRunUsesTheGivenBudget(t *testing.T) {
	src := &fakeSource{layers: []ds.Layer{layer(t, "k.md", strings.Repeat("x", 44))}}
	tight, _ := NewAuditor(src, nil, ds.Budget{Layers: map[string]int{"k.md": 10}})
	free, _ := NewAuditor(src, nil, ds.Budget{})
	if rep, _ := tight.Run(context.Background()); len(rep.Overruns) != 1 || rep.Clean() {
		t.Fatalf("with a limit of 10 tokens: overruns = %v, want 1 and not clean", rep.Overruns)
	}
	if rep, _ := free.Run(context.Background()); len(rep.Overruns) != 0 || !rep.Clean() {
		t.Fatalf("with no limit: overruns = %v, want none and clean", rep.Overruns)
	}
}
