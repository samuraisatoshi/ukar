package envset

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/envsnap"
)

// Service is the use-case facade over the envsnap domain. Each dependency is a
// domain port; transport adapters construct a Service with the subset of ports
// they own (unused ports may be nil for methods that never touch them).
type Service struct {
	configs     envsnap.EnvConfigRepo
	snapshots   envsnap.EnvSnapshotRepo
	resolutions envsnap.EnvMergeResolutionRepo
	hasher      envsnap.Hasher
	clock       envsnap.Clock
	newID       func() string
}

// NewService wires the envset application service. newID generates EnvConfig
// identifiers (injected so the app layer never imports an infra UUID library).
func NewService(
	configs envsnap.EnvConfigRepo,
	snapshots envsnap.EnvSnapshotRepo,
	resolutions envsnap.EnvMergeResolutionRepo,
	hasher envsnap.Hasher,
	clock envsnap.Clock,
	newID func() string,
) *Service {
	return &Service{
		configs:     configs,
		snapshots:   snapshots,
		resolutions: resolutions,
		hasher:      hasher,
		clock:       clock,
		newID:       newID,
	}
}

// Init is an idempotent alias of Create (CD-339: the envset-init tool).
func (s *Service) Init(ctx context.Context, cmd CreateCommand) (CreateResult, error) {
	return s.Create(ctx, cmd)
}

// Create idempotently provisions a workspace-scoped EnvConfig. If a config with
// the same (workspace, name) already exists it is returned with AlreadyExisted.
func (s *Service) Create(ctx context.Context, cmd CreateCommand) (CreateResult, error) {
	if cmd.WorkspaceID == "" {
		return CreateResult{}, invalidErr("workspace_id is required")
	}
	if cmd.Name == "" {
		return CreateResult{}, invalidErr("name is required")
	}

	existing, err := s.configs.FindByName(ctx, cmd.Name, cmd.WorkspaceID)
	if err == nil {
		return CreateResult{
			ConfigID:       string(existing.ID()),
			Name:           existing.Name(),
			CreatedAt:      existing.CreatedAt(),
			AlreadyExisted: true,
		}, nil
	}
	if !isNotFound(err) {
		return CreateResult{}, internalErr(err)
	}

	id := envsnap.EnvConfigID(s.newID())
	cfg, domErr := envsnap.NewEnvConfig(id, cmd.WorkspaceID, cmd.Name, s.clock)
	if domErr != nil {
		return CreateResult{}, domainInvalid(domErr)
	}
	if saveErr := s.configs.Save(ctx, cfg); saveErr != nil {
		return CreateResult{}, internalErr(saveErr)
	}
	return CreateResult{
		ConfigID:  string(cfg.ID()),
		Name:      cfg.Name(),
		CreatedAt: cfg.CreatedAt(),
	}, nil
}

// Delete soft-deletes a config. Confirm must be true; snapshots are preserved.
func (s *Service) Delete(ctx context.Context, cmd DeleteCommand) (DeleteResult, error) {
	if cmd.WorkspaceID == "" {
		return DeleteResult{}, invalidErr("workspace_id is required")
	}
	if cmd.ConfigID == "" {
		return DeleteResult{}, invalidErr("config_id is required")
	}
	if !cmd.Confirm {
		return DeleteResult{}, invalidErr("confirm:true is required for envset-delete")
	}

	cfg, err := s.configs.FindByID(ctx, envsnap.EnvConfigID(cmd.ConfigID), cmd.WorkspaceID)
	if isNotFound(err) {
		return DeleteResult{}, notFoundErr("env config not found")
	}
	if err != nil {
		return DeleteResult{}, internalErr(err)
	}
	if cfg.IsDeleted() {
		return DeleteResult{}, conflictErr("env config is already deleted")
	}
	if err := cfg.SoftDelete(s.clock); err != nil {
		return DeleteResult{}, unprocessableErr(err.Error())
	}
	if err := s.configs.Update(ctx, cfg); err != nil {
		return DeleteResult{}, internalErr(err)
	}
	return DeleteResult{
		ConfigID:           cmd.ConfigID,
		DeletedAt:          *cfg.DeletedAt(),
		SnapshotsPreserved: "snapshots are append-only and are never deleted",
	}, nil
}

// Baseline sets or clears the config's baseline snapshot. A non-empty reason is
// required for audit; the snapshot must belong to the same config.
func (s *Service) Baseline(ctx context.Context, cmd BaselineCommand) (BaselineResult, error) {
	if cmd.WorkspaceID == "" {
		return BaselineResult{}, invalidErr("workspace_id is required")
	}
	if cmd.ConfigID == "" {
		return BaselineResult{}, invalidErr("config_id is required")
	}
	if cmd.Reason == "" {
		return BaselineResult{}, invalidErr("reason is required for baseline changes")
	}

	cfg, err := s.configs.FindByID(ctx, envsnap.EnvConfigID(cmd.ConfigID), cmd.WorkspaceID)
	if isNotFound(err) {
		return BaselineResult{}, notFoundErr("env config not found")
	}
	if err != nil {
		return BaselineResult{}, internalErr(err)
	}
	if cfg.IsDeleted() {
		return BaselineResult{}, conflictErr("env config is deleted")
	}

	oldHash := hashPtrToStr(cfg.BaselineSnapshotID())

	if cmd.SnapshotHash == nil {
		if err := cfg.ClearBaseline(s.clock); err != nil {
			return BaselineResult{}, unprocessableErr(err.Error())
		}
	} else {
		hash := envsnap.SnapshotHash(*cmd.SnapshotHash)
		if err := hash.Validate(); err != nil {
			return BaselineResult{}, invalidErr("invalid snapshot_hash: " + err.Error())
		}
		_, snapErr := s.snapshots.FindByHash(ctx, hash, cfg.ID())
		if isSnapshotNotFound(snapErr) {
			return BaselineResult{}, unprocessableErr(
				"snapshot_hash not found for this config — must use a snapshot owned by config_id")
		}
		if snapErr != nil {
			return BaselineResult{}, internalErr(snapErr)
		}
		if err := cfg.SetBaseline(hash, s.clock); err != nil {
			return BaselineResult{}, unprocessableErr(err.Error())
		}
	}

	if err := s.configs.Update(ctx, cfg); err != nil {
		return BaselineResult{}, internalErr(err)
	}
	return BaselineResult{
		ConfigID:        cmd.ConfigID,
		NewBaselineHash: hashPtrToStr(cfg.BaselineSnapshotID()),
		OldBaselineHash: oldHash,
		UpdatedAt:       cfg.UpdatedAt(),
	}, nil
}
