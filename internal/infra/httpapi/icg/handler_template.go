package icghttp

import (
	"context"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ICGTemplateSvc is the template sub-interface consumed by ICGTemplateHandlers.
type ICGTemplateSvc interface {
	RegisterTemplate(ctx context.Context, entityType, body, description string) (icg.Template, error)
	RenderTemplate(ctx context.Context, workspaceID, entityType, env string) (string, error)
	ListTemplates(ctx context.Context) ([]icg.Template, error)
}

// ICGTemplateHandlers wires the W4-1 template engine tools into the HTTP mux.
type ICGTemplateHandlers struct {
	svc    ICGTemplateSvc
	bootWS string
}

// NewICGTemplateHandlers constructs the template handler set.
func NewICGTemplateHandlers(svc ICGTemplateSvc, bootWS string) *ICGTemplateHandlers {
	return &ICGTemplateHandlers{svc: svc, bootWS: bootWS}
}

// Register mounts the three template tool routes.
func (h *ICGTemplateHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/icg.template-register", h.handleTemplateRegister)
	mux.HandleFunc("POST /tools/icg.template-render", h.handleTemplateRender)
	mux.HandleFunc("POST /tools/icg.template-list", h.handleTemplateList)
}

type templateRegisterReq struct {
	EntityType   string `json:"entity_type"`
	TemplateBody string `json:"template_body"`
	Description  string `json:"description"`
}

func (h *ICGTemplateHandlers) handleTemplateRegister(w http.ResponseWriter, r *http.Request) {
	var req templateRegisterReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	tmpl, err := h.svc.RegisterTemplate(r.Context(), req.EntityType, req.TemplateBody, req.Description)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, tmpl)
}

type templateRenderReq struct {
	EntityType  string `json:"entity_type"`
	Env         string `json:"env"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *ICGTemplateHandlers) handleTemplateRender(w http.ResponseWriter, r *http.Request) {
	var req templateRenderReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	output, err := h.svc.RenderTemplate(r.Context(), resolveWorkspace(r, req.WorkspaceID, h.bootWS), req.EntityType, req.Env)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"output": output})
}

func (h *ICGTemplateHandlers) handleTemplateList(w http.ResponseWriter, r *http.Request) {
	templates, err := h.svc.ListTemplates(r.Context())
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	if templates == nil {
		templates = []icg.Template{}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"templates": templates, "count": len(templates)})
}
