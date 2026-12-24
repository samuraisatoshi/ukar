// CD-EPIC-ADVERSARIAL-GATE-T02: HTTP-level coverage of the pre-complete
// check wired into handleEpicComplete — the 3 AntagonistVerdict outcomes.
package kbhttp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	acapp "github.com/samuraisatoshi/ukar/internal/app/agentcontext"
	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentcontext"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type egClock struct{}

func (egClock) Now() time.Time { return time.Unix(1700000000, 0).UTC() }

// --- minimal fakes, local to this file ---

type egEpics struct{ epics map[string]kanban.Epic }

func (f *egEpics) GetEpic(_ context.Context, id string) (kanban.Epic, error) {
	e, ok := f.epics[id]
	if !ok {
		return kanban.Epic{}, kanban.ErrNotFound
	}
	return e, nil
}
func (f *egEpics) ListEpics(_ context.Context) ([]kanban.Epic, error)      { return nil, nil }
func (f *egEpics) SaveEpic(_ context.Context, _ kanban.Epic) error         { return nil }
func (f *egEpics) CountByStatus(_ context.Context, _ kanban.EpicStatus) (int, error) {
	return 0, nil
}
func (f *egEpics) DeleteEpic(_ context.Context, _ string) error { return nil }

type egCards struct{ cards map[string]kanban.Card }

func (f *egCards) GetCard(_ context.Context, id string) (kanban.Card, error) {
	c, ok := f.cards[id]
	if !ok {
		return kanban.Card{}, kanban.ErrNotFound
	}
	return c, nil
}
func (f *egCards) ListCards(_ context.Context, flt kanban.CardFilter) ([]kanban.Card, error) {
	out := make([]kanban.Card, 0)
	for _, c := range f.cards {
		if flt.EpicID != "" && c.EpicID != flt.EpicID {
			continue
		}
		out = append(out, c)
	}
	return out, nil
}

type egSprints struct{ sprints map[string]kanban.Sprint }

func (f *egSprints) GetSprint(_ context.Context, id string) (kanban.Sprint, error) {
	s, ok := f.sprints[id]
	if !ok {
		return kanban.Sprint{}, kanban.ErrNotFound
	}
	return s, nil
}
func (f *egSprints) ListSprints(_ context.Context) ([]kanban.Sprint, error)        { return nil, nil }
func (f *egSprints) ListSprintsFiltered(_ context.Context, _ kanban.SprintStatus, _ string, _, _ int) ([]kanban.Sprint, int, error) {
	return nil, 0, nil
}
func (f *egSprints) SaveSprint(_ context.Context, _ kanban.Sprint) error           { return nil }
func (f *egSprints) AddDependency(_ context.Context, _, _ string) error            { return nil }
func (f *egSprints) RemoveDependency(_ context.Context, _, _ string) error         { return nil }
func (f *egSprints) AddInvariant(_ context.Context, _, _ string) error             { return nil }
func (f *egSprints) RemoveInvariant(_ context.Context, _, _ string) error          { return nil }

type egArtifactRepo struct{ byEpic map[string][]string }

func (f *egArtifactRepo) RecordArtifacts(_ context.Context, _, _ string, _ []string, _ time.Time) error {
	return nil
}
func (f *egArtifactRepo) ListByCard(_ context.Context, _ string) ([]string, error) { return nil, nil }
func (f *egArtifactRepo) ListByEpic(_ context.Context, epicID string) ([]string, error) {
	return f.byEpic[epicID], nil
}

var _ domain.ArtifactRepository = (*egArtifactRepo)(nil)

type egInferenceSpy struct{ response string }

func (s *egInferenceSpy) Complete(_ context.Context, _ inference.CompletionRequest) (string, error) {
	return s.response, nil
}

// egEpicSvc stubs EpicSvc.Complete only — every other method panics if hit,
// so an unexpected call fails loudly rather than silently.
type egEpicSvc struct{ EpicSvc }

func (egEpicSvc) Complete(_ context.Context, _ string) error { return nil }

func newEpicGateTestHandlers(antagonistResp string) (*KanbanHandlers, *egArtifactRepo) {
	epics := &egEpics{epics: map[string]kanban.Epic{"EP-1": {ID: "EP-1", Title: "Test epic"}}}
	cards := &egCards{cards: map[string]kanban.Card{
		"CD-1": {ID: "CD-1", EpicID: "EP-1", SprintID: "SP-1"},
	}}
	sprints := &egSprints{sprints: map[string]kanban.Sprint{
		"SP-1": {ID: "SP-1", Invariants: []string{"suportar múltiplos segmentos CPG"}},
	}}
	artifactRepo := &egArtifactRepo{byEpic: map[string][]string{"EP-1": {"internal/app/x.go"}}}
	ledger := acapp.NewLedgerService(artifactRepo, cards, egClock{})
	antagonist := kbapp.NewAntagonistService(&egInferenceSpy{response: antagonistResp})
	gateSvc := kbapp.NewEpicAdversarialGateService(epics, cards, sprints, ledger, antagonist)

	return &KanbanHandlers{d: KanbanDeps{
		WorkspaceID: "WS-1",
		EpicFactory: func(string) EpicSvc { return egEpicSvc{} },
		EpicGateFactory: func(string) *kbapp.EpicAdversarialGateService {
			return gateSvc
		},
	}}, artifactRepo
}

func postEpicComplete(h *KanbanHandlers, epicID string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/tools/kanban.epic-complete",
		bytes.NewBufferString(`{"id":"`+epicID+`"}`))
	rec := httptest.NewRecorder()
	h.handleEpicComplete(rec, req)
	return rec
}

func TestEpicComplete_AdversarialGate_Refuted_Blocks(t *testing.T) {
	h, _ := newEpicGateTestHandlers(`{"refuted":true,"findings":["hardcode de industry enum"],"confidence":0.9}`)
	rec := postEpicComplete(h, "EP-1")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want 422, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestEpicComplete_AdversarialGate_NotRefuted_Proceeds(t *testing.T) {
	h, _ := newEpicGateTestHandlers(`{"refuted":false,"findings":[],"confidence":0.8}`)
	rec := postEpicComplete(h, "EP-1")
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestEpicComplete_AdversarialGate_Indeterminate_FailsOpen(t *testing.T) {
	h, _ := newEpicGateTestHandlers(`not json at all`)
	rec := postEpicComplete(h, "EP-1")
	if rec.Code != http.StatusOK {
		t.Fatalf("indeterminate must fail-open (want 200), got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestEpicComplete_NoGateFactory_FailsOpen(t *testing.T) {
	h := &KanbanHandlers{d: KanbanDeps{
		WorkspaceID: "WS-1",
		EpicFactory: func(string) EpicSvc { return egEpicSvc{} },
	}}
	rec := postEpicComplete(h, "EP-1")
	if rec.Code != http.StatusOK {
		t.Fatalf("nil EpicGateFactory must fail-open (want 200), got %d: %s", rec.Code, rec.Body.String())
	}
}
