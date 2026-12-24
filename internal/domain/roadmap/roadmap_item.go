package roadmap

import (
	"fmt"
	"time"
)

// ItemStatus represents the lifecycle state of a roadmap item.
type ItemStatus string

const (
	ItemStatusPlanned    ItemStatus = "planned"
	ItemStatusInProgress ItemStatus = "in-progress"
	ItemStatusDelivered  ItemStatus = "delivered"
)

// RoadmapItem is an individual deliverable within a release.
type RoadmapItem struct {
	ID          string     `json:"id"`
	WorkspaceID string     `json:"workspace_id"`
	ReleaseID   string     `json:"release_id"`
	Title       string     `json:"title"`
	Description string     `json:"description,omitempty"`
	EpicIDs     []string   `json:"epic_ids"`
	Status      ItemStatus `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// NewRoadmapItem constructs a RoadmapItem with a generated ID.
func NewRoadmapItem(workspaceID, releaseID, title string) RoadmapItem {
	now := time.Now().UTC()
	return RoadmapItem{
		ID:          fmt.Sprintf("ritem--%d", now.UnixMilli()),
		WorkspaceID: workspaceID,
		ReleaseID:   releaseID,
		Title:       title,
		Status:      ItemStatusPlanned,
		EpicIDs:     []string{},
		CreatedAt:   now,
		UpdatedAt:   now,
	}
}

// Update applies non-empty field updates to the item.
func (i *RoadmapItem) Update(title, description, status string) {
	if title != "" {
		i.Title = title
	}
	if description != "" {
		i.Description = description
	}
	if status != "" {
		i.Status = ItemStatus(status)
	}
	i.UpdatedAt = time.Now().UTC()
}

// AddEpic links an epic ID to this item if not already present.
func (i *RoadmapItem) AddEpic(epicID string) {
	for _, id := range i.EpicIDs {
		if id == epicID {
			return
		}
	}
	i.EpicIDs = append(i.EpicIDs, epicID)
	i.UpdatedAt = time.Now().UTC()
}

// Complete marks the item as delivered.
func (i *RoadmapItem) Complete() {
	i.Status = ItemStatusDelivered
	i.UpdatedAt = time.Now().UTC()
}
