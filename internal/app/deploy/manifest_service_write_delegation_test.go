package depapp

// manifest_service_write_delegation_test.go — split out of
// manifest_service_test.go (LOC guardrail): SetWriteDelegation regression
// test for NOVO-2 (re-review, 2026-08-29) — exercises the REAL ManifestService
// (not a test-only fake that re-implements the same logic) so a mutation in
// the production DelegationAudit wiring cannot slip through undetected.

import (
	"context"
	"testing"
)

func TestManifestServiceSetWriteDelegation_RecordsAuditTrail(t *testing.T) {
	svc, repo := newManifestSvc()
	ctx := context.Background()
	m := validManifest()
	m.Ownership.OwnerWorkspaceID = "BACK-END"
	_ = repo.SaveManifest(ctx, m)

	got, err := svc.SetWriteDelegation(ctx, m.Service, m.Env, "acme-api", true, "HUMAN-ORCH", "incident 123")
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	if len(got.DelegatedWriters) != 1 || got.DelegatedWriters[0] != "acme-api" {
		t.Fatalf("expected acme-api in DelegatedWriters, got %v", got.DelegatedWriters)
	}
	if len(got.DelegationAudit) != 1 {
		t.Fatalf("expected exactly one DelegationAudit record after grant, got %+v", got.DelegationAudit)
	}
	rec := got.DelegationAudit[0]
	if rec.Workspace != "acme-api" || rec.GrantedBy != "HUMAN-ORCH" || rec.Justification != "incident 123" {
		t.Fatalf("audit record fields wrong, got %+v", rec)
	}
	if rec.GrantedAt.IsZero() {
		t.Fatal("GrantedAt must be set")
	}
	if rec.RevokedAt != nil {
		t.Fatal("RevokedAt must be nil right after grant")
	}

	got, err = svc.SetWriteDelegation(ctx, m.Service, m.Env, "acme-api", false, "HUMAN-ORCH", "")
	if err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if len(got.DelegatedWriters) != 0 {
		t.Fatalf("expected DelegatedWriters empty after revoke, got %v", got.DelegatedWriters)
	}
	if len(got.DelegationAudit) != 1 || got.DelegationAudit[0].RevokedAt == nil {
		t.Fatalf("expected the existing audit record marked revoked, got %+v", got.DelegationAudit)
	}
}
