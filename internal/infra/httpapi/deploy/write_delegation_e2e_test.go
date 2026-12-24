package deployhttp

// write_delegation_e2e_test.go — Decision D (2026-08-29), T06: the full round
// trip through the authz decorator — a non-owner is 403 before delegation,
// writes successfully once delegated, and is 403 again after revocation. This
// is the integration proof that DelegatedWriters (T01), SetWriteDelegation
// (T02), and the authz bypass (T03) actually compose end-to-end; the HTTP
// handler's own validation (by_human, justification, workspace existence) is
// covered separately in write_delegation_test.go.

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// SetWriteDelegation mirrors SetOwnership's in-memory mutation for mapManifestSvc
// (defined in authz_manifest_test.go), so this test can drive delegation through
// the same fake used by the rest of the EP-117 authz suite. Also records the
// DelegationAudit trail, mirroring ManifestService.SetWriteDelegation.
func (m *mapManifestSvc) SetWriteDelegation(_ context.Context, service string, env deploy.Env, delegateWorkspaceID string, grant bool, grantedBy, justification string) (deploy.Manifest, error) {
	key := service + "|" + string(env)
	man := m.store[key]
	now := time.Now()
	if grant {
		man.Ownership = man.Ownership.WithDelegatedWriter(delegateWorkspaceID).
			WithDelegationRecord(delegateWorkspaceID, grantedBy, justification, now)
	} else {
		man.Ownership = man.Ownership.WithoutDelegatedWriter(delegateWorkspaceID).
			WithDelegationRevokeRecord(delegateWorkspaceID, now)
	}
	m.store[key] = man
	return man, nil
}

func TestAuthz_WriteDelegation_GrantThenRevoke(t *testing.T) {
	inner := newMapSvc(owned("api", "dev", "COMP-A", false))
	a := newAuthzManifestSvc(inner, "COMP-A", "ORCH", nil) // owner
	b := newAuthzManifestSvc(inner, "COMP-B", "ORCH", nil) // non-owner, delegate-to-be

	// Baseline: non-owner blocked before any delegation.
	if _, err := b.AddEnvVar(context.Background(), "api", "dev", deploy.EnvVar{Key: "X"}); !errors.Is(err, errForbidden) {
		t.Fatalf("non-owner must be forbidden before delegation, got %v", err)
	}

	// Grant.
	if _, err := a.SetWriteDelegation(context.Background(), "api", "dev", "COMP-B", true, "COMP-A", "onboarding COMP-B"); err != nil {
		t.Fatalf("grant delegation: %v", err)
	}
	if _, err := b.AddEnvVar(context.Background(), "api", "dev", deploy.EnvVar{Key: "X"}); err != nil {
		t.Fatalf("delegated writer must be able to write after grant, got %v", err)
	}
	// Owner's own write authority is unaffected by delegating to someone else.
	if _, err := a.AddEnvVar(context.Background(), "api", "dev", deploy.EnvVar{Key: "Y"}); err != nil {
		t.Fatalf("owner must still write after delegating, got %v", err)
	}
	audit := inner.store["api|dev"].DelegationAudit
	if len(audit) != 1 || audit[0].Workspace != "COMP-B" || audit[0].GrantedBy != "COMP-A" ||
		audit[0].Justification != "onboarding COMP-B" || audit[0].RevokedAt != nil {
		t.Fatalf("grant must be recorded in DelegationAudit, got %+v", audit)
	}

	// Revoke.
	if _, err := a.SetWriteDelegation(context.Background(), "api", "dev", "COMP-B", false, "COMP-A", ""); err != nil {
		t.Fatalf("revoke delegation: %v", err)
	}
	if _, err := b.AddEnvVar(context.Background(), "api", "dev", deploy.EnvVar{Key: "X"}); !errors.Is(err, errForbidden) {
		t.Fatalf("non-owner must be forbidden again after revoke, got %v", err)
	}
	audit = inner.store["api|dev"].DelegationAudit
	if len(audit) != 1 || audit[0].RevokedAt == nil {
		t.Fatalf("revoke must mark RevokedAt on the existing grant record, got %+v", audit)
	}
}

// TestAuthz_DelegatedWriter_CanReadThroughDecorator is the regression test for
// finding #3 (post-review re-review): it must call b.Get — the DECORATED
// authzManifestSvc.Get, which is what every read-before-write mutation handler
// (add-consumer, transfer-owner, who-owns) actually goes through — not the
// inner service's Get, which is unauthorized and would pass even with the bug
// present. That distinction is exactly why the original e2e test (AddEnvVar
// only, which reads via the UNDECORATED inner.Get inside mapManifestSvc) went
// green despite CanRead not yet consulting DelegatedWriters.
func TestAuthz_DelegatedWriter_CanReadThroughDecorator(t *testing.T) {
	inner := newMapSvc(owned("api", "dev", "COMP-A", false))
	a := newAuthzManifestSvc(inner, "COMP-A", "ORCH", nil)
	b := newAuthzManifestSvc(inner, "COMP-B", "ORCH", nil)

	if _, err := b.Get(context.Background(), "api", "dev"); !errors.Is(err, errForbidden) {
		t.Fatalf("non-delegated non-owner must not read through the decorator, got %v", err)
	}

	if _, err := a.SetWriteDelegation(context.Background(), "api", "dev", "COMP-B", true, "COMP-A", "x"); err != nil {
		t.Fatalf("grant delegation: %v", err)
	}
	if _, err := b.Get(context.Background(), "api", "dev"); err != nil {
		t.Fatalf("delegated writer must be able to Get through authzManifestSvc, got %v", err)
	}

	if _, err := a.SetWriteDelegation(context.Background(), "api", "dev", "COMP-B", false, "COMP-A", ""); err != nil {
		t.Fatalf("revoke delegation: %v", err)
	}
	if _, err := b.Get(context.Background(), "api", "dev"); !errors.Is(err, errForbidden) {
		t.Fatalf("revoked delegated writer must not read through the decorator anymore, got %v", err)
	}
}

// TestWriteDelegation_NonOwnerRequestorCanDelegate is the regression test for
// NOVO-5 (re-review, 2026-08-29): a human-approved delegation request from a
// requestor who is NEITHER the owner NOR the orchestrator — the feature's core
// use case — must succeed. Unlike the other handler-level tests in
// write_delegation_test.go (which use DeployDeps{Manifest: spy} and so never
// exercise the authz decorator at all), this test wires ManifestFactory +
// Workspaces so h.manifest(r) returns a REAL authzManifestSvc — reproducing
// the exact production path where the platform-owned pre-check regressed to
// reading through the decorated (CanRead-gated) service instead of the raw one.
func TestWriteDelegation_NonOwnerRequestorCanDelegate(t *testing.T) {
	inner := newMapSvc(owned("core-api", "prod", "COMP-A", false))
	h := NewDeployHandlers(DeployDeps{
		ManifestFactory:    func(scope string) DeployManifestSvc { return inner },
		Workspaces:         scopeSpyScoper{mapping: map[string]string{"COMP-B": "ORCH"}},
		WorkspaceExistence: fakeWorkspaceExistence{known: map[string]bool{"COMP-B": true}},
	})
	body := `{"service":"core-api","env":"prod","delegate_workspace_id":"COMP-B","justification":"human approved","by_human":true}`
	r := httptest.NewRequest("POST", "/tools/deploy.manifest-set-write-delegation", strings.NewReader(body))
	r.Header.Set("X-Ukar-Workspace", "COMP-B")
	w := httptest.NewRecorder()
	h.handleManifestSetWriteDelegation(w, r)
	if w.Code != 200 {
		t.Fatalf("a human-approved delegation request from a non-owner, non-orchestrator requestor must succeed (the whole point of the feature), got %d body=%s", w.Code, w.Body.String())
	}
	if got := inner.store["core-api|prod"].DelegatedWriters; len(got) != 1 || got[0] != "COMP-B" {
		t.Fatalf("expected COMP-B to be recorded as a delegated writer, got %v", got)
	}
}
