// Package roadmap contains the domain entities and repository contracts for
// the roadmap bounded context.
package roadmap

import (
	"fmt"
	"time"
)

// ReleaseStatus represents the lifecycle state of a release.
type ReleaseStatus string

const (
	ReleaseStatusPlanned    ReleaseStatus = "planned"
	ReleaseStatusInProgress ReleaseStatus = "in-progress"
	ReleaseStatusDelivered  ReleaseStatus = "delivered"
	ReleaseStatusCancelled  ReleaseStatus = "cancelled"
)

// Release is the aggregate root for a product release on the roadmap.
type Release struct {
	ID             string        `json:"id"`
	WorkspaceID    string        `json:"workspace_id"`
	Title          string        `json:"title"`
	Description    string        `json:"description,omitempty"`
	Version        string        `json:"version"`
	Status         ReleaseStatus `json:"status"`
	RoadmapItemIDs []string      `json:"roadmap_item_ids"`
	CreatedAt      time.Time     `json:"created_at"`
	UpdatedAt      time.Time     `json:"updated_at"`
}

// NewRelease constructs a Release with a generated ID.
func NewRelease(workspaceID, title, version string) Release {
	now := time.Now().UTC()
	return Release{
		ID:             fmt.Sprintf("release--%d", now.UnixMilli()),
		WorkspaceID:    workspaceID,
		Title:          title,
		Version:        version,
		Status:         ReleaseStatusPlanned,
		RoadmapItemIDs: []string{},
		CreatedAt:      now,
		UpdatedAt:      now,
	}
}

// Update applies non-empty field updates to the release.
func (r *Release) Update(title, description, version, status string) {
	if title != "" {
		r.Title = title
	}
	if description != "" {
		r.Description = description
	}
	if version != "" {
		r.Version = version
	}
	if status != "" {
		r.Status = ReleaseStatus(status)
	}
	r.UpdatedAt = time.Now().UTC()
}

// AddItem adds a roadmap item ID if not already present.
func (r *Release) AddItem(itemID string) {
	for _, id := range r.RoadmapItemIDs {
		if id == itemID {
			return
		}
	}
	r.RoadmapItemIDs = append(r.RoadmapItemIDs, itemID)
	r.UpdatedAt = time.Now().UTC()
}

// RemoveItem removes a roadmap item ID from the release.
func (r *Release) RemoveItem(itemID string) {
	out := r.RoadmapItemIDs[:0]
	for _, id := range r.RoadmapItemIDs {
		if id != itemID {
			out = append(out, id)
		}
	}
	r.RoadmapItemIDs = out
	r.UpdatedAt = time.Now().UTC()
}
