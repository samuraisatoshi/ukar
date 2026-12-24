package syshttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"errors"
	"net/http"

	appcfg "github.com/samuraisatoshi/ukar/internal/app/ukarconfig"
	domain "github.com/samuraisatoshi/ukar/internal/domain/ukarconfig"
)

// UkarConfigHandlers exposes UKAR self-configuration via MCP tools.
type UkarConfigHandlers struct {
	svc *appcfg.ConfigService
}

func NewUkarConfigHandlers(svc *appcfg.ConfigService) *UkarConfigHandlers {
	return &UkarConfigHandlers{svc: svc}
}

func (h *UkarConfigHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/config.get", h.handleGet)
	mux.HandleFunc("POST /tools/config.set", h.handleSet)
	mux.HandleFunc("POST /tools/config.list", h.handleList)
	mux.HandleFunc("POST /tools/config.reset", h.handleReset)
}

type cfgKeyReq struct {
	Key string `json:"key"`
}

func (h *UkarConfigHandlers) handleGet(w http.ResponseWriter, r *http.Request) {
	var req cfgKeyReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Key == "" {
		httputil.WriteError(w, http.StatusBadRequest, "key is required")
		return
	}
	val, err := h.svc.Get(req.Key)
	if err != nil {
		httputil.WriteError(w, cfgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"key": req.Key, "value": val})
}

type cfgSetReq struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

func (h *UkarConfigHandlers) handleSet(w http.ResponseWriter, r *http.Request) {
	var req cfgSetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Key == "" {
		httputil.WriteError(w, http.StatusBadRequest, "key is required")
		return
	}
	if err := h.svc.Set(req.Key, req.Value); err != nil {
		httputil.WriteError(w, cfgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func (h *UkarConfigHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"config": h.svc.List()})
}

func (h *UkarConfigHandlers) handleReset(w http.ResponseWriter, r *http.Request) {
	var req cfgKeyReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Key == "" {
		httputil.WriteError(w, http.StatusBadRequest, "key is required")
		return
	}
	if err := h.svc.Reset(req.Key); err != nil {
		httputil.WriteError(w, cfgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

func cfgErr(err error) int {
	if errors.Is(err, domain.ErrUnknownKey) {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}
