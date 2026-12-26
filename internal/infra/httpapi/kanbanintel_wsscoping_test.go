package httpapi_test

// CD-708: per-request workspace scoping tests for KanbanIntelHandlers.
// Verifies that X-Ukar-Workspace header routes card/sprint lookups to the
// correct workspace factory instead of the boot-time singleton.

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// ── workspace-keyed fakes ─────────────────────────────────────────────────────

// wsCardReader returns cards only if the request belongs to the expected
// workspace; otherwise returns ErrNotFound.
type wsCardReader struct {
	workspaceID string
	card        kanban.Card
}

func (r *wsCardReader) GetCard(_ context.Context, id string) (kanban.Card, error) {
	if r.card.ID == id {
		return r.card, nil
	}
	return kanban.Card{}, kanban.ErrNotFound
}

func (r *wsCardReader) ListCards(_ context.Context, _ kanban.CardFilter) ([]kanban.Card, error) {
	return []kanban.Card{r.card}, nil
}

// wsSprintRepo returns a sprint only for the expected workspace.
type wsSprintRepo struct {
	workspaceID string
	sprint      kanban.Sprint
}

func (r *wsSprintRepo) GetSprint(_ context.Context, id string) (kanban.Sprint, error) {
	if r.sprint.ID == id {
		return r.sprint, nil
	}
	return kanban.Sprint{}, kanban.ErrNotFound
}

func (r *wsSprintRepo) ListSprints(_ context.Context) ([]kanban.Sprint, error) {
	return []kanban.Sprint{r.sprint}, nil
}

func (r *wsSprintRepo) ListSprintsFiltered(_ context.Context, _ kanban.SprintStatus, _ string, _, _ int) ([]kanban.Sprint, int, error) {
	return []kanban.Sprint{r.sprint}, 1, nil
}

func (r *wsSprintRepo) SaveSprint(_ context.Context, s kanban.Sprint) error { return nil }

func (r *wsSprintRepo) AddDependency(_ context.Context, sprintID, dependsOn string) error {
	return nil
}

func (r *wsSprintRepo) RemoveDependency(_ context.Context, sprintID, dependsOn string) error {
	return nil
}

func (r *wsSprintRepo) AddInvariant(_ context.Context, sprintID, invariant string) error {
	return nil
}

func (r *wsSprintRepo) RemoveInvariant(_ context.Context, sprintID, invariant string) error {
	return nil
}

// wsCardMeta is a no-op metadata writer for tests.
type wsCardMeta struct{}

func (m *wsCardMeta) SetMetadata(_ context.Context, _, _, _ string) error { return nil }
func (m *wsCardMeta) GetMetadata(_ context.Context, _, _ string) (string, error) {
	return "", nil
}

// ── helper: build server with ws-keyed factories ──────────────────────────────

// buildWSScopingServer creates a KanbanIntelHandlers server whose factories are
// keyed by workspace: WS-BOOT has no cards/sprints; WS-B has cardID + sprintID.
func buildWSScopingServer(t *testing.T, bootWS, cardWS, cardID, sprintWS, sprintID string) *httptest.Server {
	t.Helper()

	cardsByWS := map[string]*wsCardReader{
		cardWS: {
			workspaceID: cardWS,
			card: kanban.Card{
				ID:          cardID,
				WorkspaceID: cardWS,
				Title:       "Cross-workspace card",
			},
		},
	}
	sprintsByWS := map[string]*wsSprintRepo{
		sprintWS: {
			workspaceID: sprintWS,
			sprint:      kanban.Sprint{ID: sprintID, Goal: "goal for " + sprintID},
		},
	}

	d := httpapi.KanbanIntelDeps{
		WorkspaceID: bootWS,
		Gates:       &stubGateRepo21{},
		Completer:   alwaysErrInference{},
		CardsFactory: func(ws string) kanban.CardReader {
			if r, ok := cardsByWS[ws]; ok {
				return r
			}
			// Return an empty reader for unknown workspaces (simulates 404).
			return &wsCardReader{workspaceID: ws}
		},
		MetaFactory: func(_ string) kanban.CardMetadataWriter {
			return &wsCardMeta{}
		},
		SprintsFactory: func(ws string) kanban.SprintRepo {
			if r, ok := sprintsByWS[ws]; ok {
				return r
			}
			return &wsSprintRepo{workspaceID: ws}
		},
	}

	mux := http.NewServeMux()
	httpapi.NewKanbanIntelHandlers(d).Register(mux)
	return httptest.NewServer(mux)
}

// ── postWithHeader posts JSON to url and sets an extra header. ────────────────

func postWithHeader(t *testing.T, url, body, headerKey, headerVal string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if headerKey != "" && headerVal != "" {
		req.Header.Set(headerKey, headerVal)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	return resp
}

// ── TestKanbanIntelGroomingValidate_CrossWorkspace ────────────────────────────

// TestKanbanIntelGroomingValidate_CrossWorkspace_CardInWSB: a request with
// X-Ukar-Workspace: WS-B finds CD-WB-001 (which lives in WS-B) instead of 404.
// The full grooming classify will fail because Ollama/claude-cli is absent in
// test → 503 from the classifier; but the important assertion is that we do NOT
// get 404 (card-not-found in boot workspace).
func TestKanbanIntelGroomingValidate_CrossWorkspace_CardInWSB(t *testing.T) {
	t.Parallel()
	srv := buildWSScopingServer(t, "WS-BOOT", "WS-B", "CD-WB-001", "WS-B", "SP-B-1")
	defer srv.Close()

	body := `{"card_id":"CD-WB-001"}`
	resp := postWithHeader(t, srv.URL+"/tools/kanban.grooming-validate", body,
		"X-Ukar-Workspace", "WS-B")
	defer resp.Body.Close()

	// Must NOT be 404 (card-not-found in boot workspace).
	// Will be 503 (noopCompleter: no Ollama/claude-cli in test env) or 200.
	if resp.StatusCode == http.StatusNotFound {
		t.Errorf("got 404: factory did not route to WS-B (boot-bound regression)")
	}
}

// TestKanbanIntelGroomingValidate_BootWS_CardNotInWSB: request WITHOUT header
// falls back to boot workspace; CD-WB-001 does NOT exist there → 404.
// Confirms the factory returns an empty reader for the boot workspace.
func TestKanbanIntelGroomingValidate_BootWS_CardNotInWSB(t *testing.T) {
	t.Parallel()
	srv := buildWSScopingServer(t, "WS-BOOT", "WS-B", "CD-WB-001", "WS-B", "SP-B-1")
	defer srv.Close()

	body := `{"card_id":"CD-WB-001"}`
	// No X-Ukar-Workspace header → boot workspace (WS-BOOT) has no cards.
	resp := postWithHeader(t, srv.URL+"/tools/kanban.grooming-validate", body, "", "")
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("want 404 (card not in boot WS), got %d", resp.StatusCode)
	}
}

// TestKanbanIntelSprintConflict_CrossWorkspace_SprintInWSB: request with
// X-Ukar-Workspace: WS-B resolves sprint SP-B-1 from WS-B factory. The
// conflict-detect endpoint calls the LLM → 503; but must NOT be 404.
func TestKanbanIntelSprintConflict_CrossWorkspace_SprintInWSB(t *testing.T) {
	t.Parallel()
	srv := buildWSScopingServer(t, "WS-BOOT", "WS-B", "CD-WB-001", "WS-B", "SP-B-1")
	defer srv.Close()

	body := `{"sprint_id":"SP-B-1","new_demand":"new feature"}`
	resp := postWithHeader(t, srv.URL+"/tools/kanban.sprint-conflict-detect", body,
		"X-Ukar-Workspace", "WS-B")
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		t.Errorf("got 404: SprintsFactory did not route to WS-B (boot-bound regression)")
	}
}

// TestKanbanIntelSprintConflict_BootWS_SprintNotInWSB: without header, the
// boot workspace has no SP-B-1 → 404.
func TestKanbanIntelSprintConflict_BootWS_SprintNotInWSB(t *testing.T) {
	t.Parallel()
	srv := buildWSScopingServer(t, "WS-BOOT", "WS-B", "CD-WB-001", "WS-B", "SP-B-1")
	defer srv.Close()

	body := `{"sprint_id":"SP-B-1","new_demand":"new feature"}`
	// No header → boot workspace has no SP-B-1.
	resp := postWithHeader(t, srv.URL+"/tools/kanban.sprint-conflict-detect", body, "", "")
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("want 404 (sprint not in boot WS), got %d", resp.StatusCode)
	}
}

// TestKanbanIntelEffectiveWS_FallsBackToBoot: when X-Ukar-Workspace header is
// absent AND boot workspace has the card, grooming-validate resolves it.
// Uses the boot WS = WS-B so that card lookup hits the factory correctly.
func TestKanbanIntelEffectiveWS_FallsBackToBoot(t *testing.T) {
	t.Parallel()
	// Boot = WS-B; card exists in WS-B. No header sent → effectiveWS = WS-B.
	srv := buildWSScopingServer(t, "WS-B", "WS-B", "CD-BOOT-001", "WS-B", "SP-B-1")
	defer srv.Close()

	body := `{"card_id":"CD-BOOT-001"}`
	resp := postWithHeader(t, srv.URL+"/tools/kanban.grooming-validate", body, "", "")
	defer resp.Body.Close()

	// Must NOT be 404 — boot workspace fallback should find the card.
	if resp.StatusCode == http.StatusNotFound {
		t.Errorf("got 404: boot-workspace fallback failed in effectiveWS")
	}
}
