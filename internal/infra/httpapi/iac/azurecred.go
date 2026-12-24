package iachttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"

	appcred "github.com/samuraisatoshi/ukar/internal/app/azurecred"
	domain "github.com/samuraisatoshi/ukar/internal/domain/azurecred"
)

// AzureCredHandlers exposes credential management tools via MCP HTTP.
type AzureCredHandlers struct {
	svc *appcred.CredentialService
}

// NewAzureCredHandlers constructs AzureCredHandlers.
func NewAzureCredHandlers(svc *appcred.CredentialService) *AzureCredHandlers {
	return &AzureCredHandlers{svc: svc}
}

// Register attaches credential endpoints to mux.
func (h *AzureCredHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/credential.status", h.handleStatus)
	mux.HandleFunc("POST /tools/credential.rotate", h.handleRotate)
	mux.HandleFunc("POST /tools/credential.test", h.handleTest)
	mux.HandleFunc("POST /tools/credential.store", h.handleStore)
}

type credTypeReq struct {
	Type string `json:"type"`
}

func (h *AzureCredHandlers) handleStatus(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4*1024)
	var req credTypeReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ct, ok := parseCredType(w, req.Type)
	if !ok {
		return
	}
	result, err := h.svc.Status(r.Context(), ct)
	if err != nil {
		httputil.WriteError(w, credErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *AzureCredHandlers) handleRotate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4*1024)
	var req credTypeReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ct, ok := parseCredType(w, req.Type)
	if !ok {
		return
	}
	result, err := h.svc.Rotate(r.Context(), ct)
	if err != nil {
		httputil.WriteError(w, credErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *AzureCredHandlers) handleTest(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4*1024)
	var req credTypeReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ct, ok := parseCredType(w, req.Type)
	if !ok {
		return
	}
	result, err := h.svc.Test(r.Context(), ct)
	if err != nil {
		httputil.WriteError(w, credErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *AzureCredHandlers) handleStore(w http.ResponseWriter, r *http.Request) {
	// Limit body to 8 KiB — tokens are never larger than this.
	r.Body = http.MaxBytesReader(w, r.Body, 8*1024)
	var req struct {
		Account string `json:"account"` // e.g. "pat/example-org"
		Value   string `json:"value"`   // raw credential — zeroed after write
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Account == "" {
		httputil.WriteError(w, http.StatusBadRequest, "account is required")
		return
	}
	if req.Value == "" {
		httputil.WriteError(w, http.StatusBadRequest, "value is required")
		return
	}
	masked, err := h.svc.Store(req.Account, req.Value)
	// Zero the value from this stack frame as soon as possible.
	for i := range req.Value {
		req.Value = req.Value[:i] + "\x00" + req.Value[i+1:]
	}
	req.Value = ""
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"account": req.Account, "masked_value": masked})
}

// ── helpers ───────────────────────────────────────────────────────────────────

func parseCredType(w http.ResponseWriter, raw string) (domain.CredentialType, bool) {
	if raw == "" {
		httputil.WriteError(w, http.StatusBadRequest, "type is required (pat | ssh | msal)")
		return "", false
	}
	ct := domain.CredentialType(raw)
	if _, ok := domain.ValidTypes[ct]; !ok {
		httputil.WriteError(w, http.StatusBadRequest, "unknown type: "+raw+"; valid values: pat, ssh, msal")
		return "", false
	}
	return ct, true
}

func credErr(err error) int {
	switch err {
	case domain.ErrUnknownType, domain.ErrInvalidFormat:
		return http.StatusBadRequest
	case domain.ErrNotConfigured:
		return http.StatusPreconditionRequired
	case domain.ErrConnectivity:
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}
