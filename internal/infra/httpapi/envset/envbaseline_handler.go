package envsethttp

import (
	"net/http"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/envset"
	"github.com/samuraisatoshi/ukar/internal/domain/envsnap"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// EnvBaselineHandlers exposes the envset-baseline write tool, delegating to the
// service. Kept separate from EnvStatusHandlers to enforce CQRS (status reads
// the baseline; baseline writes it).
type EnvBaselineHandlers struct {
	svc *envset.Service
}

// NewEnvBaselineHandlers constructs EnvBaselineHandlers. Signature preserved.
func NewEnvBaselineHandlers(
	configs envsnap.EnvConfigRepo,
	snapshots envsnap.EnvSnapshotRepo,
	clock envsnap.Clock,
) *EnvBaselineHandlers {
	svc := envset.NewService(configs, snapshots, nil, nil, clock, nil)
	return &EnvBaselineHandlers{svc: svc}
}

// Register attaches envset-baseline to mux.
func (h *EnvBaselineHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/envset-baseline", h.handleBaseline)
}

// ── request / response ────────────────────────────────────────────────────────

type envBaselineReq struct {
	WorkspaceID  string  `json:"workspace_id"`
	ConfigID     string  `json:"config_id"`
	SnapshotHash *string `json:"snapshot_hash"` // null = clear baseline
	Reason       string  `json:"reason"`
}

type envBaselineResp struct {
	ConfigID        string    `json:"config_id"`
	NewBaselineHash *string   `json:"new_baseline_hash"`
	OldBaselineHash *string   `json:"old_baseline_hash"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// ── handler ───────────────────────────────────────────────────────────────────

func (h *EnvBaselineHandlers) handleBaseline(w http.ResponseWriter, r *http.Request) {
	var req envBaselineReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	res, err := h.svc.Baseline(r.Context(), envset.BaselineCommand{
		WorkspaceID:  req.WorkspaceID,
		ConfigID:     req.ConfigID,
		SnapshotHash: req.SnapshotHash,
		Reason:       req.Reason,
	})
	if err != nil {
		writeEnvsetError(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, envBaselineResp{
		ConfigID:        res.ConfigID,
		NewBaselineHash: res.NewBaselineHash,
		OldBaselineHash: res.OldBaselineHash,
		UpdatedAt:       res.UpdatedAt,
	})
}
