package roadmap

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/roadmap"
)

// ── fakes ──────────────────────────────────────────────────────────────────

type fakeReleaseRepo struct{ releases []roadmap.Release }

func (f *fakeReleaseRepo) Save(context.Context, roadmap.Release) error { return nil }
func (f *fakeReleaseRepo) FindByID(context.Context, string) (roadmap.Release, error) {
	return roadmap.Release{}, roadmap.ErrNotFound
}
func (f *fakeReleaseRepo) List(context.Context, string) ([]roadmap.Release, error) {
	return f.releases, nil
}
func (f *fakeReleaseRepo) Delete(context.Context, string) error { return nil }

type fakeItemRepo struct{ byRelease map[string][]roadmap.RoadmapItem }

func (f *fakeItemRepo) Save(context.Context, roadmap.RoadmapItem) error { return nil }
func (f *fakeItemRepo) FindByID(context.Context, string) (roadmap.RoadmapItem, error) {
	return roadmap.RoadmapItem{}, roadmap.ErrNotFound
}
func (f *fakeItemRepo) ListByRelease(_ context.Context, releaseID string) ([]roadmap.RoadmapItem, error) {
	return f.byRelease[releaseID], nil
}
func (f *fakeItemRepo) Delete(context.Context, string) error { return nil }

type fakeEpicCost struct {
	costs map[string]EpicCost
	calls map[string]int
}

func (f *fakeEpicCost) EpicCost(_ context.Context, epicID string) (EpicCost, error) {
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[epicID]++
	return f.costs[epicID], nil
}

// ── tests ──────────────────────────────────────────────────────────────────

// TestRollup_MultiLevelAggregation: epic costs roll up to item, release, total.
func TestRollup_MultiLevelAggregation(t *testing.T) {
	relRepo := &fakeReleaseRepo{releases: []roadmap.Release{
		{ID: "release--1", Title: "R1", Version: "1.0"},
		{ID: "release--2", Title: "R2", Version: "2.0"},
	}}
	itemRepo := &fakeItemRepo{byRelease: map[string][]roadmap.RoadmapItem{
		"release--1": {{ID: "ritem--1", Title: "I1", EpicIDs: []string{"EP-1", "EP-2"}}},
		"release--2": {{ID: "ritem--2", Title: "I2", EpicIDs: []string{"EP-3"}}},
	}}
	epicCost := &fakeEpicCost{costs: map[string]EpicCost{
		"EP-1": {EpicID: "EP-1", TotalInput: 100, TotalOutput: 200, RecordCount: 2, CostUSD: 1.0, CardCount: 1},
		"EP-2": {EpicID: "EP-2", TotalInput: 50, TotalOutput: 50, RecordCount: 1, CostUSD: 0.5, CardCount: 1},
		"EP-3": {EpicID: "EP-3", TotalInput: 10, TotalOutput: 10, RecordCount: 1, CostUSD: 0.25, CardCount: 1},
	}}
	svc := NewRoadmapCostService(relRepo, itemRepo, epicCost)

	rc, err := svc.Rollup(context.Background(), "WS")
	if err != nil {
		t.Fatalf("Rollup: %v", err)
	}
	if len(rc.Releases) != 2 {
		t.Fatalf("releases=%d, want 2", len(rc.Releases))
	}
	// Release 1: EP-1 + EP-2 → cost 1.5, in 150, out 250, records 3.
	r1 := rc.Releases[0]
	if r1.CostUSD != 1.5 || r1.TotalInput != 150 || r1.TotalOutput != 250 || r1.RecordCount != 3 {
		t.Fatalf("release1 = %+v, want cost1.5 in150 out250 rec3", r1)
	}
	if len(r1.Items) != 1 || len(r1.Items[0].Epics) != 2 {
		t.Fatalf("release1 items/epics shape wrong: %+v", r1.Items)
	}
	// Grand total = sum of all epics: cost 1.75, in 160, out 260, records 4.
	if rc.CostUSD != 1.75 || rc.TotalInput != 160 || rc.TotalOutput != 260 || rc.RecordCount != 4 {
		t.Fatalf("total = cost%v in%d out%d rec%d, want 1.75/160/260/4",
			rc.CostUSD, rc.TotalInput, rc.TotalOutput, rc.RecordCount)
	}
	// Total must equal the sum of release subtotals.
	var sum float64
	for _, r := range rc.Releases {
		sum += r.CostUSD
	}
	if sum != rc.CostUSD {
		t.Fatalf("sum(releases)=%v != total=%v", sum, rc.CostUSD)
	}
}

// TestRollup_DedupsEpicAcrossItems: an epic linked from two items is counted once.
func TestRollup_DedupsEpicAcrossItems(t *testing.T) {
	relRepo := &fakeReleaseRepo{releases: []roadmap.Release{{ID: "release--1", Title: "R1", Version: "1.0"}}}
	itemRepo := &fakeItemRepo{byRelease: map[string][]roadmap.RoadmapItem{
		"release--1": {
			{ID: "ritem--1", Title: "I1", EpicIDs: []string{"EP-1"}},
			{ID: "ritem--2", Title: "I2", EpicIDs: []string{"EP-1"}}, // same epic again
		},
	}}
	epicCost := &fakeEpicCost{costs: map[string]EpicCost{
		"EP-1": {EpicID: "EP-1", TotalInput: 100, TotalOutput: 0, RecordCount: 1, CostUSD: 2.0, CardCount: 1},
	}}
	svc := NewRoadmapCostService(relRepo, itemRepo, epicCost)

	rc, err := svc.Rollup(context.Background(), "WS")
	if err != nil {
		t.Fatalf("Rollup: %v", err)
	}
	if epicCost.calls["EP-1"] != 1 {
		t.Fatalf("EP-1 cost queried %d times, want 1 (dedup)", epicCost.calls["EP-1"])
	}
	if rc.CostUSD != 2.0 {
		t.Fatalf("total cost=%v, want 2.0 (counted once)", rc.CostUSD)
	}
}

// TestRollup_EmptyRoadmap: no releases → zero rollup, no panic.
func TestRollup_EmptyRoadmap(t *testing.T) {
	svc := NewRoadmapCostService(&fakeReleaseRepo{}, &fakeItemRepo{}, &fakeEpicCost{})
	rc, err := svc.Rollup(context.Background(), "WS")
	if err != nil {
		t.Fatalf("Rollup: %v", err)
	}
	if rc.CostUSD != 0 || len(rc.Releases) != 0 {
		t.Fatalf("non-zero rollup for empty roadmap: %+v", rc)
	}
	if rc.Releases == nil {
		t.Fatalf("Releases should be non-nil empty slice")
	}
}
