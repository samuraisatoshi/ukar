package httpapi_test

// kanban_ws_create_test.go — CT-743-1 / EP-074 write-path workspace resolver.
//
// Verifies the fail-closed contract for CREATE handlers:
//   - card-create, epic-create, sprint-create with NO workspace_id AND NO
//     X-Ukar-Workspace header → 400 (never silently create in boot workspace)
//   - same handlers WITH X-Ukar-Workspace header → 200 (header alone is sufficient)
//
// Uses existing fakeXxxSvc / fakeXxxRepo stubs from kanban_test.go and the
// postWithHeader helper from kanbanintel_wsscoping_test.go.

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// newWSCreateServer builds a KanbanHandlers server with workspace-scoped
// factories wired. All factories return success stubs so workspace resolution
// is the only variable under test.
func newWSCreateServer(t *testing.T) *httptest.Server {
	t.Helper()
	const bootWS = "WS-BOOT"
	d := httpapi.KanbanDeps{
		WorkspaceID: bootWS,
		// Singleton fallbacks (used when factories are nil or ws is unresolved).
		Card:    fakeCardSvc{},
		Sprint:  fakeSprintSvc{},
		Epic:    fakeEpicSvc{},
		Gov:     fakeGovSvc{},
		Board:   fakeBoardSvc{},
		Cards:   fakeCardReader{},
		Sprints: fakeSprintRepo{},
		Epics:   fakeEpicRepo{},
		// Workspace-scoped factories — always return success stubs.
		CardFactory: func(_ string) httpapi.CardSvc {
			return fakeCardSvc{}
		},
		EpicFactory: func(_ string) httpapi.EpicSvc {
			return fakeEpicSvc{}
		},
		SprintFactory: func(_ string) httpapi.SprintSvc {
			return fakeSprintSvc{}
		},
	}
	mux := http.NewServeMux()
	httpapi.NewKanbanHandlers(d).Register(mux)
	return httptest.NewServer(mux)
}

// ---------------------------------------------------------------------------
// card-create
// ---------------------------------------------------------------------------

// TestCreateCard_NoWSAndNoHeader: card-create without workspace_id and without
// X-Ukar-Workspace header must be rejected with 400 — fail-closed write path.
func TestCreateCard_NoWSAndNoHeader(t *testing.T) {
	t.Parallel()
	srv := newWSCreateServer(t)
	defer srv.Close()

	resp := postWithHeader(t, srv.URL+"/tools/kanban.card-create",
		`{"id":"CD-743","title":"Test card"}`, "", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("card-create no ws no header: want 400, got %d", resp.StatusCode)
	}
}

// TestCreateCard_WithHeader: card-create with X-Ukar-Workspace header and no
// workspace_id in body must succeed — header alone resolves the workspace.
func TestCreateCard_WithHeader(t *testing.T) {
	t.Parallel()
	srv := newWSCreateServer(t)
	defer srv.Close()

	resp := postWithHeader(t, srv.URL+"/tools/kanban.card-create",
		`{"id":"CD-743","title":"Test card"}`, "X-Ukar-Workspace", "WS-TARGET")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("card-create with header: want 200, got %d", resp.StatusCode)
	}
}

// TestCreateCard_BodyWSWins: workspace_id in body wins even when header is absent.
func TestCreateCard_BodyWSWins(t *testing.T) {
	t.Parallel()
	srv := newWSCreateServer(t)
	defer srv.Close()

	resp := postWithHeader(t, srv.URL+"/tools/kanban.card-create",
		`{"workspace_id":"WS-EXPLICIT","id":"CD-743","title":"T"}`, "", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("card-create body ws wins: want 200, got %d", resp.StatusCode)
	}
}

// ---------------------------------------------------------------------------
// epic-create
// ---------------------------------------------------------------------------

// TestCreateEpic_NoWSAndNoHeader: epic-create without workspace must be
// rejected with 400 — no fallback to boot workspace allowed.
func TestCreateEpic_NoWSAndNoHeader(t *testing.T) {
	t.Parallel()
	srv := newWSCreateServer(t)
	defer srv.Close()

	resp := postWithHeader(t, srv.URL+"/tools/kanban.epic-create",
		`{"id":"EP-743","title":"Epic title"}`, "", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("epic-create no ws no header: want 400, got %d", resp.StatusCode)
	}
}

// TestCreateEpic_WithHeader: epic-create with X-Ukar-Workspace header must
// succeed — the header's workspace is used instead of the boot workspace.
func TestCreateEpic_WithHeader(t *testing.T) {
	t.Parallel()
	srv := newWSCreateServer(t)
	defer srv.Close()

	resp := postWithHeader(t, srv.URL+"/tools/kanban.epic-create",
		`{"id":"EP-743","title":"Epic title"}`, "X-Ukar-Workspace", "WS-TARGET")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("epic-create with header: want 200, got %d", resp.StatusCode)
	}
}

// ---------------------------------------------------------------------------
// sprint-create
// ---------------------------------------------------------------------------

// TestCreateSprint_NoWSAndNoHeader: sprint-create with all required fields
// (id, name, goal) but without workspace → 400 (fail-closed write path).
func TestCreateSprint_NoWSAndNoHeader(t *testing.T) {
	t.Parallel()
	srv := newWSCreateServer(t)
	defer srv.Close()

	resp := postWithHeader(t, srv.URL+"/tools/kanban.sprint-create",
		`{"id":"SP-743","name":"Sprint","goal":"deliver features"}`, "", "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("sprint-create no ws no header: want 400, got %d", resp.StatusCode)
	}
}

// TestCreateSprint_WithHeader: sprint-create with X-Ukar-Workspace header must
// succeed and route to the header's workspace factory.
func TestCreateSprint_WithHeader(t *testing.T) {
	t.Parallel()
	srv := newWSCreateServer(t)
	defer srv.Close()

	resp := postWithHeader(t, srv.URL+"/tools/kanban.sprint-create",
		`{"id":"SP-743","name":"Sprint","goal":"deliver features"}`,
		"X-Ukar-Workspace", "WS-TARGET")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("sprint-create with header: want 200, got %d", resp.StatusCode)
	}
}
