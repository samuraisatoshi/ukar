// Package httpapi_test — workspace-scoping tests for cardtask.decompose (CD-719).
//
// Verifies that:
//  1. A decompose request with X-Ukar-Workspace: WS-B for a card that exists in
//     WS-B resolves the card parent correctly and proceeds past the card-reader
//     stage (no 500 "internal" or "not found in boot" error).
//  2. A decompose request where the card does NOT exist in the effective workspace
//     returns 404 (not 500).
//  3. A request with no X-Ukar-Workspace header and a card in the boot workspace
//     also works (backward-compatibility).
//
// No real Postgres is used — all dependencies are injected via fakes.
package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	ctdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// ---------------------------------------------------------------------------
// Fakes
// ---------------------------------------------------------------------------

// fakeDecomposeCardRepo is a CardTaskRepository stub that always succeeds on
// Save (so decompose can persist tasks) and returns ErrNotFound for Get.
// The decompose path only calls Save, so this is sufficient.
type fakeDecomposeCardRepo struct{}

func (f *fakeDecomposeCardRepo) Get(_ context.Context, _ string) (ctdomain.CardTask, error) {
	return ctdomain.CardTask{}, ctdomain.ErrNotFound
}
func (f *fakeDecomposeCardRepo) Save(_ context.Context, _ ctdomain.CardTask) error   { return nil }
func (f *fakeDecomposeCardRepo) Update(_ context.Context, _ ctdomain.CardTask) error { return nil }
func (f *fakeDecomposeCardRepo) ListByCard(_ context.Context, _ string) ([]ctdomain.CardTask, error) {
	return nil, nil
}
func (f *fakeDecomposeCardRepo) ListByStatus(_ context.Context, _ ctdomain.TaskStatus) ([]ctdomain.CardTask, error) {
	return nil, nil
}
func (f *fakeDecomposeCardRepo) Delete(_ context.Context, _ string) error { return nil }
func (f *fakeDecomposeCardRepo) AllValidated(_ context.Context, _ string) (bool, error) {
	return false, nil
}

// fakeKanbanReader is a workspace-keyed kanban.CardReader stub.
// It returns a minimal card when the requested cardID matches the known cardID
// for that workspace; otherwise it returns kanban.ErrNotFound.
type fakeKanbanReader struct {
	workspaceID string // the workspace this reader is scoped to
	cardID      string // the only card known in this workspace
}

func (f *fakeKanbanReader) GetCard(_ context.Context, cardID string) (kanban.Card, error) {
	if cardID == f.cardID {
		return kanban.Card{
			ID:    cardID,
			Title: "test card in " + f.workspaceID,
			Criteria: []kanban.Criterion{
				{Description: "AC1: does the thing"},
			},
		}, nil
	}
	return kanban.Card{}, kanban.ErrNotFound
}

// Satisfy remaining CardReader methods (unused in decompose path).
func (f *fakeKanbanReader) ListCards(_ context.Context, _ kanban.CardFilter) ([]kanban.Card, error) {
	return nil, nil
}

// fakeCardsFactory returns a fakeKanbanReader scoped to the given workspaceID.
// It knows two workspaces: "WS-BOOT" (card CD-BOOT-001) and "WS-B" (card CD-IRE-033).
func fakeCardsFactory(wsID string) kanban.CardReader {
	switch wsID {
	case "WS-B":
		return &fakeKanbanReader{workspaceID: "WS-B", cardID: "CD-IRE-033"}
	case "WS-BOOT", "":
		return &fakeKanbanReader{workspaceID: "WS-BOOT", cardID: "CD-BOOT-001"}
	default:
		// Unknown workspace → empty reader (every card lookup returns ErrNotFound)
		return &fakeKanbanReader{workspaceID: wsID, cardID: ""}
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func newDecomposeServer(t *testing.T) *httptest.Server {
	t.Helper()
	h := httpapi.NewCardTaskDecomposeHandlers(fakeCardsFactory, func(string) ctdomain.CardTaskRepository { return &fakeDecomposeCardRepo{} })
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

// postDecompose sends POST /tools/cardtask.decompose with a minimal units list.
func postDecompose(t *testing.T, srv *httptest.Server, cardID, wsHeader string) *http.Response {
	t.Helper()
	payload := map[string]interface{}{
		"card_id": cardID,
		"units": []map[string]interface{}{
			{"type": "class", "name": "SomeService"},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/tools/cardtask.decompose",
		bytes.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if wsHeader != "" {
		req.Header.Set("X-Ukar-Workspace", wsHeader)
	}
	resp, httpErr := http.DefaultClient.Do(req)
	if httpErr != nil {
		t.Fatalf("POST decompose: %v", httpErr)
	}
	return resp
}

// readBodyStr reads the full response body as a string.
func readBodyStr(t *testing.T, r *http.Response) string {
	t.Helper()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(r.Body); err != nil {
		t.Fatalf("read body: %v", err)
	}
	return buf.String()
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

// TestCardTaskDecompose_CrossWorkspace_CardExists verifies that when
// X-Ukar-Workspace: WS-B is set and the card exists in WS-B, decompose succeeds
// (returns 200 with tasks) rather than returning 500 or 404 from a boot-scoped
// reader that doesn't own the card.
func TestCardTaskDecompose_CrossWorkspace_CardExists(t *testing.T) {
	srv := newDecomposeServer(t)
	defer srv.Close()

	resp := postDecompose(t, srv, "CD-IRE-033", "WS-B")
	defer resp.Body.Close()
	body := readBodyStr(t, resp)

	if resp.StatusCode != http.StatusOK {
		t.Errorf("card exists in WS-B: want 200, got %d; body=%q", resp.StatusCode, body)
	}
	// Response must be a JSON array of tasks.
	var tasks []map[string]interface{}
	if err := json.Unmarshal([]byte(body), &tasks); err != nil {
		t.Errorf("response is not a JSON array of tasks: %v; body=%q", err, body)
	}
	if len(tasks) == 0 {
		t.Errorf("expected at least one task in response; body=%q", body)
	}
	t.Logf("status=%d tasks=%d (CD-719 cross-workspace decompose OK)", resp.StatusCode, len(tasks))
}

// TestCardTaskDecompose_SatisfiesCriteria_PassesThrough verifies that
// units[].satisfies_criteria in the request body reaches the persisted
// contract (CD-KANBAN-CREATION-GATE) — previously silently dropped because
// ctUnitHintReq had no matching JSON field.
func TestCardTaskDecompose_SatisfiesCriteria_PassesThrough(t *testing.T) {
	srv := newDecomposeServer(t)
	defer srv.Close()

	payload := map[string]interface{}{
		"card_id": "CD-IRE-033",
		"units": []map[string]interface{}{
			{"type": "class", "name": "SomeService", "satisfies_criteria": []int{0}},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/tools/cardtask.decompose", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Ukar-Workspace", "WS-B")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST decompose: %v", err)
	}
	defer resp.Body.Close()
	respBody := readBodyStr(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d; body=%q", resp.StatusCode, respBody)
	}

	var tasks []struct {
		Contract struct {
			SatisfiesCriteria []int `json:"satisfies_criteria"`
		} `json:"contract"`
	}
	if err := json.Unmarshal([]byte(respBody), &tasks); err != nil {
		t.Fatalf("unmarshal: %v; body=%q", err, respBody)
	}
	if len(tasks) != 1 || len(tasks[0].Contract.SatisfiesCriteria) != 1 || tasks[0].Contract.SatisfiesCriteria[0] != 0 {
		t.Fatalf("satisfies_criteria did not round-trip: %q", respBody)
	}
}

// TestCardTaskDecompose_CrossWorkspace_CardNotInWorkspace verifies that when
// X-Ukar-Workspace: WS-B is set but the card does NOT belong to WS-B (it belongs
// to WS-BOOT), the handler returns 404 (not 500) — correct error semantics.
func TestCardTaskDecompose_CrossWorkspace_CardNotInWorkspace(t *testing.T) {
	srv := newDecomposeServer(t)
	defer srv.Close()

	// CD-BOOT-001 lives in WS-BOOT, not WS-B.
	resp := postDecompose(t, srv, "CD-BOOT-001", "WS-B")
	defer resp.Body.Close()
	body := readBodyStr(t, resp)

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("card not in WS-B: want 404, got %d; body=%q", resp.StatusCode, body)
	}
	t.Logf("status=%d (CD-719 card-not-found in WS-B → 404, not 500)", resp.StatusCode)
}

// TestCardTaskDecompose_BootWorkspace_NoHeader verifies backward-compat: a request
// with no X-Ukar-Workspace header and a card in the boot workspace succeeds.
func TestCardTaskDecompose_BootWorkspace_NoHeader(t *testing.T) {
	srv := newDecomposeServer(t)
	defer srv.Close()

	// No wsHeader → falls back to boot workspace (WS-BOOT in the fake).
	// CD-BOOT-001 exists in WS-BOOT, so decompose should succeed.
	// Note: bootWorkspaceID defaults to os.Getenv("UKAR_WORKSPACE_ID") which is
	// "" in tests, mapped to "WS-BOOT"/"" by fakeCardsFactory — card CD-BOOT-001
	// is known in both.
	resp := postDecompose(t, srv, "CD-BOOT-001", "")
	defer resp.Body.Close()
	body := readBodyStr(t, resp)

	if resp.StatusCode != http.StatusOK {
		t.Errorf("boot workspace no header: want 200, got %d; body=%q", resp.StatusCode, body)
	}
	t.Logf("status=%d (boot workspace backward-compat OK)", resp.StatusCode)
}

// TestCardTaskDecompose_UnknownWorkspace verifies that when X-Ukar-Workspace is
// set to a workspace that has no cards registered, decompose returns 404.
func TestCardTaskDecompose_UnknownWorkspace(t *testing.T) {
	srv := newDecomposeServer(t)
	defer srv.Close()

	resp := postDecompose(t, srv, "CD-IRE-033", "WS-UNKNOWN")
	defer resp.Body.Close()
	body := readBodyStr(t, resp)

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown workspace: want 404, got %d; body=%q", resp.StatusCode, body)
	}
	t.Logf("status=%d (unknown workspace → 404)", resp.StatusCode)
}

// TestCardTaskDecompose_MissingCardID verifies that omitting card_id returns 400.
func TestCardTaskDecompose_MissingCardID(t *testing.T) {
	srv := newDecomposeServer(t)
	defer srv.Close()

	body := bytes.NewReader([]byte(`{"units":[{"type":"class","name":"Foo"}]}`))
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/tools/cardtask.decompose", body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, httpErr := http.DefaultClient.Do(req)
	if httpErr != nil {
		t.Fatalf("request: %v", httpErr)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("missing card_id: want 400, got %d", resp.StatusCode)
	}
}

// Ensure the fakeKanbanReader implements kanban.CardReader — compile-time check.
var _ kanban.CardReader = (*fakeKanbanReader)(nil)

// Ensure fakeDecomposeCardRepo satisfies the repository interface — compile-time check.
var _ ctdomain.CardTaskRepository = (*fakeDecomposeCardRepo)(nil)

// unused time import guard — CardTask timestamps use time.Time.
var _ = time.Now
