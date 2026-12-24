package workspace

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// ── fakes ────────────────────────────────────────────────────────────────────

type fakeWsRepo struct {
	data map[string]*workspace.Workspace
}

func (r *fakeWsRepo) FindByID(_ context.Context, id string) (*workspace.Workspace, error) {
	w, ok := r.data[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return w, nil
}
func (r *fakeWsRepo) FindByDirectory(_ context.Context, _ string) (*workspace.Workspace, error) {
	return nil, errors.New("not implemented")
}
func (r *fakeWsRepo) List(_ context.Context, _ string) ([]*workspace.Workspace, error) {
	return nil, nil
}
func (r *fakeWsRepo) Save(_ context.Context, _ *workspace.Workspace) error { return nil }
func (r *fakeWsRepo) Delete(_ context.Context, _ string) error             { return nil }
func (r *fakeWsRepo) DeleteChecked(_ context.Context, _ string, _ bool) (map[string]int, error) {
	return nil, nil
}
func (r *fakeWsRepo) FindByDirectoryPrefix(_ context.Context, _ string) (*workspace.Workspace, error) {
	return nil, nil
}
func (r *fakeWsRepo) FindGroupMembers(_ context.Context, _ string) ([]*workspace.Workspace, error) {
	return nil, nil
}
func (r *fakeWsRepo) Search(_ context.Context, q string) ([]*workspace.Workspace, error) {
	var out []*workspace.Workspace
	lower := strings.ToLower(q)
	for _, ws := range r.data {
		if strings.Contains(strings.ToLower(ws.ID.String()), lower) || strings.Contains(strings.ToLower(ws.Name), lower) {
			out = append(out, ws)
		}
	}
	return out, nil
}

type fakeDepRepo struct {
	deps []workspace.WorkspaceDep
}

func (r *fakeDepRepo) FindDeps(_ context.Context, sourceID string) ([]workspace.WorkspaceDep, error) {
	out := make([]workspace.WorkspaceDep, 0)
	for _, d := range r.deps {
		if d.SourceID == sourceID {
			out = append(out, d)
		}
	}
	return out, nil
}
func (r *fakeDepRepo) FindDependents(_ context.Context, targetID string) ([]workspace.WorkspaceDep, error) {
	out := make([]workspace.WorkspaceDep, 0)
	for _, d := range r.deps {
		if d.TargetID == targetID {
			out = append(out, d)
		}
	}
	return out, nil
}
func (r *fakeDepRepo) SaveDep(_ context.Context, dep workspace.WorkspaceDep) error { return nil }
func (r *fakeDepRepo) DeleteDep(_ context.Context, _, _ string) error              { return nil }

// ── helpers ───────────────────────────────────────────────────────────────────

func newAuthSvc(wsData map[string]*workspace.Workspace, deps []workspace.WorkspaceDep) *WorkspaceAuthService {
	return NewWorkspaceAuthService(&fakeWsRepo{data: wsData}, &fakeDepRepo{deps: deps})
}

// ── tests ─────────────────────────────────────────────────────────────────────

func TestAuthService_SameWorkspace(t *testing.T) {
	svc := newAuthSvc(nil, nil)
	ok, err := svc.IsAuthorized(context.Background(), "WS-A", "WS-A")
	if err != nil || !ok {
		t.Fatalf("same workspace must be authorized: ok=%v err=%v", ok, err)
	}
}

func TestAuthService_ParentCanAccessComponent(t *testing.T) {
	wsData := map[string]*workspace.Workspace{
		"WS-COMP": {ParentWorkspaceID: "WS-ORCH"},
	}
	svc := newAuthSvc(wsData, nil)
	ok, err := svc.IsAuthorized(context.Background(), "WS-ORCH", "WS-COMP")
	if err != nil || !ok {
		t.Fatalf("orchestrator must access component: ok=%v err=%v", ok, err)
	}
}

func TestAuthService_ExplicitDepLink(t *testing.T) {
	wsData := map[string]*workspace.Workspace{
		"WS-B": {ParentWorkspaceID: ""},
	}
	deps := []workspace.WorkspaceDep{{SourceID: "WS-A", TargetID: "WS-B"}}
	svc := newAuthSvc(wsData, deps)
	ok, err := svc.IsAuthorized(context.Background(), "WS-A", "WS-B")
	if err != nil || !ok {
		t.Fatalf("explicit dep link must authorize: ok=%v err=%v", ok, err)
	}
}

func TestAuthService_UnrelatedWorkspaces_Denied(t *testing.T) {
	wsData := map[string]*workspace.Workspace{
		"WS-B": {ParentWorkspaceID: "OTHER"},
	}
	svc := newAuthSvc(wsData, nil)
	ok, err := svc.IsAuthorized(context.Background(), "WS-A", "WS-B")
	if err != nil || ok {
		t.Fatalf("unrelated workspaces must be denied: ok=%v err=%v", ok, err)
	}
}

func TestAuthService_TargetNotFound_Denied(t *testing.T) {
	svc := newAuthSvc(map[string]*workspace.Workspace{}, nil)
	ok, err := svc.IsAuthorized(context.Background(), "WS-A", "WS-MISSING")
	if err != nil || ok {
		t.Fatalf("missing target must be denied (no error): ok=%v err=%v", ok, err)
	}
}

// TestAuthService_SameWorkspace_CaseInsensitive reproduces
// CD-UKAR-WS-ID-NORMALIZATION: a roster-derived identity ("AGENT-C") must
// resolve as the SAME workspace as its canonically-stored, differently-cased
// id ("agent-c") — a same-workspace write must never trip the cross-workspace
// gate just because the two strings differ in case.
func TestAuthService_SameWorkspace_CaseInsensitive(t *testing.T) {
	svc := newAuthSvc(nil, nil)
	ok, err := svc.IsAuthorized(context.Background(), "AGENT-C", "agent-c")
	if err != nil || !ok {
		t.Fatalf("same workspace with differing case must be authorized: ok=%v err=%v", ok, err)
	}
}

func TestAuthService_ParentCanAccessComponent_CaseInsensitive(t *testing.T) {
	wsData := map[string]*workspace.Workspace{
		"WS-COMP": {ParentWorkspaceID: "WS-ORCH"},
	}
	svc := newAuthSvc(wsData, nil)
	ok, err := svc.IsAuthorized(context.Background(), "ws-orch", "WS-COMP")
	if err != nil || !ok {
		t.Fatalf("orchestrator must access component despite requestor casing: ok=%v err=%v", ok, err)
	}
}

// TestAuthService_UnrelatedWorkspaces_StillDenied_DespiteCaseFold guards
// against the case-insensitive fix over-widening the gate: two genuinely
// distinct workspaces must still be denied, case-insensitivity notwithstanding.
func TestAuthService_UnrelatedWorkspaces_StillDenied_DespiteCaseFold(t *testing.T) {
	wsData := map[string]*workspace.Workspace{
		"WS-B": {ParentWorkspaceID: "OTHER"},
	}
	svc := newAuthSvc(wsData, nil)
	ok, err := svc.IsAuthorized(context.Background(), "ws-a", "WS-B")
	if err != nil || ok {
		t.Fatalf("unrelated workspaces must stay denied regardless of casing: ok=%v err=%v", ok, err)
	}
}
