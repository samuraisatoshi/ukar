package workspace_test

import (
	"context"
	"errors"
	"testing"
	"time"

	wsapp "github.com/samuraisatoshi/ukar/internal/app/workspace"
	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// stubSessionRepo satisfies ctxdomain.SessionRepository for guard tests.
type stubSessionRepo struct {
	sessions map[string]ctxdomain.Session
}

func (r *stubSessionRepo) FindByID(_ context.Context, id string) (ctxdomain.Session, error) {
	if s, ok := r.sessions[id]; ok {
		return s, nil
	}
	return ctxdomain.Session{}, errors.New("not found")
}
func (r *stubSessionRepo) FindActive(_ context.Context, _ string) (*ctxdomain.Session, error) {
	return nil, nil
}
func (r *stubSessionRepo) List(_ context.Context, _ string) ([]ctxdomain.Session, error) {
	return nil, nil
}
func (r *stubSessionRepo) Save(_ context.Context, _ ctxdomain.Session) error { return nil }
func (r *stubSessionRepo) Delete(_ context.Context, _ string) error          { return nil }

// ── helpers ──────────────────────────────────────────────────────────────────

func makeGuardWS(id, dir string, wsType wsdomain.WorkspaceType) *wsdomain.Workspace {
	return &wsdomain.Workspace{
		ID:            wsdomain.MustWorkspaceID(id),
		Name:          id,
		Directory:     dir,
		Status:        wsdomain.StatusActive,
		WorkspaceType: wsType,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}
}

func makeGuardSession(id, gitWsID string) ctxdomain.Session {
	return ctxdomain.ReconstituteSession(
		id, "WS", "test session", ctxdomain.SessionStatePlanning,
		"", ctxdomain.SessionTypeCardWork, "default",
		time.Now(), nil, "", gitWsID,
	)
}

func newGuard(wsRepo wsdomain.WorkspaceRepository, sessRepo ctxdomain.SessionRepository) *wsapp.GitGuard {
	return wsapp.NewGitGuard(wsRepo, sessRepo)
}

// ── tests ────────────────────────────────────────────────────────────────────

// TestGitGuard_I4_NoWorkspaceForRemoteMutate verifies that KindRemoteMutate
// with no resolvable workspace triggers invariant I4 (hard-deny).
func TestGitGuard_I4_NoWorkspaceForRemoteMutate(t *testing.T) {
	guard := newGuard(newStubWSRepo(), &stubSessionRepo{sessions: map[string]ctxdomain.Session{}})
	res, err := guard.Evaluate(context.Background(), wsapp.GuardInput{
		Kind: wsapp.KindRemoteMutate,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Decision.Allowed {
		t.Error("expected hard-deny (I4)")
	}
	if res.Decision.Invariant != "I4" {
		t.Errorf("expected invariant I4, got %q", res.Decision.Invariant)
	}
}

// TestGitGuard_I1_Disambiguation verifies that an ambiguous workspace
// resolution triggers invariant I1 for KindRemoteMutate.
// Two component workspaces score equal (component bonus only) — tied, no clear winner.
func TestGitGuard_I1_Disambiguation(t *testing.T) {
	wsRepo := newStubWSRepo()
	wsA := makeGuardWS("WS-A", "/srv/a", wsdomain.TypeComponent)
	wsB := makeGuardWS("WS-B", "/srv/b", wsdomain.TypeComponent)
	wsRepo.byID["WS-A"] = wsA
	wsRepo.byID["WS-B"] = wsB

	guard := newGuard(wsRepo, &stubSessionRepo{sessions: map[string]ctxdomain.Session{}})
	res, err := guard.Evaluate(context.Background(), wsapp.GuardInput{
		Kind:         wsapp.KindRemoteMutate,
		SourceBranch: "feature/shared",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Decision.Allowed {
		t.Error("expected hard-deny (I1)")
	}
	if res.Decision.Invariant != "I1" {
		t.Errorf("expected invariant I1, got %q", res.Decision.Invariant)
	}
	if !res.Resolution.Ambiguous {
		t.Error("expected Ambiguous=true in resolution")
	}
	if len(res.Resolution.Candidates) < 2 {
		t.Errorf("expected at least 2 candidates, got %d", len(res.Resolution.Candidates))
	}
}

// TestGitGuard_I2_MismatchWarning verifies that an explicit workspace_id
// that differs from session.git_workspace_id produces an I2 soft warning
// but still allows the operation.
func TestGitGuard_I2_MismatchWarning(t *testing.T) {
	wsRepo := newStubWSRepo()
	wsA := makeGuardWS("WS-A", "/srv/a", wsdomain.TypeStandalone)
	wsA.ADOProject = "IA"
	wsA.ADORepoID = "repo-a"
	wsRepo.byID["WS-A"] = wsA

	sess := makeGuardSession("sess-1", "WS-B") // session points to different workspace
	sessRepo := &stubSessionRepo{sessions: map[string]ctxdomain.Session{"sess-1": sess}}

	guard := newGuard(wsRepo, sessRepo)
	res, err := guard.Evaluate(context.Background(), wsapp.GuardInput{
		Kind:        wsapp.KindRemoteMutate,
		WorkspaceID: "WS-A",
		SessionID:   "sess-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Decision.Allowed {
		t.Errorf("expected allowed, got denied: %s", res.Decision.Message)
	}
	if len(res.Warnings) == 0 {
		t.Error("expected I2 warning, got none")
	}
	if res.Warnings[0].Code != "I2" {
		t.Errorf("expected warning code I2, got %q", res.Warnings[0].Code)
	}
}

// TestGitGuard_ExplicitWorkspaceID_Resolves verifies that an explicit
// workspace_id resolves and is returned in GuardResult.Workspace.
func TestGitGuard_ExplicitWorkspaceID_Resolves(t *testing.T) {
	wsRepo := newStubWSRepo()
	ws := makeGuardWS("WS-X", "/srv/x", wsdomain.TypeStandalone)
	ws.ADOProject = "ProjectX"
	ws.ADORepoID = "repo-x"
	wsRepo.byID["WS-X"] = ws

	guard := newGuard(wsRepo, &stubSessionRepo{sessions: map[string]ctxdomain.Session{}})
	res, err := guard.Evaluate(context.Background(), wsapp.GuardInput{
		Kind:        wsapp.KindRemoteMutate,
		WorkspaceID: "WS-X",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Decision.Allowed {
		t.Errorf("expected allowed, got: %s", res.Decision.Message)
	}
	if res.Workspace == nil || res.Workspace.ID.String() != "WS-X" {
		t.Error("expected Workspace=WS-X in result")
	}
}
