package httpapi

import (
	"context"
	"net/http"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/terraform"
)

// IaCDomainChecker gates terraform resource mutations on IaC domain registration.
type IaCDomainChecker interface {
	DomainExists(ctx context.Context, name string) (bool, error)
}

// TerraformHCLDeps bundles the terraform domain service.
type TerraformHCLDeps struct {
	Svc      *domain.TerraformService
	IaCDomain IaCDomainChecker // optional; nil disables the registry-first gate
}

// TerraformHCLHandlers dispatches POST /tools/terraform.* requests.
// Routes HCL file operations; no subprocess execution.
type TerraformHCLHandlers struct{ d TerraformHCLDeps }

// NewTerraformHCLHandlers constructs TerraformHCLHandlers.
func NewTerraformHCLHandlers(d TerraformHCLDeps) *TerraformHCLHandlers {
	return &TerraformHCLHandlers{d: d}
}

// Register attaches all terraform HCL endpoints to mux.
func (h *TerraformHCLHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/terraform.list", h.handleList)
	mux.HandleFunc("POST /tools/terraform.get", h.handleGet)
	mux.HandleFunc("POST /tools/terraform.set", h.handleSet)
	mux.HandleFunc("POST /tools/terraform.add-resource", h.handleAddResource)
	mux.HandleFunc("POST /tools/terraform.validate", h.handleValidate)
	mux.HandleFunc("POST /tools/terraform.vars-get", h.handleVarsGet)
	mux.HandleFunc("POST /tools/terraform.vars-set", h.handleVarsSet)
}

// ── Request DTOs ───────────────────────────────────────────────────────────────

type tfListReq struct {
	File string `json:"file"`
}

type tfGetReq struct {
	File     string `json:"file"`
	BlockRef string `json:"block_ref"`
}

type tfSetReq struct {
	File     string `json:"file"`
	BlockRef string `json:"block_ref"`
	NewValue string `json:"new_value"`
	DryRun   bool   `json:"dry_run"`
}

type tfAddResourceReq struct {
	File       string            `json:"file"`
	BlockType  string            `json:"block_type"`
	Labels     []string          `json:"labels"`
	Attributes map[string]string `json:"attributes"`
	DryRun     bool              `json:"dry_run"`
}

type tfValidateReq struct {
	File string `json:"file"`
}

type tfVarsGetReq struct {
	File string `json:"file"`
	Key  string `json:"key"`
}

type tfVarsSetReq struct {
	File  string `json:"file"`
	Key   string `json:"key"`
	Value string `json:"value"`
}

// ── Handlers ───────────────────────────────────────────────────────────────────

func (h *TerraformHCLHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req tfListReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.File == "" {
		writeError(w, http.StatusBadRequest, "file is required")
		return
	}
	if strings.Contains(req.File, "..") {
		writeError(w, http.StatusBadRequest, "path traversal not allowed")
		return
	}
	result, err := h.d.Svc.List(r.Context(), domain.ListCmd{Path: req.File})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *TerraformHCLHandlers) handleGet(w http.ResponseWriter, r *http.Request) {
	var req tfGetReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.File == "" || req.BlockRef == "" {
		writeError(w, http.StatusBadRequest, "file and block_ref are required")
		return
	}
	if strings.Contains(req.File, "..") {
		writeError(w, http.StatusBadRequest, "path traversal not allowed")
		return
	}
	result, err := h.d.Svc.Get(r.Context(), domain.GetCmd{Path: req.File, BlockRef: req.BlockRef})
	if err != nil {
		status := domainErrStatus(err)
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *TerraformHCLHandlers) handleSet(w http.ResponseWriter, r *http.Request) {
	var req tfSetReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.File == "" || req.BlockRef == "" || req.NewValue == "" {
		writeError(w, http.StatusBadRequest, "file, block_ref, and new_value are required")
		return
	}
	if strings.Contains(req.File, "..") {
		writeError(w, http.StatusBadRequest, "path traversal not allowed")
		return
	}
	// Gate: resource blocks require IaC domain registration.
	if h.d.IaCDomain != nil && strings.HasPrefix(req.BlockRef, "resource.") {
		parts := strings.SplitN(req.BlockRef, ".", 4)
		if len(parts) >= 3 {
			domainName := parts[1] + "." + parts[2]
			ok, err := h.d.IaCDomain.DomainExists(r.Context(), domainName)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "registry check failed: "+err.Error())
				return
			}
			if !ok {
				writeError(w, http.StatusUnprocessableEntity,
					"recurso '"+domainName+"' não tem registro de governança — execute iac_domain-init primeiro")
				return
			}
		}
	}
	if req.DryRun {
		writeJSON(w, http.StatusOK, map[string]any{"dry_run": true, "ok": true})
		return
	}
	if err := h.d.Svc.Set(r.Context(), domain.SetCmd{
		Path:     req.File,
		BlockRef: req.BlockRef,
		NewValue: req.NewValue,
	}); err != nil {
		status := domainErrStatus(err)
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (h *TerraformHCLHandlers) handleAddResource(w http.ResponseWriter, r *http.Request) {
	var req tfAddResourceReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.File == "" || req.BlockType == "" {
		writeError(w, http.StatusBadRequest, "file and block_type are required")
		return
	}
	if strings.Contains(req.File, "..") {
		writeError(w, http.StatusBadRequest, "path traversal not allowed")
		return
	}
	// Gate: resource blocks require IaC domain registration.
	if h.d.IaCDomain != nil && req.BlockType == "resource" && len(req.Labels) >= 2 {
		domainName := req.Labels[0] + "." + req.Labels[1]
		ok, err := h.d.IaCDomain.DomainExists(r.Context(), domainName)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "registry check failed: "+err.Error())
			return
		}
		if !ok {
			writeError(w, http.StatusUnprocessableEntity,
				"recurso '"+domainName+"' não tem registro de governança — execute iac_domain-init primeiro")
			return
		}
	}
	if req.DryRun {
		writeJSON(w, http.StatusOK, map[string]any{"dry_run": true, "ok": true})
		return
	}
	if err := h.d.Svc.AddResource(r.Context(), domain.AddResourceCmd{
		Path:       req.File,
		BlockType:  req.BlockType,
		Labels:     req.Labels,
		Attributes: req.Attributes,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "added"})
}

func (h *TerraformHCLHandlers) handleValidate(w http.ResponseWriter, r *http.Request) {
	var req tfValidateReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.File == "" {
		writeError(w, http.StatusBadRequest, "file is required")
		return
	}
	if strings.Contains(req.File, "..") {
		writeError(w, http.StatusBadRequest, "path traversal not allowed")
		return
	}
	result, err := h.d.Svc.Validate(r.Context(), domain.ValidateCmd{Path: req.File})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *TerraformHCLHandlers) handleVarsGet(w http.ResponseWriter, r *http.Request) {
	var req tfVarsGetReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.File == "" {
		writeError(w, http.StatusBadRequest, "file is required")
		return
	}
	if strings.Contains(req.File, "..") {
		writeError(w, http.StatusBadRequest, "path traversal not allowed")
		return
	}
	result, err := h.d.Svc.VarsGet(r.Context(), domain.VarsGetCmd{Path: req.File, Key: req.Key})
	if err != nil {
		status := domainErrStatus(err)
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *TerraformHCLHandlers) handleVarsSet(w http.ResponseWriter, r *http.Request) {
	var req tfVarsSetReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.File == "" || req.Key == "" || req.Value == "" {
		writeError(w, http.StatusBadRequest, "file, key, and value are required")
		return
	}
	if strings.Contains(req.File, "..") {
		writeError(w, http.StatusBadRequest, "path traversal not allowed")
		return
	}
	if err := h.d.Svc.VarsSet(r.Context(), domain.VarsSetCmd{
		Path:  req.File,
		Key:   req.Key,
		Value: req.Value,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "set"})
}

// ── Error mapping ──────────────────────────────────────────────────────────────

func domainErrStatus(err error) int {
	switch err {
	case domain.ErrBlockNotFound, domain.ErrAttrNotFound, domain.ErrVarNotFound:
		return http.StatusNotFound
	case domain.ErrPathTraversal, domain.ErrInvalidFileType:
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}
