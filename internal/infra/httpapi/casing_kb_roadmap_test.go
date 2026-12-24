// Package httpapi_test — snake_case serialisation tests for KB and roadmap domain (CD-712).
package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	apprd "github.com/samuraisatoshi/ukar/internal/app/roadmap"
	"github.com/samuraisatoshi/ukar/internal/domain/kb"
	"github.com/samuraisatoshi/ukar/internal/domain/roadmap"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// ── KBEntry ───────────────────────────────────────────────────────────────────

func TestKBEntryCasingSnakeCase(t *testing.T) {
	entry := kb.KBEntry{
		ID:          "kb-001",
		WorkspaceID: "ws-1",
		Problem:     "nil pointer panic",
		FailedApproaches: []kb.Approach{
			{Description: "check len", Reason: "did not work"},
		},
		Solution:        "add nil guard",
		SolutionContext: "init function",
		Rationale:       "defensive programming",
		Tags:            []string{"panic", "nil"},
		Status:          kb.KBDraft,
		CreatedAt:       time.Now(),
		UpdatedAt:       time.Now(),
	}
	m := mustMarshal(t, entry)

	assertKey(t, m, "id")
	assertKey(t, m, "workspace_id")
	assertKey(t, m, "problem")
	assertKey(t, m, "failed_approaches")
	assertKey(t, m, "solution")
	assertKey(t, m, "solution_context")
	assertKey(t, m, "rationale")
	assertKey(t, m, "tags")
	assertKey(t, m, "status")
	assertKey(t, m, "created_at")
	assertKey(t, m, "updated_at")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "WorkspaceID")
	refuseKey(t, m, "Problem")
	refuseKey(t, m, "FailedApproaches")
	refuseKey(t, m, "Solution")
	refuseKey(t, m, "SolutionContext")
	refuseKey(t, m, "Rationale")
	refuseKey(t, m, "Tags")
	refuseKey(t, m, "Status")
	refuseKey(t, m, "CreatedAt")
	refuseKey(t, m, "UpdatedAt")
}

// ── Release ───────────────────────────────────────────────────────────────────

func TestReleaseCasingSnakeCase(t *testing.T) {
	rel := roadmap.Release{
		ID:             "release--12345",
		WorkspaceID:    "ws-1",
		Title:          "v1.0 Release",
		Description:    "first release",
		Version:        "1.0.0",
		Status:         roadmap.ReleaseStatusPlanned,
		RoadmapItemIDs: []string{"ritem-001", "ritem-002"},
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
	}
	m := mustMarshal(t, rel)

	assertKey(t, m, "id")
	assertKey(t, m, "workspace_id")
	assertKey(t, m, "title")
	assertKey(t, m, "description")
	assertKey(t, m, "version")
	assertKey(t, m, "status")
	assertKey(t, m, "roadmap_item_ids")
	assertKey(t, m, "created_at")
	assertKey(t, m, "updated_at")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "WorkspaceID")
	refuseKey(t, m, "Title")
	refuseKey(t, m, "Status")
	refuseKey(t, m, "RoadmapItemIDs")
	refuseKey(t, m, "CreatedAt")
	refuseKey(t, m, "UpdatedAt")
}

// ── RoadmapItem ───────────────────────────────────────────────────────────────

func TestRoadmapItemCasingSnakeCase(t *testing.T) {
	item := roadmap.RoadmapItem{
		ID:          "ritem--12345",
		WorkspaceID: "ws-1",
		ReleaseID:   "release--12345",
		Title:       "Feature A",
		Description: "description",
		EpicIDs:     []string{"EP-001", "EP-002"},
		Status:      roadmap.ItemStatusPlanned,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}
	m := mustMarshal(t, item)

	assertKey(t, m, "id")
	assertKey(t, m, "workspace_id")
	assertKey(t, m, "release_id")
	assertKey(t, m, "title")
	assertKey(t, m, "description")
	assertKey(t, m, "epic_ids")
	assertKey(t, m, "status")
	assertKey(t, m, "created_at")
	assertKey(t, m, "updated_at")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "WorkspaceID")
	refuseKey(t, m, "ReleaseID")
	refuseKey(t, m, "Title")
	refuseKey(t, m, "EpicIDs")
	refuseKey(t, m, "Status")
	refuseKey(t, m, "CreatedAt")
	refuseKey(t, m, "UpdatedAt")
}

// ── HTTP endpoint integration: kb-get ─────────────────────────────────────────

func TestKBGetHTTPCasing(t *testing.T) {
	now := time.Now()
	wantEntry := kb.KBEntry{
		ID:               "kb-casing-001",
		WorkspaceID:      "ws-1",
		Problem:          "the problem",
		FailedApproaches: []kb.Approach{{Description: "try A", Reason: "failed"}},
		Solution:         "the solution",
		SolutionContext:  "in handler",
		Rationale:        "safety",
		Tags:             []string{"test"},
		Status:           kb.KBPublished,
		CreatedAt:        now,
		UpdatedAt:        now,
	}

	svc := &fakeKBSvc{
		getFn: func(_ context.Context, id string) (kb.KBEntry, error) {
			if id != wantEntry.ID {
				return kb.KBEntry{}, kb.ErrNotFound
			}
			return wantEntry, nil
		},
	}
	srv := newKBServer(svc)
	defer srv.Close()

	resp := postKB(t, srv, "/tools/workspace.kb-get", map[string]string{"kb_id": "kb-casing-001"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	defer resp.Body.Close()

	var m map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		t.Fatalf("decode: %v", err)
	}

	assertKey(t, m, "id")
	assertKey(t, m, "workspace_id")
	assertKey(t, m, "problem")
	assertKey(t, m, "failed_approaches")
	assertKey(t, m, "solution")
	assertKey(t, m, "solution_context")
	assertKey(t, m, "rationale")
	assertKey(t, m, "tags")
	assertKey(t, m, "status")
	assertKey(t, m, "created_at")
	assertKey(t, m, "updated_at")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "WorkspaceID")
	refuseKey(t, m, "Problem")
	refuseKey(t, m, "FailedApproaches")
	refuseKey(t, m, "Solution")
	refuseKey(t, m, "SolutionContext")
	refuseKey(t, m, "CreatedAt")
	refuseKey(t, m, "UpdatedAt")
}

// ── fakes for roadmap HTTP tests ──────────────────────────────────────────────

type fakeReleaseRepo struct {
	rel roadmap.Release
}

func (r *fakeReleaseRepo) Save(_ context.Context, rel roadmap.Release) error { r.rel = rel; return nil }
func (r *fakeReleaseRepo) FindByID(_ context.Context, _ string) (roadmap.Release, error) {
	return r.rel, nil
}
func (r *fakeReleaseRepo) List(_ context.Context, _ string) ([]roadmap.Release, error) {
	return []roadmap.Release{r.rel}, nil
}
func (r *fakeReleaseRepo) Delete(_ context.Context, _ string) error { return nil }

type fakeItemRepo struct {
	item roadmap.RoadmapItem
}

func (r *fakeItemRepo) Save(_ context.Context, item roadmap.RoadmapItem) error { r.item = item; return nil }
func (r *fakeItemRepo) FindByID(_ context.Context, _ string) (roadmap.RoadmapItem, error) {
	return r.item, nil
}
func (r *fakeItemRepo) ListByRelease(_ context.Context, _ string) ([]roadmap.RoadmapItem, error) {
	return []roadmap.RoadmapItem{r.item}, nil
}
func (r *fakeItemRepo) Delete(_ context.Context, _ string) error { return nil }

func newRoadmapServer(relRepo roadmap.ReleaseRepository, itemRepo roadmap.RoadmapItemRepository) *httptest.Server {
	svcFor := func(string) httpapi.RoadmapServices {
		return httpapi.RoadmapServices{
			Rel:  apprd.NewReleaseService(relRepo, itemRepo),
			Item: apprd.NewRoadmapItemService(itemRepo),
			View: apprd.NewRoadmapViewService(relRepo, itemRepo),
		}
	}
	mux := http.NewServeMux()
	httpapi.NewRoadmapHandlers(svcFor, "ws-1").Register(mux)
	return httptest.NewServer(mux)
}

// ── HTTP endpoint integration: roadmap release-get and item-get ───────────────

func TestRoadmapReleaseGetHTTPCasing(t *testing.T) {
	now := time.Now()
	rel := roadmap.Release{
		ID:             "release--99",
		WorkspaceID:    "ws-1",
		Title:          "v2.0",
		Version:        "2.0.0",
		Status:         roadmap.ReleaseStatusPlanned,
		RoadmapItemIDs: []string{},
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	srv := newRoadmapServer(&fakeReleaseRepo{rel: rel}, &fakeItemRepo{})
	defer srv.Close()

	// CD-ROADMAP-READ-SILENT-BOOTWS-FALLBACK: workspaceId is now required
	// explicitly (body or header) — no more silent fallback to bootWS.
	body := `{"id":"release--99","workspaceId":"ws-1"}`
	resp, err := http.Post(srv.URL+"/tools/roadmap.release-get", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	var outer map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&outer); err != nil {
		t.Fatalf("decode: %v", err)
	}

	data, ok := outer["data"].(map[string]any)
	if !ok {
		t.Fatalf("expected outer.data to be object, got %T", outer["data"])
	}

	assertKey(t, data, "id")
	assertKey(t, data, "workspace_id")
	assertKey(t, data, "title")
	assertKey(t, data, "version")
	assertKey(t, data, "status")
	assertKey(t, data, "roadmap_item_ids")
	assertKey(t, data, "created_at")
	assertKey(t, data, "updated_at")

	refuseKey(t, data, "ID")
	refuseKey(t, data, "WorkspaceID")
	refuseKey(t, data, "Title")
	refuseKey(t, data, "Status")
	refuseKey(t, data, "RoadmapItemIDs")
	refuseKey(t, data, "CreatedAt")
	refuseKey(t, data, "UpdatedAt")
}

func TestRoadmapItemGetHTTPCasing(t *testing.T) {
	now := time.Now()
	item := roadmap.RoadmapItem{
		ID:          "ritem--99",
		WorkspaceID: "ws-1",
		ReleaseID:   "release--99",
		Title:       "Feature X",
		EpicIDs:     []string{"EP-001"},
		Status:      roadmap.ItemStatusPlanned,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	srv := newRoadmapServer(&fakeReleaseRepo{}, &fakeItemRepo{item: item})
	defer srv.Close()

	// CD-ROADMAP-READ-SILENT-BOOTWS-FALLBACK: workspaceId is now required
	// explicitly (body or header) — no more silent fallback to bootWS.
	body := `{"id":"ritem--99","workspaceId":"ws-1"}`
	resp, err := http.Post(srv.URL+"/tools/roadmap.item-get", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	var outer map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&outer); err != nil {
		t.Fatalf("decode: %v", err)
	}

	data, ok := outer["data"].(map[string]any)
	if !ok {
		t.Fatalf("expected outer.data to be object, got %T", outer["data"])
	}

	assertKey(t, data, "id")
	assertKey(t, data, "workspace_id")
	assertKey(t, data, "release_id")
	assertKey(t, data, "title")
	assertKey(t, data, "epic_ids")
	assertKey(t, data, "status")
	assertKey(t, data, "created_at")
	assertKey(t, data, "updated_at")

	refuseKey(t, data, "ID")
	refuseKey(t, data, "WorkspaceID")
	refuseKey(t, data, "ReleaseID")
	refuseKey(t, data, "Title")
	refuseKey(t, data, "EpicIDs")
	refuseKey(t, data, "Status")
	refuseKey(t, data, "CreatedAt")
	refuseKey(t, data, "UpdatedAt")
}

// ── HTTP endpoint integration: roadmap.item-add-epic wire contract ────────────
//
// Regression for CD-ROADMAP-ADDEPIC-CASING-BUG: the MCP tool schema
// (ukar-mcp/src/tools/roadmap.ts) used to send `epic_id`, but this handler has
// always required `epicId` — the mismatched field was silently dropped by
// encoding/json, EpicID stayed empty, and every real call 400'd. This test
// pins the wire contract this handler actually speaks.
func TestRoadmapItemAddEpicHTTPContract(t *testing.T) {
	item := roadmap.RoadmapItem{ID: "ritem--1", WorkspaceID: "ws-1", EpicIDs: []string{}}
	itemRepo := &fakeItemRepo{item: item}
	srv := newRoadmapServer(&fakeReleaseRepo{}, itemRepo)
	defer srv.Close()

	// CD-ROADMAP-READ-SILENT-BOOTWS-FALLBACK: workspaceId is now required
	// explicitly (body or header) — no more silent fallback to bootWS.
	body := `{"id":"ritem--1","epicId":"EP-100","workspaceId":"ws-1"}`
	resp, err := http.Post(srv.URL+"/tools/roadmap.item-add-epic", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200 with epicId payload, got %d", resp.StatusCode)
	}
	if len(itemRepo.item.EpicIDs) != 1 || itemRepo.item.EpicIDs[0] != "EP-100" {
		t.Errorf("expected EpicIDs to contain EP-100, got %v", itemRepo.item.EpicIDs)
	}
}

func TestRoadmapItemAddEpicHTTPContract_RejectsLegacySnakeCase(t *testing.T) {
	item := roadmap.RoadmapItem{ID: "ritem--2", WorkspaceID: "ws-1", EpicIDs: []string{}}
	itemRepo := &fakeItemRepo{item: item}
	srv := newRoadmapServer(&fakeReleaseRepo{}, itemRepo)
	defer srv.Close()

	// The field name this handler does NOT understand (the bug's payload shape).
	body := `{"id":"ritem--2","epic_id":"EP-100"}`
	resp, err := http.Post(srv.URL+"/tools/roadmap.item-add-epic", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("expected 400 for unrecognised epic_id field, got %d", resp.StatusCode)
	}
	if len(itemRepo.item.EpicIDs) != 0 {
		t.Errorf("expected no write to happen on rejected request, got EpicIDs=%v", itemRepo.item.EpicIDs)
	}
}
