package icghttp

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

type gateListReq struct {
	WorkspaceID string `json:"workspace_id"`
}

func (h *ICGHandlers) handleGateList(w http.ResponseWriter, r *http.Request) {
	var req gateListReq
	// Every field is optional, so a genuinely empty body (no "{}") is a
	// valid "use the header/boot default" call, not a client error — unlike
	// routes with required fields, which do want DecodeJSON's 400 on bad JSON.
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	gates, err := h.svc.ListGates(r.Context(), h.resolveWS(r, req.WorkspaceID))
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	if gates == nil {
		gates = []icg.Gate{}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"gates": gates, "count": len(gates)})
}
