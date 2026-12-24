package depapp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// ManifestRetirer retires a stale manifest: copy, delete the manifest, remove the entity,
// write the audit entry, in this order. Spec: 11-Domain-Reference/CD-DEPLOY-MANIFEST-RETIRE-spec.
type ManifestRetirer struct {
	manifests deploy.ManifestRepo
	archive   ManifestArchive
	graph     ServiceEntityGraph
	changes   ManifestChangeLog
}

// NewManifestRetirer builds the retirer. A port that is nil makes a real call fail with
// ErrRetireNotConfigured before any write. A dry run needs the manifests and the graph only.
func NewManifestRetirer(manifests deploy.ManifestRepo, archive ManifestArchive, graph ServiceEntityGraph, changes ManifestChangeLog) *ManifestRetirer {
	return &ManifestRetirer{manifests: manifests, archive: archive, graph: graph, changes: changes}
}

// Retire retires one manifest. It stops at the first step that fails and says what is left
// (see RetireError). A dry run writes nothing and lists what a real call would remove.
func (r *ManifestRetirer) Retire(ctx context.Context, req RetireRequest) (RetireResult, error) {
	reason, err := deploy.CleanRetireReason(req.Reason)
	if err != nil {
		return RetireResult{}, err
	}
	if err := r.ready(req.DryRun); err != nil {
		return RetireResult{}, err
	}
	m, err := r.manifests.GetManifest(ctx, req.Service, req.Env)
	if err != nil {
		return RetireResult{}, err
	}
	preview, err := r.graph.PreviewServiceEntity(ctx, req.WorkspaceID, m.Env, m.Service, m.WorkloadType)
	if err != nil {
		return RetireResult{}, fmt.Errorf("depapp: retire %s/%s: read the entity of the service: %w", m.Service, m.Env, err)
	}
	plan, err := deploy.PlanRetire(m, reason, preview.Exists)
	if err != nil {
		return RetireResult{}, err
	}
	res := RetireResult{
		DryRun: req.DryRun, Service: m.Service, Env: m.Env, Reason: plan.Reason, Steps: plan.Steps,
		EntityID: preview.EntityID, EntityIDs: preview.EntityIDs, EdgeIDs: preview.EdgeIDs,
	}
	if req.DryRun {
		return res, nil
	}
	return r.run(ctx, req, m, plan, res)
}

// Retire retires a stored manifest with the retire ports of the service. It is the entry of the
// HTTP layer: the authz decorator checks the write authority, then calls it.
func (s *ManifestService) Retire(ctx context.Context, req RetireRequest) (RetireResult, error) {
	return NewManifestRetirer(s.ports.Manifests, s.ports.Archive, s.ports.Graph, s.ports.Changes).Retire(ctx, req)
}

// ready fails closed when a port that the call needs is not wired.
func (r *ManifestRetirer) ready(dryRun bool) error {
	var missing []string
	if r.manifests == nil {
		missing = append(missing, "manifests")
	}
	if r.graph == nil {
		missing = append(missing, "entity graph")
	}
	if !dryRun && r.archive == nil {
		missing = append(missing, "archive")
	}
	if !dryRun && r.changes == nil {
		missing = append(missing, "audit trail")
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: %s not wired, so the call changes nothing", ErrRetireNotConfigured, strings.Join(missing, ", "))
	}
	return nil
}

// run does the steps of a real call. A failed step ends the call with a RetireError; the
// archive row is then the record of the retire. Only a failed audit write keeps the retire.
func (r *ManifestRetirer) run(ctx context.Context, req RetireRequest, m deploy.Manifest, plan deploy.RetirePlan, res RetireResult) (RetireResult, error) {
	previewIDs := res.EntityIDs // an error names these: the retire may leave any of them
	stop := func(step deploy.RetireStep, err error) (RetireResult, error) {
		return RetireResult{}, &RetireError{Step: step, Service: m.Service, Env: m.Env, ArchiveID: res.ArchiveID, EntityID: res.EntityID, EntityIDs: previewIDs, Err: err}
	}
	id, err := r.archive.ArchiveManifest(ctx, ArchiveRecord{WorkspaceID: req.WorkspaceID, Reason: plan.Reason, Actor: req.Actor, Manifest: m})
	if err == nil && id == "" {
		err = errors.New("the archive gave no id")
	}
	if err != nil {
		return stop(deploy.RetireStepArchive, err)
	}
	res.ArchiveID = id
	if err := r.manifests.DeleteManifest(ctx, m.Service, m.Env); err != nil {
		return stop(deploy.RetireStepDeleteManifest, err)
	}
	res.EntityRemoved, res.EntityIDs, res.EdgeIDs = false, nil, nil
	if slices.Contains(plan.Steps, deploy.RetireStepRemoveEntity) {
		rem, err := r.graph.RemoveServiceEntity(ctx, req.WorkspaceID, m.Env, m.Service, m.WorkloadType, plan.Reason, req.Actor)
		if err != nil {
			return stop(deploy.RetireStepRemoveEntity, err)
		}
		if rem.EntityID != "" {
			res.EntityID = rem.EntityID
		}
		res.EntityRemoved, res.EntityIDs, res.EdgeIDs = rem.Removed, rem.EntityIDs, rem.EdgeIDs
	}
	res.AuditErr = r.audit(ctx, req, m, id, plan.Reason)
	res.AuditRecorded = res.AuditErr == nil
	return res, nil
}

func (r *ManifestRetirer) audit(ctx context.Context, req RetireRequest, m deploy.Manifest, archiveID, reason string) error {
	rec, err := RetireChangeRecord(req.WorkspaceID, m, archiveID, reason, req.Actor)
	if err != nil {
		return err
	}
	return r.changes.RecordManifestChange(ctx, rec)
}
