package roadmap

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/roadmap"
)

type memRelRepo struct{ m map[string]roadmap.Release }

func (r *memRelRepo) Save(_ context.Context, v roadmap.Release) error { r.m[v.ID] = v; return nil }
func (r *memRelRepo) FindByID(_ context.Context, id string) (roadmap.Release, error) {
	v, ok := r.m[id]
	if !ok {
		return roadmap.Release{}, roadmap.ErrNotFound
	}
	return v, nil
}
func (r *memRelRepo) List(_ context.Context, _ string) ([]roadmap.Release, error) { return nil, nil }
func (r *memRelRepo) Delete(_ context.Context, id string) error                 { delete(r.m, id); return nil }

type memItemRepo struct{ m map[string]roadmap.RoadmapItem }

func (r *memItemRepo) Save(_ context.Context, v roadmap.RoadmapItem) error { r.m[v.ID] = v; return nil }
func (r *memItemRepo) FindByID(_ context.Context, id string) (roadmap.RoadmapItem, error) {
	v, ok := r.m[id]
	if !ok {
		return roadmap.RoadmapItem{}, roadmap.ErrNotFound
	}
	return v, nil
}
func (r *memItemRepo) ListByRelease(_ context.Context, _ string) ([]roadmap.RoadmapItem, error) {
	return nil, nil
}
func (r *memItemRepo) Delete(_ context.Context, id string) error { delete(r.m, id); return nil }

type fakeRoadmapEmitter struct {
	releases []string
	items    []string
	epics    []string
}

func (f *fakeRoadmapEmitter) EmitReleaseObjective(_ context.Context, _, releaseID, _, _, _, status string) {
	f.releases = append(f.releases, releaseID+":"+status)
}
func (f *fakeRoadmapEmitter) EmitItemCapability(_ context.Context, _, itemID, _, _, _, status string) {
	f.items = append(f.items, itemID+":"+status)
}
func (f *fakeRoadmapEmitter) LinkEpicToItem(_ context.Context, _, itemID, epicID string) {
	f.epics = append(f.epics, itemID+"->"+epicID)
}

func TestRoadmapServices_EmitOntologyOnLifecycle(t *testing.T) {
	relRepo := &memRelRepo{m: map[string]roadmap.Release{}}
	itemRepo := &memItemRepo{m: map[string]roadmap.RoadmapItem{}}
	emitter := &fakeRoadmapEmitter{}

	relSvc := NewReleaseService(relRepo, itemRepo).WithOntology(emitter)
	itemSvc := NewRoadmapItemService(itemRepo).WithOntology(emitter)

	ctx := context.Background()
	rel, err := relSvc.Create(ctx, "ws-1", "Ontology v2", "v2.0.0", "Add ontology")
	if err != nil {
		t.Fatalf("release create: %v", err)
	}
	if err := relSvc.Update(ctx, rel.ID, "Ontology v2.1", "Desc", "v2.0.0", "released"); err != nil {
		t.Fatalf("release update: %v", err)
	}

	item, err := itemSvc.Create(ctx, "ws-1", rel.ID, "Board ontology", "Top-down emission")
	if err != nil {
		t.Fatalf("item create: %v", err)
	}
	if err := itemSvc.AddEpic(ctx, item.ID, "EP-1"); err != nil {
		t.Fatalf("item add epic: %v", err)
	}
	if err := itemSvc.Complete(ctx, item.ID); err != nil {
		t.Fatalf("item complete: %v", err)
	}

	if len(emitter.releases) != 2 {
		t.Fatalf("expected 2 release emissions, got %v", emitter.releases)
	}
	if len(emitter.items) != 2 {
		t.Fatalf("expected 2 item emissions, got %v", emitter.items)
	}
	if len(emitter.epics) != 1 || emitter.epics[0] != item.ID+"->EP-1" {
		t.Fatalf("unexpected epic links: %v", emitter.epics)
	}
}
