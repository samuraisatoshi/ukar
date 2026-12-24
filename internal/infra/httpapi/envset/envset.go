package envsethttp

import (
	"net/http"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/envset"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

const envSetMaxPayloadBytes = 1 << 20

// EnvSetHandlers wires the envset application service to all 8 envset-* HTTP
// endpoints. No domain repositories are touched here; all orchestration lives
// in the app service (SOLID / DDD transport isolation).
type EnvSetHandlers struct {
	svc             *envset.Service
	bootWorkspaceID string // boot-time default workspace; set from UKAR_WORKSPACE_ID via wiring
}

// NewEnvSetHandlers constructs EnvSetHandlers with the application service.
func NewEnvSetHandlers(svc *envset.Service) *EnvSetHandlers {
	return &EnvSetHandlers{svc: svc}
}

// WithBootWorkspaceID sets the boot-time default workspace used to validate
// cross-workspace mutation requests. Call from the composition root after
// NewEnvSetHandlers to wire the workspace guard without altering the public
// constructor signature.
func (h *EnvSetHandlers) WithBootWorkspaceID(id string) *EnvSetHandlers {
	h.bootWorkspaceID = id
	return h
}

// effectiveWS returns the workspace bound to this request: X-Ukar-Workspace
// header (injected by the MCP proxy from the session cwd, CD-689) when present,
// else the boot-time default.
func (h *EnvSetHandlers) effectiveWS(r *http.Request) string {
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws
	}
	return h.bootWorkspaceID
}

// checkWorkspaceMismatch returns true (and writes 403) when the request body
// carries a workspace_id that diverges from the session's effective workspace.
// Returns false (safe to proceed) when there is no mismatch or when the
// effective workspace is unknown (i.e. boot default is empty and no header).
func (h *EnvSetHandlers) checkWorkspaceMismatch(w http.ResponseWriter, r *http.Request, reqWorkspaceID string) bool {
	if reqWorkspaceID == "" {
		return false // no body workspace → nothing to check
	}
	effective := h.effectiveWS(r)
	if effective == "" {
		return false // cannot determine session workspace → allow (graceful fallback)
	}
	if reqWorkspaceID != effective {
		httputil.WriteError(w, http.StatusForbidden, "workspace_id does not match the session workspace")
		return true
	}
	return false
}

// Register attaches all envset-* endpoints to mux.
func (h *EnvSetHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/envset-create", h.handleCreate)
	mux.HandleFunc("POST /tools/envset-snapshot", h.handleSnapshot)
	mux.HandleFunc("POST /tools/envset-list", h.handleList)
	mux.HandleFunc("POST /tools/envset-get", h.handleGet)
	mux.HandleFunc("POST /tools/envset-delete", h.handleDelete)
	mux.HandleFunc("POST /tools/envset-status", h.handleStatus)
	mux.HandleFunc("POST /tools/envset-merge", h.handleMerge)
	mux.HandleFunc("POST /tools/envset-baseline", h.handleBaseline)
}

// ── envset-create ─────────────────────────────────────────────────────────────

type esCreateReq struct {
	WorkspaceID string `json:"workspace_id"`
	Name        string `json:"name"`
}

type esCreateResp struct {
	ConfigID       string    `json:"config_id"`
	Name           string    `json:"name"`
	CreatedAt      time.Time `json:"created_at"`
	AlreadyExisted bool      `json:"already_existed"`
}

func (h *EnvSetHandlers) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req esCreateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if h.checkWorkspaceMismatch(w, r, req.WorkspaceID) {
		return
	}
	res, err := h.svc.Create(r.Context(), envset.CreateCommand{
		WorkspaceID: req.WorkspaceID,
		Name:        req.Name,
	})
	if err != nil {
		writeEnvsetError(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, esCreateResp{
		ConfigID:       res.ConfigID,
		Name:           res.Name,
		CreatedAt:      res.CreatedAt,
		AlreadyExisted: res.AlreadyExisted,
	})
}

// ── envset-snapshot ───────────────────────────────────────────────────────────

type esSnapshotReq struct {
	WorkspaceID string            `json:"workspace_id"`
	ConfigID    string            `json:"config_id"`
	Vars        map[string]string `json:"vars"`
}

type esSnapshotResp struct {
	SnapshotHash   string    `json:"snapshot_hash"`
	Seq            int64     `json:"seq"`
	KeyCount       int       `json:"key_count"`
	CreatedAt      time.Time `json:"created_at"`
	AlreadyExisted bool      `json:"already_existed"`
}

func (h *EnvSetHandlers) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, envSetMaxPayloadBytes)
	var req esSnapshotReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if h.checkWorkspaceMismatch(w, r, req.WorkspaceID) {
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
	httputil.WriteJSON(w, http.StatusOK, esSnapshotResp{
		SnapshotHash:   res.SnapshotHash,
		Seq:            res.Seq,
		KeyCount:       res.KeyCount,
		CreatedAt:      res.CreatedAt,
		AlreadyExisted: res.AlreadyExisted,
	})
}

// ── envset-list ───────────────────────────────────────────────────────────────

type esListReq struct {
	WorkspaceID string `json:"workspace_id"`
	ConfigID    string `json:"config_id"`
	Limit       int    `json:"limit,omitempty"`
	Cursor      string `json:"cursor,omitempty"`
}

type esListSnap struct {
	SnapshotHash string    `json:"snapshot_hash"`
	Seq          int64     `json:"seq"`
	KeyCount     int       `json:"key_count"`
	CreatedAt    time.Time `json:"created_at"`
	IsBaseline   bool      `json:"is_baseline"`
}

type esListResp struct {
	Snapshots  []esListSnap `json:"snapshots"`
	NextCursor string       `json:"next_cursor,omitempty"`
}

func (h *EnvSetHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req esListReq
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
	httputil.WriteJSON(w, http.StatusOK, esListResp{
		Snapshots:  listSnapsToHTTP(res.Snapshots),
		NextCursor: res.NextCursor,
	})
}

// ── envset-get ────────────────────────────────────────────────────────────────

type esGetReq struct {
	WorkspaceID  string `json:"workspace_id"`
	ConfigID     string `json:"config_id"`
	SnapshotHash string `json:"snapshot_hash"`
}

type esGetResp struct {
	SnapshotHash string            `json:"snapshot_hash"`
	Seq          int64             `json:"seq"`
	CreatedAt    time.Time         `json:"created_at"`
	Vars         map[string]string `json:"vars"`
	KeyCount     int               `json:"key_count"`
}

func (h *EnvSetHandlers) handleGet(w http.ResponseWriter, r *http.Request) {
	var req esGetReq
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
	httputil.WriteJSON(w, http.StatusOK, esGetResp{
		SnapshotHash: res.SnapshotHash,
		Seq:          res.Seq,
		CreatedAt:    res.CreatedAt,
		Vars:         res.Vars,
		KeyCount:     res.KeyCount,
	})
}

// ── envset-delete ─────────────────────────────────────────────────────────────

type esDeleteReq struct {
	WorkspaceID string `json:"workspace_id"`
	ConfigID    string `json:"config_id"`
	Confirm     bool   `json:"confirm"`
}

type esDeleteResp struct {
	ConfigID           string    `json:"config_id"`
	DeletedAt          time.Time `json:"deleted_at"`
	SnapshotsPreserved string    `json:"snapshots_preserved"`
}

func (h *EnvSetHandlers) handleDelete(w http.ResponseWriter, r *http.Request) {
	var req esDeleteReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if h.checkWorkspaceMismatch(w, r, req.WorkspaceID) {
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
	httputil.WriteJSON(w, http.StatusOK, esDeleteResp{
		ConfigID:           res.ConfigID,
		DeletedAt:          res.DeletedAt,
		SnapshotsPreserved: res.SnapshotsPreserved,
	})
}

// ── envset-status ─────────────────────────────────────────────────────────────

type esStatusReq struct {
	WorkspaceID string `json:"workspace_id"`
	ConfigID    string `json:"config_id"`
	History     bool   `json:"history,omitempty"`
	Limit       int    `json:"limit,omitempty"`
	Cursor      string `json:"cursor,omitempty"`
}

type esDriftEntry struct {
	Key           string `json:"key"`
	BaselineValue string `json:"baseline_value,omitempty"`
	CurrentValue  string `json:"current_value,omitempty"`
	Kind          string `json:"kind"`
}

type esDriftInfo struct {
	Status  string         `json:"status"`
	Added   []esDriftEntry `json:"added,omitempty"`
	Removed []esDriftEntry `json:"removed,omitempty"`
	Changed []esDriftEntry `json:"changed,omitempty"`
}

type esSnapMeta struct {
	SnapshotHash string    `json:"snapshot_hash"`
	Seq          int64     `json:"seq"`
	CreatedAt    time.Time `json:"created_at"`
	KeyCount     int       `json:"key_count"`
	IsBaseline   bool      `json:"is_baseline,omitempty"`
}

type esStatusResp struct {
	ConfigID         string       `json:"config_id"`
	ConfigName       string       `json:"config_name"`
	ConfigStatus     string       `json:"config_status"`
	CurrentSnapshot  *esSnapMeta  `json:"current_snapshot,omitempty"`
	BaselineSnapshot *esSnapMeta  `json:"baseline_snapshot,omitempty"`
	Drift            *esDriftInfo `json:"drift,omitempty"`
}

type esHistoryResp struct {
	ConfigID   string       `json:"config_id"`
	Snapshots  []esSnapMeta `json:"snapshots"`
	NextCursor string       `json:"next_cursor,omitempty"`
}

func (h *EnvSetHandlers) handleStatus(w http.ResponseWriter, r *http.Request) {
	var req esStatusReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	res, err := h.svc.StatusOrHistory(r.Context(), envset.StatusOrHistoryQuery{
		WorkspaceID: req.WorkspaceID,
		ConfigID:    req.ConfigID,
		History:     req.History,
		Limit:       req.Limit,
		Cursor:      req.Cursor,
	})
	if err != nil {
		writeEnvsetError(w, err)
		return
	}
	if res.IsHistory {
		httputil.WriteJSON(w, http.StatusOK, toHistoryHTTP(*res.History))
	} else {
		httputil.WriteJSON(w, http.StatusOK, toStatusHTTP(*res.Status))
	}
}

// ── response mapping helpers ──────────────────────────────────────────────────

func snapMetaToHTTP(s envset.SnapshotMeta) esSnapMeta {
	return esSnapMeta{
		SnapshotHash: s.SnapshotHash,
		Seq:          s.Seq,
		CreatedAt:    s.CreatedAt,
		KeyCount:     s.KeyCount,
		IsBaseline:   s.IsBaseline,
	}
}

func listSnapsToHTTP(snaps []envset.SnapshotMeta) []esListSnap {
	items := make([]esListSnap, 0, len(snaps))
	for _, s := range snaps {
		items = append(items, esListSnap{
			SnapshotHash: s.SnapshotHash,
			Seq:          s.Seq,
			KeyCount:     s.KeyCount,
			CreatedAt:    s.CreatedAt,
			IsBaseline:   s.IsBaseline,
		})
	}
	return items
}

func toHistoryHTTP(res envset.HistoryResult) esHistoryResp {
	items := make([]esSnapMeta, 0, len(res.Snapshots))
	for _, s := range res.Snapshots {
		items = append(items, snapMetaToHTTP(s))
	}
	return esHistoryResp{ConfigID: res.ConfigID, Snapshots: items, NextCursor: res.NextCursor}
}

func toStatusHTTP(res envset.StatusResult) esStatusResp {
	resp := esStatusResp{
		ConfigID:     res.ConfigID,
		ConfigName:   res.ConfigName,
		ConfigStatus: res.ConfigStatus,
	}
	if res.CurrentSnapshot != nil {
		m := snapMetaToHTTP(*res.CurrentSnapshot)
		resp.CurrentSnapshot = &m
	}
	if res.BaselineSnapshot != nil {
		m := snapMetaToHTTP(*res.BaselineSnapshot)
		resp.BaselineSnapshot = &m
	}
	if res.Drift != nil {
		resp.Drift = driftToHTTP(res.Drift)
	}
	return resp
}

// driftToHTTP converts an app-layer DriftInfo to the HTTP response type.
// Values are already masked by the app service (AC#5).
func driftToHTTP(d *envset.DriftInfo) *esDriftInfo {
	if d == nil {
		return nil
	}
	info := &esDriftInfo{Status: d.Status}
	for _, e := range d.Added {
		info.Added = append(info.Added, esDriftEntry{Key: e.Key, CurrentValue: e.CurrentValue, Kind: e.Kind})
	}
	for _, e := range d.Removed {
		info.Removed = append(info.Removed, esDriftEntry{Key: e.Key, BaselineValue: e.BaselineValue, Kind: e.Kind})
	}
	for _, e := range d.Changed {
		info.Changed = append(info.Changed, esDriftEntry{Key: e.Key, BaselineValue: e.BaselineValue, CurrentValue: e.CurrentValue, Kind: e.Kind})
	}
	return info
}

// ── envset-merge ──────────────────────────────────────────────────────────────

type esMergeReq struct {
	WorkspaceID    string            `json:"workspace_id"`
	TargetConfigID string            `json:"target_config_id"`
	SourceConfigID string            `json:"source_config_id,omitempty"`
	SourceHash     string            `json:"source_hash"`
	Strategy       string            `json:"strategy"`
	Resolutions    map[string]string `json:"resolutions,omitempty"`
	ExpectedSeq    int64             `json:"expected_seq"`
	DryRun         bool              `json:"dry_run,omitempty"`
}

type esMergeResp struct {
	NewSnapshotHash string    `json:"new_snapshot_hash"`
	NewSeq          int64     `json:"new_seq,omitempty"`
	StrategyUsed    string    `json:"strategy_used"`
	KeysMerged      int       `json:"keys_merged"`
	KeysConflicted  int       `json:"keys_conflicted"`
	CreatedAt       time.Time `json:"created_at"`
	DryRun          bool      `json:"dry_run"`
}

func (h *EnvSetHandlers) handleMerge(w http.ResponseWriter, r *http.Request) {
	var req esMergeReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if h.checkWorkspaceMismatch(w, r, req.WorkspaceID) {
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
	httputil.WriteJSON(w, http.StatusOK, esMergeResp{
		NewSnapshotHash: res.NewSnapshotHash,
		NewSeq:          res.NewSeq,
		StrategyUsed:    res.StrategyUsed,
		KeysMerged:      res.KeysMerged,
		KeysConflicted:  res.KeysConflicted,
		CreatedAt:       res.CreatedAt,
		DryRun:          res.DryRun,
	})
}

// ── envset-baseline ───────────────────────────────────────────────────────────

type esBaselineReq struct {
	WorkspaceID  string  `json:"workspace_id"`
	ConfigID     string  `json:"config_id"`
	SnapshotHash *string `json:"snapshot_hash"`
	Reason       string  `json:"reason"`
}

type esBaselineResp struct {
	ConfigID        string    `json:"config_id"`
	NewBaselineHash *string   `json:"new_baseline_hash"`
	OldBaselineHash *string   `json:"old_baseline_hash"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (h *EnvSetHandlers) handleBaseline(w http.ResponseWriter, r *http.Request) {
	var req esBaselineReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if h.checkWorkspaceMismatch(w, r, req.WorkspaceID) {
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
	httputil.WriteJSON(w, http.StatusOK, esBaselineResp{
		ConfigID:        res.ConfigID,
		NewBaselineHash: res.NewBaselineHash,
		OldBaselineHash: res.OldBaselineHash,
		UpdatedAt:       res.UpdatedAt,
	})
}
