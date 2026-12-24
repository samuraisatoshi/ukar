// Test for CD-CARDTASK-SPRINT-FREEZE-GAP: cardtask.create must enforce the
// same CD-KANBAN-CREATION-GATE that cardtask.decompose already has — an
// emergent card in an active sprint requires SatisfiesCriteria, while a
// planned card (or one with factories unwired) stays unaffected.
package kbhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func sprintGateHandlers(t *testing.T, store *fakeCTStore, card kanban.Card, sprints map[string]kanban.Sprint) *CardTaskHandlers {
	t.Helper()
	repoFor := func(ws string) domain.CardTaskRepository { return store }
	cardsFactory := func(string) kanban.CardReader { return &fakeCardReader{card: card} }
	sprintsFactory := func(string) kanban.SprintRepo { return &fakeLockedSprintRepo{sprints: sprints} }
	return NewCardTaskHandlers(repoFor, "agent-c").WithSprintGate(cardsFactory, sprintsFactory)
}

func newCreateReqBodyWithCriteria(t *testing.T, id, cardID string, satisfies []int) []byte {
	t.Helper()
	b, err := json.Marshal(ctCreateReq{
		ID:       id,
		CardID:   cardID,
		Contract: ctContractReq{CardSummary: "s", UnitType: "class", UnitName: "foo.Bar", SatisfiesCriteria: satisfies},
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func TestCardTaskHandlers_HandleCreate_SprintFreezeGate_EmergentActiveSprint_MissingSatisfiesCriteria_422(t *testing.T) {
	card := kanban.Card{
		ID:       "CD-EMERGENT-1",
		SprintID: "SP-1",
		Origin:   kanban.OriginEmergent,
		Criteria: []kanban.Criterion{{Description: "ac1"}},
	}
	h := sprintGateHandlers(t, &fakeCTStore{}, card, map[string]kanban.Sprint{"SP-1": {ID: "SP-1", Status: kanban.SprintActive}})

	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.create",
		bytes.NewReader(newCreateReqBodyWithCriteria(t, "CT-1", "CD-EMERGENT-1", nil)))
	w := httptest.NewRecorder()
	h.handleCreate(w, req)

	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, body = %s, want 422 (emergent card in an active sprint without SatisfiesCriteria must be rejected)", w.Code, w.Body.String())
	}
}

func TestCardTaskHandlers_HandleCreate_SprintFreezeGate_EmergentActiveSprint_ValidSatisfiesCriteria_Allowed(t *testing.T) {
	card := kanban.Card{
		ID:       "CD-EMERGENT-2",
		SprintID: "SP-1",
		Origin:   kanban.OriginEmergent,
		Criteria: []kanban.Criterion{{Description: "ac1"}},
	}
	store := &fakeCTStore{}
	h := sprintGateHandlers(t, store, card, map[string]kanban.Sprint{"SP-1": {ID: "SP-1", Status: kanban.SprintActive}})

	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.create",
		bytes.NewReader(newCreateReqBodyWithCriteria(t, "CT-2", "CD-EMERGENT-2", []int{0})))
	w := httptest.NewRecorder()
	h.handleCreate(w, req)

	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s, want success with a valid SatisfiesCriteria index", w.Code, w.Body.String())
	}
	if len(store.saved) != 1 {
		t.Fatalf("expected 1 task saved, got %d", len(store.saved))
	}
}

func TestCardTaskHandlers_HandleCreate_SprintFreezeGate_PlannedCard_Unaffected(t *testing.T) {
	card := kanban.Card{
		ID:       "CD-PLANNED-1",
		SprintID: "SP-1",
		Origin:   kanban.OriginPlanned,
	}
	h := sprintGateHandlers(t, &fakeCTStore{}, card, map[string]kanban.Sprint{"SP-1": {ID: "SP-1", Status: kanban.SprintActive}})

	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.create",
		bytes.NewReader(newCreateReqBodyWithCriteria(t, "CT-3", "CD-PLANNED-1", nil)))
	w := httptest.NewRecorder()
	h.handleCreate(w, req)

	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s, a planned card within the original plan must never be gated", w.Code, w.Body.String())
	}
}

func TestCardTaskHandlers_HandleCreate_SprintFreezeGate_FactoriesUnwired_FailsOpen(t *testing.T) {
	store := &fakeCTStore{}
	repoFor := func(ws string) domain.CardTaskRepository { return store }
	h := NewCardTaskHandlers(repoFor, "agent-c") // no WithSprintGate call

	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.create",
		bytes.NewReader(newCreateReqBodyWithCriteria(t, "CT-4", "CD-ANY", nil)))
	w := httptest.NewRecorder()
	h.handleCreate(w, req)

	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s, without WithSprintGate the check must be skipped entirely", w.Code, w.Body.String())
	}
}

func TestCardTaskHandlers_HandleCreate_SprintFreezeGate_CardLookupError_FailsOpen(t *testing.T) {
	store := &fakeCTStore{}
	repoFor := func(ws string) domain.CardTaskRepository { return store }
	cardsFactory := func(string) kanban.CardReader { return &fakeFailingCardReader{} }
	sprintsFactory := func(string) kanban.SprintRepo {
		return &fakeLockedSprintRepo{sprints: map[string]kanban.Sprint{"SP-1": {ID: "SP-1", Status: kanban.SprintActive}}}
	}
	h := NewCardTaskHandlers(repoFor, "agent-c").WithSprintGate(cardsFactory, sprintsFactory)

	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.create",
		bytes.NewReader(newCreateReqBodyWithCriteria(t, "CT-5", "CD-MISSING", nil)))
	w := httptest.NewRecorder()
	h.handleCreate(w, req)

	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s, a card-lookup error must never turn into a blocked create", w.Code, w.Body.String())
	}
}

type fakeFailingCardReader struct{}

func (f *fakeFailingCardReader) GetCard(context.Context, string) (kanban.Card, error) {
	return kanban.Card{}, kanban.ErrNotFound
}
func (f *fakeFailingCardReader) ListCards(context.Context, kanban.CardFilter) ([]kanban.Card, error) {
	return nil, nil
}
