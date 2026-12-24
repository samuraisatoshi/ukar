package wshttp

// cd717_workspace_test.go — CD-717 errmap tests for workspace package.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

type stubWsRepo717 struct {
	ws  *wsdomain.Workspace
	err error
}

func (s *stubWsRepo717) FindByID(_ context.Context, _ string) (*wsdomain.Workspace, error) {
	return s.ws, s.err
}
func (s *stubWsRepo717) FindByDirectory(_ context.Context, _ string) (*wsdomain.Workspace, error) {
	return s.ws, s.err
}
func (s *stubWsRepo717) List(_ context.Context, _ string) ([]*wsdomain.Workspace, error) {
	return nil, nil
}
func (s *stubWsRepo717) Save(_ context.Context, _ *wsdomain.Workspace) error { return nil }
func (s *stubWsRepo717) Delete(_ context.Context, _ string) error            { return nil }
func (s *stubWsRepo717) DeleteChecked(_ context.Context, _ string, _ bool) (map[string]int, error) {
	return nil, nil
}
func (s *stubWsRepo717) FindGroupMembers(_ context.Context, _ string) ([]*wsdomain.Workspace, error) {
	return nil, nil
}
func (s *stubWsRepo717) FindByDirectoryPrefix(_ context.Context, _ string) (*wsdomain.Workspace, error) {
	return nil, nil
}
func (s *stubWsRepo717) Search(_ context.Context, _ string) ([]*wsdomain.Workspace, error) {
	return nil, nil
}

func TestGitstate_DBError_Returns500(t *testing.T) {
	h := NewGitstateHandlers(&stubWsRepo717{err: fmt.Errorf("pg: connection refused")})
	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/tools/gitstate", strings.NewReader(`{"workspace_id":"ws-1"}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("DB error: want 500, got %d", rr.Code)
	}
}

func TestGitstate_WorkspaceNotFound_Sentinel_Returns404(t *testing.T) {
	h := NewGitstateHandlers(&stubWsRepo717{err: fmt.Errorf("%w: ws-1", wsdomain.ErrNotFound)})
	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/tools/gitstate", strings.NewReader(`{"workspace_id":"ws-1"}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("sentinel not-found: want 404, got %d", rr.Code)
	}
}

func TestGitstate_NilWorkspace_Returns404(t *testing.T) {
	h := NewGitstateHandlers(&stubWsRepo717{ws: nil, err: nil})
	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/tools/gitstate", strings.NewReader(`{"workspace_id":"ws-1"}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("nil workspace: want 404, got %d", rr.Code)
	}
}

func TestWsErrStatus_NotFoundSentinel_Returns404(t *testing.T) {
	got := wsErrStatus(fmt.Errorf("wrap: %w", wsdomain.ErrNotFound))
	if got != http.StatusNotFound {
		t.Fatalf("want 404, got %d", got)
	}
}

func TestWsErrStatus_GenericError_Returns500(t *testing.T) {
	got := wsErrStatus(fmt.Errorf("sql: some DB error"))
	if got != http.StatusInternalServerError {
		t.Fatalf("want 500, got %d", got)
	}
}

func TestWsErrStatus_Nil_ReturnsOK(t *testing.T) {
	if got := wsErrStatus(nil); got != http.StatusOK {
		t.Fatalf("want 200, got %d", got)
	}
}

// TestWsErrStatus_ComponentRequiresParentSentinel_Returns400 is the regression
// test for CD-WORKSPACE-UPDATE-COMPONENT-500-MAPPING: workspace_update with
// workspaceType=component and no ParentWorkspaceID is a client validation
// error (ValidateGitConfig), not a server failure — it must map to 400, not
// fall through to the generic 500 default.
func TestWsErrStatus_ComponentRequiresParentSentinel_Returns400(t *testing.T) {
	got := wsErrStatus(fmt.Errorf("wrap: %w", wsdomain.ErrComponentRequiresParent))
	if got != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", got)
	}
}

// TestWsErrStatus_ParentNotOrchestratorSentinel_Returns400 and
// TestWsErrStatus_SelfParentSentinel_Returns400 are the CD-WORKSPACE-COMPONENT-
// PARENT-FIELD regression: workspace_update's error mapping must also treat
// the new parent-validation sentinels as client errors (400), not fall
// through to the generic 500 default like any unrecognized error would.
func TestWsErrStatus_ParentNotOrchestratorSentinel_Returns400(t *testing.T) {
	got := wsErrStatus(fmt.Errorf("wrap: %w", wsdomain.ErrParentNotOrchestrator))
	if got != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", got)
	}
}

func TestWsErrStatus_SelfParentSentinel_Returns400(t *testing.T) {
	got := wsErrStatus(fmt.Errorf("wrap: %w", wsdomain.ErrSelfParent))
	if got != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", got)
	}
}
