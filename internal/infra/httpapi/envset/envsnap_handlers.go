package envsethttp

import (
	"net/http"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/envset"
	"github.com/samuraisatoshi/ukar/internal/domain/envsnap"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"

	"github.com/google/uuid"
)

const envSnapMaxPayloadBytes = 1 << 20 // 1 MB

// generateUUID supplies EnvConfig IDs, keeping the app layer free of an infra
// UUID dependency.
func generateUUID() string { return uuid.New().String() }

// EnvSnapHandlers exposes the config/snapshot envset tools over HTTP. All
// orchestration is delegated to the envset application service; this struct only
// decodes requests, maps results to the wire contract and maps errors to status.
type EnvSnapHandlers struct {
	svc *envset.Service
}

// NewEnvSnapHandlers constructs EnvSnapHandlers. The signature is preserved for
// existing callers; the service is assembled internally (generateUUID supplies
// EnvConfig IDs, keeping the app layer free of an infra UUID dependency).
func NewEnvSnapHandlers(
	configs envsnap.EnvConfigRepo,
	snapshots envsnap.EnvSnapshotRepo,
	hasher envsnap.Hasher,
	clock envsnap.Clock,
) *EnvSnapHandlers {
	svc := envset.NewService(configs, snapshots, nil, hasher, clock, generateUUID)
	return &EnvSnapHandlers{svc: svc}
}

// Register attaches all envset.* config/snapshot endpoints to mux.
func (h *EnvSnapHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/envset-create", h.handleCreate)
	mux.HandleFunc("POST /tools/envset-init", h.handleInit)
	mux.HandleFunc("POST /tools/envset-snapshot", h.handleSnapshot)
	mux.HandleFunc("POST /tools/envset-list", h.handleList)
	mux.HandleFunc("POST /tools/envset-get", h.handleGet)
	mux.HandleFunc("POST /tools/envset-delete", h.handleDelete)
}

// ── envset-create / envset-init ───────────────────────────────────────────────

type envCreateReq struct {
	WorkspaceID string `json:"workspace_id"`
	Name        string `json:"name"`
}

type envCreateResp struct {
	ConfigID       string    `json:"config_id"`
	Name           string    `json:"name"`
	CreatedAt      time.Time `json:"created_at"`
	AlreadyExisted bool      `json:"already_existed"`
}

func (h *EnvSnapHandlers) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req envCreateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	res, err := h.svc.Create(r.Context(), envset.CreateCommand{WorkspaceID: req.WorkspaceID, Name: req.Name})
	h.respondCreate(w, res, err)
}

// handleInit is the idempotent envset-init alias of envset-create (CD-339).
func (h *EnvSnapHandlers) handleInit(w http.ResponseWriter, r *http.Request) {
	var req envCreateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	res, err := h.svc.Init(r.Context(), envset.CreateCommand{WorkspaceID: req.WorkspaceID, Name: req.Name})
	h.respondCreate(w, res, err)
}

func (h *EnvSnapHandlers) respondCreate(w http.ResponseWriter, res envset.CreateResult, err error) {
	if err != nil {
		writeEnvsetError(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, envCreateResp{
		ConfigID:       res.ConfigID,
		Name:           res.Name,
		CreatedAt:      res.CreatedAt,
		AlreadyExisted: res.AlreadyExisted,
	})
}

// ── envset-snapshot ───────────────────────────────────────────────────────────

type envSnapshotReq struct {
	WorkspaceID    string            `json:"workspace_id"`
	ConfigID       string            `json:"config_id"`
	Vars           map[string]string `json:"vars"`
	IdempotencyKey string            `json:"idempotency_key,omitempty"`
}

type envSnapshotResp struct {
	SnapshotHash   string    `json:"snapshot_hash"`
	Seq            int64     `json:"seq"`
	KeyCount       int       `json:"key_count"`
	CreatedAt      time.Time `json:"created_at"`
	AlreadyExisted bool      `json:"already_existed"`
}

func (h *EnvSnapHandlers) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, envSnapMaxPayloadBytes)
	var req envSnapshotReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	res, err := h.svc.Snapshot(r.Context(), envset.SnapshotCommand{
		WorkspaceID: req.WorkspaceID,
		ConfigID:    req.ConfigID,
		Vars:        req.Vars,
	})
	if err != nil {
		writeEnvsetError(w, err)
		return
	}
	// SEC: response never contains var values — only metadata.
	httputil.WriteJSON(w, http.StatusOK, envSnapshotResp{
		SnapshotHash:   res.SnapshotHash,
		Seq:            res.Seq,
		KeyCount:       res.KeyCount,
		CreatedAt:      res.CreatedAt,
		AlreadyExisted: res.AlreadyExisted,
	})
}

// ── envset-list ───────────────────────────────────────────────────────────────

type envListReq struct {
	WorkspaceID    string `json:"workspace_id"`
	ConfigID       string `json:"config_id"`
	Limit          int    `json:"limit,omitempty"`
	Cursor         string `json:"cursor,omitempty"`
	IncludeDeleted bool   `json:"include_deleted,omitempty"`
}

type envListSnap struct {
	SnapshotHash string    `json:"snapshot_hash"`
	Seq          int64     `json:"seq"`
	KeyCount     int       `json:"key_count"`
	CreatedAt    time.Time `json:"created_at"`
	IsBaseline   bool      `json:"is_baseline"`
}

type envListResp struct {
	Snapshots  []envListSnap `json:"snapshots"`
	NextCursor string        `json:"next_cursor,omitempty"`
}

func (h *EnvSnapHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req envListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	res, err := h.svc.List(r.Context(), envset.ListQuery{
		WorkspaceID: req.WorkspaceID,
		ConfigID:    req.ConfigID,
		Limit:       req.Limit,
		Cursor:      req.Cursor,
	})
	if err != nil {
		writeEnvsetError(w, err)
		return
	}
	items := make([]envListSnap, 0, len(res.Snapshots))
	for _, m := range res.Snapshots {
		items = append(items, envListSnap{
			SnapshotHash: m.SnapshotHash,
			Seq:          m.Seq,
			KeyCount:     m.KeyCount,
			CreatedAt:    m.CreatedAt,
			IsBaseline:   m.IsBaseline,
		})
	}
	httputil.WriteJSON(w, http.StatusOK, envListResp{Snapshots: items, NextCursor: res.NextCursor})
}

// ── envset-get ────────────────────────────────────────────────────────────────

type envGetReq struct {
	WorkspaceID  string `json:"workspace_id"`
	ConfigID     string `json:"config_id"`
	SnapshotHash string `json:"snapshot_hash"`
}

type envGetResp struct {
	SnapshotHash string            `json:"snapshot_hash"`
	Seq          int64             `json:"seq"`
	CreatedAt    time.Time         `json:"created_at"`
	Vars         map[string]string `json:"vars"`
	KeyCount     int               `json:"key_count"`
}

func (h *EnvSnapHandlers) handleGet(w http.ResponseWriter, r *http.Request) {
	var req envGetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	res, err := h.svc.Get(r.Context(), envset.GetQuery{
		WorkspaceID:  req.WorkspaceID,
		ConfigID:     req.ConfigID,
		SnapshotHash: req.SnapshotHash,
	})
	if err != nil {
		writeEnvsetError(w, err)
		return
	}
	// SEC: sensitive values were masked to "***" in the service layer.
	httputil.WriteJSON(w, http.StatusOK, envGetResp{
		SnapshotHash: res.SnapshotHash,
		Seq:          res.Seq,
		CreatedAt:    res.CreatedAt,
		Vars:         res.Vars,
		KeyCount:     res.KeyCount,
	})
}

// ── envset-delete ─────────────────────────────────────────────────────────────

type envDeleteReq struct {
	WorkspaceID string `json:"workspace_id"`
	ConfigID    string `json:"config_id"`
	Confirm     bool   `json:"confirm"`
}

type envDeleteResp struct {
	ConfigID           string    `json:"config_id"`
	DeletedAt          time.Time `json:"deleted_at"`
	SnapshotsPreserved string    `json:"snapshots_preserved"`
}

func (h *EnvSnapHandlers) handleDelete(w http.ResponseWriter, r *http.Request) {
	var req envDeleteReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	res, err := h.svc.Delete(r.Context(), envset.DeleteCommand{
		WorkspaceID: req.WorkspaceID,
		ConfigID:    req.ConfigID,
		Confirm:     req.Confirm,
	})
	if err != nil {
		writeEnvsetError(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, envDeleteResp{
		ConfigID:           res.ConfigID,
		DeletedAt:          res.DeletedAt,
		SnapshotsPreserved: res.SnapshotsPreserved,
	})
}
