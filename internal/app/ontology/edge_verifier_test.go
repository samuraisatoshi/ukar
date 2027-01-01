package ontology_test

import (
	"context"
	"testing"

	apponto "github.com/samuraisatoshi/ukar/internal/app/ontology"
	domonto "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	tboxloader "github.com/samuraisatoshi/ukar/internal/ontology"
)

type stubEdgeEvidence struct {
	code  map[string]apponto.CodeEntityEvidence
	files map[string]struct {
		hash   string
		exists bool
		err    error
	}
}

func (s stubEdgeEvidence) LookupCodeEntities(_ context.Context, _ string, fqns []string) (map[string]apponto.CodeEntityEvidence, error) {
	out := make(map[string]apponto.CodeEntityEvidence, len(fqns))
	for _, f := range fqns {
		if ev, ok := s.code[f]; ok {
			out[f] = ev
		}
	}
	return out, nil
}

func (s stubEdgeEvidence) HashWorkspaceFile(_ context.Context, _, relPath string) (string, bool, error) {
	if f, ok := s.files[relPath]; ok {
		return f.hash, f.exists, f.err
	}
	return "", false, nil
}

func TestEdgeVerificationService_AllTransitionsAndDryRun(t *testing.T) {
	tb, err := tboxloader.LoadDomainTBox()
	if err != nil {
		t.Fatalf("LoadDomainTBox: %v", err)
	}
	ctx := context.Background()
	repo := newMemOntoRepo()
	svc := apponto.NewService(repo, repo, tb)

	// Seed nodes: active capability, quarantined capability, deprecated capability, active constraint, active invariant.
	mustNode := func(id string, kind domonto.NodeKind, st domonto.LifecycleStatus) {
		if _, err := svc.UpsertNode(ctx, apponto.UpsertNodeInput{
			ID: id, WorkspaceID: "ws", Kind: kind, Title: id, Status: st,
		}); err != nil {
			t.Fatalf("upsert %s: %v", id, err)
		}
	}
	mustNode("CAP-ACTIVE", domonto.NodeCapability, domonto.StatusImplemented)
	mustNode("CAP-QUAR", domonto.NodeCapability, domonto.StatusProposed)
	mustNode("CAP-DEPR", domonto.NodeCapability, domonto.StatusDeprecated)
	mustNode("CONST-SEC-DB_ACCESS", domonto.NodeConstraint, domonto.StatusImplemented)
	mustNode("INV-SPEC-1", domonto.NodeInvariant, domonto.StatusImplemented)

	mustEdge := func(id, fromID string, toKind domonto.EndpointKind, toID string, kind domonto.RelationKind, st domonto.LifecycleStatus, hash string) {
		if _, err := svc.LinkEdge(ctx, apponto.LinkEdgeInput{
			ID: id, WorkspaceID: "ws",
			FromKind: domonto.EndpointOntology, FromID: fromID,
			ToKind: toKind, ToID: toID,
			Kind: kind, Status: st, Provenance: domonto.ProvenanceExtractedAST, TargetHash: hash,
		}); err != nil {
			t.Fatalf("link %s: %v", id, err)
		}
	}
	mustEdge("e-promote", "CAP-ACTIVE", domonto.EndpointCodeEntity, "pkg.Good", domonto.RelRealizedBy, domonto.StatusProposed, "")
	mustEdge("e-missing-prop", "CAP-ACTIVE", domonto.EndpointCodeEntity, "pkg.Gone", domonto.RelRealizedBy, domonto.StatusProposed, "")
	mustEdge("e-missing-ver", "CAP-ACTIVE", domonto.EndpointCodeEntity, "pkg.GoneVer", domonto.RelRealizedBy, domonto.StatusVerified, "oldgone")
	mustEdge("e-drift", "CAP-ACTIVE", domonto.EndpointCodeEntity, "pkg.Changed", domonto.RelRealizedBy, domonto.StatusVerified, "oldhash")
	mustEdge("e-fresh", "CAP-ACTIVE", domonto.EndpointCodeEntity, "pkg.Same", domonto.RelRealizedBy, domonto.StatusVerified, "samehash")
	mustEdge("e-quar", "CAP-QUAR", domonto.EndpointCodeEntity, "pkg.Good", domonto.RelRealizedBy, domonto.StatusProposed, "")
	mustEdge("e-depr", "CAP-DEPR", domonto.EndpointCodeEntity, "pkg.Good", domonto.RelRealizedBy, domonto.StatusProposed, "")
	mustEdge("e-role-ok", "CONST-SEC-DB_ACCESS", domonto.EndpointCodeEntity, "pkg.DB", domonto.RelEnforcedBy, domonto.StatusProposed, "")
	mustEdge("e-role-bad", "CONST-SEC-DB_ACCESS", domonto.EndpointCodeEntity, "pkg.NoRole", domonto.RelEnforcedBy, domonto.StatusProposed, "")
	mustEdge("e-impl-drift", "CAP-ACTIVE", domonto.EndpointCodeEntity, "pkg.Changed", domonto.RelRealizedBy, domonto.StatusImplemented, "oldimpl")
	mustEdge("e-tla-ok", "INV-SPEC-1", domonto.EndpointTLASpec, "spec/ok.spock", domonto.RelVerifiedBy, domonto.StatusImplemented, "")
	mustEdge("e-tla-miss", "INV-SPEC-1", domonto.EndpointVaultDoc, "docs/missing.md", domonto.RelVerifiedBy, domonto.StatusVerified, "hdoc")

	ev := stubEdgeEvidence{
		code: map[string]apponto.CodeEntityEvidence{
			"pkg.Good":    {FQN: "pkg.Good", ContentHash: "hgood"},
			"pkg.Changed": {FQN: "pkg.Changed", ContentHash: "newhash"},
			"pkg.Same":    {FQN: "pkg.Same", ContentHash: "samehash"},
			"pkg.DB":      {FQN: "pkg.DB", ContentHash: "hdb", Roles: []string{"db_access"}},
			"pkg.NoRole":  {FQN: "pkg.NoRole", ContentHash: "hnr", Roles: []string{"http_handler"}},
		},
		files: map[string]struct {
			hash   string
			exists bool
			err    error
		}{
			"spec/ok.spock": {hash: "htla", exists: true},
		},
	}

	verifier := apponto.NewEdgeVerificationService(svc, ev)

	// Dry run performs zero writes.
	dry, err := verifier.Verify(ctx, apponto.VerifyEdgesInput{WorkspaceID: "ws", DryRun: true, IncludeImplemented: true})
	if err != nil {
		t.Fatalf("dry Verify: %v", err)
	}
	if dry.PromotedToVerified != 3 || dry.AlreadyVerified != 1 || dry.Deprecated != 3 || dry.Drifted != 4 || dry.SkippedQuarantined != 1 || dry.RoleMismatches != 1 {
		t.Fatalf("unexpected dry report: %+v", dry)
	}
	if e, _ := svc.GetEdge(ctx, "ws", "e-promote"); e.Status != domonto.StatusProposed {
		t.Fatalf("dry run mutated e-promote: %+v", e)
	}

	// Real run persists every transition accurately.
	rep, err := verifier.Verify(ctx, apponto.VerifyEdgesInput{WorkspaceID: "ws", IncludeImplemented: true})
	if err != nil {
		t.Fatalf("real Verify: %v", err)
	}
	if rep.PromotedToVerified != 3 || rep.AlreadyVerified != 1 || rep.Deprecated != 3 || rep.Drifted != 4 {
		t.Fatalf("unexpected report: %+v", rep)
	}
	assertEdge := func(id string, wantSt domonto.LifecycleStatus, wantHash string) {
		t.Helper()
		e, err := svc.GetEdge(ctx, "ws", id)
		if err != nil || e.Status != wantSt || e.TargetHash != wantHash {
			t.Fatalf("edge %s: got status=%q hash=%q err=%v, want %q/%q", id, e.Status, e.TargetHash, err, wantSt, wantHash)
		}
	}
	assertEdge("e-promote", domonto.StatusVerified, "hgood")
	assertEdge("e-role-ok", domonto.StatusVerified, "hdb")
	assertEdge("e-tla-ok", domonto.StatusVerified, "htla")
	assertEdge("e-missing-prop", domonto.StatusDeprecated, "")
	assertEdge("e-role-bad", domonto.StatusDeprecated, "")
	assertEdge("e-depr", domonto.StatusDeprecated, "")
	assertEdge("e-quar", domonto.StatusProposed, "")
	assertEdge("e-drift", domonto.StatusDrifted, "oldhash")
	assertEdge("e-impl-drift", domonto.StatusDrifted, "oldimpl")
	assertEdge("e-missing-ver", domonto.StatusDrifted, "oldgone")
	assertEdge("e-tla-miss", domonto.StatusDrifted, "hdoc")
	assertEdge("e-fresh", domonto.StatusVerified, "samehash")
}

func TestEdgeVerificationService_ConsecutiveRunsIdempotent(t *testing.T) {
	tb, err := tboxloader.LoadDomainTBox()
	if err != nil {
		t.Fatalf("LoadDomainTBox: %v", err)
	}
	ctx := context.Background()
	repo := newMemOntoRepo()
	svc := apponto.NewService(repo, repo, tb)

	if _, err := svc.UpsertNode(ctx, apponto.UpsertNodeInput{
		ID: "CAP-STABLE", WorkspaceID: "ws", Kind: domonto.NodeCapability, Title: "Stable", Status: domonto.StatusImplemented,
	}); err != nil {
		t.Fatalf("upsert node: %v", err)
	}
	if _, err := svc.LinkEdge(ctx, apponto.LinkEdgeInput{
		ID: "e-stable", WorkspaceID: "ws",
		FromKind: domonto.EndpointOntology, FromID: "CAP-STABLE",
		ToKind: domonto.EndpointCodeEntity, ToID: "pkg.Stable",
		Kind: domonto.RelRealizedBy, Status: domonto.StatusProposed, Provenance: domonto.ProvenanceExtractedAST,
	}); err != nil {
		t.Fatalf("link edge: %v", err)
	}

	ev := stubEdgeEvidence{
		code: map[string]apponto.CodeEntityEvidence{
			"pkg.Stable": {FQN: "pkg.Stable", ContentHash: "code-hash-stable"},
		},
	}
	verifier := apponto.NewEdgeVerificationService(svc, ev)

	first, err := verifier.Verify(ctx, apponto.VerifyEdgesInput{WorkspaceID: "ws", IncludeImplemented: true})
	if err != nil {
		t.Fatalf("first Verify: %v", err)
	}
	if first.PromotedToVerified != 1 || first.Drifted != 0 || first.AlreadyVerified != 0 {
		t.Fatalf("unexpected first report: %+v", first)
	}

	second, err := verifier.Verify(ctx, apponto.VerifyEdgesInput{WorkspaceID: "ws", IncludeImplemented: true})
	if err != nil {
		t.Fatalf("second Verify: %v", err)
	}
	if second.PromotedToVerified != 0 || second.Drifted != 0 || second.AlreadyVerified != 1 {
		t.Fatalf("unexpected second report: %+v", second)
	}

	edge, err := svc.GetEdge(ctx, "ws", "e-stable")
	if err != nil || edge.Status != domonto.StatusVerified || edge.TargetHash != "code-hash-stable" {
		t.Fatalf("edge after consecutive runs: status=%q hash=%q err=%v", edge.Status, edge.TargetHash, err)
	}
}
