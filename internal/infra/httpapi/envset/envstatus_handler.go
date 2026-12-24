package envsethttp

import (
	"net/http"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/envset"
	"github.com/samuraisatoshi/ukar/internal/domain/envsnap"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// EnvStatusHandlers exposes the envset-status read tool. It is a distinct struct
// from EnvSnapHandlers to honour CQRS — no mutation is reachable through it. All
// logic is delegated to the envset application service.
type EnvStatusHandlers struct {
	svc *envset.Service
}

// NewEnvStatusHandlers constructs EnvStatusHandlers. Signature preserved.
func NewEnvStatusHandlers(configs envsnap.EnvConfigRepo, snapshots envsnap.EnvSnapshotRepo) *EnvStatusHandlers {
	svc := envset.NewService(configs, snapshots, nil, nil, nil, nil)
	return &EnvStatusHandlers{svc: svc}
}

// Register attaches the envset-status endpoint to mux.
func (h *EnvStatusHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/envset-status", h.handleStatus)
}

// ── request / response types ─────────────────────────────────────────────────

type envStatusReq struct {
	WorkspaceID string `json:"workspace_id"`
	ConfigID    string `json:"config_id"`
	History     bool   `json:"history,omitempty"`
	Limit       int    `json:"limit,omitempty"`
	Cursor      string `json:"cursor,omitempty"`
}

type envSnapMeta struct {
	SnapshotHash string    `json:"snapshot_hash"`
	Seq          int64     `json:"seq"`
	CreatedAt    time.Time `json:"created_at"`
	KeyCount     int       `json:"key_count"`
}

type envSnapMetaWithBaseline struct {
	envSnapMeta
	IsBaseline bool `json:"is_baseline"`
}

type envDriftEntry struct {
	Key           string `json:"key"`
	BaselineValue string `json:"baseline_value,omitempty"`
	CurrentValue  string `json:"current_value,omitempty"`
	Kind          string `json:"kind"`
}

type envDriftInfo struct {
	Status  string          `json:"status"` // clean|drifted|no_baseline|no_snapshots|baseline_gone
	Added   []envDriftEntry `json:"added,omitempty"`
	Removed []envDriftEntry `json:"removed,omitempty"`
	Changed []envDriftEntry `json:"changed,omitempty"`
}

type envStatusResp struct {
	ConfigID         string        `json:"config_id"`
	ConfigName       string        `json:"config_name"`
	Status           string        `json:"config_status"`
	CurrentSnapshot  *envSnapMeta  `json:"current_snapshot,omitempty"`
	BaselineSnapshot *envSnapMeta  `json:"baseline_snapshot,omitempty"`
	Drift            *envDriftInfo `json:"drift,omitempty"`
}

type envHistoryResp struct {
	ConfigID   string                    `json:"config_id"`
	Snapshots  []envSnapMetaWithBaseline `json:"snapshots"`
	NextCursor string                    `json:"next_cursor,omitempty"`
}

// ── handler ───────────────────────────────────────────────────────────────────

func (h *EnvStatusHandlers) handleStatus(w http.ResponseWriter, r *http.Request) {
	var req envStatusReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.History {
		h.handleHistory(w, r, req)
		return
	}

	res, err := h.svc.Status(r.Context(), envset.StatusQuery{
		WorkspaceID: req.WorkspaceID,
		ConfigID:    req.ConfigID,
	})
	if err != nil {
		writeEnvsetError(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, envStatusResp{
		ConfigID:         res.ConfigID,
		ConfigName:       res.ConfigName,
		Status:           res.ConfigStatus,
		CurrentSnapshot:  toEnvSnapMeta(res.CurrentSnapshot),
		BaselineSnapshot: toEnvSnapMeta(res.BaselineSnapshot),
		Drift:            toEnvDriftInfo(res.Drift),
	})
}

func (h *EnvStatusHandlers) handleHistory(w http.ResponseWriter, r *http.Request, req envStatusReq) {
	res, err := h.svc.History(r.Context(), envset.HistoryQuery{
		WorkspaceID: req.WorkspaceID,
		ConfigID:    req.ConfigID,
		Limit:       req.Limit,
		Cursor:      req.Cursor,
	})
	if err != nil {
		writeEnvsetError(w, err)
		return
	}
	items := make([]envSnapMetaWithBaseline, 0, len(res.Snapshots))
	for _, m := range res.Snapshots {
		items = append(items, envSnapMetaWithBaseline{
			envSnapMeta: envSnapMeta{
				SnapshotHash: m.SnapshotHash,
				Seq:          m.Seq,
				CreatedAt:    m.CreatedAt,
				KeyCount:     m.KeyCount,
			},
			IsBaseline: m.IsBaseline,
		})
	}
	httputil.WriteJSON(w, http.StatusOK, envHistoryResp{
		ConfigID:   res.ConfigID,
		Snapshots:  items,
		NextCursor: res.NextCursor,
	})
}

// toEnvSnapMeta maps app snapshot metadata to the wire shape (nil-safe).
func toEnvSnapMeta(m *envset.SnapshotMeta) *envSnapMeta {
	if m == nil {
		return nil
	}
	return &envSnapMeta{
		SnapshotHash: m.SnapshotHash,
		Seq:          m.Seq,
		CreatedAt:    m.CreatedAt,
		KeyCount:     m.KeyCount,
	}
}

// toEnvDriftInfo maps the app DriftInfo (values pre-masked) to the wire shape.
func toEnvDriftInfo(d *envset.DriftInfo) *envDriftInfo {
	if d == nil {
		return nil
	}
	info := &envDriftInfo{Status: d.Status}
	for _, e := range d.Added {
		info.Added = append(info.Added, envDriftEntry{Key: e.Key, CurrentValue: e.CurrentValue, Kind: e.Kind})
	}
	for _, e := range d.Removed {
		info.Removed = append(info.Removed, envDriftEntry{Key: e.Key, BaselineValue: e.BaselineValue, Kind: e.Kind})
	}
	for _, e := range d.Changed {
		info.Changed = append(info.Changed, envDriftEntry{
			Key:           e.Key,
			BaselineValue: e.BaselineValue,
			CurrentValue:  e.CurrentValue,
			Kind:          e.Kind,
		})
	}
	return info
}
