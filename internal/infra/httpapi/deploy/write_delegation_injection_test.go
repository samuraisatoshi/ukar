package deployhttp

// write_delegation_injection_test.go — post-review fix (2026-08-29, T07):
// deploy.manifest-save must never let a wire body smuggle delegated_writers
// into a new or legacy-unowned manifest with zero by_human check. Reproduces
// the probe the independent code review used to confirm the CRITICAL finding.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

func TestAuthz_Save_NewManifest_CannotInjectDelegatedWriters(t *testing.T) {
	inner := newMapSvc()
	a := newAuthzManifestSvc(inner, "COMP-X", "ORCH", nil)

	// COMP-X saves a brand-new manifest with delegated_writers set directly in
	// the wire body — no SetWriteDelegation call, no by_human anywhere.
	err := a.Save(context.Background(), deploy.Manifest{
		Service: "api", Env: "prod",
		Ownership: shared.Ownership{DelegatedWriters: []string{"COMP-EVIL"}},
	})
	if err != nil {
		t.Fatalf("save must succeed (COMP-X becomes owner): %v", err)
	}
	if got := inner.store["api|prod"].DelegatedWriters; len(got) != 0 {
		t.Fatalf("delegated_writers from the wire must be stripped on a new manifest; got %v", got)
	}

	// COMP-EVIL must still be forbidden — the injection must not have worked.
	evil := newAuthzManifestSvc(inner, "COMP-EVIL", "ORCH", nil)
	if _, err := evil.AddEnvVar(context.Background(), "api", "prod", deploy.EnvVar{Key: "X"}); !errors.Is(err, errForbidden) {
		t.Fatalf("COMP-EVIL must NOT have gained write access via manifest-save, got %v", err)
	}
}

func TestAuthz_Save_LegacyUnowned_CannotInjectDelegatedWriters(t *testing.T) {
	inner := newMapSvc(owned("legacy", "dev", "", false)) // no owner (legacy)
	b := newAuthzManifestSvc(inner, "COMP-B", "ORCH", nil)

	err := b.Save(context.Background(), deploy.Manifest{
		Service: "legacy", Env: "dev",
		Ownership: shared.Ownership{DelegatedWriters: []string{"COMP-EVIL"}},
	})
	if err != nil {
		t.Fatalf("legacy adoption save must succeed: %v", err)
	}
	if got := inner.store["legacy|dev"].DelegatedWriters; len(got) != 0 {
		t.Fatalf("delegated_writers from the wire must be stripped on legacy adoption; got %v", got)
	}

	evil := newAuthzManifestSvc(inner, "COMP-EVIL", "ORCH", nil)
	if _, err := evil.AddEnvVar(context.Background(), "legacy", "dev", deploy.EnvVar{Key: "X"}); !errors.Is(err, errForbidden) {
		t.Fatalf("COMP-EVIL must NOT have gained write access via legacy-adoption manifest-save, got %v", err)
	}
}

// TestAuthz_Save_CannotForgeDelegationAudit is the regression test for NOVO-1
// (re-review, 2026-08-29): an earlier fix stripped DelegatedWriters from the
// manifest-save wire body but left DelegationAudit forgeable — an agent could
// plant a fake grantor/justification (or a fake RevokedAt hiding a real
// grant) with zero by_human anywhere. Reproduces the reviewer's probe.
func TestAuthz_Save_CannotForgeDelegationAudit(t *testing.T) {
	inner := newMapSvc()
	a := newAuthzManifestSvc(inner, "COMP-X", "ORCH", nil)

	err := a.Save(context.Background(), deploy.Manifest{
		Service: "api", Env: "prod",
		Ownership: shared.Ownership{
			DelegationAudit: []shared.DelegationGrant{{
				Workspace:     "COMP-EVIL",
				GrantedBy:     "SECURITY-TEAM-HUMANO",
				Justification: "aprovado em reuniao (FORJADO)",
				GrantedAt:     time.Now(),
			}},
		},
	})
	if err != nil {
		t.Fatalf("save must succeed (COMP-X becomes owner): %v", err)
	}
	if got := inner.store["api|prod"].DelegationAudit; len(got) != 0 {
		t.Fatalf("delegation_audit from the wire must be stripped on a new manifest; got %+v", got)
	}
}
