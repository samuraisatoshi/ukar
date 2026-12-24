package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// ---------------------------------------------------------------------------
// Fakes implementing the httpapi service ports.
// ---------------------------------------------------------------------------

type fakeCardSvc struct {
	err   error
	view  interface{}
	cards []kanban.Card // when nil, List keeps its legacy return-nil behavior
}

func (f fakeCardSvc) Create(_ context.Context, _, id, title, _ string, _ kanban.Priority, _ []kanban.Criterion) (kanban.Card, error) {
	return kanban.Card{ID: id, Title: title, Status: kanban.StatusBacklog}, f.err
}
func (f fakeCardSvc) Move(context.Context, string, kanban.CardStatus) error { return f.err }
func (f fakeCardSvc) MoveForced(context.Context, string) error              { return f.err }
func (f fakeCardSvc) Assign(context.Context, string, string) error          { return f.err }
func (f fakeCardSvc) AssignSprint(context.Context, string, string) error    { return f.err }
func (f fakeCardSvc) AssignEpic(context.Context, string, string) error      { return f.err }
func (f fakeCardSvc) AddCriterion(context.Context, string, string) error    { return f.err }
func (f fakeCardSvc) MeetCriterion(context.Context, string, int) error      { return f.err }
func (f fakeCardSvc) SetGitState(context.Context, string, kanban.GitPhase, string) error {
	return f.err
}
func (f fakeCardSvc) DependsOn(context.Context, string, string) error        { return f.err }
func (f fakeCardSvc) RemoveDependency(context.Context, string, string) error { return f.err }
func (f fakeCardSvc) FieldGet(_ context.Context, _, _ string) (interface{}, error) {
	return nil, f.err
}
func (f fakeCardSvc) FieldSet(context.Context, string, string, string) error    { return f.err }
func (f fakeCardSvc) ArrayOp(_ context.Context, _, _, _, _ string, _ int) error { return f.err }
func (f fakeCardSvc) Transpile(_ context.Context, _, _ string, _ bool) (interface{}, error) {
	return f.view, f.err
}
func (f fakeCardSvc) List(_ context.Context, filter kanban.CardFilter) ([]kanban.Card, error) {
	if f.cards == nil {
		return nil, f.err
	}
	out := make([]kanban.Card, 0, len(f.cards))
	for _, c := range f.cards {
		if filter.Status != "" && c.Status != filter.Status {
			continue
		}
		if !filter.IncludeDone && (c.Status == kanban.StatusDone || c.Status == kanban.StatusDiscarded) {
			continue
		}
		out = append(out, c)
		if filter.Limit > 0 && len(out) >= filter.Limit {
			break
		}
	}
	return out, f.err
}

func (f fakeCardSvc) Update(_ context.Context, _, _, _ string, _ kanban.Priority) error {
	return f.err
}
func (f fakeCardSvc) Delete(_ context.Context, _ string) error       { return f.err }
func (f fakeCardSvc) ScopeDoc(_ context.Context, _, _ string) error  { return f.err }
func (f fakeCardSvc) Close(_ context.Context, _ string) error        { return f.err }
func (f fakeCardSvc) BlockedBy(_ context.Context, _, _ string) error { return f.err }
func (f fakeCardSvc) Unblock(_ context.Context, _, _ string) error   { return f.err }
func (f fakeCardSvc) Brief(_ context.Context, _ string) (kanban.Card, error) {
	return kanban.Card{}, f.err
}

type fakeSprintSvc struct{ err error }

func (f fakeSprintSvc) Create(_ context.Context, id, name, _ string, _ int) (kanban.Sprint, error) {
	return kanban.Sprint{ID: id, Name: name, Status: kanban.SprintPlanning}, f.err
}
func (f fakeSprintSvc) Get(_ context.Context, _ string) (kanban.Sprint, error) {
	return kanban.Sprint{}, f.err
}
func (f fakeSprintSvc) Activate(context.Context, string) error   { return f.err }
func (f fakeSprintSvc) Close(context.Context, string) error      { return f.err }
func (f fakeSprintSvc) Cancel(_ context.Context, _ string) error { return f.err }
func (f fakeSprintSvc) Backlog(_ context.Context, _ string) ([]kanban.Card, error) {
	return nil, f.err
}
func (f fakeSprintSvc) Update(_ context.Context, _ string, _, _ *string, _ *int) error { return f.err }
func (f fakeSprintSvc) Swap(_ context.Context, _, _, _, _ string) error                { return f.err }
func (f fakeSprintSvc) Fork(_ context.Context, _, _, _, _, _ string) (kbapp.ForkResult, error) {
	return kbapp.ForkResult{}, f.err
}
func (f fakeSprintSvc) AddInvariant(_ context.Context, _, _ string) error    { return f.err }
func (f fakeSprintSvc) RemoveInvariant(_ context.Context, _, _ string) error { return f.err }
func (f fakeSprintSvc) Replan(_ context.Context, _ string) (kbapp.ReplanResult, error) {
	return kbapp.ReplanResult{}, f.err
}
func (f fakeSprintSvc) Metrics(_ context.Context, _ string) (kbapp.SprintMetrics, error) {
	return kbapp.SprintMetrics{}, f.err
}

type fakeEpicSvc struct{ err error }

func (f fakeEpicSvc) Create(_ context.Context, id, title, _ string, _ kanban.Priority) (kanban.Epic, error) {
	return kanban.Epic{ID: id, Title: title, Status: kanban.EpicBacklog}, f.err
}
func (f fakeEpicSvc) Get(_ context.Context, _ string) (kanban.Epic, error) {
	return kanban.Epic{}, f.err
}
func (f fakeEpicSvc) Start(context.Context, string) error         { return f.err }
func (f fakeEpicSvc) Pause(context.Context, string) error         { return f.err }
func (f fakeEpicSvc) Complete(context.Context, string) error      { return f.err }
func (f fakeEpicSvc) Approve(context.Context, string, bool) error { return f.err }
func (f fakeEpicSvc) Update(_ context.Context, _, _, _ string, _ kanban.Priority) error {
	return f.err
}
func (f fakeEpicSvc) Delete(_ context.Context, _ string) error { return f.err }

type fakeGovSvc struct{ err error }

func (f fakeGovSvc) NextStep(context.Context, string) (kanban.Action, error) {
	return kanban.Action{Intent: "groom", ToStatus: kanban.StatusGrooming}, f.err
}
func (f fakeGovSvc) Validate(_ context.Context, _ string) (kanban.Action, error) {
	return kanban.Action{}, f.err
}
func (f fakeGovSvc) Policies(_ context.Context) ([]kanban.Policy, error) { return nil, f.err }
func (f fakeGovSvc) ListGates(_ context.Context, _ string) ([]kanban.Gate, error) {
	return nil, f.err
}
func (f fakeGovSvc) RunGate(context.Context, string, string, string) error          { return f.err }
func (f fakeGovSvc) PassGate(context.Context, string, string, string, string) error { return f.err }
func (f fakeGovSvc) FailGate(context.Context, string, string, string, string) error { return f.err }
func (f fakeGovSvc) SkipGate(context.Context, string, string, string, string) error { return f.err }

type fakeBoardSvc struct{ err error }

func (f fakeBoardSvc) View(context.Context, bool, string) (kbapp.BoardView, error) {
	return kbapp.BoardView{Workspace: "ws"}, f.err
}
func (f fakeBoardSvc) WIP(context.Context, string) ([]kbapp.WIPColumn, error) { return nil, f.err }
func (f fakeBoardSvc) Statistics(context.Context) (kbapp.Stats, error)        { return kbapp.Stats{}, f.err }

// minimal read ports
type fakeCardReader struct{ err error }

func (f fakeCardReader) GetCard(_ context.Context, id string) (kanban.Card, error) {
	return kanban.Card{ID: id}, f.err
}
func (f fakeCardReader) ListCards(context.Context, kanban.CardFilter) ([]kanban.Card, error) {
	return nil, f.err
}

type fakeSprintRepo struct{}

func (fakeSprintRepo) GetSprint(context.Context, string) (kanban.Sprint, error) {
	return kanban.Sprint{}, nil
}
func (fakeSprintRepo) ListSprints(context.Context) ([]kanban.Sprint, error) { return nil, nil }
func (fakeSprintRepo) ListSprintsFiltered(context.Context, kanban.SprintStatus, string, int, int) ([]kanban.Sprint, int, error) {
	return nil, 0, nil
}
func (fakeSprintRepo) SaveSprint(context.Context, kanban.Sprint) error      { return nil }
func (fakeSprintRepo) AddDependency(context.Context, string, string) error { return nil }
func (fakeSprintRepo) RemoveDependency(context.Context, string, string) error { return nil }
func (fakeSprintRepo) AddInvariant(context.Context, string, string) error     { return nil }
func (fakeSprintRepo) RemoveInvariant(context.Context, string, string) error  { return nil }

type fakeEpicRepo struct{}

func (fakeEpicRepo) GetEpic(context.Context, string) (kanban.Epic, error) { return kanban.Epic{}, nil }
func (fakeEpicRepo) ListEpics(context.Context) ([]kanban.Epic, error)     { return nil, nil }
func (fakeEpicRepo) SaveEpic(context.Context, kanban.Epic) error          { return nil }
func (fakeEpicRepo) DeleteEpic(context.Context, string) error             { return nil }
func (fakeEpicRepo) CountByStatus(context.Context, kanban.EpicStatus) (int, error) {
	return 0, nil
}

func newServer(card kanban.CardReader, cardSvc httpapi.CardSvc, sprintSvc httpapi.SprintSvc,
	epicSvc httpapi.EpicSvc, govSvc httpapi.GovSvc, boardSvc httpapi.BoardSvc) *httptest.Server {
	h := httpapi.NewKanbanHandlers(httpapi.KanbanDeps{
		Card: cardSvc, Sprint: sprintSvc, Epic: epicSvc, Gov: govSvc, Board: boardSvc,
		Cards: card, Sprints: fakeSprintRepo{}, Epics: fakeEpicRepo{},
	})
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

func post(t *testing.T, url, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(url, "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("post %s: %v", url, err)
	}
	return resp
}

func TestKanbanRoutesHappyPaths(t *testing.T) {
	srv := newServer(fakeCardReader{}, fakeCardSvc{}, fakeSprintSvc{}, fakeEpicSvc{}, fakeGovSvc{}, fakeBoardSvc{})
	defer srv.Close()

	cases := []struct{ path, body string }{
		{"/tools/kanban.card-create", `{"workspace_id":"ws-1","id":"CD-1","title":"T","priority":"high"}`},
		{"/tools/kanban.card-move", `{"id":"CD-1","to":"grooming"}`},
		{"/tools/kanban.board-view", `{"include_done":false}`},
		// CT-743-1: sprint-create now requires workspace_id (or X-Ukar-Workspace header) + goal
		{"/tools/kanban.sprint-create", `{"workspace_id":"ws-1","id":"SP-1","name":"S1","goal":"deliver features"}`},
		{"/tools/kanban.epic-start", `{"id":"EP-1"}`},
		{"/tools/kanban.next-step", `{"card_id":"CD-1"}`},
		{"/tools/kanban.gate-run", `{"card_id":"CD-1","phase":"doing","name":"build"}`},
	}
	for _, c := range cases {
		resp := post(t, srv.URL+c.path, c.body)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s: want 200, got %d", c.path, resp.StatusCode)
		}
		resp.Body.Close()
	}
}

func TestKanbanRoutesErrorMapping(t *testing.T) {
	srv := newServer(
		fakeCardReader{},
		fakeCardSvc{err: kanban.ErrInvalidTransition},
		fakeSprintSvc{err: kanban.ErrInvalidTransition},
		fakeEpicSvc{err: kanban.ErrApprovalRequired},
		fakeGovSvc{err: kanban.ErrGateNotMet},
		fakeBoardSvc{},
	)
	defer srv.Close()

	cases := []struct {
		path, body string
		want       int
	}{
		{"/tools/kanban.card-move", `{"id":"CD-1","to":"done"}`, http.StatusUnprocessableEntity},
		{"/tools/kanban.sprint-activate", `{"id":"SP-1"}`, http.StatusUnprocessableEntity},
		{"/tools/kanban.epic-approve", `{"id":"EP-1","by_human":false}`, http.StatusUnprocessableEntity},
		{"/tools/kanban.gate-pass", `{"card_id":"CD-1","phase":"doing","name":"build","evidence":"x"}`, http.StatusUnprocessableEntity},
		// malformed JSON -> 400
		{"/tools/kanban.card-move", `{`, http.StatusBadRequest},
		// missing required -> 400
		{"/tools/kanban.card-move", `{"id":""}`, http.StatusBadRequest},
	}
	for _, c := range cases {
		resp := post(t, srv.URL+c.path, c.body)
		if resp.StatusCode != c.want {
			t.Errorf("%s: want %d, got %d", c.path, c.want, resp.StatusCode)
		}
		// No-secret-leak: error bodies must not contain credential-like tokens.
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		resp.Body.Close()
		low := strings.ToLower(buf.String())
		if strings.Contains(low, "password") || strings.Contains(low, "postgres://") {
			t.Errorf("%s: error body leaked a secret: %s", c.path, buf.String())
		}
	}
}

func TestKanbanCardCreateEncodesCard(t *testing.T) {
	srv := newServer(fakeCardReader{}, fakeCardSvc{}, fakeSprintSvc{}, fakeEpicSvc{}, fakeGovSvc{}, fakeBoardSvc{})
	defer srv.Close()
	resp := post(t, srv.URL+"/tools/kanban.card-create", `{"workspace_id":"ws-1","id":"CD-9","title":"Hello","priority":"high"}`)
	defer resp.Body.Close()
	var c kanban.Card
	if err := json.NewDecoder(resp.Body).Decode(&c); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if c.ID != "CD-9" || c.Title != "Hello" {
		t.Errorf("unexpected card: %+v", c)
	}
}

func TestHandleCardCreate_MissingWorkspaceID(t *testing.T) {
	srv := newServer(fakeCardReader{}, fakeCardSvc{}, fakeSprintSvc{}, fakeEpicSvc{}, fakeGovSvc{}, fakeBoardSvc{})
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.card-create", `{"id":"CD-1","title":"T"}`)
	defer resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Errorf("want 400, got %d", resp.StatusCode)
	}
}

func TestHandleCardCreate_Conflict(t *testing.T) {
	srv := newServer(fakeCardReader{}, fakeCardSvc{err: kanban.ErrCardAlreadyExists}, fakeSprintSvc{}, fakeEpicSvc{}, fakeGovSvc{}, fakeBoardSvc{})
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.card-create", `{"workspace_id":"ws-1","id":"CD-1","title":"T"}`)
	defer resp.Body.Close()
	if resp.StatusCode != 409 {
		t.Errorf("want 409, got %d", resp.StatusCode)
	}
}

func TestCardList_Limit_TruncatesResults(t *testing.T) {
	cards := []kanban.Card{
		{ID: "CD-1", Status: kanban.StatusBacklog},
		{ID: "CD-2", Status: kanban.StatusBacklog},
		{ID: "CD-3", Status: kanban.StatusBacklog},
	}
	srv := newServer(fakeCardReader{}, fakeCardSvc{cards: cards}, fakeSprintSvc{}, fakeEpicSvc{}, fakeGovSvc{}, fakeBoardSvc{})
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.card-list", `{"workspace_id":"ws-1","limit":2}`)
	defer resp.Body.Close()
	var body struct {
		Cards []kanban.Card `json:"cards"`
		Total int           `json:"total"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Total != 2 {
		t.Errorf("total: want 2, got %d", body.Total)
	}
}

func TestCardList_ExcludedDoneFlag_SetWhenOmitting(t *testing.T) {
	cards := []kanban.Card{
		{ID: "CD-1", Status: kanban.StatusBacklog},
		{ID: "CD-2", Status: kanban.StatusDone},
	}
	srv := newServer(fakeCardReader{}, fakeCardSvc{cards: cards}, fakeSprintSvc{}, fakeEpicSvc{}, fakeGovSvc{}, fakeBoardSvc{})
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.card-list", `{"workspace_id":"ws-1"}`)
	defer resp.Body.Close()
	var body struct {
		ExcludedDoneDiscarded bool `json:"excluded_done_discarded"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !body.ExcludedDoneDiscarded {
		t.Error("excluded_done_discarded: want true, got false")
	}
}

func TestCardList_ExcludedDoneFlag_FalseWhenNoneOmitted(t *testing.T) {
	cards := []kanban.Card{
		{ID: "CD-1", Status: kanban.StatusBacklog},
	}
	srv := newServer(fakeCardReader{}, fakeCardSvc{cards: cards}, fakeSprintSvc{}, fakeEpicSvc{}, fakeGovSvc{}, fakeBoardSvc{})
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.card-list", `{"workspace_id":"ws-1"}`)
	defer resp.Body.Close()
	var body struct {
		ExcludedDoneDiscarded bool `json:"excluded_done_discarded"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.ExcludedDoneDiscarded {
		t.Error("excluded_done_discarded: want false, got true")
	}
}
