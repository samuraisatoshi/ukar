package httpapi_test

// CD-721: cross-workspace scoping tests for card-move and board-view.
// Verifies that X-Ukar-Workspace header routes both handlers to the correct
// workspace factory instead of the boot-time singleton.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// ---------------------------------------------------------------------------
// Workspace-keyed fakes for card-move / board-view
// ---------------------------------------------------------------------------

// wsCardSvc is a CardSvc that only succeeds for the workspace it was created
// for; any Move on an unknown card returns ErrNotFound.
type wsCardSvc struct {
	workspaceID string
	cardID      string
}

func (s *wsCardSvc) Create(_ context.Context, _, id, title, _ string, _ kanban.Priority, _ []kanban.Criterion) (kanban.Card, error) {
	return kanban.Card{ID: id, Title: title}, nil
}
func (s *wsCardSvc) Move(_ context.Context, id string, _ kanban.CardStatus) error {
	if id == s.cardID {
		return nil
	}
	return kanban.ErrNotFound
}
func (s *wsCardSvc) MoveForced(_ context.Context, id string) error {
	if id == s.cardID {
		return nil
	}
	return kanban.ErrNotFound
}
func (s *wsCardSvc) Assign(context.Context, string, string) error       { return nil }
func (s *wsCardSvc) AssignSprint(context.Context, string, string) error { return nil }
func (s *wsCardSvc) AssignEpic(context.Context, string, string) error   { return nil }
func (s *wsCardSvc) AddCriterion(context.Context, string, string) error { return nil }
func (s *wsCardSvc) MeetCriterion(context.Context, string, int) error   { return nil }
func (s *wsCardSvc) SetGitState(context.Context, string, kanban.GitPhase, string) error {
	return nil
}
func (s *wsCardSvc) DependsOn(context.Context, string, string) error        { return nil }
func (s *wsCardSvc) RemoveDependency(context.Context, string, string) error { return nil }
func (s *wsCardSvc) FieldGet(_ context.Context, _, _ string) (interface{}, error) {
	return nil, nil
}
func (s *wsCardSvc) FieldSet(context.Context, string, string, string) error { return nil }
func (s *wsCardSvc) ArrayOp(_ context.Context, _, _, _, _ string, _ int) error {
	return nil
}
func (s *wsCardSvc) Transpile(_ context.Context, _, _ string, _ bool) (interface{}, error) {
	return nil, nil
}
func (s *wsCardSvc) List(_ context.Context, _ kanban.CardFilter) ([]kanban.Card, error) {
	return nil, nil
}
func (s *wsCardSvc) Update(_ context.Context, _, _, _ string, _ kanban.Priority) error {
	return nil
}
func (s *wsCardSvc) Delete(_ context.Context, _ string) error       { return nil }
func (s *wsCardSvc) ScopeDoc(_ context.Context, _, _ string) error  { return nil }
func (s *wsCardSvc) Close(_ context.Context, _ string) error        { return nil }
func (s *wsCardSvc) BlockedBy(_ context.Context, _, _ string) error { return nil }
func (s *wsCardSvc) Unblock(_ context.Context, _, _ string) error   { return nil }
func (s *wsCardSvc) Brief(_ context.Context, _ string) (kanban.Card, error) {
	return kanban.Card{}, nil
}

// wsBoardSvc is a BoardSvc that returns populated columns only for the
// workspace it was created for; other workspaces return empty columns.
type wsBoardSvc struct {
	workspaceID string
	column      kbapp.ColumnView
}

func (b *wsBoardSvc) View(_ context.Context, _ bool, wsID string) (kbapp.BoardView, error) {
	if wsID == b.workspaceID && b.column.Title != "" {
		return kbapp.BoardView{
			Workspace: b.workspaceID,
			Columns:   []kbapp.ColumnView{b.column},
		}, nil
	}
	return kbapp.BoardView{Workspace: wsID, Columns: []kbapp.ColumnView{}}, nil
}
func (b *wsBoardSvc) WIP(context.Context, string) ([]kbapp.WIPColumn, error) { return nil, nil }
func (b *wsBoardSvc) Statistics(context.Context) (kbapp.Stats, error)        { return kbapp.Stats{}, nil }

// ---------------------------------------------------------------------------
// Server builder for CD-721 cross-workspace tests
// ---------------------------------------------------------------------------

// buildKanbanWSScopingServer creates a KanbanHandlers server whose card/board
// factories are keyed by workspace: bootWS has no relevant card/board; targetWS
// has cardID and a non-empty board column.
func buildKanbanWSScopingServer(t *testing.T, bootWS, targetWS, cardID string) *httptest.Server {
	t.Helper()

	cardSvcsByWS := map[string]*wsCardSvc{
		targetWS: {workspaceID: targetWS, cardID: cardID},
		// boot: empty svc — Move on cardID returns ErrNotFound
		bootWS: {workspaceID: bootWS, cardID: ""},
	}
	boardSvcsByWS := map[string]*wsBoardSvc{
		targetWS: {
			workspaceID: targetWS,
			column: kbapp.ColumnView{
				Status: kanban.StatusBacklog,
				Title:  "Backlog",
				Cards:  []kanban.Card{{ID: cardID, WorkspaceID: targetWS}},
			},
		},
		bootWS: {workspaceID: bootWS},
	}

	d := httpapi.KanbanDeps{
		WorkspaceID: bootWS,
		// Boot-time singletons — will be ignored when factories are wired.
		Card:    cardSvcsByWS[bootWS],
		Board:   boardSvcsByWS[bootWS],
		Sprint:  fakeSprintSvc{},
		Epic:    fakeEpicSvc{},
		Gov:     fakeGovSvc{},
		Cards:   fakeCardReader{},
		Sprints: fakeSprintRepo{},
		Epics:   fakeEpicRepo{},
		CardFactory: func(ws string) httpapi.CardSvc {
			if svc, ok := cardSvcsByWS[ws]; ok {
				return svc
			}
			return &wsCardSvc{workspaceID: ws}
		},
		BoardFactory: func(ws string) httpapi.BoardSvc {
			if svc, ok := boardSvcsByWS[ws]; ok {
				return svc
			}
			return &wsBoardSvc{workspaceID: ws}
		},
	}

	mux := http.NewServeMux()
	httpapi.NewKanbanHandlers(d).Register(mux)
	return httptest.NewServer(mux)
}

// ---------------------------------------------------------------------------
// card-move: cross-workspace
// ---------------------------------------------------------------------------

// TestCardMove_CrossWorkspace_WithHeader: X-Ukar-Workspace routes card-move to
// targetWS factory where the card exists → 200.
func TestCardMove_CrossWorkspace_WithHeader(t *testing.T) {
	t.Parallel()
	const bootWS, targetWS, cardID = "WS-BOOT", "WS-TARGET", "CD-721-X"
	srv := buildKanbanWSScopingServer(t, bootWS, targetWS, cardID)
	defer srv.Close()

	body := `{"id":"CD-721-X","to":"grooming"}`
	resp := postWithHeader(t, srv.URL+"/tools/kanban.card-move", body, "X-Ukar-Workspace", targetWS)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("card-move with header: want 200, got %d (factory not routing to %s)", resp.StatusCode, targetWS)
	}
}

// TestCardMove_BootWorkspace_CardNotInTarget: without header, falls back to
// boot workspace; card exists only in targetWS → 404.
func TestCardMove_BootWorkspace_CardNotInTarget(t *testing.T) {
	t.Parallel()
	const bootWS, targetWS, cardID = "WS-BOOT", "WS-TARGET", "CD-721-X"
	srv := buildKanbanWSScopingServer(t, bootWS, targetWS, cardID)
	defer srv.Close()

	body := `{"id":"CD-721-X","to":"grooming"}`
	resp := postWithHeader(t, srv.URL+"/tools/kanban.card-move", body, "", "")
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("card-move without header: want 404 (card not in boot WS), got %d", resp.StatusCode)
	}
}

// TestCardMove_ExplicitWorkspaceInBody: workspace_id in body wins over header;
// card lives in targetWS and body specifies targetWS → 200.
func TestCardMove_ExplicitWorkspaceInBody(t *testing.T) {
	t.Parallel()
	const bootWS, targetWS, cardID = "WS-BOOT", "WS-TARGET", "CD-721-X"
	srv := buildKanbanWSScopingServer(t, bootWS, targetWS, cardID)
	defer srv.Close()

	body := `{"id":"CD-721-X","to":"grooming","workspace_id":"WS-TARGET"}`
	// header points at boot, but body wins
	resp := postWithHeader(t, srv.URL+"/tools/kanban.card-move", body, "X-Ukar-Workspace", bootWS)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("card-move with explicit body workspace_id: want 200, got %d", resp.StatusCode)
	}
}

// ---------------------------------------------------------------------------
// board-view: cross-workspace
// ---------------------------------------------------------------------------

// TestBoardView_CrossWorkspace_WithHeader: X-Ukar-Workspace routes board-view
// to targetWS factory; board has one column with a card → Columns non-empty.
func TestBoardView_CrossWorkspace_WithHeader(t *testing.T) {
	t.Parallel()
	const bootWS, targetWS, cardID = "WS-BOOT", "WS-TARGET", "CD-721-X"
	srv := buildKanbanWSScopingServer(t, bootWS, targetWS, cardID)
	defer srv.Close()

	body := `{"include_done":false}`
	resp := postWithHeader(t, srv.URL+"/tools/kanban.board-view", body, "X-Ukar-Workspace", targetWS)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("board-view with header: want 200, got %d", resp.StatusCode)
	}
	var view kbapp.BoardView
	if err := json.NewDecoder(resp.Body).Decode(&view); err != nil {
		t.Fatalf("decode board view: %v", err)
	}
	if len(view.Columns) == 0 {
		t.Errorf("board-view with header: want non-empty Columns for %s, got []", targetWS)
	}
}

// TestBoardView_BootWorkspace_EmptyColumns: without header, boot workspace has
// no columns defined in our fake → Columns empty.
func TestBoardView_BootWorkspace_EmptyColumns(t *testing.T) {
	t.Parallel()
	const bootWS, targetWS, cardID = "WS-BOOT", "WS-TARGET", "CD-721-X"
	srv := buildKanbanWSScopingServer(t, bootWS, targetWS, cardID)
	defer srv.Close()

	body := `{"include_done":false}`
	resp := postWithHeader(t, srv.URL+"/tools/kanban.board-view", body, "", "")
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("board-view without header: want 200, got %d", resp.StatusCode)
	}
	var view kbapp.BoardView
	if err := json.NewDecoder(resp.Body).Decode(&view); err != nil {
		t.Fatalf("decode board view: %v", err)
	}
	if len(view.Columns) != 0 {
		t.Errorf("board-view without header: want empty Columns for boot WS, got %d cols", len(view.Columns))
	}
}

// TestBoardView_HeaderAndBodyAgree_TargetWS: when both X-Ukar-Workspace header
// and body workspace_id agree on targetWS, board-view returns populated columns.
func TestBoardView_HeaderAndBodyAgree_TargetWS(t *testing.T) {
	t.Parallel()
	const bootWS, targetWS, cardID = "WS-BOOT", "WS-TARGET", "CD-721-X"
	srv := buildKanbanWSScopingServer(t, bootWS, targetWS, cardID)
	defer srv.Close()

	body := `{"include_done":false,"workspace_id":"WS-TARGET"}`
	resp := postWithHeader(t, srv.URL+"/tools/kanban.board-view", body, "X-Ukar-Workspace", targetWS)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("board-view header+body targetWS: want 200, got %d", resp.StatusCode)
	}
	var view kbapp.BoardView
	if err := json.NewDecoder(resp.Body).Decode(&view); err != nil {
		t.Fatalf("decode board view: %v", err)
	}
	if len(view.Columns) == 0 {
		t.Errorf("board-view header+body targetWS: want non-empty Columns, got []")
	}
}
