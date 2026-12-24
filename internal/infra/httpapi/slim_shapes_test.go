package httpapi_test

// slim_shapes_test.go — verifies the EP-056 read-surface slim response shapes.
// Each test asserts the new {count, items} or {id}/{ack} shape without checking
// removed full-entity fields.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kb"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// ---------------------------------------------------------------------------
// kanban.sprint-backlog → {count, items:[{id,title,state}]}
// ---------------------------------------------------------------------------

type fakeSprintSvcWithBacklog struct {
	fakeSprintSvc
	cards []kanban.Card
}

func (f fakeSprintSvcWithBacklog) Backlog(_ context.Context, _ string) ([]kanban.Card, error) {
	return f.cards, f.err
}

func TestSlim_SprintBacklog_CountItems(t *testing.T) {
	cards := []kanban.Card{
		{ID: "CD-1", Title: "First task", Status: kanban.StatusDoing},
		{ID: "CD-2", Title: "Second task", Status: kanban.StatusBacklog},
	}
	svc := fakeSprintSvcWithBacklog{fakeSprintSvc{}, cards}
	srv := newServer(fakeCardReader{}, fakeCardSvc{}, svc, fakeEpicSvc{}, fakeGovSvc{}, fakeBoardSvc{})
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.sprint-backlog", `{"id":"SP-1"}`)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}

	count, ok := body["count"].(float64)
	if !ok || int(count) != 2 {
		t.Errorf("want count=2, got %v", body["count"])
	}
	items, ok := body["items"].([]any)
	if !ok || len(items) != 2 {
		t.Fatalf("want items len=2, got %v", body["items"])
	}
	item0 := items[0].(map[string]any)
	if item0["id"] == nil {
		t.Error("items[0] must have 'id' field")
	}
	if item0["title"] == nil {
		t.Error("items[0] must have 'title' field")
	}
	if item0["state"] == nil {
		t.Error("items[0] must have 'state' field")
	}
	// Must NOT contain full card fields.
	if _, hasAssignee := item0["assignee"]; hasAssignee {
		t.Error("slim backlog item must not include 'assignee'")
	}
}

// ---------------------------------------------------------------------------
// kanban.sprint-create → {id}
// ---------------------------------------------------------------------------

func TestSlim_SprintCreate_IDOnly(t *testing.T) {
	srv := newServer(fakeCardReader{}, fakeCardSvc{}, fakeSprintSvc{}, fakeEpicSvc{}, fakeGovSvc{}, fakeBoardSvc{})
	defer srv.Close()

	// CT-743-1: workspace_id required for create handlers.
	resp := post(t, srv.URL+"/tools/kanban.sprint-create",
		`{"workspace_id":"ws-1","id":"SP-42","name":"Sprint 42","goal":"deliver value"}`)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["id"] != "SP-42" {
		t.Errorf("want id=SP-42, got %q", body["id"])
	}
	// Must NOT contain full sprint fields.
	if _, hasGoal := body["goal"]; hasGoal {
		t.Error("sprint-create slim response must not include 'goal'")
	}
}

// ---------------------------------------------------------------------------
// kanban.epic-create → {id}
// ---------------------------------------------------------------------------

func TestSlim_EpicCreate_IDOnly(t *testing.T) {
	srv := newServer(fakeCardReader{}, fakeCardSvc{}, fakeSprintSvc{}, fakeEpicSvc{}, fakeGovSvc{}, fakeBoardSvc{})
	defer srv.Close()

	// CT-743-1: workspace_id required for create handlers.
	resp := post(t, srv.URL+"/tools/kanban.epic-create",
		`{"workspace_id":"ws-1","id":"EP-10","title":"New Epic"}`)
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["id"] != "EP-10" {
		t.Errorf("want id=EP-10, got %q", body["id"])
	}
	if _, hasDesc := body["description"]; hasDesc {
		t.Error("epic-create slim response must not include 'description'")
	}
}

// ---------------------------------------------------------------------------
// workspace.kb-list → {count, items:[{id, problem_excerpt, status}]}
// ---------------------------------------------------------------------------

func TestSlim_KBList_CountItems(t *testing.T) {
	svc := &fakeKBSvc{
		listFn: func(_ context.Context, _ string, _ kb.KBStatus, _ []string) ([]kb.KBEntry, error) {
			return []kb.KBEntry{
				{ID: "kb-001", Problem: "service crashes on startup", Status: kb.KBDraft},
				{ID: "kb-002", Problem: "memory leak in goroutine pool", Status: kb.KBPublished},
			}, nil
		},
	}
	srv := newKBServer(svc)
	defer srv.Close()

	resp := postKB(t, srv, "/tools/workspace.kb-list", map[string]string{"workspace_id": "ws-1"})
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	count, ok := body["count"].(float64)
	if !ok || int(count) != 2 {
		t.Errorf("want count=2, got %v", body["count"])
	}
	items, ok := body["items"].([]any)
	if !ok || len(items) != 2 {
		t.Fatalf("want items len=2, got %v", body["items"])
	}
	item0 := items[0].(map[string]any)
	if item0["id"] == nil {
		t.Error("items[0] must have 'id'")
	}
	if item0["problem_excerpt"] == nil {
		t.Error("items[0] must have 'problem_excerpt'")
	}
	if item0["status"] == nil {
		t.Error("items[0] must have 'status'")
	}
	// Must NOT contain full entry fields.
	if _, hasSolution := item0["solution"]; hasSolution {
		t.Error("kb-list slim item must not include 'solution'")
	}
}

// ---------------------------------------------------------------------------
// iac.domain-list → {count, items:[{name, status}]}
// ---------------------------------------------------------------------------

func TestSlim_IaCDomainList_CountItems(t *testing.T) {
	dom := &fakeIaCDomainSvc{
		domains: []iac.IaCDomain{
			{Name: "payments-db", Status: iac.DomainStatusPlanned},
		},
	}
	h := newIaCHandlers(&fakeIaCConfigSvc{}, dom, &fakeIaCDriftSvc{},
		fakeIaCApplySvc{}, fakeIaCVizSvc{})

	w := iacPost(h, "/tools/iac.domain-list", map[string]any{})
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}

	var body map[string]any
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	count, ok := body["count"].(float64)
	if !ok || int(count) != 1 {
		t.Errorf("want count=1, got %v", body["count"])
	}
	if _, ok := body["items"]; !ok {
		t.Error("domain-list response must have 'items'")
	}
}

// ---------------------------------------------------------------------------
// squad.create → {id, status:"created"}
// ---------------------------------------------------------------------------

func TestSlim_SquadCreate_IDAndStatus(t *testing.T) {
	mux := http.NewServeMux()
	httpapi.NewSquadHandlers().Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	body := `{"name":"Alpha Squad","members":[{"agent_id":"agent-1","name":"Alice","capabilities":["build"]}]}`
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/tools/squad.create", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("want 201, got %d", resp.StatusCode)
	}
	var got map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got["id"] == "" {
		t.Error("squad.create must return non-empty id")
	}
	if got["status"] != "created" {
		t.Errorf("want status=created, got %q", got["status"])
	}
	// Must NOT contain members list.
	if _, hasMembers := got["members"]; hasMembers {
		t.Error("squad.create slim response must not include 'members'")
	}
}

// ---------------------------------------------------------------------------
// squad.status (all squads) → {count, items:[{id, name}]}
// ---------------------------------------------------------------------------

func TestSlim_SquadStatus_AllSquads_CountItems(t *testing.T) {
	mux := http.NewServeMux()
	h := httpapi.NewSquadHandlers()
	h.Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Create two squads first
	for _, body := range []string{
		`{"name":"Alpha","members":[{"agent_id":"a1","name":"A","capabilities":["x"]}]}`,
		`{"name":"Beta","members":[{"agent_id":"a2","name":"B","capabilities":["y"]}]}`,
	} {
		r, _ := http.NewRequest(http.MethodPost, srv.URL+"/tools/squad.create", bytes.NewBufferString(body))
		r.Header.Set("Content-Type", "application/json")
		resp, _ := http.DefaultClient.Do(r)
		resp.Body.Close()
	}

	// GET all squads
	resp, err := http.Get(srv.URL + "/tools/squad.status")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var got map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	count, ok := got["count"].(float64)
	if !ok || int(count) != 2 {
		t.Errorf("want count=2, got %v", got["count"])
	}
	items, ok := got["items"].([]any)
	if !ok || len(items) != 2 {
		t.Fatalf("want items len=2, got %v", got["items"])
	}
	item0 := items[0].(map[string]any)
	if item0["id"] == nil {
		t.Error("items[0] must have 'id'")
	}
	if item0["name"] == nil {
		t.Error("items[0] must have 'name'")
	}
	// Must NOT contain members list.
	if _, hasMembers := item0["members"]; hasMembers {
		t.Error("squad.status slim item must not include 'members'")
	}
}

// ---------------------------------------------------------------------------
// iac.mark-drifted / iac.fail → {ack: true}
// ---------------------------------------------------------------------------

func TestSlim_IaCMarkDrifted_Ack(t *testing.T) {
	h := newIaCHandlers(&fakeIaCConfigSvc{}, &fakeIaCDomainSvc{}, &fakeIaCDriftSvc{},
		fakeIaCApplySvc{}, fakeIaCVizSvc{})
	w := iacPost(h, "/tools/iac.mark-drifted", map[string]any{"name": "infra"})

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", w.Code)
	}
	var body map[string]any
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if ack, ok := body["ack"].(bool); !ok || !ack {
		t.Errorf("want ack=true, got %v", body["ack"])
	}
}

func TestSlim_IaCFail_Ack(t *testing.T) {
	h := newIaCHandlers(&fakeIaCConfigSvc{}, &fakeIaCDomainSvc{}, &fakeIaCDriftSvc{},
		fakeIaCApplySvc{}, fakeIaCVizSvc{})
	w := iacPost(h, "/tools/iac.fail", map[string]any{"name": "infra"})

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", w.Code)
	}
	var body map[string]any
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if ack, ok := body["ack"].(bool); !ok || !ack {
		t.Errorf("want ack=true, got %v", body["ack"])
	}
}

func TestSlim_IaCConfigUpsert_Ack(t *testing.T) {
	h := newIaCHandlers(&fakeIaCConfigSvc{}, &fakeIaCDomainSvc{}, &fakeIaCDriftSvc{},
		fakeIaCApplySvc{}, fakeIaCVizSvc{})
	w := iacPost(h, "/tools/iac.config-upsert", map[string]any{
		"name": "DB_URL", "env": "dev", "value": "postgres://localhost/db", "secret": false,
	})

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", w.Code)
	}
	var body map[string]any
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if ack, ok := body["ack"].(bool); !ok || !ack {
		t.Errorf("want ack=true, got %v", body["ack"])
	}
}
