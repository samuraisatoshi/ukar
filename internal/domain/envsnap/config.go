package envsnap

import (
	"regexp"
	"time"
)

// EnvConfigID is a UUID v4 string identifier for an environment configuration.
type EnvConfigID string

var envConfigIDRE = regexp.MustCompile(
	`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`,
)

// Validate checks that id is a valid UUID v4.
func (id EnvConfigID) Validate() error {
	if id == "" {
		return ErrConfigIDRequired
	}
	if !envConfigIDRE.MatchString(string(id)) {
		return ErrConfigIDRequired
	}
	return nil
}

// ConfigStatus represents the lifecycle state of an EnvConfig.
type ConfigStatus string

const (
	ConfigStatusActive  ConfigStatus = "active"
	ConfigStatusDeleted ConfigStatus = "deleted"
)

// configNameRE validates env config names: printable ASCII, 1-128 chars,
// no path separators (prevents "../../etc/passwd" style injection).
var configNameRE = regexp.MustCompile(`^[^\x00-\x1f/\\]{1,128}$`)

// EnvConfig is the mutable aggregate root for a named workspace-scoped
// environment variable set. It owns the baseline pointer and soft-delete state
// but never owns snapshot content (that belongs to EnvSnapshot).
type EnvConfig struct {
	id                 EnvConfigID
	workspaceID        string
	name               string
	baselineSnapshotID *SnapshotHash // nil = no baseline configured
	status             ConfigStatus
	createdAt          time.Time
	updatedAt          time.Time
	deletedAt          *time.Time
}

// NewEnvConfig constructs a validated, active EnvConfig.
func NewEnvConfig(id EnvConfigID, workspaceID, name string, clock Clock) (EnvConfig, error) {
	if err := id.Validate(); err != nil {
		return EnvConfig{}, err
	}
	if workspaceID == "" {
		return EnvConfig{}, ErrWorkspaceIDRequired
	}
	if !configNameRE.MatchString(name) {
		return EnvConfig{}, ErrInvalidConfigName
	}
	now := clock.Now()
	return EnvConfig{
		id:          id,
		workspaceID: workspaceID,
		name:        name,
		status:      ConfigStatusActive,
		createdAt:   now,
		updatedAt:   now,
	}, nil
}

// RehydrateEnvConfig reconstructs an EnvConfig from persisted state.
func RehydrateEnvConfig(
	id EnvConfigID,
	workspaceID, name string,
	baselineSnapshotID *SnapshotHash,
	status ConfigStatus,
	createdAt, updatedAt time.Time,
	deletedAt *time.Time,
) EnvConfig {
	return EnvConfig{
		id:                 id,
		workspaceID:        workspaceID,
		name:               name,
		baselineSnapshotID: baselineSnapshotID,
		status:             status,
		createdAt:          createdAt,
		updatedAt:          updatedAt,
		deletedAt:          deletedAt,
	}
}

func (c EnvConfig) ID() EnvConfigID              { return c.id }
func (c EnvConfig) WorkspaceID() string           { return c.workspaceID }
func (c EnvConfig) Name() string                  { return c.name }
func (c EnvConfig) Status() ConfigStatus          { return c.status }
func (c EnvConfig) CreatedAt() time.Time          { return c.createdAt }
func (c EnvConfig) UpdatedAt() time.Time          { return c.updatedAt }
func (c EnvConfig) DeletedAt() *time.Time         { return c.deletedAt }
func (c EnvConfig) IsDeleted() bool               { return c.status == ConfigStatusDeleted }

// BaselineSnapshotID returns the current baseline hash (nil if not set).
func (c EnvConfig) BaselineSnapshotID() *SnapshotHash {
	if c.baselineSnapshotID == nil {
		return nil
	}
	cp := *c.baselineSnapshotID
	return &cp
}

// SetBaseline assigns a new baseline snapshot.
func (c *EnvConfig) SetBaseline(hash SnapshotHash, clock Clock) error {
	if c.status == ConfigStatusDeleted {
		return ErrConfigAlreadyDeleted
	}
	if err := hash.Validate(); err != nil {
		return err
	}
	c.baselineSnapshotID = &hash
	c.updatedAt = clock.Now()
	return nil
}

// ClearBaseline removes the baseline assignment.
func (c *EnvConfig) ClearBaseline(clock Clock) error {
	if c.status == ConfigStatusDeleted {
		return ErrConfigAlreadyDeleted
	}
	c.baselineSnapshotID = nil
	c.updatedAt = clock.Now()
	return nil
}

// SoftDelete marks the config as deleted. Idempotency: returns ErrConfigAlreadyDeleted if already deleted.
func (c *EnvConfig) SoftDelete(clock Clock) error {
	if c.status == ConfigStatusDeleted {
		return ErrConfigAlreadyDeleted
	}
	now := clock.Now()
	c.status = ConfigStatusDeleted
	c.deletedAt = &now
	c.updatedAt = now
	return nil
}
