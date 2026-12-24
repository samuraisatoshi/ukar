package depapp

// CD-DEPLOY-MANIFEST-RETIRE: the use case of the retire. One test for each failure step. Each test
// reads the state back from the fakes: the manifest in the repo, the archive rows, the audit entries.

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// retireLog records the order of the calls of all the fakes.
type retireLog struct{ steps []string }

func (l *retireLog) add(s string) { l.steps = append(l.steps, s) }

type retireRepo struct {
	*fakeManifestRepo
	log       *retireLog
	deleteErr error
	deleted   []string
}

func (r *retireRepo) DeleteManifest(ctx context.Context, service string, env deploy.Env) error {
	r.log.add("delete")
	r.deleted = append(r.deleted, repoKey(service, env))
	if r.deleteErr != nil {
		return r.deleteErr
	}
	return r.fakeManifestRepo.DeleteManifest(ctx, service, env)
}

type retireArchive struct {
	log  *retireLog
	recs []ArchiveRecord
	err  error
	id   string
}

func (a *retireArchive) ArchiveManifest(_ context.Context, rec ArchiveRecord) (string, error) {
	a.log.add("archive")
	if a.err != nil {
		return "", a.err
	}
	a.recs = append(a.recs, rec)
	return a.id, nil
}

type graphCall struct {
	workspace, service, reason, actor string
	env                               deploy.Env
	workload                          deploy.WorkloadType
}

type retireGraph struct {
	log        *retireLog
	preview    EntityPreview
	previewErr error
	removal    EntityRemoval
	removeErr  error
	previews   []graphCall
	removals   []graphCall
}

func (g *retireGraph) PreviewServiceEntity(_ context.Context, ws string, env deploy.Env, service string, workload deploy.WorkloadType) (EntityPreview, error) {
	g.log.add("preview")
	g.previews = append(g.previews, graphCall{workspace: ws, env: env, service: service, workload: workload})
	return g.preview, g.previewErr
}

func (g *retireGraph) RemoveServiceEntity(_ context.Context, ws string, env deploy.Env, service string, workload deploy.WorkloadType, reason, actor string) (EntityRemoval, error) {
	g.log.add("remove")
	if g.removeErr != nil {
		return EntityRemoval{}, g.removeErr
	}
	g.removals = append(g.removals, graphCall{workspace: ws, env: env, service: service, workload: workload, reason: reason, actor: actor})
	return g.removal, nil
}

type retireChanges struct {
	log  *retireLog
	recs []ManifestChange
	err  error
}

func (c *retireChanges) RecordManifestChange(_ context.Context, rc ManifestChange) error {
	c.log.add("audit")
	if c.err != nil {
		return c.err
	}
	c.recs = append(c.recs, rc)
	return nil
}

type retireRig struct {
	log     *retireLog
	repo    *retireRepo
	archive *retireArchive
	graph   *retireGraph
	changes *retireChanges
	orig    deploy.Manifest
}

const retireEntityID = "dev:service:core-api"

func newRetireRig(t *testing.T) *retireRig {
	t.Helper()
	log := &retireLog{}
	orig := everyFieldManifest(t, "sa@p.iam")
	repo := &retireRepo{fakeManifestRepo: newFakeManifestRepo(), log: log}
	if err := repo.fakeManifestRepo.SaveManifest(context.Background(), orig); err != nil {
		t.Fatal(err)
	}
	other := orig
	other.Service = "other-api"
	if err := repo.fakeManifestRepo.SaveManifest(context.Background(), other); err != nil {
		t.Fatal(err)
	}
	return &retireRig{
		log: log, repo: repo, orig: orig,
		archive: &retireArchive{log: log, id: "arc-1"},
		graph: &retireGraph{log: log,
			preview: EntityPreview{EntityID: retireEntityID, Exists: true, EdgeIDs: []string{"e1", "e2"}},
			removal: EntityRemoval{EntityID: retireEntityID, Removed: true, EdgeIDs: []string{"e1", "e2"}}},
		changes: &retireChanges{log: log},
	}
}

func (g *retireRig) retirer() *ManifestRetirer {
	return NewManifestRetirer(g.repo, g.archive, g.graph, g.changes)
}

func (g *retireRig) req() RetireRequest {
	return RetireRequest{WorkspaceID: "WS-1", Service: "core-api", Env: deploy.EnvDev, Reason: "  stale since March  ", Actor: "sess-1"}
}

func (g *retireRig) stored(service string) bool {
	_, err := g.repo.GetManifest(context.Background(), service, deploy.EnvDev)
	return err == nil
}

func (g *retireRig) wantLog(t *testing.T, want ...string) {
	t.Helper()
	if !reflect.DeepEqual(g.log.steps, want) {
		t.Fatalf("calls = %v, want %v", g.log.steps, want)
	}
}

func asRetireError(t *testing.T, err error) *RetireError {
	t.Helper()
	var re *RetireError
	if !errors.As(err, &re) {
		t.Fatalf("want a *RetireError, got %T: %v", err, err)
	}
	return re
}

func TestRetire_RealCallRunsTheStepsInOrder(t *testing.T) {
	rig := newRetireRig(t)
	res, err := rig.retirer().Retire(context.Background(), rig.req())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	rig.wantLog(t, "preview", "archive", "delete", "remove", "audit")
	wantSteps := []deploy.RetireStep{deploy.RetireStepArchive, deploy.RetireStepDeleteManifest, deploy.RetireStepRemoveEntity, deploy.RetireStepAudit}
	if !reflect.DeepEqual(res.Steps, wantSteps) {
		t.Fatalf("steps = %v, want %v", res.Steps, wantSteps)
	}
	if res.DryRun || res.Service != "core-api" || res.Env != deploy.EnvDev || res.Reason != "stale since March" {
		t.Fatalf("bad identity in %+v", res)
	}
	if res.ArchiveID != "arc-1" || res.EntityID != retireEntityID || !res.EntityRemoved || !res.AuditRecorded || res.AuditErr != nil {
		t.Fatalf("bad answer %+v", res)
	}
	if !reflect.DeepEqual(res.EdgeIDs, []string{"e1", "e2"}) {
		t.Fatalf("edges = %v", res.EdgeIDs)
	}
	if rig.stored("core-api") {
		t.Fatal("the manifest must be gone")
	}
}

func TestRetire_OnlyTheNamedManifestGoes(t *testing.T) {
	rig := newRetireRig(t)
	if _, err := rig.retirer().Retire(context.Background(), rig.req()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !reflect.DeepEqual(rig.repo.deleted, []string{"core-api|dev"}) {
		t.Fatalf("deleted = %v, want only core-api|dev", rig.repo.deleted)
	}
	if !rig.stored("other-api") {
		t.Fatal("another manifest was deleted")
	}
}

func TestRetire_TheArchiveGetsTheFullManifestAsStored(t *testing.T) {
	rig := newRetireRig(t)
	if _, err := rig.retirer().Retire(context.Background(), rig.req()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rig.archive.recs) != 1 {
		t.Fatalf("archive rows = %d, want 1", len(rig.archive.recs))
	}
	rec := rig.archive.recs[0]
	if !reflect.DeepEqual(rec.Manifest, rig.orig) {
		t.Fatalf("the archive copy differs from the stored manifest:\n got %+v\nwant %+v", rec.Manifest, rig.orig)
	}
	if rec.Manifest.EnvVars[0].Value != "db-pass:3" {
		t.Fatalf("the archive lost the secret reference: %q", rec.Manifest.EnvVars[0].Value)
	}
	if rec.WorkspaceID != "WS-1" || rec.Actor != "sess-1" || rec.Reason != "stale since March" {
		t.Fatalf("bad archive row %+v", rec)
	}
}

func TestRetire_TheGraphGetsTheWorkspaceTheEnvTheServiceAndTheReason(t *testing.T) {
	rig := newRetireRig(t)
	if _, err := rig.retirer().Retire(context.Background(), rig.req()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := graphCall{workspace: "WS-1", env: deploy.EnvDev, service: "core-api", workload: rig.orig.WorkloadType}
	if len(rig.graph.previews) != 1 || rig.graph.previews[0] != want {
		t.Fatalf("preview calls = %+v, want %+v", rig.graph.previews, want)
	}
	want.reason, want.actor = "stale since March", "sess-1"
	if len(rig.graph.removals) != 1 || rig.graph.removals[0] != want {
		t.Fatalf("removal calls = %+v, want %+v", rig.graph.removals, want)
	}
}

func TestRetire_TheAuditEntryHoldsTheMaskTheArchiveIdAndTheReason(t *testing.T) {
	rig := newRetireRig(t)
	if _, err := rig.retirer().Retire(context.Background(), rig.req()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rig.changes.recs) != 1 {
		t.Fatalf("audit entries = %d, want 1", len(rig.changes.recs))
	}
	rec := rig.changes.recs[0]
	if rec.Op != "retire" || rec.Service != "core-api" || rec.Env != "dev" || rec.WorkspaceID != "WS-1" || rec.Actor != "sess-1" {
		t.Fatalf("bad audit entry %+v", rec)
	}
	before, after := string(rec.Before), string(rec.After)
	if strings.Contains(before, "db-pass:3") || strings.Contains(after, "db-pass:3") {
		t.Fatalf("the audit entry holds a raw secret reference:\n%s\n%s", before, after)
	}
	if !strings.Contains(before, "***") {
		t.Fatalf("the audit entry holds no mask: %s", before)
	}
	if !strings.Contains(before, "debug") {
		t.Fatalf("the masked copy lost a plain value: %s", before)
	}
	if after != `{"archive_id":"arc-1","reason":"stale since March"}` {
		t.Fatalf("after = %s", after)
	}
}

func TestRetire_DryRunWritesNothingAndListsWhatWouldGo(t *testing.T) {
	rig := newRetireRig(t)
	req := rig.req()
	req.DryRun = true
	res, err := rig.retirer().Retire(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	rig.wantLog(t, "preview")
	if !res.DryRun || res.ArchiveID != "" || res.EntityRemoved || res.AuditRecorded {
		t.Fatalf("a dry run answer must show no write: %+v", res)
	}
	if res.EntityID != retireEntityID || !reflect.DeepEqual(res.EdgeIDs, []string{"e1", "e2"}) {
		t.Fatalf("a dry run must list the entity and the edges: %+v", res)
	}
	wantSteps := []deploy.RetireStep{deploy.RetireStepArchive, deploy.RetireStepDeleteManifest, deploy.RetireStepRemoveEntity, deploy.RetireStepAudit}
	if !reflect.DeepEqual(res.Steps, wantSteps) {
		t.Fatalf("steps = %v, want %v", res.Steps, wantSteps)
	}
	if !rig.stored("core-api") {
		t.Fatal("a dry run deleted the manifest")
	}
}

func TestRetire_DryRunNeedsNeitherTheArchiveNorTheAuditTrail(t *testing.T) {
	rig := newRetireRig(t)
	req := rig.req()
	req.DryRun = true
	if _, err := NewManifestRetirer(rig.repo, nil, rig.graph, nil).Retire(context.Background(), req); err != nil {
		t.Fatalf("a dry run must work without the archive and the audit trail: %v", err)
	}
}

func TestRetire_RefusesABadReasonBeforeAnyPort(t *testing.T) {
	for _, dry := range []bool{false, true} {
		for _, reason := range []string{"", "   ", strings.Repeat("a", 501), strings.Repeat("é", 251)} {
			rig := newRetireRig(t)
			req := rig.req()
			req.Reason, req.DryRun = reason, dry
			_, err := rig.retirer().Retire(context.Background(), req)
			if !errors.Is(err, deploy.ErrRetireReasonRequired) {
				t.Fatalf("dry=%v reason of %d bytes: want ErrRetireReasonRequired, got %v", dry, len(reason), err)
			}
			rig.wantLog(t)
			if !rig.stored("core-api") {
				t.Fatal("a refused call deleted the manifest")
			}
		}
	}
}

func TestRetire_AMissingPortStopsTheCallBeforeAnyWrite(t *testing.T) {
	tests := []struct {
		name string
		dry  bool
		make func(g *retireRig) *ManifestRetirer
		port string
	}{
		{"no audit trail", false, func(g *retireRig) *ManifestRetirer { return NewManifestRetirer(g.repo, g.archive, g.graph, nil) }, "audit trail"},
		{"no archive", false, func(g *retireRig) *ManifestRetirer { return NewManifestRetirer(g.repo, nil, g.graph, g.changes) }, "archive"},
		{"no graph", false, func(g *retireRig) *ManifestRetirer { return NewManifestRetirer(g.repo, g.archive, nil, g.changes) }, "entity graph"},
		{"no graph on a dry run", true, func(g *retireRig) *ManifestRetirer { return NewManifestRetirer(g.repo, nil, nil, nil) }, "entity graph"},
		{"no manifests", false, func(g *retireRig) *ManifestRetirer { return NewManifestRetirer(nil, g.archive, g.graph, g.changes) }, "manifests"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rig := newRetireRig(t)
			req := rig.req()
			req.DryRun = tc.dry
			_, err := tc.make(rig).Retire(context.Background(), req)
			if !errors.Is(err, ErrRetireNotConfigured) {
				t.Fatalf("want ErrRetireNotConfigured, got %v", err)
			}
			if !strings.Contains(err.Error(), tc.port) {
				t.Fatalf("the error must name the port %q: %v", tc.port, err)
			}
			rig.wantLog(t)
			if !rig.stored("core-api") {
				t.Fatal("a call that cannot run deleted the manifest")
			}
		})
	}
}

func TestRetire_AMissingManifestIsNotFoundAndWritesNothing(t *testing.T) {
	rig := newRetireRig(t)
	req := rig.req()
	req.Service = "ghost-api"
	_, err := rig.retirer().Retire(context.Background(), req)
	if !errors.Is(err, deploy.ErrNotFound) {
		t.Fatalf("want deploy.ErrNotFound, got %v", err)
	}
	rig.wantLog(t)
}

func TestRetire_ASecondCallFindsNoManifest(t *testing.T) {
	rig := newRetireRig(t)
	if _, err := rig.retirer().Retire(context.Background(), rig.req()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	rig.log.steps = nil
	_, err := rig.retirer().Retire(context.Background(), rig.req())
	if !errors.Is(err, deploy.ErrNotFound) {
		t.Fatalf("want deploy.ErrNotFound, got %v", err)
	}
	rig.wantLog(t)
	if len(rig.archive.recs) != 1 {
		t.Fatalf("archive rows = %d, want 1: the second call must write no row", len(rig.archive.recs))
	}
}

func TestRetire_FailureOfTheEntityReadStopsBeforeAnyWrite(t *testing.T) {
	rig := newRetireRig(t)
	cause := errors.New("graph is down")
	rig.graph.previewErr = cause
	_, err := rig.retirer().Retire(context.Background(), rig.req())
	if !errors.Is(err, cause) {
		t.Fatalf("want the cause in the error, got %v", err)
	}
	rig.wantLog(t, "preview")
	if !rig.stored("core-api") || len(rig.archive.recs) != 0 {
		t.Fatal("the call changed something before the entity read")
	}
}

func TestRetire_FailureOfTheArchiveStopsTheCallAndChangesNothing(t *testing.T) {
	rig := newRetireRig(t)
	cause := errors.New("disk full")
	rig.archive.err = cause
	_, err := rig.retirer().Retire(context.Background(), rig.req())
	re := asRetireError(t, err)
	if re.Step != deploy.RetireStepArchive || !errors.Is(err, cause) {
		t.Fatalf("want step archive with the cause, got %+v", re)
	}
	if !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("the error must say that nothing changed: %v", err)
	}
	rig.wantLog(t, "preview", "archive")
	if !rig.stored("core-api") {
		t.Fatal("the manifest was deleted without a copy")
	}
}

func TestRetire_AnArchiveWithNoIdStopsTheCall(t *testing.T) {
	rig := newRetireRig(t)
	rig.archive.id = ""
	_, err := rig.retirer().Retire(context.Background(), rig.req())
	if re := asRetireError(t, err); re.Step != deploy.RetireStepArchive {
		t.Fatalf("want step archive, got %+v", re)
	}
	rig.wantLog(t, "preview", "archive")
	if !rig.stored("core-api") {
		t.Fatal("the manifest was deleted although the copy has no id")
	}
}

func TestRetire_FailureOfTheDeleteKeepsTheManifestTheCopyAndTheEntity(t *testing.T) {
	rig := newRetireRig(t)
	cause := errors.New("db timeout")
	rig.repo.deleteErr = cause
	_, err := rig.retirer().Retire(context.Background(), rig.req())
	re := asRetireError(t, err)
	if re.Step != deploy.RetireStepDeleteManifest || re.ArchiveID != "arc-1" || !errors.Is(err, cause) {
		t.Fatalf("want step delete-manifest with archive id and cause, got %+v", re)
	}
	if !strings.Contains(err.Error(), "arc-1") {
		t.Fatalf("the error must name the archive row: %v", err)
	}
	rig.wantLog(t, "preview", "archive", "delete")
	if !rig.stored("core-api") || len(rig.archive.recs) != 1 {
		t.Fatal("the manifest must stay and the archive row must stay")
	}
}

func TestRetire_FailureOfTheEntityRemovalNamesTheEntityAndLeavesTheCopy(t *testing.T) {
	rig := newRetireRig(t)
	cause := errors.New("constraint violation")
	rig.graph.removeErr = cause
	_, err := rig.retirer().Retire(context.Background(), rig.req())
	re := asRetireError(t, err)
	if re.Step != deploy.RetireStepRemoveEntity || re.ArchiveID != "arc-1" || re.EntityID != retireEntityID || !errors.Is(err, cause) {
		t.Fatalf("want step remove-entity with archive id, entity id and cause, got %+v", re)
	}
	for _, want := range []string{retireEntityID, "arc-1", "icg_entity-delete"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("the error must contain %q: %v", want, err)
		}
	}
	rig.wantLog(t, "preview", "archive", "delete", "remove")
	if rig.stored("core-api") {
		t.Fatal("the manifest must be gone: it goes before the entity")
	}
	if len(rig.archive.recs) != 1 {
		t.Fatal("the archive row must stay")
	}
}

func TestRetire_FailureOfTheAuditWriteKeepsTheRetireAndSaysSo(t *testing.T) {
	rig := newRetireRig(t)
	cause := errors.New("audit store down")
	rig.changes.err = cause
	res, err := rig.retirer().Retire(context.Background(), rig.req())
	if err != nil {
		t.Fatalf("a failed audit write must not fail the retire: %v", err)
	}
	if res.AuditRecorded || !errors.Is(res.AuditErr, cause) {
		t.Fatalf("want AuditRecorded false with the cause, got %+v", res)
	}
	if res.ArchiveID != "arc-1" || !res.EntityRemoved {
		t.Fatalf("the retire must stay complete: %+v", res)
	}
	if rig.stored("core-api") {
		t.Fatal("the manifest must be gone")
	}
}

func TestRetire_ServiceWithNoEntitySkipsTheRemoval(t *testing.T) {
	rig := newRetireRig(t)
	rig.graph.preview = EntityPreview{EntityID: retireEntityID, Exists: false}
	res, err := rig.retirer().Retire(context.Background(), rig.req())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	rig.wantLog(t, "preview", "archive", "delete", "audit")
	if res.EntityRemoved || len(res.EdgeIDs) != 0 {
		t.Fatalf("nothing was removed from the graph: %+v", res)
	}
	for _, s := range res.Steps {
		if s == deploy.RetireStepRemoveEntity {
			t.Fatalf("steps must not list the removal: %v", res.Steps)
		}
	}
	if !res.AuditRecorded || res.ArchiveID != "arc-1" || rig.stored("core-api") {
		t.Fatalf("the retire must finish: %+v", res)
	}
}

func TestRetire_AnEntityThatVanishedBetweenTheReadAndTheRemovalIsNotAnError(t *testing.T) {
	rig := newRetireRig(t)
	rig.graph.removal = EntityRemoval{Removed: false}
	res, err := rig.retirer().Retire(context.Background(), rig.req())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.EntityRemoved || len(res.EdgeIDs) != 0 || res.EntityID != retireEntityID {
		t.Fatalf("want entity_removed false, no edges, and the entity id of the read: %+v", res)
	}
}
