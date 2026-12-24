package iachttp

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/catalog"
	"github.com/samuraisatoshi/ukar/internal/domain/iac"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// iacConfigManageReq unifies all 4 config actions in a single request type.
// The description, owner, and justification fields are mandatory for the upsert
// action — the server returns 422 when any is absent or "UNSET".
type iacConfigManageReq struct {
	Action string          `json:"action"`
	Name   string          `json:"name"`
	Env    string          `json:"env"`
	Value  string          `json:"value"`
	Secret bool            `json:"secret"`
	From   string          `json:"from"`
	To     string          `json:"to"`
	Envs   []iac.ConfigEnv `json:"envs"`
	// Mandatory governance context (upsert only).
	Description   string `json:"description"`
	Owner         string `json:"owner"`
	Justification string `json:"justification"`
	// Optional catalog fields for dual-write to iac_catalog.
	CatalogService string `json:"catalog_service"`
}

// handleConfigManage is the deep-module replacement for the 4 shallow config
// tools (config-upsert, config-promote, config-parity, config-preflight).
// Actions: upsert | promote | parity | preflight
func (h *IaCHandlers) handleConfigManage(w http.ResponseWriter, r *http.Request) {
	var req iacConfigManageReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Action == "" {
		httputil.WriteError(w, http.StatusBadRequest, "action is required (upsert|promote|parity|preflight)")
		return
	}
	svc := h.configSvc(r)

	switch req.Action {
	case "upsert":
		if req.Name == "" || req.Env == "" {
			httputil.WriteError(w, http.StatusBadRequest, "name and env are required for upsert")
			return
		}
		if err := svc.Upsert(r.Context(), req.Name, iac.ConfigEnv(req.Env), req.Value, req.Secret,
			req.Description, req.Owner, req.Justification); err != nil {
			httputil.WriteError(w, iacErr(err), err.Error())
			return
		}
		// Dual-write to catalog when a CatalogFactory is wired AND a catalog_service
		// is given. The catalog entry requires a service, so without catalog_service
		// the dual-write is skipped (best-effort) rather than failing the config
		// upsert — the config registry write above is the source of truth (CD-1238).
		if catSvc := h.catalogSvc(r); catSvc != nil && req.CatalogService != "" {
			entryType := catalog.EntryTypeEnvVar
			if req.Secret {
				entryType = catalog.EntryTypeSecret
			}
			ce := catalog.CatalogEntry{
				Type:          entryType,
				Name:          req.Name,
				Env:           catalog.CatalogEnv(req.Env),
				Service:       req.CatalogService,
				Description:   req.Description,
				Owner:         req.Owner,
				Justification: req.Justification,
				Sensitive:     req.Secret,
				Lifecycle:     catalog.LifecycleActive,
			}
			if err := catSvc.Register(r.Context(), ce); err != nil {
				httputil.WriteError(w, catalogErr(err), "catalog dual-write: "+err.Error())
				return
			}
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true})

	case "promote":
		if req.Name == "" || req.From == "" || req.To == "" {
			httputil.WriteError(w, http.StatusBadRequest, "name, from and to are required for promote")
			return
		}
		if err := svc.Promote(r.Context(), req.Name, iac.ConfigEnv(req.From), iac.ConfigEnv(req.To)); err != nil {
			httputil.WriteError(w, iacErr(err), err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true})

	case "parity":
		results, err := svc.ParityCheck(r.Context(), req.Envs)
		if err != nil {
			httputil.WriteError(w, iacErr(err), err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, results)

	case "preflight":
		if req.Env == "" {
			httputil.WriteError(w, http.StatusBadRequest, "env is required for preflight")
			return
		}
		problems, err := svc.Preflight(r.Context(), iac.ConfigEnv(req.Env))
		if err != nil {
			httputil.WriteError(w, iacErr(err), err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string][]string{"problems": problems})

	default:
		httputil.WriteError(w, http.StatusBadRequest,
			"unknown action: "+req.Action+"; supported: upsert|promote|parity|preflight")
	}
}
