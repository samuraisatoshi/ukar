// Package kbhttp — regression tests for CD-CARDTASK-DISCARDED-STATE:
// cardtask.move to "discarded" must require a non-empty reason, and must
// never delete the row.
package kbhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
)

// fakeDiscardStore is a minimal in-memory CardTaskRepository supporting
// Get/Update/Save — fakeCTStore (cardtask_workspace_target_test.go) embeds
// the bare interface and panics on those, so handleMove needs its own fake.
type fakeDiscardStore struct {
	domain.CardTaskRepository
	tasks map[string]domain.CardTask
}

func newFakeDiscardStore() *fakeDiscardStore {
	return &fakeDiscardStore{tasks: map[string]domain.CardTask{}}
}

func (f *fakeDiscardStore) Save(_ context.Context, t domain.CardTask) error {
	f.tasks[t.ID] = t
	return nil
}

func (f *fakeDiscardStore) Get(_ context.Context, id string) (domain.CardTask, error) {
	t, ok := f.tasks[id]
	if !ok {
		return domain.CardTask{}, domain.ErrNotFound
	}
	return t, nil
}

func (f *fakeDiscardStore) Update(_ context.Context, t domain.CardTask) error {
	if _, ok := f.tasks[t.ID]; !ok {
		return domain.ErrNotFound
	}
	f.tasks[t.ID] = t
	return nil
}

func newDraftTaskForDiscard(t *testing.T, id string) domain.CardTask {
	t.Helper()
	ct, err := domain.NewCardTask(id, domain.TaskContract{
		TaskID: id, CardID: "CD-DISCARD-HTTP-TEST", CardSummary: "s",
		Unit: domain.Unit{Type: domain.UnitClass, Name: "Foo"},
	}, time.Now())
	if err != nil {
		t.Fatalf("NewCardTask: %v", err)
	}
	return ct
}

func moveReqBody(t *testing.T, id, to, reason string) []byte {
	t.Helper()
	b, err := json.Marshal(ctMoveReq{ID: id, To: to, Reason: reason})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func TestCardTaskHandlers_HandleMove_DiscardRequiresReason(t *testing.T) {
	store := newFakeDiscardStore()
	task := newDraftTaskForDiscard(t, "CT-D-1")
	_ = store.Save(context.Background(), task)
	repoFor := func(string) domain.CardTaskRepository { return store }
	h := NewCardTaskHandlers(repoFor, "ws")

	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.move",
		bytes.NewReader(moveReqBody(t, "CT-D-1", "discarded", "")))
	w := httptest.NewRecorder()
	h.handleMove(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (reason required), body = %s", w.Code, w.Body.String())
	}
	got, err := store.Get(context.Background(), "CT-D-1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != domain.StatusDraft {
		t.Errorf("status = %q, want unchanged draft (rejected discard must not mutate)", got.Status)
	}
}

func TestCardTaskHandlers_HandleMove_DiscardWithReasonSucceeds(t *testing.T) {
	store := newFakeDiscardStore()
	task := newDraftTaskForDiscard(t, "CT-D-2")
	_ = store.Save(context.Background(), task)
	repoFor := func(string) domain.CardTaskRepository { return store }
	h := NewCardTaskHandlers(repoFor, "ws")

	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.move",
		bytes.NewReader(moveReqBody(t, "CT-D-2", "discarded", "superseded by CT-D-5")))
	w := httptest.NewRecorder()
	h.handleMove(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body = %s", w.Code, w.Body.String())
	}
	got, err := store.Get(context.Background(), "CT-D-2")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != domain.StatusDiscarded {
		t.Errorf("status = %q, want discarded", got.Status)
	}
	if got.DiscardedReason != "superseded by CT-D-5" {
		t.Errorf("DiscardedReason = %q, want the given reason", got.DiscardedReason)
	}

	// The row must still be reachable — never deleted.
	if _, err := store.Get(context.Background(), "CT-D-2"); err != nil {
		t.Fatalf("discarded task must remain reachable for audit, got: %v", err)
	}
}
