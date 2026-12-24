// Tests for CD-CARDTASK-DECOMPOSE-500: idempotent decompose re-run over
// partial state and 422-mappable sentinel on validate outside doing.
package cardtask

import (
	"context"
	"errors"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
)

// dupRepo wraps fakeRepo with a Save that behaves like Postgres under the
// composite PK: inserting an existing ID returns domain.ErrDuplicate.
type dupRepo struct {
	fakeRepo
	saved []string
}

func (d *dupRepo) Save(_ context.Context, t domain.CardTask) error {
	for _, existing := range d.tasks {
		if existing.ID == t.ID {
			return domain.ErrDuplicate
		}
	}
	d.tasks = append(d.tasks, t)
	d.saved = append(d.saved, t.ID)
	return nil
}

type fakeCards struct{ summary CardSummary }

func (f fakeCards) Summary(context.Context, string) (CardSummary, error) { return f.summary, nil }

func TestDecompose_IdempotentOnDuplicate(t *testing.T) {
	// CD-2539-T01 was left behind by a previous partial decompose.
	leftover := domain.CardTask{
		ID: "CD-2539-T01", CardID: "CD-2539", Status: domain.StatusDraft,
		Contract: domain.TaskContract{TaskID: "CD-2539-T01", CardID: "CD-2539", CardSummary: "pre-existing", Unit: domain.Unit{Type: domain.UnitClass, Name: "GoBucketRuntimeReconfig"}},
	}
	repo := &dupRepo{fakeRepo: fakeRepo{tasks: []domain.CardTask{leftover}}}
	svc := NewDecomposeService(fakeCards{summary: CardSummary{ID: "CD-2539", Title: "t", Description: "d."}}, repo)

	tasks, err := svc.Decompose(context.Background(), DecomposeRequest{
		CardID: "CD-2539",
		Units: []UnitHint{
			{Type: domain.UnitClass, Name: "GoBucketRuntimeReconfig"},
			{Type: domain.UnitClass, Name: "SecondUnit"},
		},
	})
	if err != nil {
		t.Fatalf("re-run over partial state must not fail, got: %v", err)
	}
	if len(tasks) != 2 {
		t.Fatalf("want 2 tasks (existing + new), got %d", len(tasks))
	}
	if tasks[0].Contract.CardSummary != "pre-existing" {
		t.Fatalf("duplicate slot must keep the EXISTING task (first-write-wins), got summary %q", tasks[0].Contract.CardSummary)
	}
	if len(repo.saved) != 1 || repo.saved[0] != "CD-2539-T02" {
		t.Fatalf("only the missing unit must be saved, got %v", repo.saved)
	}
}

func TestDecompose_DuplicateAndGetFails_SurfacesError(t *testing.T) {
	// Save says duplicate but Get can't find it → must surface, never loop.
	repo := &dupRepoGetGone{}
	svc := NewDecomposeService(fakeCards{summary: CardSummary{ID: "CD-1", Title: "t"}}, repo)
	_, err := svc.Decompose(context.Background(), DecomposeRequest{CardID: "CD-1", Units: []UnitHint{{Type: domain.UnitClass, Name: "U"}}})
	if err == nil || !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("want wrapped ErrNotFound from Get, got: %v", err)
	}
}

type dupRepoGetGone struct{ fakeRepo }

func (d *dupRepoGetGone) Save(context.Context, domain.CardTask) error { return domain.ErrDuplicate }

func TestValidate_NotDoing_ReturnsInvalidTransition(t *testing.T) {
	task := domain.CardTask{
		ID: "CT-1", CardID: "CD-1", Status: domain.StatusDraft,
		Contract: domain.TaskContract{TaskID: "CT-1", CardID: "CD-1", CardSummary: "s", Unit: domain.Unit{Type: domain.UnitClass, Name: "x"}},
	}
	repo := &fakeRepo{tasks: []domain.CardTask{task}}
	svc := NewValidationService(repo, fakeCards{summary: CardSummary{ID: "CD-1"}})

	_, err := svc.Validate(context.Background(), ValidateRequest{TaskID: "CT-1", Approved: true})
	if err == nil || !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("validate on non-doing task must wrap ErrInvalidTransition (422), got: %v", err)
	}
}
