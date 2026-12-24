package agentshttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

const a2aBodyLimit = 64 * 1024 // 64 KiB

// AgentA2AHandlers dispatches the A2A task lifecycle endpoints.
type AgentA2AHandlers struct {
	tasks     *appregistry.TaskService
	scheduler *appregistry.AgentSchedulerService
	delivery  appregistry.AgentDeliveryPort
}

// NewAgentA2AHandlers constructs AgentA2AHandlers with required dependencies.
func NewAgentA2AHandlers(
	tasks *appregistry.TaskService,
	scheduler *appregistry.AgentSchedulerService,
	delivery appregistry.AgentDeliveryPort,
) *AgentA2AHandlers {
	return &AgentA2AHandlers{tasks: tasks, scheduler: scheduler, delivery: delivery}
}

// Register attaches all A2A task endpoints to mux.
func (h *AgentA2AHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/a2a.task.send", h.handleSubmit)
	mux.HandleFunc("POST /tools/a2a.task.message", h.handleMessage)
	mux.HandleFunc("POST /tools/a2a.task.get", h.handleGet)
	mux.HandleFunc("POST /tools/a2a.task.cancel", h.handleCancel)
	mux.HandleFunc("GET /a2a/tasks/{taskID}/stream", h.handleStream)
}

// -- request / response types -------------------------------------------------

type a2aSubmitReq struct {
	AgentID string `json:"agent_id"`
	Prompt  string `json:"prompt"`
}

type a2aSubmitResp struct {
	TaskID    domain.TaskID     `json:"task_id"`
	Status    domain.TaskStatus `json:"status"`
	CreatedAt time.Time         `json:"created_at"`
}

type a2aMessageReq struct {
	TaskID  string `json:"task_id"`
	Role    string `json:"role"`
	Content string `json:"content"`
}

type a2aGetReq struct {
	TaskID string `json:"task_id"`
}

type a2aCancelReq struct {
	TaskID string `json:"task_id"`
}

// -- handlers -----------------------------------------------------------------

func (h *AgentA2AHandlers) handleSubmit(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, a2aBodyLimit)
	var req a2aSubmitReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.AgentID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "agent_id is required")
		return
	}
	if req.Prompt == "" {
		httputil.WriteError(w, http.StatusBadRequest, "prompt is required")
		return
	}

	task, err := h.tasks.Submit(r.Context(), domain.AgentProfileID(req.AgentID), req.Prompt)
	if err != nil {
		httputil.WriteError(w, a2aTaskErr(err), err.Error())
		return
	}

	// Best-effort: spawn an instance and deliver the initial payload.
	// Failures are logged but do not affect the 201 response — the task is
	// persisted and the agent can be retried independently.
	inst, spawnErr := h.scheduler.SpawnForCapability(r.Context(), req.AgentID)
	if spawnErr != nil {
		slog.Error("a2a submit: spawn agent failed", "agent_id", req.AgentID, "task_id", task.ID, "err", spawnErr)
	} else {
		if deliverErr := h.delivery.Deliver(r.Context(), inst.ID, marshalTaskPayload(task), nil); deliverErr != nil {
			slog.Error("a2a submit: deliver task failed", "agent_id", req.AgentID, "instance_id", inst.ID, "task_id", task.ID, "err", deliverErr)
		}
	}

	httputil.WriteJSON(w, http.StatusCreated, a2aSubmitResp{
		TaskID:    task.ID,
		Status:    task.Status,
		CreatedAt: task.CreatedAt,
	})
}

func (h *AgentA2AHandlers) handleMessage(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, a2aBodyLimit)
	var req a2aMessageReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.TaskID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "task_id is required")
		return
	}
	if req.Role == "" {
		httputil.WriteError(w, http.StatusBadRequest, "role is required")
		return
	}
	if req.Content == "" {
		httputil.WriteError(w, http.StatusBadRequest, "content is required")
		return
	}

	task, err := h.tasks.AppendMessage(r.Context(), domain.TaskID(req.TaskID), req.Role, req.Content)
	if err != nil {
		httputil.WriteError(w, a2aTaskErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"task_id": string(task.ID), "status": string(task.Status)})
}

func (h *AgentA2AHandlers) handleGet(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, a2aBodyLimit)
	var req a2aGetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.TaskID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "task_id is required")
		return
	}

	task, err := h.tasks.Get(r.Context(), domain.TaskID(req.TaskID))
	if err != nil {
		httputil.WriteError(w, a2aTaskErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, task)
}

func (h *AgentA2AHandlers) handleCancel(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, a2aBodyLimit)
	var req a2aCancelReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.TaskID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "task_id is required")
		return
	}

	taskID := domain.TaskID(req.TaskID)
	if err := h.tasks.Cancel(r.Context(), taskID); err != nil {
		httputil.WriteError(w, a2aTaskErr(err), err.Error())
		return
	}

	task, err := h.tasks.Get(r.Context(), taskID)
	if err != nil {
		httputil.WriteError(w, a2aTaskErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"task_id": string(task.ID), "status": string(task.Status)})
}

// handleStream streams task state changes as Server-Sent Events.
// Polls every 500 ms, emitting status_change, history_entry, artifact, and done events.
func (h *AgentA2AHandlers) handleStream(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("taskID")
	if taskID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "taskID path parameter is required")
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		httputil.WriteError(w, http.StatusInternalServerError, "streaming not supported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher.Flush()

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	var (
		lastStatus  domain.TaskStatus
		lastHistLen int
		lastArtLen  int
	)

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			task, err := h.tasks.Get(r.Context(), domain.TaskID(taskID))
			if err != nil {
				if errors.Is(err, domain.ErrTaskNotFound) {
					emitSSE(w, flusher, "error", map[string]string{"message": "task not found"})
				}
				return
			}

			if lastStatus == "" {
				lastStatus = task.Status
			} else if task.Status != lastStatus {
				emitSSE(w, flusher, "status_change", map[string]string{"status": string(task.Status)})
				lastStatus = task.Status
			}

			for i := lastHistLen; i < len(task.History); i++ {
				emitSSE(w, flusher, "history_entry", task.History[i])
			}
			lastHistLen = len(task.History)

			for i := lastArtLen; i < len(task.Artifacts); i++ {
				emitSSE(w, flusher, "artifact", task.Artifacts[i])
			}
			lastArtLen = len(task.Artifacts)

			if isTerminalStatus(task.Status) {
				emitSSE(w, flusher, "done", map[string]string{"status": string(task.Status)})
				return
			}
		}
	}
}

// -- helpers ------------------------------------------------------------------

func isTerminalStatus(s domain.TaskStatus) bool {
	return s == domain.TaskCompleted || s == domain.TaskFailed || s == domain.TaskCancelled
}

// emitSSE writes a single SSE event frame and flushes.
func emitSSE(w http.ResponseWriter, flusher http.Flusher, eventType string, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_, _ = w.Write([]byte("event: " + eventType + "\ndata: " + string(data) + "\n\n"))
	flusher.Flush()
}

// marshalTaskPayload serialises the task into a compact JSON string for delivery.
func marshalTaskPayload(task domain.AgentTask) string {
	b, err := json.Marshal(task)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// a2aTaskErr maps domain errors to HTTP status codes.
func a2aTaskErr(err error) int {
	switch {
	case errors.Is(err, domain.ErrTaskNotFound), errors.Is(err, domain.ErrProfileNotFound):
		return http.StatusNotFound
	case errors.Is(err, domain.ErrInvalidTaskTransition),
		errors.Is(err, domain.ErrInvalidRole),
		errors.Is(err, domain.ErrInvalidArtifactType),
		errors.Is(err, domain.ErrAgentNotActive):
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}
