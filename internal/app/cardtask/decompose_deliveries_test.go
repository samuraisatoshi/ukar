// Tests for CD-GROOMING-DET-DELIVERY-DECOMPOSE: cardtask_decompose makes one task for each delivery of the spec doc,
// when the service has a DeliveryReader and the call has no units.
package cardtask

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
)

const (
	delCardID = "CD-DEL-1"
	delDoc    = "11-Domain-Reference/del-spec.md"
)

// delItems are not in alphabetical order: the order of the doc must stay.
var delItems = []string{"Zeta delivery text.", "Alpha delivery text.", "Mid delivery text.", "Omega delivery text."}

// fakeDeliveries is a DeliveryReader that records the doc of each call.
type fakeDeliveries struct {
	items []string
	err   error
	docs  []string
}

func (f *fakeDeliveries) Deliveries(_ context.Context, scopeDoc string) ([]string, error) {
	f.docs = append(f.docs, scopeDoc)
	return f.items, f.err
}

func delCard(criteria ...string) CardSummary {
	return CardSummary{ID: delCardID, Title: "Deliveries", Description: "A card.", ScopeDoc: delDoc, AcceptanceCriteria: criteria}
}

func TestDecomposeDeliveries_OneTaskForEachDeliveryInTheOrderOfTheDoc(t *testing.T) {
	reader := &fakeDeliveries{items: delItems}
	repo := &dupRepo{}
	// Three criteria and four deliveries: no criterion may leak into a task.
	svc := NewDecomposeService(fakeCards{summary: delCard("criterion one", "criterion two", "criterion three")}, repo).WithDeliveries(reader)

	tasks, err := svc.Decompose(context.Background(), DecomposeRequest{CardID: delCardID})
	if err != nil {
		t.Fatalf("Decompose: %v", err)
	}
	if len(tasks) != len(delItems) {
		t.Fatalf("want %d tasks, got %d", len(delItems), len(tasks))
	}
	for i, task := range tasks {
		c := task.Contract
		wantID := fmt.Sprintf("%s-T%02d", delCardID, i+1)
		wantUnit := fmt.Sprintf("%s.Delivery%02d", delCardID, i+1)
		if task.ID != wantID || c.TaskID != wantID {
			t.Errorf("task %d: id %q and %q, want %q", i, task.ID, c.TaskID, wantID)
		}
		if c.Unit.Name != wantUnit || c.Unit.Type != domain.UnitClass {
			t.Errorf("task %d: unit %s %q, want class %q", i, c.Unit.Type, c.Unit.Name, wantUnit)
		}
		if c.CardSummary != delItems[i] {
			t.Errorf("task %d: card summary %q, want the delivery %q", i, c.CardSummary, delItems[i])
		}
		if !reflect.DeepEqual(c.AcceptanceCriteria, []string{delItems[i]}) {
			t.Errorf("task %d: criteria %q, want only the delivery", i, c.AcceptanceCriteria)
		}
		if len(c.SatisfiesCriteria) != 0 {
			t.Errorf("task %d: satisfies %v, want none", i, c.SatisfiesCriteria)
		}
	}
	if !reflect.DeepEqual(reader.docs, []string{delDoc}) {
		t.Errorf("the reader was called with %q, want one call with %q", reader.docs, delDoc)
	}
	if len(repo.saved) != len(delItems) {
		t.Errorf("saved %v, want %d tasks", repo.saved, len(delItems))
	}
}

func TestDecomposeDeliveries_ACardWithNoCriteriaStillGetsTasks(t *testing.T) {
	svc := NewDecomposeService(fakeCards{summary: delCard()}, &dupRepo{}).WithDeliveries(&fakeDeliveries{items: delItems[:2]})

	tasks, err := svc.Decompose(context.Background(), DecomposeRequest{CardID: delCardID})
	if err != nil {
		t.Fatalf("Decompose: %v", err)
	}
	if len(tasks) != 2 || tasks[1].Contract.CardSummary != delItems[1] {
		t.Fatalf("want 2 tasks that follow the deliveries, got %+v", tasks)
	}
}

func TestDecomposeDeliveries_UnitsOfTheCallerWinAndTheDocIsNotRead(t *testing.T) {
	reader := &fakeDeliveries{items: delItems, err: errors.New("the reader must not be called")}
	svc := NewDecomposeService(fakeCards{summary: delCard("criterion one", "criterion two")}, &dupRepo{}).WithDeliveries(reader)

	tasks, err := svc.Decompose(context.Background(), DecomposeRequest{
		CardID: delCardID,
		Units:  []UnitHint{{Type: domain.UnitClass, Name: "pkg.One"}, {Type: domain.UnitClass, Name: "pkg.Two"}},
	})
	if err != nil {
		t.Fatalf("Decompose: %v", err)
	}
	if len(reader.docs) != 0 {
		t.Fatalf("the doc was read for a call with units: %q", reader.docs)
	}
	if len(tasks) != 2 || tasks[0].Contract.Unit.Name != "pkg.One" || tasks[1].Contract.Unit.Name != "pkg.Two" {
		t.Fatalf("want the two units of the caller, got %+v", tasks)
	}
	for i, task := range tasks {
		wantAC := []string{[]string{"criterion one", "criterion two"}[i]}
		if !reflect.DeepEqual(task.Contract.AcceptanceCriteria, wantAC) || task.Contract.CardSummary != "Deliveries: A card." {
			t.Errorf("task %d changed for a call with units: summary %q, criteria %q", i, task.Contract.CardSummary, task.Contract.AcceptanceCriteria)
		}
	}
}

// TestDecomposeDeliveries_WithoutAReaderTheTasksComeFromTheCriteria is the old format: a service with no reader, or a nil
// reader, derives the tasks from the criteria as before.
func TestDecomposeDeliveries_WithoutAReaderTheTasksComeFromTheCriteria(t *testing.T) {
	for name, build := range map[string]func(*DecomposeService) *DecomposeService{
		"no option":  func(s *DecomposeService) *DecomposeService { return s },
		"nil reader": func(s *DecomposeService) *DecomposeService { return s.WithDeliveries(nil) },
	} {
		t.Run(name, func(t *testing.T) {
			svc := build(NewDecomposeService(fakeCards{summary: delCard("Given X then first", "Given X then second")}, &dupRepo{}))

			tasks, err := svc.Decompose(context.Background(), DecomposeRequest{CardID: delCardID})
			if err != nil {
				t.Fatalf("Decompose: %v", err)
			}
			if len(tasks) != 2 {
				t.Fatalf("want 2 tasks, one for each criterion, got %d", len(tasks))
			}
			wantNames := []string{"first", "second"}
			wantAC := []string{"Given X then first", "Given X then second"}
			for i, task := range tasks {
				c := task.Contract
				if c.Unit.Name != wantNames[i] || c.CardSummary != "Deliveries: A card." ||
					!reflect.DeepEqual(c.AcceptanceCriteria, []string{wantAC[i]}) || !reflect.DeepEqual(c.SatisfiesCriteria, []int{i}) {
					t.Errorf("task %d is not the old format: %+v", i, c)
				}
			}
		})
	}
}

func TestDecomposeDeliveries_AReaderErrorStopsTheCallAndSavesNothing(t *testing.T) {
	cause := fmt.Errorf("%w: the doc has no numbered item", domain.ErrNoDeliveries)
	repo := &dupRepo{}
	svc := NewDecomposeService(fakeCards{summary: delCard("criterion one")}, repo).WithDeliveries(&fakeDeliveries{err: cause})

	tasks, err := svc.Decompose(context.Background(), DecomposeRequest{CardID: delCardID})
	if !errors.Is(err, domain.ErrNoDeliveries) {
		t.Fatalf("want ErrNoDeliveries, got %v", err)
	}
	if !strings.Contains(err.Error(), delCardID) || !strings.Contains(err.Error(), "no numbered item") {
		t.Errorf("the error must name the card and keep the cause, got %q", err)
	}
	if tasks != nil || len(repo.saved) != 0 {
		t.Errorf("no fallback to the criteria: got tasks %v and saved %v", tasks, repo.saved)
	}
}

func TestDecomposeDeliveries_AnEmptyListIsTheSameFaultAsAnError(t *testing.T) {
	repo := &dupRepo{}
	svc := NewDecomposeService(fakeCards{summary: delCard("criterion one")}, repo).WithDeliveries(&fakeDeliveries{})

	_, err := svc.Decompose(context.Background(), DecomposeRequest{CardID: delCardID})
	if !errors.Is(err, domain.ErrNoDeliveries) {
		t.Fatalf("want ErrNoDeliveries for an empty list, got %v", err)
	}
	if len(repo.saved) != 0 {
		t.Errorf("saved %v, want none", repo.saved)
	}
}

func TestDecomposeDeliveries_AFaultOfTheReaderIsNotANoDeliveriesError(t *testing.T) {
	boom := errors.New("the vault is down")
	svc := NewDecomposeService(fakeCards{summary: delCard("criterion one")}, &dupRepo{}).WithDeliveries(&fakeDeliveries{err: boom})

	_, err := svc.Decompose(context.Background(), DecomposeRequest{CardID: delCardID})
	if !errors.Is(err, boom) || errors.Is(err, domain.ErrNoDeliveries) {
		t.Fatalf("want the cause, and not ErrNoDeliveries (that one is a 422), got %v", err)
	}
}

func TestDecomposeDeliveries_ARerunKeepsTheTasksThatExistAndAddsTheMissing(t *testing.T) {
	leftover := domain.CardTask{
		ID: delCardID + "-T01", CardID: delCardID, Status: domain.StatusDraft,
		Contract: domain.TaskContract{TaskID: delCardID + "-T01", CardID: delCardID, CardSummary: "old text", Unit: domain.Unit{Type: domain.UnitClass, Name: "old.Unit"}},
	}
	repo := &dupRepo{fakeRepo: fakeRepo{tasks: []domain.CardTask{leftover}}}
	svc := NewDecomposeService(fakeCards{summary: delCard("criterion one")}, repo).WithDeliveries(&fakeDeliveries{items: delItems[:2]})

	tasks, err := svc.Decompose(context.Background(), DecomposeRequest{CardID: delCardID})
	if err != nil {
		t.Fatalf("Decompose: %v", err)
	}
	if len(tasks) != 2 || tasks[0].Contract.CardSummary != "old text" {
		t.Fatalf("the task that exists must stay as it is, got %+v", tasks)
	}
	if !reflect.DeepEqual(repo.saved, []string{delCardID + "-T02"}) {
		t.Fatalf("only the missing task must be saved, got %v", repo.saved)
	}

	again, err := svc.Decompose(context.Background(), DecomposeRequest{CardID: delCardID})
	if err != nil || len(again) != 2 || len(repo.saved) != 1 {
		t.Fatalf("a second rerun must change nothing: err %v, tasks %d, saved %v", err, len(again), repo.saved)
	}
}

func TestDecomposeDeliveries_ACardThatNeedsCriteriaForEachUnitGetsTheOldError(t *testing.T) {
	card := delCard("criterion one")
	card.RequireSatisfiesCriteria = true
	repo := &dupRepo{}
	svc := NewDecomposeService(fakeCards{summary: card}, repo).WithDeliveries(&fakeDeliveries{items: delItems[:2]})

	_, err := svc.Decompose(context.Background(), DecomposeRequest{CardID: delCardID})
	if !errors.Is(err, domain.ErrMissingSatisfiesCriteria) {
		t.Fatalf("want ErrMissingSatisfiesCriteria, got %v", err)
	}
	if !strings.Contains(err.Error(), delCardID+".Delivery01") || len(repo.saved) != 0 {
		t.Errorf("the error must name the unit and nothing is saved: %q, saved %v", err, repo.saved)
	}
}

func TestDeliveryUnits_TheNameHasTheCardIdAndTheTwoDigitPosition(t *testing.T) {
	got := deliveryUnits("CD-X", 12)
	if len(got) != 12 {
		t.Fatalf("want 12 units, got %d", len(got))
	}
	for i, want := range map[int]string{0: "CD-X.Delivery01", 8: "CD-X.Delivery09", 9: "CD-X.Delivery10", 11: "CD-X.Delivery12"} {
		if got[i].Name != want {
			t.Errorf("unit %d is %q, want %q", i, got[i].Name, want)
		}
	}
	if got[0].Type != domain.UnitClass || len(got[0].SatisfiesCriteria) != 0 {
		t.Errorf("a unit is a class with no SatisfiesCriteria, got %+v", got[0])
	}
	if n := len(deliveryUnits("CD-X", 0)); n != 0 {
		t.Errorf("no delivery gives no unit, got %d", n)
	}
}
