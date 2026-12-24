package httpapi_test

// CD-ROADMAP-READ-SILENT-BOOTWS-FALLBACK: proves every roadmap handler that
// used to fall back silently to the boot-time default workspace now fails
// explicit (400) when neither the request body nor the X-Ukar-Workspace
// header resolve a workspace — the same principle release-create/item-create
// already enforced via resolveWriteWS — and that item-add-epic maps a
// not-found item to 404 instead of a generic 500.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	apprd "github.com/samuraisatoshi/ukar/internal/app/roadmap"
	"github.com/samuraisatoshi/ukar/internal/domain/roadmap"
	kbhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/kanban"
)

// wsScopedReleaseRepo is a minimal in-memory ReleaseRepository, workspace-
// scoped like the real Postgres repo (releases only visible under their own
// ws) — distinct from fakeReleaseRepo (casing_kb_roadmap_test.go), which
// holds a single release ignoring workspace entirely and can't exercise
// cross-workspace isolation.
type wsScopedReleaseRepo struct {
	ws    string
	store map[string]map[string]roadmap.Release // ws -> id -> release
}

func (r *wsScopedReleaseRepo) Save(_ context.Context, rel roadmap.Release) error {
	if r.store[rel.WorkspaceID] == nil {
		r.store[rel.WorkspaceID] = map[string]roadmap.Release{}
	}
	r.store[rel.WorkspaceID][rel.ID] = rel
	return nil
}
func (r *wsScopedReleaseRepo) FindByID(_ context.Context, id string) (roadmap.Release, error) {
	if m, ok := r.store[r.ws]; ok {
		if rel, ok := m[id]; ok {
			return rel, nil
		}
	}
	return roadmap.Release{}, roadmap.ErrNotFound
}
func (r *wsScopedReleaseRepo) List(_ context.Context, ws string) ([]roadmap.Release, error) {
	var out []roadmap.Release
	for _, rel := range r.store[ws] {
		out = append(out, rel)
	}
	return out, nil
}
func (r *wsScopedReleaseRepo) Delete(_ context.Context, id string) error {
	delete(r.store[r.ws], id)
	return nil
}

// wsScopedItemRepo is workspace-scoped exactly like PgRoadmapItemRepo: bound
// to one ws at construction (mirroring svcFor(ws) building a fresh
// per-request repo), backed by a shared cross-instance store so a Save under
// one ws is invisible to a repo instance bound to a different ws — the same
// property that makes the real bug reproducible. Distinct from fakeItemRepo
// (casing_kb_roadmap_test.go), which holds a single item ignoring workspace.
type wsScopedItemRepo struct {
	ws    string
	store map[string]map[string]roadmap.RoadmapItem // ws -> id -> item
}

func (r *wsScopedItemRepo) Save(_ context.Context, item roadmap.RoadmapItem) error {
	if r.store[item.WorkspaceID] == nil {
		r.store[item.WorkspaceID] = map[string]roadmap.RoadmapItem{}
	}
	r.store[item.WorkspaceID][item.ID] = item
	return nil
}
func (r *wsScopedItemRepo) FindByID(_ context.Context, id string) (roadmap.RoadmapItem, error) {
	if m, ok := r.store[r.ws]; ok {
		if item, ok := m[id]; ok {
			return item, nil
		}
	}
	return roadmap.RoadmapItem{}, roadmap.ErrNotFound
}
func (r *wsScopedItemRepo) ListByRelease(_ context.Context, releaseID string) ([]roadmap.RoadmapItem, error) {
	var out []roadmap.RoadmapItem
	for _, item := range r.store[r.ws] {
		if item.ReleaseID == releaseID {
			out = append(out, item)
		}
	}
	return out, nil
}
func (r *wsScopedItemRepo) Delete(_ context.Context, id string) error {
	delete(r.store[r.ws], id)
	return nil
}

func buildRoadmapServer(t *testing.T) *httptest.Server {
	t.Helper()
	sharedItems := map[string]map[string]roadmap.RoadmapItem{}
	sharedReleases := map[string]map[string]roadmap.Release{}
	svcFor := func(ws string) kbhttp.RoadmapServices {
		itemRepo := &wsScopedItemRepo{ws: ws, store: sharedItems}
		relRepo := &wsScopedReleaseRepo{ws: ws, store: sharedReleases}
		return kbhttp.RoadmapServices{
			Rel:  apprd.NewReleaseService(relRepo, itemRepo),
			Item: apprd.NewRoadmapItemService(itemRepo),
		}
	}
	h := kbhttp.NewRoadmapHandlers(svcFor, "BOOT-DEFAULT-WS")
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

func postRoadmap(t *testing.T, srv *httptest.Server, path string, body map[string]any, ws string) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if ws != "" {
		req.Header.Set("X-Ukar-Workspace", ws)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request %s: %v", path, err)
	}
	return resp
}

// TestRoadmapHandlers_NoWorkspace_Returns400 is the core regression: every one
// of the 8 handlers that used to silently query bootWS must now fail
// explicit instead of guessing a workspace.
func TestRoadmapHandlers_NoWorkspace_Returns400(t *testing.T) {
	t.Parallel()
	srv := buildRoadmapServer(t)
	defer srv.Close()

	cases := []struct {
		path string
		body map[string]any
	}{
		{"/tools/roadmap.release-get", map[string]any{"id": "rel-1"}},
		{"/tools/roadmap.release-update", map[string]any{"id": "rel-1", "title": "x"}},
		{"/tools/roadmap.release-delete", map[string]any{"id": "rel-1"}},
		{"/tools/roadmap.item-get", map[string]any{"id": "ritem-1"}},
		{"/tools/roadmap.item-list", map[string]any{"releaseId": "rel-1"}},
		{"/tools/roadmap.item-update", map[string]any{"id": "ritem-1", "title": "x"}},
		{"/tools/roadmap.item-complete", map[string]any{"id": "ritem-1"}},
		{"/tools/roadmap.item-add-epic", map[string]any{"id": "ritem-1", "epicId": "EP-1"}},
	}
	for _, tc := range cases {
		resp := postRoadmap(t, srv, tc.path, tc.body, "" /* no header, no workspaceId in body */)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s without workspace: status = %d, want 400 (must not silently fall back to bootWS)", tc.path, resp.StatusCode)
		}
	}
}

// TestRoadmapItemGet_HeaderResolvesCorrectWorkspace_BackwardCompatible confirms
// the existing body/header resolution behavior is unchanged: an item created
// under workspace A resolves via item-get when the header carries workspace A,
// and is correctly invisible (404) under a different workspace B — the fix
// closes the silent-wrong-workspace bug without breaking legitimate
// cross-workspace isolation.
func TestRoadmapItemGet_HeaderResolvesCorrectWorkspace_BackwardCompatible(t *testing.T) {
	t.Parallel()
	srv := buildRoadmapServer(t)
	defer srv.Close()

	createResp := postRoadmap(t, srv, "/tools/roadmap.item-create", map[string]any{
		"workspaceId": "WS-A", "releaseId": "rel-1", "title": "Item A",
	}, "")
	defer createResp.Body.Close()
	if createResp.StatusCode != http.StatusOK {
		t.Fatalf("item-create: status = %d", createResp.StatusCode)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(createResp.Body).Decode(&created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}

	// Header-only resolution (no body workspaceId) — must find the item under its own workspace.
	getOK := postRoadmap(t, srv, "/tools/roadmap.item-get", map[string]any{"id": created.ID}, "WS-A")
	defer getOK.Body.Close()
	if getOK.StatusCode != http.StatusOK {
		t.Errorf("item-get with matching header: status = %d, want 200", getOK.StatusCode)
	}

	// A different workspace's header must NOT see WS-A's item — isolation preserved.
	getWrongWS := postRoadmap(t, srv, "/tools/roadmap.item-get", map[string]any{"id": created.ID}, "WS-B")
	defer getWrongWS.Body.Close()
	if getWrongWS.StatusCode != http.StatusNotFound {
		t.Errorf("item-get from unrelated workspace: status = %d, want 404", getWrongWS.StatusCode)
	}
}

// TestRoadmapItemAddEpic_NotFound_Returns404NotGeneric500 guards the second
// fix: AddEpic's underlying FindByID miss must surface as 404 via roadmapErr,
// not the previous unconditional 500.
func TestRoadmapItemAddEpic_NotFound_Returns404NotGeneric500(t *testing.T) {
	t.Parallel()
	srv := buildRoadmapServer(t)
	defer srv.Close()

	resp := postRoadmap(t, srv, "/tools/roadmap.item-add-epic",
		map[string]any{"id": "does-not-exist", "epicId": "EP-1"}, "WS-A")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("item-add-epic on missing item: status = %d, want 404 (via roadmapErr)", resp.StatusCode)
	}
}
