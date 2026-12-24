package httpapi_test

// CD-707: workspace-scoping tests for card-field-set, card-field-get,
// card-array-op and card-transpile.
//
// Verifies that X-Ukar-Workspace header routes all four handlers to the correct
// workspace factory via h.cardSvcFor — matching the canonic pattern already
// used by card-move (kanban_wsscoping_test.go).

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// ---------------------------------------------------------------------------
// Workspace-keyed fake CardSvc for field-ops
// ---------------------------------------------------------------------------

// fieldCardSvc is a workspace-scoped CardSvc where FieldGet/FieldSet/ArrayOp/
// Transpile return sentinel values keyed by the card owned by this workspace.
// Requests for unknown card IDs return ErrNotFound so tests can assert routing.
type fieldCardSvc struct {
	workspaceID string
	cardID      string
	// stored is the last value written via FieldSet (per-key store).
	stored map[string]string
}

func newFieldCardSvc(ws, card string) *fieldCardSvc {
	return &fieldCardSvc{workspaceID: ws, cardID: card, stored: make(map[string]string)}
}

func (s *fieldCardSvc) ownsCard(id string) bool { return id == s.cardID }

// -- field-ops (under test) --

func (s *fieldCardSvc) FieldGet(_ context.Context, id, key string) (interface{}, error) {
	if !s.ownsCard(id) {
		return nil, kanban.ErrNotFound
	}
	v, ok := s.stored[key]
	if !ok {
		return nil, kanban.ErrFieldNotFound
	}
	return v, nil
}

func (s *fieldCardSvc) FieldSet(_ context.Context, id, key, value string) error {
	if !s.ownsCard(id) {
		return kanban.ErrNotFound
	}
	s.stored[key] = value
	return nil
}

func (s *fieldCardSvc) ArrayOp(_ context.Context, id, _, op, _ string, _ int) error {
	if !s.ownsCard(id) {
		return kanban.ErrNotFound
	}
	if op != "add" && op != "remove" {
		return kanban.ErrInvalidArrayOp
	}
	return nil
}

func (s *fieldCardSvc) Transpile(_ context.Context, id, lens string, _ bool) (interface{}, error) {
	if !s.ownsCard(id) {
		return nil, kanban.ErrNotFound
	}
	if lens == "unknown" {
		return nil, kanban.ErrUnknownLens
	}
	return map[string]string{"ws": s.workspaceID, "lens": lens}, nil
}

// -- remaining CardSvc methods (noop) --

func (s *fieldCardSvc) Create(_ context.Context, _, id, title, _ string, _ kanban.Priority, _ []kanban.Criterion) (kanban.Card, error) {
	return kanban.Card{ID: id, Title: title}, nil
}
func (s *fieldCardSvc) Move(_ context.Context, _ string, _ kanban.CardStatus) error { return nil }
func (s *fieldCardSvc) MoveForced(_ context.Context, _ string) error                { return nil }
func (s *fieldCardSvc) Assign(context.Context, string, string) error                { return nil }
func (s *fieldCardSvc) AssignSprint(context.Context, string, string) error          { return nil }
func (s *fieldCardSvc) AssignEpic(context.Context, string, string) error            { return nil }
func (s *fieldCardSvc) AddCriterion(context.Context, string, string) error          { return nil }
func (s *fieldCardSvc) MeetCriterion(context.Context, string, int) error            { return nil }
func (s *fieldCardSvc) SetGitState(context.Context, string, kanban.GitPhase, string) error {
	return nil
}
func (s *fieldCardSvc) DependsOn(context.Context, string, string) error        { return nil }
func (s *fieldCardSvc) RemoveDependency(context.Context, string, string) error { return nil }
func (s *fieldCardSvc) List(_ context.Context, _ kanban.CardFilter) ([]kanban.Card, error) {
	return nil, nil
}
func (s *fieldCardSvc) Update(_ context.Context, _, _, _ string, _ kanban.Priority) error {
	return nil
}
func (s *fieldCardSvc) Delete(_ context.Context, _ string) error       { return nil }
func (s *fieldCardSvc) ScopeDoc(_ context.Context, _, _ string) error  { return nil }
func (s *fieldCardSvc) Close(_ context.Context, _ string) error        { return nil }
func (s *fieldCardSvc) BlockedBy(_ context.Context, _, _ string) error { return nil }
func (s *fieldCardSvc) Unblock(_ context.Context, _, _ string) error   { return nil }
func (s *fieldCardSvc) Brief(_ context.Context, _ string) (kanban.Card, error) {
	return kanban.Card{}, nil
}

// ---------------------------------------------------------------------------
// Server builder for CD-707 field-ops workspace-scoping tests
// ---------------------------------------------------------------------------

// buildFieldOpsServer creates a KanbanHandlers server whose CardFactory is keyed
// by workspace: bootWS owns no card, targetWS owns cardID.
// Returns the server and a direct reference to the targetWS svc for assertions.
func buildFieldOpsServer(t *testing.T, bootWS, targetWS, cardID string) (*httptest.Server, *fieldCardSvc) {
	t.Helper()

	bootSvc := newFieldCardSvc(bootWS, "") // owns no card
	targetSvc := newFieldCardSvc(targetWS, cardID)

	svcsByWS := map[string]*fieldCardSvc{
		bootWS:   bootSvc,
		targetWS: targetSvc,
	}

	d := httpapi.KanbanDeps{
		WorkspaceID: bootWS,
		Card:        bootSvc,
		Board:       &wsBoardSvc{workspaceID: bootWS},
		Sprint:      fakeSprintSvc{},
		Epic:        fakeEpicSvc{},
		Gov:         fakeGovSvc{},
		Cards:       fakeCardReader{},
		Sprints:     fakeSprintRepo{},
		Epics:       fakeEpicRepo{},
		CardFactory: func(ws string) httpapi.CardSvc {
			if svc, ok := svcsByWS[ws]; ok {
				return svc
			}
			return newFieldCardSvc(ws, "")
		},
	}

	mux := http.NewServeMux()
	httpapi.NewKanbanHandlers(d).Register(mux)
	return httptest.NewServer(mux), targetSvc
}

// ---------------------------------------------------------------------------
// card-field-set: X-Ukar-Workspace header routes to targetWS
// ---------------------------------------------------------------------------

// TestKanbanFields_CardFieldSet_HeaderRoutes: with X-Ukar-Workspace: WS-B and
// no workspace_id in body, field-set writes to WS-B's card, not boot.
func TestKanbanFields_CardFieldSet_HeaderRoutes(t *testing.T) {
	t.Parallel()
	const bootWS, targetWS, cardID = "WS-BOOT", "WS-B", "CD-707-A"
	srv, targetSvc := buildFieldOpsServer(t, bootWS, targetWS, cardID)
	defer srv.Close()

	body := `{"id":"CD-707-A","key":"priority","value":"high"}`
	resp := postWithHeader(t, srv.URL+"/tools/kanban.card-field-set", body, "X-Ukar-Workspace", targetWS)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("field-set with header: want 200, got %d (factory not routing to %s)", resp.StatusCode, targetWS)
	}
	if got := targetSvc.stored["priority"]; got != "high" {
		t.Errorf("field-set with header: want stored priority='high' in WS-B, got %q", got)
	}
}

// TestKanbanFields_CardFieldSet_NoHeaderFallsToBootAndFails: without header,
// boot workspace owns no card → ErrNotFound → 404.
func TestKanbanFields_CardFieldSet_NoHeaderFallsToBootAndFails(t *testing.T) {
	t.Parallel()
	const bootWS, targetWS, cardID = "WS-BOOT", "WS-B", "CD-707-A"
	srv, _ := buildFieldOpsServer(t, bootWS, targetWS, cardID)
	defer srv.Close()

	body := `{"id":"CD-707-A","key":"priority","value":"high"}`
	resp := postWithHeader(t, srv.URL+"/tools/kanban.card-field-set", body, "", "")
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("field-set no header: want 404 (card not in boot WS), got %d", resp.StatusCode)
	}
}

// ---------------------------------------------------------------------------
// card-field-get: X-Ukar-Workspace header routes to targetWS
// ---------------------------------------------------------------------------

// TestKanbanFields_CardFieldGet_HeaderRoutes: pre-store a value in targetWS svc,
// then field-get with X-Ukar-Workspace: WS-B returns that value.
func TestKanbanFields_CardFieldGet_HeaderRoutes(t *testing.T) {
	t.Parallel()
	const bootWS, targetWS, cardID = "WS-BOOT", "WS-B", "CD-707-B"
	srv, targetSvc := buildFieldOpsServer(t, bootWS, targetWS, cardID)
	defer srv.Close()

	// Pre-store directly in targetSvc so field-get can find it.
	targetSvc.stored["status"] = "grooming"

	body := `{"id":"CD-707-B","key":"status"}`
	resp := postWithHeader(t, srv.URL+"/tools/kanban.card-field-get", body, "X-Ukar-Workspace", targetWS)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("field-get with header: want 200, got %d", resp.StatusCode)
	}
	var got map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got["value"] != "grooming" {
		t.Errorf("field-get with header: want value='grooming', got %v", got["value"])
	}
}

// TestKanbanFields_CardFieldGet_NoHeaderFallsToBootAndFails: without header,
// boot WS owns no card → ErrNotFound → 404.
func TestKanbanFields_CardFieldGet_NoHeaderFallsToBootAndFails(t *testing.T) {
	t.Parallel()
	const bootWS, targetWS, cardID = "WS-BOOT", "WS-B", "CD-707-B"
	srv, _ := buildFieldOpsServer(t, bootWS, targetWS, cardID)
	defer srv.Close()

	body := `{"id":"CD-707-B","key":"status"}`
	resp := postWithHeader(t, srv.URL+"/tools/kanban.card-field-get", body, "", "")
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("field-get no header: want 404 (card not in boot WS), got %d", resp.StatusCode)
	}
}

// ---------------------------------------------------------------------------
// card-array-op: X-Ukar-Workspace header routes to targetWS
// ---------------------------------------------------------------------------

// TestKanbanFields_CardArrayOp_HeaderRoutes: array-op add with header → 200.
func TestKanbanFields_CardArrayOp_HeaderRoutes(t *testing.T) {
	t.Parallel()
	const bootWS, targetWS, cardID = "WS-BOOT", "WS-B", "CD-707-C"
	srv, _ := buildFieldOpsServer(t, bootWS, targetWS, cardID)
	defer srv.Close()

	body := `{"id":"CD-707-C","array":"ac","op":"add","value":"New criterion"}`
	resp := postWithHeader(t, srv.URL+"/tools/kanban.card-array-op", body, "X-Ukar-Workspace", targetWS)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("array-op with header: want 200, got %d (factory not routing to %s)", resp.StatusCode, targetWS)
	}
}

// TestKanbanFields_CardArrayOp_NoHeaderFallsToBootAndFails: without header,
// boot WS owns no card → ErrNotFound → 404.
func TestKanbanFields_CardArrayOp_NoHeaderFallsToBootAndFails(t *testing.T) {
	t.Parallel()
	const bootWS, targetWS, cardID = "WS-BOOT", "WS-B", "CD-707-C"
	srv, _ := buildFieldOpsServer(t, bootWS, targetWS, cardID)
	defer srv.Close()

	body := `{"id":"CD-707-C","array":"ac","op":"add","value":"New criterion"}`
	resp := postWithHeader(t, srv.URL+"/tools/kanban.card-array-op", body, "", "")
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("array-op no header: want 404 (card not in boot WS), got %d", resp.StatusCode)
	}
}

// ---------------------------------------------------------------------------
// card-transpile: X-Ukar-Workspace header routes to targetWS
// ---------------------------------------------------------------------------

// TestKanbanFields_CardTranspile_HeaderRoutes: transpile with header → 200,
// response identifies the targetWS workspace.
func TestKanbanFields_CardTranspile_HeaderRoutes(t *testing.T) {
	t.Parallel()
	const bootWS, targetWS, cardID = "WS-BOOT", "WS-B", "CD-707-D"
	srv, _ := buildFieldOpsServer(t, bootWS, targetWS, cardID)
	defer srv.Close()

	body := `{"id":"CD-707-D","lens":"core"}`
	resp := postWithHeader(t, srv.URL+"/tools/kanban.card-transpile", body, "X-Ukar-Workspace", targetWS)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("transpile with header: want 200, got %d", resp.StatusCode)
	}
	var got map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got["ws"] != targetWS {
		t.Errorf("transpile with header: want ws=%s in response, got %v", targetWS, got["ws"])
	}
}

// TestKanbanFields_CardTranspile_NoHeaderFallsToBootAndFails: without header,
// boot WS owns no card → ErrNotFound → 404.
func TestKanbanFields_CardTranspile_NoHeaderFallsToBootAndFails(t *testing.T) {
	t.Parallel()
	const bootWS, targetWS, cardID = "WS-BOOT", "WS-B", "CD-707-D"
	srv, _ := buildFieldOpsServer(t, bootWS, targetWS, cardID)
	defer srv.Close()

	body := `{"id":"CD-707-D","lens":"core"}`
	resp := postWithHeader(t, srv.URL+"/tools/kanban.card-transpile", body, "", "")
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("transpile no header: want 404 (card not in boot WS), got %d", resp.StatusCode)
	}
}

// ---------------------------------------------------------------------------
// card-field-set: explicit workspace_id in body wins over header
// ---------------------------------------------------------------------------

// TestKanbanFields_CardFieldSet_BodyWorkspaceWinsOverHeader: body workspace_id
// takes precedence; header points at boot but body specifies targetWS → 200.
func TestKanbanFields_CardFieldSet_BodyWorkspaceWinsOverHeader(t *testing.T) {
	t.Parallel()
	const bootWS, targetWS, cardID = "WS-BOOT", "WS-B", "CD-707-E"
	srv, _ := buildFieldOpsServer(t, bootWS, targetWS, cardID)
	defer srv.Close()

	body := `{"id":"CD-707-E","key":"priority","value":"low","workspace_id":"WS-B"}`
	// header says boot — body must win
	resp := postWithHeader(t, srv.URL+"/tools/kanban.card-field-set", body, "X-Ukar-Workspace", bootWS)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("field-set body wins: want 200, got %d", resp.StatusCode)
	}
}

// ---------------------------------------------------------------------------
// helper: postWithHeader (reused from kanban_wsscoping_test.go pattern)
// ---------------------------------------------------------------------------

// postWithHeader sends a POST request with an optional header key/value.
// If headerKey is empty, no header is added.
// Re-declared here for test isolation (same package httpapi_test, no conflict
// because kanban_wsscoping_test.go already declares postWithHeader — skip
// re-declaration if already present in the test binary).
//
// NOTE: postWithHeader is already declared in kanban_wsscoping_test.go so we
// do NOT re-declare it here.  We also re-use wsBoardSvc from that file as a
// value (not pointer) to satisfy BoardSvc in KanbanDeps.

// Compile-time guard: ensure fieldCardSvc satisfies CardSvc.
var _ httpapi.CardSvc = (*fieldCardSvc)(nil)
