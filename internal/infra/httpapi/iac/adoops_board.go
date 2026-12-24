package iachttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"errors"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/adoops"
	"github.com/samuraisatoshi/ukar/internal/domain/adopr"
)

// ADOBoardHandlers serves the 3 azure-board-* MCP tool endpoints.
type ADOBoardHandlers struct{ client adoops.ADOOpsClient }

// NewADOBoardHandlers constructs handlers backed by client.
func NewADOBoardHandlers(client adoops.ADOOpsClient) *ADOBoardHandlers {
	return &ADOBoardHandlers{client: client}
}

// Register attaches board endpoints to mux.
func (h *ADOBoardHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/azure-board-setup", h.handleSetup)
	mux.HandleFunc("POST /tools/azure-board-column-list", h.handleColumnList)
	mux.HandleFunc("POST /tools/azure-board-field-map", h.handleFieldMap)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type boardSetupReq struct {
	ProjectID string `json:"project_id"`
	TeamID    string `json:"team_id"`
	BoardID   string `json:"board_id"`
	Columns   []struct {
		Name          string            `json:"name"`
		ColumnType    string            `json:"column_type"`
		IsSplit       bool              `json:"is_split"`
		ItemLimit     int               `json:"item_limit"`
		StateMappings map[string]string `json:"state_mappings"`
	} `json:"columns"`
}

type boardQueryReq struct {
	ProjectID string `json:"project_id"`
	TeamID    string `json:"team_id"`
	BoardID   string `json:"board_id"`
}

// ── Handlers ─────────────────────────────────────────────────────────────────

func (h *ADOBoardHandlers) handleSetup(w http.ResponseWriter, r *http.Request) {
	var req boardSetupReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ProjectID == "" || req.TeamID == "" || req.BoardID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "project_id, team_id and board_id are required")
		return
	}
	cols := make([]adoops.BoardColumn, len(req.Columns))
	for i, c := range req.Columns {
		cols[i] = adoops.BoardColumn{
			Name:          c.Name,
			ColumnType:    c.ColumnType,
			IsSplit:       c.IsSplit,
			ItemLimit:     c.ItemLimit,
			StateMappings: c.StateMappings,
		}
	}
	result, err := h.client.SetBoardColumns(r.Context(), req.ProjectID, req.TeamID, req.BoardID, cols)
	if err != nil {
		httputil.WriteError(w, adoOpsErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true, "count": len(result)})
}

func (h *ADOBoardHandlers) handleColumnList(w http.ResponseWriter, r *http.Request) {
	var req boardQueryReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ProjectID == "" || req.TeamID == "" || req.BoardID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "project_id, team_id and board_id are required")
		return
	}
	cols, err := h.client.ListBoardColumns(r.Context(), req.ProjectID, req.TeamID, req.BoardID)
	if err != nil {
		httputil.WriteError(w, adoOpsErr(err), err.Error())
		return
	}
	stubs := make([]map[string]string, 0, len(cols))
	for _, c := range cols {
		stubs = append(stubs, map[string]string{"id": c.ID, "name": c.Name})
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"count": len(stubs), "items": stubs})
}

// adoOpsErr maps adopr sentinel errors to HTTP status codes for all adoops handlers.

func adoOpsErr(err error) int {
	switch {
	case errors.Is(err, adopr.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, adopr.ErrUnauthorized):
		return http.StatusUnauthorized
	case errors.Is(err, adopr.ErrADORequest):
		return http.StatusBadGateway
	default:
		return http.StatusInternalServerError
	}
}

func (h *ADOBoardHandlers) handleFieldMap(w http.ResponseWriter, r *http.Request) {
	var req boardQueryReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ProjectID == "" || req.TeamID == "" || req.BoardID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "project_id, team_id and board_id are required")
		return
	}
	fms, err := h.client.GetBoardFieldMappings(r.Context(), req.ProjectID, req.TeamID, req.BoardID)
	if err != nil {
		httputil.WriteError(w, adoOpsErr(err), err.Error())
		return
	}
	stubs := make([]map[string]string, 0, len(fms))
	for _, fm := range fms {
		stubs = append(stubs, map[string]string{"field": fm.Field})
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"count": len(stubs), "items": stubs})
}

