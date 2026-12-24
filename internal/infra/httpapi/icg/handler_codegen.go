package icghttp

import (
	"context"
	"errors"
	"net/http"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ICGCodegenSvc is the codegen sub-interface consumed by ICGCodegenHandlers.
type ICGCodegenSvc interface {
	CompileCodegen(ctx context.Context, workspaceID, sessionID, env string, types []string, outputDir string) (icgapp.CompileResult, error)
	PreviewCodegen(ctx context.Context, workspaceID, env string, types []string) (map[string]string, error)
}

// ICGCodegenHandlers wires the W4-2 codegen tools into the HTTP mux.
type ICGCodegenHandlers struct {
	svc    ICGCodegenSvc
	bootWS string
}

// NewICGCodegenHandlers constructs the codegen handler set.
func NewICGCodegenHandlers(svc ICGCodegenSvc, bootWS string) *ICGCodegenHandlers {
	return &ICGCodegenHandlers{svc: svc, bootWS: bootWS}
}

// Register mounts the two codegen tool routes.
func (h *ICGCodegenHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/icg.codegen-compile", h.handleCompile)
	mux.HandleFunc("POST /tools/icg.codegen-preview", h.handlePreview)
}

// ─── icg.codegen-compile ─────────────────────────────────────────────────────

type codegenCompileReq struct {
	Env         string   `json:"env"`
	Types       []string `json:"types"`
	OutputDir   string   `json:"output_dir"`
	WorkspaceID string   `json:"workspace_id"`
}

func (h *ICGCodegenHandlers) handleCompile(w http.ResponseWriter, r *http.Request) {
	var req codegenCompileReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env is required")
		return
	}
	sessionID := r.Header.Get("X-Ukar-Session-ID")
	result, err := h.svc.CompileCodegen(r.Context(), resolveWorkspace(r, req.WorkspaceID, h.bootWS), sessionID, req.Env, req.Types, req.OutputDir)
	if err != nil {
		var gateErr *icgapp.ErrCodegenGateClosed
		if errors.As(err, &gateErr) {
			httputil.WriteJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"error":          gateErr.Error(),
				"violations":     gateErr.Violations,
				"missing_checks": gateErr.MissingChecks,
			})
			return
		}
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, result)
}

// ─── icg.codegen-preview ─────────────────────────────────────────────────────

type codegenPreviewReq struct {
	Env         string   `json:"env"`
	Types       []string `json:"types"`
	WorkspaceID string   `json:"workspace_id"`
}

func (h *ICGCodegenHandlers) handlePreview(w http.ResponseWriter, r *http.Request) {
	var req codegenPreviewReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env is required")
		return
	}
	files, err := h.svc.PreviewCodegen(r.Context(), resolveWorkspace(r, req.WorkspaceID, h.bootWS), req.Env, req.Types)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"files": files})
}
