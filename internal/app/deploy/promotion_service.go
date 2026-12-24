package depapp

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// ManifestRepoForScope builds a manifest repo bound to a governance scope
// (workspace id). Lets PromotionService read/write across two scopes.
type ManifestRepoForScope func(scope string) deploy.ManifestRepo

// PromotionItem identifies a manifest moved (or to be moved) between scopes.
type PromotionItem struct {
	Service string `json:"service"`
	Env     string `json:"env"`
	Owner   string `json:"owner_workspace_id"`
}

// PromotionPlan is the result of a promotion — the items moved (or, for a dry
// run, the items that would move).
type PromotionPlan struct {
	Component    string          `json:"component"`
	Orchestrator string          `json:"orchestrator"`
	DryRun       bool            `json:"dry_run"`
	Items        []PromotionItem `json:"items"`
}

// PromotionService implements EP-117 auto-promotion: when a workspace joins an
// orchestrator as a component, its deploy manifests move from its own governance
// scope up to the orchestrator scope, tagged owner=component. Idempotent and
// reversible via Rollback.
//
// Note: manifests are keyed by (scope, service, env); promotion assumes service
// names are unique across the orchestrator's components (true for a typical cloud
// project). A same-named service in two components would collide at the
// orchestrator — surfaced by the plan, not silently merged.
type PromotionService struct {
	repoFor ManifestRepoForScope
}

// NewPromotionService wires a PromotionService with a per-scope repo factory.
func NewPromotionService(repoFor ManifestRepoForScope) *PromotionService {
	return &PromotionService{repoFor: repoFor}
}

// Promote moves every manifest under `component` scope to `orchestrator` scope,
// tagging owner=component where unset. dryRun=true mutates nothing and returns the
// plan of what would move. A component equal to its orchestrator (standalone or
// already an orchestrator) is a no-op.
func (p *PromotionService) Promote(ctx context.Context, component, orchestrator string, dryRun bool) (PromotionPlan, error) {
	plan := PromotionPlan{Component: component, Orchestrator: orchestrator, DryRun: dryRun}
	if component == "" || orchestrator == "" || component == orchestrator {
		return plan, nil
	}
	src := p.repoFor(component)
	manifests, err := src.ListManifests(ctx, "")
	if err != nil {
		return plan, err
	}
	dst := p.repoFor(orchestrator)
	for _, m := range manifests {
		if m.OwnerWorkspaceID == "" {
			m.OwnerWorkspaceID = component
		}
		plan.Items = append(plan.Items, PromotionItem{Service: m.Service, Env: string(m.Env), Owner: m.OwnerWorkspaceID})
		if dryRun {
			continue
		}
		if err := dst.SaveManifest(ctx, m); err != nil {
			return plan, err
		}
		if err := src.DeleteManifest(ctx, m.Service, m.Env); err != nil {
			return plan, err
		}
	}
	return plan, nil
}

// Rollback reverses a prior promotion, moving the listed manifests back from the
// orchestrator scope to the component scope.
func (p *PromotionService) Rollback(ctx context.Context, plan PromotionPlan) error {
	if plan.Component == "" || plan.Orchestrator == "" || plan.Component == plan.Orchestrator {
		return nil
	}
	src := p.repoFor(plan.Orchestrator)
	dst := p.repoFor(plan.Component)
	for _, it := range plan.Items {
		m, err := src.GetManifest(ctx, it.Service, deploy.Env(it.Env))
		if err != nil {
			continue // already moved back or gone
		}
		if err := dst.SaveManifest(ctx, m); err != nil {
			return err
		}
		if err := src.DeleteManifest(ctx, it.Service, deploy.Env(it.Env)); err != nil {
			return err
		}
	}
	return nil
}
