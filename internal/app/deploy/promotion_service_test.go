package depapp

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// memManifestRepo is an in-memory deploy.ManifestRepo scoped to one workspace.
type memManifestRepo struct {
	store map[string]deploy.Manifest // key = service|env
}

func newMemRepo(seed ...deploy.Manifest) *memManifestRepo {
	r := &memManifestRepo{store: map[string]deploy.Manifest{}}
	for _, m := range seed {
		r.store[m.Service+"|"+string(m.Env)] = m
	}
	return r
}
func (r *memManifestRepo) GetManifest(_ context.Context, s string, e deploy.Env) (deploy.Manifest, error) {
	if m, ok := r.store[s+"|"+string(e)]; ok {
		return m, nil
	}
	return deploy.Manifest{}, deploy.ErrNotFound
}
func (r *memManifestRepo) SaveManifest(_ context.Context, m deploy.Manifest) error {
	r.store[m.Service+"|"+string(m.Env)] = m
	return nil
}
func (r *memManifestRepo) ListManifests(_ context.Context, e deploy.Env) ([]deploy.Manifest, error) {
	out := []deploy.Manifest{}
	for _, m := range r.store {
		if e == "" || m.Env == e {
			out = append(out, m)
		}
	}
	return out, nil
}
func (r *memManifestRepo) DeleteManifest(_ context.Context, s string, e deploy.Env) error {
	delete(r.store, s+"|"+string(e))
	return nil
}

// scopedRepos returns a repo factory over a fixed set of per-scope repos.
func scopedRepos(repos map[string]*memManifestRepo) ManifestRepoForScope {
	return func(scope string) deploy.ManifestRepo {
		if r, ok := repos[scope]; ok {
			return r
		}
		r := newMemRepo()
		repos[scope] = r
		return r
	}
}

func TestPromotion_DryRunDoesNotMutate(t *testing.T) {
	comp := newMemRepo(deploy.Manifest{Service: "web", Env: "dev"})
	repos := map[string]*memManifestRepo{"COMP": comp, "ORCH": newMemRepo()}
	svc := NewPromotionService(scopedRepos(repos))

	plan, err := svc.Promote(context.Background(), "COMP", "ORCH", true)
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if len(plan.Items) != 1 || !plan.DryRun {
		t.Fatalf("dry-run plan wrong: %+v", plan)
	}
	if len(comp.store) != 1 || len(repos["ORCH"].store) != 0 {
		t.Fatal("dry-run must not move anything")
	}
}

func TestPromotion_MovesAndTagsOwner(t *testing.T) {
	comp := newMemRepo(deploy.Manifest{Service: "web", Env: "dev"}, deploy.Manifest{Service: "web", Env: "prod"})
	repos := map[string]*memManifestRepo{"COMP": comp, "ORCH": newMemRepo()}
	svc := NewPromotionService(scopedRepos(repos))

	plan, err := svc.Promote(context.Background(), "COMP", "ORCH", false)
	if err != nil {
		t.Fatalf("promote: %v", err)
	}
	if len(plan.Items) != 2 {
		t.Fatalf("want 2 promoted, got %d", len(plan.Items))
	}
	if len(comp.store) != 0 {
		t.Fatalf("source must be emptied after move; got %d", len(comp.store))
	}
	got := repos["ORCH"].store["web|dev"]
	if got.OwnerWorkspaceID != "COMP" {
		t.Fatalf("promoted manifest must be owned by component; got %q", got.OwnerWorkspaceID)
	}

	// Rollback restores the component scope.
	if err := svc.Rollback(context.Background(), plan); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if len(comp.store) != 2 || len(repos["ORCH"].store) != 0 {
		t.Fatalf("rollback must restore component scope; comp=%d orch=%d", len(comp.store), len(repos["ORCH"].store))
	}
}

func TestPromotion_NoopWhenStandalone(t *testing.T) {
	repos := map[string]*memManifestRepo{"WS": newMemRepo(deploy.Manifest{Service: "x", Env: "dev"})}
	svc := NewPromotionService(scopedRepos(repos))
	plan, err := svc.Promote(context.Background(), "WS", "WS", false)
	if err != nil || len(plan.Items) != 0 {
		t.Fatalf("standalone promote must be a no-op; plan=%+v err=%v", plan, err)
	}
}
