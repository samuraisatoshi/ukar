package kbhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/tip"
)

// ---------------------------------------------------------------------------
// Fake service
// ---------------------------------------------------------------------------

type fakeTipSvc struct {
	addFn         func(ctx context.Context, t tip.Tip) (tip.Tip, error)
	updateFn      func(ctx context.Context, workspaceID, tipID, content string, category tip.Category) (tip.Tip, error)
	listFn        func(ctx context.Context, workspaceID string, category tip.Category) ([]tip.Tip, error)
	deleteFn      func(ctx context.Context, tipID string) error
	searchFn      func(ctx context.Context, workspaceID, query string, k int) ([]tip.Tip, error)
	sessionLoadFn func(ctx context.Context, workspaceID string, k int) (string, error)
	bulkLoadFn    func(ctx context.Context, workspaceID string, tips []tip.Tip) (int, int, error)
}

func (f *fakeTipSvc) Add(ctx context.Context, t tip.Tip) (tip.Tip, error) {
	return f.addFn(ctx, t)
}
func (f *fakeTipSvc) Update(ctx context.Context, workspaceID, tipID, content string, category tip.Category) (tip.Tip, error) {
	return f.updateFn(ctx, workspaceID, tipID, content, category)
}
func (f *fakeTipSvc) List(ctx context.Context, workspaceID string, category tip.Category) ([]tip.Tip, error) {
	return f.listFn(ctx, workspaceID, category)
}
func (f *fakeTipSvc) Delete(ctx context.Context, tipID string) error {
	return f.deleteFn(ctx, tipID)
}
func (f *fakeTipSvc) Search(ctx context.Context, workspaceID, query string, k int) ([]tip.Tip, error) {
	return f.searchFn(ctx, workspaceID, query, k)
}
func (f *fakeTipSvc) SessionLoad(ctx context.Context, workspaceID string, k int) (string, error) {
	return f.sessionLoadFn(ctx, workspaceID, k)
}
func (f *fakeTipSvc) BulkLoad(ctx context.Context, workspaceID string, tips []tip.Tip) (int, int, error) {
	return f.bulkLoadFn(ctx, workspaceID, tips)
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func newTipMux(svc TipSvc) *http.ServeMux {
	mux := http.NewServeMux()
	NewTipHandlers(TipDeps{Svc: svc}).Register(mux)
	return mux
}

func postTip(mux *http.ServeMux, path string, body any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	return rr
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestTipUpdateHappyPath(t *testing.T) {
	svc := &fakeTipSvc{
		updateFn: func(_ context.Context, ws, id, content string, cat tip.Category) (tip.Tip, error) {
			return tip.Tip{ID: id, WorkspaceID: ws, Content: content, Category: cat}, nil
		},
	}
	rr := postTip(newTipMux(svc), "/tools/workspace.tip-update", map[string]string{
		"workspace_id": "ws-1",
		"tip_id":       "tip-1",
		"content":      "edited content",
		"category":     "operational",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp tipSlim
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.ID != "tip-1" || resp.Content != "edited content" || resp.Category != "operational" {
		t.Errorf("unexpected response: %+v", resp)
	}
}

func TestTipUpdateNotFound(t *testing.T) {
	svc := &fakeTipSvc{
		updateFn: func(_ context.Context, _, _, _ string, _ tip.Category) (tip.Tip, error) {
			return tip.Tip{}, tip.ErrNotFound
		},
	}
	rr := postTip(newTipMux(svc), "/tools/workspace.tip-update", map[string]string{
		"workspace_id": "ws-1", "tip_id": "ghost", "content": "x",
	})
	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestTipUpdateMissingTipID(t *testing.T) {
	rr := postTip(newTipMux(&fakeTipSvc{}), "/tools/workspace.tip-update", map[string]string{
		"workspace_id": "ws-1", "content": "x",
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing tip_id, got %d", rr.Code)
	}
}

func TestTipAddHappyPath(t *testing.T) {
	stored := tip.Tip{
		ID:          "tip-1",
		WorkspaceID: "ws-1",
		Content:     "use defer for cleanup",
		Category:    tip.CategoryFunctional,
		CreatedAt:   time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	svc := &fakeTipSvc{
		addFn: func(_ context.Context, _ tip.Tip) (tip.Tip, error) { return stored, nil },
	}
	rr := postTip(newTipMux(svc), "/tools/workspace.tip-add", map[string]string{
		"workspace_id": "ws-1",
		"content":      "use defer for cleanup",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp tipAddResp
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.ID != "tip-1" {
		t.Errorf("expected id=tip-1, got %q", resp.ID)
	}
	if resp.ContentHash == "" {
		t.Error("content_hash must not be empty")
	}
	if resp.CreatedAt == "" {
		t.Error("created_at must not be empty")
	}
}

func TestTipSessionLoadHappyPath(t *testing.T) {
	block := "## Workspace Tips\n- [functional] use defer for cleanup\n- [decisional] prefer composition over inheritance\n"
	svc := &fakeTipSvc{
		sessionLoadFn: func(_ context.Context, _ string, _ int) (string, error) {
			return block, nil
		},
	}
	rr := postTip(newTipMux(svc), "/tools/workspace.tip-session-load", map[string]string{
		"workspace_id": "ws-1",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp tipSessionLoadResp
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.ContextBlock != block {
		t.Error("context_block mismatch")
	}
	if resp.Count != 2 {
		t.Errorf("expected count=2, got %d", resp.Count)
	}
}

func TestTipBulkLoadHappyPath(t *testing.T) {
	svc := &fakeTipSvc{
		bulkLoadFn: func(_ context.Context, _ string, tips []tip.Tip) (int, int, error) {
			return len(tips), 0, nil
		},
	}
	rr := postTip(newTipMux(svc), "/tools/workspace.tip-bulk-load", map[string]any{
		"workspace_id": "ws-1",
		"tips": []map[string]string{
			{"content": "tip one", "category": "functional"},
			{"content": "tip two", "category": "decisional"},
		},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp tipBulkLoadResp
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Added != 2 {
		t.Errorf("expected added=2, got %d", resp.Added)
	}
	if resp.Skipped != 0 {
		t.Errorf("expected skipped=0, got %d", resp.Skipped)
	}
}

func TestTipAddMissingWorkspaceID(t *testing.T) {
	svc := &fakeTipSvc{}
	rr := postTip(newTipMux(svc), "/tools/workspace.tip-add", map[string]string{
		"content": "some tip",
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestTipDeleteHappyPath(t *testing.T) {
	svc := &fakeTipSvc{
		deleteFn: func(_ context.Context, tipID string) error { return nil },
	}
	rr := postTip(newTipMux(svc), "/tools/workspace.tip-delete", map[string]string{
		"tip_id": "tip-abc",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp map[string]bool
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !resp["ok"] {
		t.Error("expected ok=true")
	}
}
