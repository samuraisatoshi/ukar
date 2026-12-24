package cardtask

import (
	"context"
	"reflect"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
)

type fakeOntoSummaryReader struct{ summary CardSummary }

func (f fakeOntoSummaryReader) Summary(_ context.Context, _ string) (CardSummary, error) {
	return f.summary, nil
}

type fakeOntoTaskRepo struct {
	saved []domain.CardTask
}

func (f *fakeOntoTaskRepo) Save(_ context.Context, t domain.CardTask) error {
	f.saved = append(f.saved, t)
	return nil
}
func (f *fakeOntoTaskRepo) Update(_ context.Context, _ domain.CardTask) error { return nil }
func (f *fakeOntoTaskRepo) Get(_ context.Context, _ string) (domain.CardTask, error) {
	return domain.CardTask{}, domain.ErrNotFound
}
func (f *fakeOntoTaskRepo) ListByCard(_ context.Context, _ string) ([]domain.CardTask, error) {
	return f.saved, nil
}
func (f *fakeOntoTaskRepo) ListByStatus(_ context.Context, _ domain.TaskStatus) ([]domain.CardTask, error) {
	return nil, nil
}
func (f *fakeOntoTaskRepo) Delete(_ context.Context, _ string) error         { return nil }
func (f *fakeOntoTaskRepo) AllValidated(_ context.Context, _ string) (bool, error) { return true, nil }

type fakeTaskOntoEmitter struct {
	emitted []domain.CardTask
}

func (f *fakeTaskOntoEmitter) EmitTaskOntology(_ context.Context, _ string, task domain.CardTask) {
	f.emitted = append(f.emitted, task)
}

func TestDecomposeService_InheritsCardOntologyAndEmits(t *testing.T) {
	repo := &fakeOntoTaskRepo{}
	onto := &fakeTaskOntoEmitter{}
	svc := NewDecomposeService(fakeOntoSummaryReader{
		summary: CardSummary{
			ID:                 "CD-10",
			Title:              "Enforce ontology",
			AcceptanceCriteria: []string{"Enforce BR-1", "Enforce BR-2"},
			RuleRefs:           []string{"BR-1"},
			InvariantRefs:      []string{"INV-1"},
			ProblemRef:         "PROB-1",
			CapabilityID:       "CAP-EP-1",
		},
	}, repo).WithOntology("ws-1", onto)

	tasks, err := svc.Decompose(context.Background(), DecomposeRequest{
		CardID: "CD-10",
		Units: []UnitHint{
			{Type: domain.UnitClass, Name: "app/onto.UnitA"},
			{
				Type:              domain.UnitClass,
				Name:              "app/onto.UnitB",
				ImplementsRules:   []string{"BR-2"},
				TargetsCapability: "CAP-CUSTOM",
			},
		},
	})
	if err != nil {
		t.Fatalf("decompose: %v", err)
	}
	if len(tasks) != 2 || len(onto.emitted) != 2 {
		t.Fatalf("expected 2 decomposed + emitted tasks, got %d / %d", len(tasks), len(onto.emitted))
	}
	if !reflect.DeepEqual(tasks[0].Contract.ImplementsRules, []string{"BR-1"}) ||
		tasks[0].Contract.TargetsCapability != "CAP-EP-1" ||
		!reflect.DeepEqual(tasks[0].Contract.AddressesProblems, []string{"PROB-1"}) {
		t.Fatalf("unexpected inherited ontology refs on task 0: %+v", tasks[0].Contract)
	}
	if !reflect.DeepEqual(tasks[1].Contract.ImplementsRules, []string{"BR-2"}) ||
		tasks[1].Contract.TargetsCapability != "CAP-CUSTOM" {
		t.Fatalf("unexpected explicit override ontology refs on task 1: %+v", tasks[1].Contract)
	}
}
