package envsethttp

import (
	"net/http"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/envset"
	"github.com/samuraisatoshi/ukar/internal/domain/envsnap"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// EnvMergeHandlers exposes the envset-merge tool, delegating to the service.
type EnvMergeHandlers struct {
	svc *envset.Service
}

// NewEnvMergeHandlers constructs EnvMergeHandlers. Signature preserved.
func NewEnvMergeHandlers(
	configs envsnap.EnvConfigRepo,
	snapshots envsnap.EnvSnapshotRepo,
	resolutions envsnap.EnvMergeResolutionRepo,
	hasher envsnap.Hasher,
	clock envsnap.Clock,
) *EnvMergeHandlers {
	svc := envset.NewService(configs, snapshots, resolutions, hasher, clock, nil)
	return &EnvMergeHandlers{svc: svc}
}

// Register attaches envset-merge to mux.
func (h *EnvMergeHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/envset-merge", h.handleMerge)
}

// ── request / response types ─────────────────────────────────────────────────

type envMergeReq struct {
	WorkspaceID    string            `json:"workspace_id"`
	TargetConfigID string            `json:"target_config_id"`
	SourceConfigID string            `json:"source_config_id"` // config that owns source_hash
	SourceHash     string            `json:"source_hash"`
	Strategy       string            `json:"strategy"` // overwrite|additive|selective|deep
	Resolutions    map[string]string `json:"resolutions,omitempty"`
	ExpectedSeq    int64             `json:"expected_seq"`
	DryRun         bool              `json:"dry_run,omitempty"`
}

type envMergeResp struct {
	NewSnapshotHash string    `json:"new_snapshot_hash"`
	NewSeq          int64     `json:"new_seq,omitempty"`
	StrategyUsed    string    `json:"strategy_used"`
	KeysMerged      int       `json:"keys_merged"`
	KeysConflicted  int       `json:"keys_conflicted"`
	CreatedAt       time.Time `json:"created_at"`
	DryRun          bool      `json:"dry_run"`
}

// ── handler ───────────────────────────────────────────────────────────────────

func (h *EnvMergeHandlers) handleMerge(w http.ResponseWriter, r *http.Request) {
	var req envMergeReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	res, err := h.svc.Merge(r.Context(), envset.MergeCommand{
		WorkspaceID:    req.WorkspaceID,
		TargetConfigID: req.TargetConfigID,
		SourceConfigID: req.SourceConfigID,
		SourceHash:     req.SourceHash,
		Strategy:       req.Strategy,
		Resolutions:    req.Resolutions,
		ExpectedSeq:    req.ExpectedSeq,
		DryRun:         req.DryRun,
	})
	if err != nil {
		writeEnvsetError(w, err)
		return
	}
	// SEC: response never contains var values.
	httputil.WriteJSON(w, http.StatusOK, envMergeResp{
		NewSnapshotHash: res.NewSnapshotHash,
		NewSeq:          res.NewSeq,
		StrategyUsed:    res.StrategyUsed,
		KeysMerged:      res.KeysMerged,
		KeysConflicted:  res.KeysConflicted,
		CreatedAt:       res.CreatedAt,
		DryRun:          res.DryRun,
	})
}
