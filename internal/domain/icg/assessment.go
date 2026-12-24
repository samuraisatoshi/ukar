package icg

import "time"

// Assessment represents a scheduled periodic compliance evaluation for a
// (workspace, env) pair.
type Assessment struct {
	WorkspaceID     string     `json:"workspace_id"`
	Env             string     `json:"env"`
	IntervalMinutes int        `json:"interval_minutes"`
	LastRunAt       *time.Time `json:"last_run_at,omitempty"`
	NextRunAt       time.Time  `json:"next_run_at"`
	Active          bool       `json:"active"`
	// AutoDiscover, when true, makes the assessment ticker run icg.discover for
	// the env before evaluating compliance (EP-112 W3).
	AutoDiscover bool      `json:"auto_discover"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}
