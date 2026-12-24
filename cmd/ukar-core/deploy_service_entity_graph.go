package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync/atomic"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// The graph side of the retire of a manifest (CD-DEPLOY-MANIFEST-RETIRE): it reads the entity of the
// service and its edges, and removes them with the ICG service that has the correction store and the audit trail.

// icgServiceHolder carries the wired ICG service from registerICG to the deploy wiring. registerICG runs
// after the deploy registration, so the retire reads the service when a call comes, not when it is built.
type icgServiceHolder struct {
	svc atomic.Pointer[icgapp.Service]
}

// Set stores the service. It is called once, by registerICG.
func (h *icgServiceHolder) Set(s *icgapp.Service) { h.svc.Store(s) }

// graphReader is the read side of the ICG store that the retire needs.
type graphReader interface {
	GetEntity(ctx context.Context, workspaceID, id string) (icg.Entity, error)
	ListEdgesFrom(ctx context.Context, workspaceID, entityID string) ([]icg.Edge, error)
	ListEdgesTo(ctx context.Context, workspaceID, entityID string) ([]icg.Edge, error)
}

// entityRemover is the write side: the ICG service. Its removal gives each edge and the entity an audit event.
type entityRemover interface {
	CorrectionsReady() error
	RemoveEntity(ctx context.Context, workspaceID, id, reason string, cascade bool) (icgapp.RemovalResult, error)
}

// serviceEntityGraph implements depapp.ServiceEntityGraph over the ICG store and service.
type serviceEntityGraph struct {
	reader  graphReader
	remover func() entityRemover
}

// newServiceEntityGraph builds the port. It gives a nil port when the reader or the holder is missing,
// so a real retire fails with ErrRetireNotConfigured before any write.
func newServiceEntityGraph(reader graphReader, holder *icgServiceHolder) depapp.ServiceEntityGraph {
	if reader == nil || holder == nil {
		return nil
	}
	return &serviceEntityGraph{reader: reader, remover: func() entityRemover {
		if s := holder.svc.Load(); s != nil {
			return s
		}
		return nil
	}}
}

// manifestEntityIDs gives every id that can hold the entity of the manifest, the current one first. A static
// site may also have the legacy service entity (CD-DEPLOY-DERIVE-STATIC-SITE).
func manifestEntityIDs(env deploy.Env, workload deploy.WorkloadType, service string) []string {
	return icgapp.ManifestEntityIDs(string(env), string(workload), service)
}

func (g *serviceEntityGraph) ready() (entityRemover, error) {
	rm := g.remover()
	if rm == nil {
		return nil, fmt.Errorf("%w: entity graph: the graph service is not wired", depapp.ErrRetireNotConfigured)
	}
	if err := rm.CorrectionsReady(); err != nil {
		return nil, fmt.Errorf("%w: entity graph: %v", depapp.ErrRetireNotConfigured, err)
	}
	return rm, nil
}

// existing gives, in order, the ids of the entities of the manifest that exist.
func (g *serviceEntityGraph) existing(ctx context.Context, workspaceID string, candidates []string) ([]string, error) {
	found := make([]string, 0, len(candidates))
	for _, id := range candidates {
		if _, err := g.reader.GetEntity(ctx, workspaceID, id); err != nil {
			if errors.Is(err, icg.ErrEntityNotFound) {
				continue
			}
			return nil, fmt.Errorf("read entity %s: %w", id, err)
		}
		found = append(found, id)
	}
	return found, nil
}

// PreviewServiceEntity says which entities and which edges a removal would take. It fails with
// ErrRetireNotConfigured when the graph cannot remove, so the retire stops before its first write.
func (g *serviceEntityGraph) PreviewServiceEntity(ctx context.Context, workspaceID string, env deploy.Env, service string, workload deploy.WorkloadType) (depapp.EntityPreview, error) {
	if _, err := g.ready(); err != nil {
		return depapp.EntityPreview{}, err
	}
	candidates := manifestEntityIDs(env, workload, service)
	found, err := g.existing(ctx, workspaceID, candidates)
	if err != nil {
		return depapp.EntityPreview{}, err
	}
	if len(found) == 0 {
		return depapp.EntityPreview{EntityID: candidates[0]}, nil
	}
	var edgeIDs []string
	for _, id := range found {
		from, err := g.reader.ListEdgesFrom(ctx, workspaceID, id)
		if err != nil {
			return depapp.EntityPreview{}, fmt.Errorf("list the edges from %s: %w", id, err)
		}
		to, err := g.reader.ListEdgesTo(ctx, workspaceID, id)
		if err != nil {
			return depapp.EntityPreview{}, fmt.Errorf("list the edges to %s: %w", id, err)
		}
		for _, e := range from {
			edgeIDs = append(edgeIDs, e.ID)
		}
		for _, e := range to {
			edgeIDs = append(edgeIDs, e.ID)
		}
	}
	return depapp.EntityPreview{EntityID: found[0], Exists: true, EntityIDs: found, EdgeIDs: uniqueSorted(edgeIDs)}, nil
}

// RemoveServiceEntity removes each entity of the manifest and its edges (cascade) with the reason and the actor.
// A manifest with no entity is not an error: Removed is false. The entities of the secrets stay.
func (g *serviceEntityGraph) RemoveServiceEntity(ctx context.Context, workspaceID string, env deploy.Env, service string, workload deploy.WorkloadType, reason, actor string) (depapp.EntityRemoval, error) {
	rm, err := g.ready()
	if err != nil {
		return depapp.EntityRemoval{}, err
	}
	candidates := manifestEntityIDs(env, workload, service)
	out := depapp.EntityRemoval{EntityID: candidates[0]}
	var edgeIDs []string
	for _, id := range candidates {
		res, err := rm.RemoveEntity(icgapp.ContextWithActor(ctx, actor), workspaceID, id, reason, true)
		if err != nil {
			if errors.Is(err, icg.ErrEntityNotFound) {
				continue
			}
			return depapp.EntityRemoval{}, fmt.Errorf("remove entity %s: %w", id, err)
		}
		if !out.Removed {
			out.EntityID, out.Removed = res.EntityID, true
		}
		out.EntityIDs = append(out.EntityIDs, res.EntityID)
		for _, e := range res.EdgesRemoved {
			edgeIDs = append(edgeIDs, e.ID)
		}
	}
	if out.Removed {
		out.EdgeIDs = uniqueSorted(edgeIDs)
	}
	return out, nil
}

// uniqueSorted gives the ids in order, each id once: an edge from and to the same entity is in both lists.
func uniqueSorted(ids []string) []string {
	seen := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}
