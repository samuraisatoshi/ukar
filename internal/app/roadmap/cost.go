package roadmap

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/roadmap"
)

// EpicCost is the token-usage / USD-cost aggregate for a single epic. It mirrors
// the fields of a tokenmetrics epic report but is a roadmap-reporting type so the
// app/roadmap package stays free of a tokenmetrics import (the mapping happens in
// the injected EpicCostSource adapter at the composition root). CD-735.
type EpicCost struct {
	EpicID      string  `json:"epicId"`
	TotalInput  int64   `json:"totalInput"`
	TotalOutput int64   `json:"totalOutput"`
	RecordCount int64   `json:"recordCount"`
	CostUSD     float64 `json:"costUsd"`
	CardCount   int64   `json:"cardCount"`
}

// ItemCost rolls an epic's costs up to a roadmap item.
type ItemCost struct {
	ItemID      string     `json:"itemId"`
	Title       string     `json:"title"`
	TotalInput  int64      `json:"totalInput"`
	TotalOutput int64      `json:"totalOutput"`
	RecordCount int64      `json:"recordCount"`
	CostUSD     float64    `json:"costUsd"`
	Epics       []EpicCost `json:"epics"`
}

// ReleaseCost rolls item costs up to a release.
type ReleaseCost struct {
	ReleaseID   string     `json:"releaseId"`
	Title       string     `json:"title"`
	Version     string     `json:"version"`
	TotalInput  int64      `json:"totalInput"`
	TotalOutput int64      `json:"totalOutput"`
	RecordCount int64      `json:"recordCount"`
	CostUSD     float64    `json:"costUsd"`
	Items       []ItemCost `json:"items"`
}

// RoadmapCost is the full release→item→epic cost rollup for a workspace.
type RoadmapCost struct {
	WorkspaceID string        `json:"workspaceId"`
	TotalInput  int64         `json:"totalInput"`
	TotalOutput int64         `json:"totalOutput"`
	RecordCount int64         `json:"recordCount"`
	CostUSD     float64       `json:"costUsd"`
	Releases    []ReleaseCost `json:"releases"`
}

// EpicCostSource yields the usage/cost aggregate for one epic. The adapter behind
// it resolves the epic's cards (kanban) and aggregates their token cost
// (tokenmetrics); this package only consumes the result.
type EpicCostSource interface {
	EpicCost(ctx context.Context, epicID string) (EpicCost, error)
}

// RoadmapCostService composes the roadmap hierarchy (release→item→epicIDs) with a
// per-epic cost source to produce a multi-level USD/token rollup.
type RoadmapCostService struct {
	releaseRepo roadmap.ReleaseRepository
	itemRepo    roadmap.RoadmapItemRepository
	epicCost    EpicCostSource
}

// NewRoadmapCostService wires a RoadmapCostService.
func NewRoadmapCostService(releaseRepo roadmap.ReleaseRepository, itemRepo roadmap.RoadmapItemRepository, epicCost EpicCostSource) *RoadmapCostService {
	return &RoadmapCostService{releaseRepo: releaseRepo, itemRepo: itemRepo, epicCost: epicCost}
}

// Rollup builds the cost rollup for a workspace. Each epic is counted once across
// the whole roadmap (the first item/release it appears in); this keeps the grand
// total equal to the sum of release subtotals even if an epic is linked from more
// than one item.
func (s *RoadmapCostService) Rollup(ctx context.Context, workspaceID string) (RoadmapCost, error) {
	releases, err := s.releaseRepo.List(ctx, workspaceID)
	if err != nil {
		return RoadmapCost{}, fmt.Errorf("roadmap.RoadmapCostService.Rollup: %w", err)
	}
	out := RoadmapCost{WorkspaceID: workspaceID, Releases: []ReleaseCost{}}
	seenEpics := map[string]bool{}
	for _, rel := range releases {
		items, err := s.itemRepo.ListByRelease(ctx, rel.ID)
		if err != nil {
			return RoadmapCost{}, fmt.Errorf("roadmap.RoadmapCostService.Rollup items for %s: %w", rel.ID, err)
		}
		rc := ReleaseCost{ReleaseID: rel.ID, Title: rel.Title, Version: rel.Version, Items: []ItemCost{}}
		for _, item := range items {
			ic := ItemCost{ItemID: item.ID, Title: item.Title, Epics: []EpicCost{}}
			for _, epicID := range item.EpicIDs {
				if seenEpics[epicID] {
					continue
				}
				seenEpics[epicID] = true
				ec, err := s.epicCost.EpicCost(ctx, epicID)
				if err != nil {
					return RoadmapCost{}, fmt.Errorf("roadmap.RoadmapCostService.Rollup epic %s: %w", epicID, err)
				}
				ic.Epics = append(ic.Epics, ec)
				ic.TotalInput += ec.TotalInput
				ic.TotalOutput += ec.TotalOutput
				ic.RecordCount += ec.RecordCount
				ic.CostUSD += ec.CostUSD
			}
			rc.Items = append(rc.Items, ic)
			rc.TotalInput += ic.TotalInput
			rc.TotalOutput += ic.TotalOutput
			rc.RecordCount += ic.RecordCount
			rc.CostUSD += ic.CostUSD
		}
		out.Releases = append(out.Releases, rc)
		out.TotalInput += rc.TotalInput
		out.TotalOutput += rc.TotalOutput
		out.RecordCount += rc.RecordCount
		out.CostUSD += rc.CostUSD
	}
	return out, nil
}
