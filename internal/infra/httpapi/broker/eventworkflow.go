package brokerhttp

import (
	"context"
	"log/slog"
	"net/http"

	ewapp "github.com/samuraisatoshi/ukar/internal/app/eventworkflow"
	"github.com/samuraisatoshi/ukar/internal/domain/eventworkflow"
	httputil "github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// EventWorkflowShowSvc is the show use-case surface.
type EventWorkflowShowSvc interface {
	Show(ctx context.Context, workspaceDir string) (*eventworkflow.EventWorkflow, error)
}

// EventWorkflowValidateSvc is the validate use-case surface.
type EventWorkflowValidateSvc interface {
	Validate(ctx context.Context, workspaceDir string) (eventworkflow.ValidationResult, error)
}

// EventWorkflowTopicAddSvc is the topic-add use-case surface.
type EventWorkflowTopicAddSvc interface {
	Generate(ctx context.Context, req ewapp.TopicAddRequest) (string, error)
}

// EventWorkflowSubAddSvc is the subscription-add use-case surface.
type EventWorkflowSubAddSvc interface {
	Generate(ctx context.Context, req ewapp.SubscriptionAddRequest) (string, error)
}

// EventWorkflowSessionSpecSvc is the session-spec use-case surface.
type EventWorkflowSessionSpecSvc interface {
	Generate(ctx context.Context, workspaceDir, sessionType string) (string, error)
}

// EventWorkflowDiffSvc is the diff use-case surface.
type EventWorkflowDiffSvc interface {
	Diff(ctx context.Context, workspaceDir string) (eventworkflow.DiffResult, error)
}

// EventWorkflowDeps bundles dependencies for EventWorkflowHandlers.
type EventWorkflowDeps struct {
	Show        EventWorkflowShowSvc
	Validate    EventWorkflowValidateSvc
	TopicAdd    EventWorkflowTopicAddSvc
	SubAdd      EventWorkflowSubAddSvc
	SessionSpec EventWorkflowSessionSpecSvc
	Diff        EventWorkflowDiffSvc
	WorkRoot    string
	Log         *slog.Logger
}

// EventWorkflowHandlers dispatches POST /tools/event-workflow.* requests.
type EventWorkflowHandlers struct{ d EventWorkflowDeps }

// NewEventWorkflowHandlers constructs EventWorkflowHandlers from its dependencies.
func NewEventWorkflowHandlers(d EventWorkflowDeps) *EventWorkflowHandlers {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &EventWorkflowHandlers{d: d}
}

// Register attaches every event-workflow tool endpoint to mux.
func (h *EventWorkflowHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/event-workflow.show", h.handleShow)
	mux.HandleFunc("POST /tools/event-workflow.validate", h.handleValidate)
	mux.HandleFunc("POST /tools/event-workflow.topic-add", h.handleTopicAdd)
	mux.HandleFunc("POST /tools/event-workflow.subscription-add", h.handleSubscriptionAdd)
	mux.HandleFunc("POST /tools/event-workflow.session-spec", h.handleSessionSpec)
	mux.HandleFunc("POST /tools/event-workflow.diff", h.handleDiff)
}

// ── Request types ─────────────────────────────────────────────────────────────

type ewShowReq struct {
	WorkspaceID string `json:"workspaceId"`
}

type ewValidateReq struct {
	WorkspaceID string `json:"workspaceId"`
}

type ewTopicAddReq struct {
	WorkspaceID string `json:"workspaceId"`
	Key         string `json:"topic"`
	Name        string `json:"name"`
	Publisher   string `json:"publisher"`
	Subscriber  string `json:"subscriber"`
	Dlq         string `json:"dlq"`
}

type ewSubAddReq struct {
	WorkspaceID         string `json:"workspaceId"`
	Key                 string `json:"key"`
	Topic               string `json:"topic"`
	SubType             string `json:"type"`
	Endpoint            string `json:"endpoint"`
	AckDeadlineSeconds  int    `json:"ackDeadlineSeconds"`
	OidcServiceAccount  string `json:"oidcServiceAccount"`
	DlqTopic            string `json:"dlqTopic"`
	MaxDeliveryAttempts int    `json:"maxDeliveryAttempts"`
}

type ewSessionSpecReq struct {
	WorkspaceID string `json:"workspaceId"`
	SessionType string `json:"sessionType"`
}

type ewDiffReq struct {
	WorkspaceID string `json:"workspaceId"`
}

// ── Handlers ──────────────────────────────────────────────────────────────────

func (h *EventWorkflowHandlers) handleShow(w http.ResponseWriter, r *http.Request) {
	var req ewShowReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	wf, err := h.d.Show.Show(r.Context(), h.resolveWorkspace(req.WorkspaceID))
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, wf)
}

func (h *EventWorkflowHandlers) handleValidate(w http.ResponseWriter, r *http.Request) {
	var req ewValidateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	result, err := h.d.Validate.Validate(r.Context(), h.resolveWorkspace(req.WorkspaceID))
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *EventWorkflowHandlers) handleTopicAdd(w http.ResponseWriter, r *http.Request) {
	var req ewTopicAddReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	snippet, err := h.d.TopicAdd.Generate(r.Context(), ewapp.TopicAddRequest{
		WorkspaceDir: h.resolveWorkspace(req.WorkspaceID),
		Key:          req.Key,
		Name:         req.Name,
		Publisher:    req.Publisher,
		Subscriber:   req.Subscriber,
		Dlq:          req.Dlq,
	})
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"snippet": snippet})
}

func (h *EventWorkflowHandlers) handleSubscriptionAdd(w http.ResponseWriter, r *http.Request) {
	var req ewSubAddReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	snippet, err := h.d.SubAdd.Generate(r.Context(), ewapp.SubscriptionAddRequest{
		WorkspaceDir:        h.resolveWorkspace(req.WorkspaceID),
		Key:                 req.Key,
		Topic:               req.Topic,
		SubType:             req.SubType,
		Endpoint:            req.Endpoint,
		AckDeadlineSeconds:  req.AckDeadlineSeconds,
		OidcServiceAccount:  req.OidcServiceAccount,
		DlqTopic:            req.DlqTopic,
		MaxDeliveryAttempts: req.MaxDeliveryAttempts,
	})
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"snippet": snippet})
}

func (h *EventWorkflowHandlers) handleSessionSpec(w http.ResponseWriter, r *http.Request) {
	var req ewSessionSpecReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	spec, err := h.d.SessionSpec.Generate(r.Context(), h.resolveWorkspace(req.WorkspaceID), req.SessionType)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"spec": spec})
}

func (h *EventWorkflowHandlers) handleDiff(w http.ResponseWriter, r *http.Request) {
	var req ewDiffReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	result, err := h.d.Diff.Diff(r.Context(), h.resolveWorkspace(req.WorkspaceID))
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *EventWorkflowHandlers) resolveWorkspace(id string) string {
	if id == "" || h.d.WorkRoot == "" {
		return h.d.WorkRoot
	}
	return h.d.WorkRoot + "/" + id
}
