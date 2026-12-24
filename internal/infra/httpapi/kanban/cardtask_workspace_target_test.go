// Package kbhttp — regression tests for CD-ORCHOPS-B3: cardtask.create/decompose
// must be able to target a component workspace (with group authorization), so
// card-tasks-required (governance_service.go) sees the tasks in the CARD's own
// workspace instead of the actor's (CD-2131 repro).
//
// Reuses fakeAuthorizer (authwrite_test.go, key format "requestor->target") —
// the same scripted authorizer already used by CD-ORCHOPS-A1/B2 tests in this
// package. fakeCTStore is distinct from cardtask_dispatch_authz_test.go's
// fakeCTRepo (that one is a stateless no-op; this one records Save calls).
package kbhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type fakeCTStore struct {
	domain.CardTaskRepository
	saved []domain.CardTask
}

func (f *fakeCTStore) Save(_ context.Context, t domain.CardTask) error {
	f.saved = append(f.saved, t)
	return nil
}

func (f *fakeCTStore) ListByStatus(_ context.Context, status domain.TaskStatus) ([]domain.CardTask, error) {
	var out []domain.CardTask
	for _, t := range f.saved {
		if t.Status == status {
			out = append(out, t)
		}
	}
	return out, nil
}

func (f *fakeCTStore) ListByCard(_ context.Context, cardID string) ([]domain.CardTask, error) {
	var out []domain.CardTask
	for _, t := range f.saved {
		if t.CardID == cardID {
			out = append(out, t)
		}
	}
	return out, nil
}

// fakeCardReader serves a single fixed card regardless of ID (enough for decompose).
type fakeCardReader struct{ card kanban.Card }

func (f *fakeCardReader) GetCard(context.Context, string) (kanban.Card, error) { return f.card, nil }
func (f *fakeCardReader) ListCards(context.Context, kanban.CardFilter) ([]kanban.Card, error) {
	return []kanban.Card{f.card}, nil
}

func newCreateReqBody(t *testing.T, id, cardID, workspaceID string) []byte {
	t.Helper()
	b, err := json.Marshal(ctCreateReq{
		ID:          id,
		CardID:      cardID,
		Contract:    ctContractReq{CardSummary: "s", UnitType: "class", UnitName: "foo.Bar"},
		WorkspaceID: workspaceID,
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func TestCardTaskHandlers_HandleCreate_CrossWorkspaceTarget(t *testing.T) {
	acmeApi := &fakeCTStore{}
	backEnd := &fakeCTStore{}
	repos := map[string]*fakeCTStore{"acme-api": acmeApi, "BACK-END": backEnd}
	repoFor := func(ws string) domain.CardTaskRepository { return repos[ws] }

	h := NewCardTaskHandlers(repoFor, "acme-api").
		WithAuthorizer(fakeAuthorizer{allow: map[string]bool{"acme-api->BACK-END": true}})

	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.create",
		bytes.NewReader(newCreateReqBody(t, "CT-001", "CD-2131", "BACK-END")))
	req.Header.Set("X-Ukar-Workspace", "acme-api")
	w := httptest.NewRecorder()

	h.handleCreate(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	if len(acmeApi.saved) != 0 {
		t.Fatalf("expected 0 tasks saved in actor workspace acme-api, got %d", len(acmeApi.saved))
	}

	// The exact check card-tasks-required runs: ListByCard against the repo scoped
	// to the CARD's own workspace. Before this fix the task landed under acme-api
	// and this would return empty, blocking doing despite 5/5 AC met (CD-2131).
	tasks, err := backEnd.ListByCard(context.Background(), "CD-2131")
	if err != nil {
		t.Fatalf("ListByCard: %v", err)
	}
	if len(tasks) != 1 {
		t.Fatalf("card-tasks-required would see %d tasks in BACK-END, want 1", len(tasks))
	}
}

func TestCardTaskHandlers_HandleCreate_UnauthorizedTargetForbidden(t *testing.T) {
	acmeApi := &fakeCTStore{}
	otherGroup := &fakeCTStore{}
	repos := map[string]*fakeCTStore{"acme-api": acmeApi, "OTHER-GROUP": otherGroup}
	repoFor := func(ws string) domain.CardTaskRepository { return repos[ws] }

	h := NewCardTaskHandlers(repoFor, "acme-api").
		WithAuthorizer(fakeAuthorizer{allow: map[string]bool{}})

	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.create",
		bytes.NewReader(newCreateReqBody(t, "CT-002", "CD-9", "OTHER-GROUP")))
	req.Header.Set("X-Ukar-Workspace", "acme-api")
	w := httptest.NewRecorder()

	h.handleCreate(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403, body = %s", w.Code, w.Body.String())
	}
	if len(otherGroup.saved) != 0 {
		t.Fatalf("expected no task saved into unauthorized target, got %d", len(otherGroup.saved))
	}
}

func TestCardTaskHandlers_HandleCreate_SameWorkspaceDefaultCompat(t *testing.T) {
	backEnd := &fakeCTStore{}
	repoFor := func(string) domain.CardTaskRepository { return backEnd }

	h := NewCardTaskHandlers(repoFor, "BACK-END") // no authorizer wired (legacy/back-compat)

	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.create",
		bytes.NewReader(newCreateReqBody(t, "CT-003", "CD-2131", "")))
	req.Header.Set("X-Ukar-Workspace", "BACK-END")
	w := httptest.NewRecorder()

	h.handleCreate(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	if len(backEnd.saved) != 1 {
		t.Fatalf("expected 1 task saved, got %d", len(backEnd.saved))
	}
}

func TestCardTaskHandlers_HandleCreate_AuthorizerErrorReturns500(t *testing.T) {
	backEnd := &fakeCTStore{}
	repoFor := func(string) domain.CardTaskRepository { return backEnd }

	h := NewCardTaskHandlers(repoFor, "acme-api").
		WithAuthorizer(fakeAuthorizer{err: errors.New("authorizer backend unreachable")})

	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.create",
		bytes.NewReader(newCreateReqBody(t, "CT-004", "CD-2131", "BACK-END")))
	req.Header.Set("X-Ukar-Workspace", "acme-api")
	w := httptest.NewRecorder()

	h.handleCreate(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500, body = %s", w.Code, w.Body.String())
	}
	if len(backEnd.saved) != 0 {
		t.Fatalf("expected no task saved when authorizer errors, got %d", len(backEnd.saved))
	}
}

// TestCardTaskHandlers_HandleCreate_UnresolvableActorFailsClosed covers the
// case where neither X-Ukar-Workspace nor the boot default resolve an actor
// (e.g. a raw HTTP call bypassing the MCP proxy, or a misconfigured boot
// workspace). A cross-workspace target must be rejected, not silently
// allowed through an unchecked gate.
func TestCardTaskHandlers_HandleCreate_UnresolvableActorFailsClosed(t *testing.T) {
	backEnd := &fakeCTStore{}
	repoFor := func(string) domain.CardTaskRepository { return backEnd }

	h := NewCardTaskHandlers(repoFor, "" /* no boot default either */).
		WithAuthorizer(fakeAuthorizer{allow: map[string]bool{"->BACK-END": true}})

	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.create",
		bytes.NewReader(newCreateReqBody(t, "CT-005", "CD-2131", "BACK-END")))
	// deliberately no X-Ukar-Workspace header
	w := httptest.NewRecorder()

	h.handleCreate(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (fail-closed), body = %s", w.Code, w.Body.String())
	}
	if len(backEnd.saved) != 0 {
		t.Fatalf("expected no task saved with unresolvable actor, got %d", len(backEnd.saved))
	}
}

func TestCardTaskDecomposeHandlers_HandleDecompose_CrossWorkspaceTarget(t *testing.T) {
	acmeApi := &fakeCTStore{}
	backEnd := &fakeCTStore{}
	repos := map[string]*fakeCTStore{"acme-api": acmeApi, "BACK-END": backEnd}
	repoFor := func(ws string) domain.CardTaskRepository { return repos[ws] }

	card := kanban.Card{
		ID:          "CD-2131",
		Title:       "pipeline-finalizer-go scaffold",
		Description: "desc",
		Criteria:    []kanban.Criterion{{Description: "AC1"}, {Description: "AC2"}},
	}
	var factoryCalledWith string
	cardsFactory := func(ws string) kanban.CardReader {
		factoryCalledWith = ws
		return &fakeCardReader{card: card}
	}

	h := NewCardTaskDecomposeHandlers(cardsFactory, repoFor).
		WithAuthorizer(fakeAuthorizer{allow: map[string]bool{"acme-api->BACK-END": true}})

	reqBody, err := json.Marshal(ctDecomposeReq{CardID: "CD-2131", WorkspaceID: "BACK-END"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.decompose", bytes.NewReader(reqBody))
	req.Header.Set("X-Ukar-Workspace", "acme-api")
	w := httptest.NewRecorder()

	h.handleDecompose(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	if len(acmeApi.saved) != 0 {
		t.Fatalf("expected 0 tasks saved in actor workspace acme-api, got %d", len(acmeApi.saved))
	}
	tasks, err := backEnd.ListByCard(context.Background(), "CD-2131")
	if err != nil {
		t.Fatalf("ListByCard: %v", err)
	}
	if len(tasks) != len(card.Criteria) {
		t.Fatalf("expected %d decomposed tasks in BACK-END, got %d", len(card.Criteria), len(tasks))
	}
	if factoryCalledWith != "BACK-END" {
		t.Fatalf("card was read from workspace %q, want BACK-END (the target, not the actor)", factoryCalledWith)
	}
}

func TestCardTaskDecomposeHandlers_HandleDecompose_UnauthorizedTargetForbidden(t *testing.T) {
	acmeApi := &fakeCTStore{}
	otherGroup := &fakeCTStore{}
	repos := map[string]*fakeCTStore{"acme-api": acmeApi, "OTHER-GROUP": otherGroup}
	repoFor := func(ws string) domain.CardTaskRepository { return repos[ws] }
	cardsFactory := func(string) kanban.CardReader { return &fakeCardReader{card: kanban.Card{ID: "CD-9"}} }

	h := NewCardTaskDecomposeHandlers(cardsFactory, repoFor).
		WithAuthorizer(fakeAuthorizer{allow: map[string]bool{}})

	reqBody, err := json.Marshal(ctDecomposeReq{CardID: "CD-9", WorkspaceID: "OTHER-GROUP"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.decompose", bytes.NewReader(reqBody))
	req.Header.Set("X-Ukar-Workspace", "acme-api")
	w := httptest.NewRecorder()

	h.handleDecompose(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403, body = %s", w.Code, w.Body.String())
	}
	if len(otherGroup.saved) != 0 {
		t.Fatalf("expected no task saved into unauthorized target, got %d", len(otherGroup.saved))
	}
}

func TestCardTaskDecomposeHandlers_HandleDecompose_SameWorkspaceDefaultCompat(t *testing.T) {
	backEnd := &fakeCTStore{}
	repoFor := func(string) domain.CardTaskRepository { return backEnd }
	card := kanban.Card{ID: "CD-2131", Criteria: []kanban.Criterion{{Description: "AC1"}}}
	cardsFactory := func(string) kanban.CardReader { return &fakeCardReader{card: card} }

	h := NewCardTaskDecomposeHandlers(cardsFactory, repoFor) // no authorizer wired (legacy/back-compat)

	reqBody, err := json.Marshal(ctDecomposeReq{CardID: "CD-2131"}) // no workspace_id
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.decompose", bytes.NewReader(reqBody))
	req.Header.Set("X-Ukar-Workspace", "BACK-END")
	w := httptest.NewRecorder()

	h.handleDecompose(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	if len(backEnd.saved) != 1 {
		t.Fatalf("expected 1 task saved, got %d", len(backEnd.saved))
	}
}

func TestCardTaskDecomposeHandlers_HandleDecompose_UnresolvableActorFailsClosed(t *testing.T) {
	t.Setenv("UKAR_WORKSPACE_ID", "") // ensure no boot fallback resolves the actor
	backEnd := &fakeCTStore{}
	repoFor := func(string) domain.CardTaskRepository { return backEnd }
	cardsFactory := func(string) kanban.CardReader {
		return &fakeCardReader{card: kanban.Card{ID: "CD-2131"}}
	}

	h := NewCardTaskDecomposeHandlers(cardsFactory, repoFor). // bootWorkspaceID from unset UKAR_WORKSPACE_ID env = ""
									WithAuthorizer(fakeAuthorizer{allow: map[string]bool{"->BACK-END": true}})

	reqBody, err := json.Marshal(ctDecomposeReq{CardID: "CD-2131", WorkspaceID: "BACK-END"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.decompose", bytes.NewReader(reqBody))
	// deliberately no X-Ukar-Workspace header
	w := httptest.NewRecorder()

	h.handleDecompose(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (fail-closed), body = %s", w.Code, w.Body.String())
	}
	if len(backEnd.saved) != 0 {
		t.Fatalf("expected no task saved with unresolvable actor, got %d", len(backEnd.saved))
	}
}
