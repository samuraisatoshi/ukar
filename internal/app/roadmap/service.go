// Package roadmap provides application services for the roadmap bounded context.
package roadmap

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/roadmap"
)

// ── ReleaseService ────────────────────────────────────────────────────────────

// ReleaseService orchestrates release lifecycle use cases.
type ReleaseService struct {
	repo     roadmap.ReleaseRepository
	itemRepo roadmap.RoadmapItemRepository
	onto     OntologyEmitter
}

// NewReleaseService constructs a ReleaseService.
func NewReleaseService(repo roadmap.ReleaseRepository, itemRepo roadmap.RoadmapItemRepository) *ReleaseService {
	return &ReleaseService{repo: repo, itemRepo: itemRepo}
}

// WithOntology wires an optional ontology emitter for release objectives.
func (s *ReleaseService) WithOntology(onto OntologyEmitter) *ReleaseService {
	s.onto = onto
	return s
}

// Create creates a new release and persists it.
func (s *ReleaseService) Create(ctx context.Context, workspaceID, title, version, description string) (roadmap.Release, error) {
	if workspaceID == "" || title == "" || version == "" {
		return roadmap.Release{}, fmt.Errorf("workspaceID, title and version are required")
	}
	r := roadmap.NewRelease(workspaceID, title, version)
	if description != "" {
		r.Description = description
	}
	if err := s.repo.Save(ctx, r); err != nil {
		return roadmap.Release{}, fmt.Errorf("roadmap.ReleaseService.Create: %w", err)
	}
	if s.onto != nil {
		s.onto.EmitReleaseObjective(ctx, r.WorkspaceID, r.ID, r.Title, r.Description, r.Version, string(r.Status))
	}
	return r, nil
}

// Get returns a release by ID.
func (s *ReleaseService) Get(ctx context.Context, id string) (roadmap.Release, error) {
	r, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return roadmap.Release{}, fmt.Errorf("roadmap.ReleaseService.Get: %w", err)
	}
	return r, nil
}

// List returns all releases for a workspace.
func (s *ReleaseService) List(ctx context.Context, workspaceID string) ([]roadmap.Release, error) {
	releases, err := s.repo.List(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("roadmap.ReleaseService.List: %w", err)
	}
	return releases, nil
}

// Update applies field-level updates to a release.
func (s *ReleaseService) Update(ctx context.Context, id, title, description, version, status string) error {
	r, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return fmt.Errorf("roadmap.ReleaseService.Update: %w", err)
	}
	r.Update(title, description, version, status)
	if err := s.repo.Save(ctx, r); err != nil {
		return fmt.Errorf("roadmap.ReleaseService.Update: %w", err)
	}
	if s.onto != nil {
		s.onto.EmitReleaseObjective(ctx, r.WorkspaceID, r.ID, r.Title, r.Description, r.Version, string(r.Status))
	}
	return nil
}

// Delete removes a release by ID.
func (s *ReleaseService) Delete(ctx context.Context, id string) error {
	if err := s.repo.Delete(ctx, id); err != nil {
		return fmt.Errorf("roadmap.ReleaseService.Delete: %w", err)
	}
	return nil
}

// AddItem upserts an item ID into a release's item list.
func (s *ReleaseService) AddItem(ctx context.Context, releaseID, itemID string) error {
	r, err := s.repo.FindByID(ctx, releaseID)
	if err != nil {
		return fmt.Errorf("roadmap.ReleaseService.AddItem: %w", err)
	}
	r.AddItem(itemID)
	if err := s.repo.Save(ctx, r); err != nil {
		return fmt.Errorf("roadmap.ReleaseService.AddItem: %w", err)
	}
	return nil
}

// ── RoadmapItemService ────────────────────────────────────────────────────────

// RoadmapItemService orchestrates roadmap item lifecycle use cases.
type RoadmapItemService struct {
	repo roadmap.RoadmapItemRepository
	onto OntologyEmitter
}

// NewRoadmapItemService constructs a RoadmapItemService.
func NewRoadmapItemService(repo roadmap.RoadmapItemRepository) *RoadmapItemService {
	return &RoadmapItemService{repo: repo}
}

// WithOntology wires an optional ontology emitter for item capabilities and epic links.
func (s *RoadmapItemService) WithOntology(onto OntologyEmitter) *RoadmapItemService {
	s.onto = onto
	return s
}

// Create creates a new roadmap item and persists it.
func (s *RoadmapItemService) Create(ctx context.Context, workspaceID, releaseID, title, description string) (roadmap.RoadmapItem, error) {
	if workspaceID == "" || releaseID == "" || title == "" {
		return roadmap.RoadmapItem{}, fmt.Errorf("workspaceID, releaseID and title are required")
	}
	item := roadmap.NewRoadmapItem(workspaceID, releaseID, title)
	if description != "" {
		item.Description = description
	}
	if err := s.repo.Save(ctx, item); err != nil {
		return roadmap.RoadmapItem{}, fmt.Errorf("roadmap.RoadmapItemService.Create: %w", err)
	}
	if s.onto != nil {
		s.onto.EmitItemCapability(ctx, item.WorkspaceID, item.ID, item.ReleaseID, item.Title, item.Description, string(item.Status))
	}
	return item, nil
}

// Get returns a roadmap item by ID.
func (s *RoadmapItemService) Get(ctx context.Context, id string) (roadmap.RoadmapItem, error) {
	item, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return roadmap.RoadmapItem{}, fmt.Errorf("roadmap.RoadmapItemService.Get: %w", err)
	}
	return item, nil
}

// List returns all items for a given release.
func (s *RoadmapItemService) List(ctx context.Context, releaseID string) ([]roadmap.RoadmapItem, error) {
	items, err := s.repo.ListByRelease(ctx, releaseID)
	if err != nil {
		return nil, fmt.Errorf("roadmap.RoadmapItemService.List: %w", err)
	}
	return items, nil
}

// Update applies field-level updates to an item.
func (s *RoadmapItemService) Update(ctx context.Context, id, title, description, status string) error {
	item, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return fmt.Errorf("roadmap.RoadmapItemService.Update: %w", err)
	}
	item.Update(title, description, status)
	if err := s.repo.Save(ctx, item); err != nil {
		return fmt.Errorf("roadmap.RoadmapItemService.Update: %w", err)
	}
	if s.onto != nil {
		s.onto.EmitItemCapability(ctx, item.WorkspaceID, item.ID, item.ReleaseID, item.Title, item.Description, string(item.Status))
	}
	return nil
}

// Complete marks an item as delivered.
func (s *RoadmapItemService) Complete(ctx context.Context, id string) error {
	item, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return fmt.Errorf("roadmap.RoadmapItemService.Complete: %w", err)
	}
	item.Complete()
	if err := s.repo.Save(ctx, item); err != nil {
		return fmt.Errorf("roadmap.RoadmapItemService.Complete: %w", err)
	}
	if s.onto != nil {
		s.onto.EmitItemCapability(ctx, item.WorkspaceID, item.ID, item.ReleaseID, item.Title, item.Description, string(item.Status))
	}
	return nil
}

// AddEpic links an epic to a roadmap item.
func (s *RoadmapItemService) AddEpic(ctx context.Context, id, epicID string) error {
	item, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return fmt.Errorf("roadmap.RoadmapItemService.AddEpic: %w", err)
	}
	item.AddEpic(epicID)
	if err := s.repo.Save(ctx, item); err != nil {
		return fmt.Errorf("roadmap.RoadmapItemService.AddEpic: %w", err)
	}
	if s.onto != nil {
		s.onto.LinkEpicToItem(ctx, item.WorkspaceID, item.ID, epicID)
	}
	return nil
}

// ── RoadmapViewService ────────────────────────────────────────────────────────

// ReleaseWithItems bundles a release with its items for the roadmap view.
type ReleaseWithItems struct {
	Release roadmap.Release      `json:"release"`
	Items   []roadmap.RoadmapItem `json:"items"`
}

// RoadmapView is the top-level view returned by RoadmapViewService.
type RoadmapView struct {
	Releases []ReleaseWithItems `json:"releases"`
}

// RoadmapViewService assembles the full roadmap view for a workspace.
type RoadmapViewService struct {
	releaseRepo roadmap.ReleaseRepository
	itemRepo    roadmap.RoadmapItemRepository
}

// NewRoadmapViewService constructs a RoadmapViewService.
func NewRoadmapViewService(releaseRepo roadmap.ReleaseRepository, itemRepo roadmap.RoadmapItemRepository) *RoadmapViewService {
	return &RoadmapViewService{releaseRepo: releaseRepo, itemRepo: itemRepo}
}

// View returns all releases with their items for the given workspace.
func (s *RoadmapViewService) View(ctx context.Context, workspaceID string) (RoadmapView, error) {
	releases, err := s.releaseRepo.List(ctx, workspaceID)
	if err != nil {
		return RoadmapView{}, fmt.Errorf("roadmap.RoadmapViewService.View: %w", err)
	}
	out := make([]ReleaseWithItems, 0, len(releases))
	for _, rel := range releases {
		items, err := s.itemRepo.ListByRelease(ctx, rel.ID)
		if err != nil {
			return RoadmapView{}, fmt.Errorf("roadmap.RoadmapViewService.View items for %s: %w", rel.ID, err)
		}
		if items == nil {
			items = []roadmap.RoadmapItem{}
		}
		out = append(out, ReleaseWithItems{Release: rel, Items: items})
	}
	return RoadmapView{Releases: out}, nil
}
