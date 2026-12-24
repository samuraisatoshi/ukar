package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/app/guidefactory"
)

// GuideFactoryHandlers dispatches the oracle.guide-factory-* HTTP surface
// (EP-106 Wave 3, GF-T04): a thin adapter over guidefactory.Pipeline (run/
// batch) and guidefactory.ReviewQueue (approve/reject/list) — no
// orchestration logic lives here, exactly like every other handler in this
// package (see oracle_consult.go).
//
// BOUNDARY: Approve here ONLY flips a ReviewItem's status to approved. It
// never writes the approved markdown to docs/oracle-guides/<tool>.md and
// never triggers oracle.reindex — that hand-off is a deliberate manual step
// orchestrated separately via the already-existing rag_oracle-index /
// oracle.reindex tools (see handleApprove below).
type GuideFactoryHandlers struct {
	pipeline *guidefactory.Pipeline
	queue    *guidefactory.ReviewQueue
}

// NewGuideFactoryHandlers constructs GuideFactoryHandlers backed by pipeline
// (run/batch) and queue (approve/reject/list — the same ReviewQueue instance
// pipeline itself enqueues into).
func NewGuideFactoryHandlers(pipeline *guidefactory.Pipeline, queue *guidefactory.ReviewQueue) *GuideFactoryHandlers {
	return &GuideFactoryHandlers{pipeline: pipeline, queue: queue}
}

// Register attaches the 5 oracle.guide-factory-* endpoints to mux.
func (h *GuideFactoryHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/oracle.guide-factory-run", h.handleRun)
	mux.HandleFunc("POST /tools/oracle.guide-factory-batch", h.handleBatch)
	mux.HandleFunc("POST /tools/oracle.guide-factory-approve", h.handleApprove)
	mux.HandleFunc("POST /tools/oracle.guide-factory-reject", h.handleReject)
	mux.HandleFunc("GET /tools/oracle.guide-factory-list", h.handleList)
}

// ── DTOs ────────────────────────────────────────────────────────────────────────

type guideFactoryRunReq struct {
	ToolName string `json:"tool_name"`
}

type guideFactoryReviewItemResp struct {
	ID           string   `json:"id"`
	ToolName     string   `json:"tool_name"`
	Markdown     string   `json:"markdown,omitempty"`
	GoFile       string   `json:"go_file,omitempty"`
	TSFile       string   `json:"ts_file,omitempty"`
	Model        string   `json:"model,omitempty"`
	LintPassed   bool     `json:"lint_passed"`
	LintIssues   []string `json:"lint_issues,omitempty"`
	Status       string   `json:"status"`
	RejectReason string   `json:"reject_reason,omitempty"`
}

func toGuideFactoryReviewItemResp(item guidefactory.ReviewItem) guideFactoryReviewItemResp {
	return guideFactoryReviewItemResp{
		ID:           item.ID,
		ToolName:     item.Draft.ToolName,
		Markdown:     item.Draft.Markdown,
		GoFile:       item.Draft.GoFile,
		TSFile:       item.Draft.TSFile,
		Model:        item.Draft.Model,
		LintPassed:   item.Lint.Passed,
		LintIssues:   item.Lint.Issues,
		Status:       string(item.Status),
		RejectReason: item.RejectReason,
	}
}

type guideFactoryBatchReq struct {
	ToolNames []string `json:"tool_names"`
}

type guideFactoryBatchErr struct {
	ToolName string `json:"tool_name"`
	Error    string `json:"error"`
}

type guideFactoryBatchResp struct {
	Processed int                    `json:"processed"`
	Enqueued  int                    `json:"enqueued"`
	Errors    []guideFactoryBatchErr `json:"errors,omitempty"`
}

type guideFactoryApproveReq struct {
	ID string `json:"id"`
}

type guideFactoryRejectReq struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// ── Handlers ────────────────────────────────────────────────────────────────────────

// handleRun runs the full pipeline (grounding -> draft -> enqueue) for one
// tool. ErrNoGrounding maps to 422 — a real, expected outcome (the tool has
// no locatable Go/TS source), never a 500.
func (h *GuideFactoryHandlers) handleRun(w http.ResponseWriter, r *http.Request) {
	var req guideFactoryRunReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.ToolName) == "" {
		writeError(w, http.StatusBadRequest, "tool_name is required")
		return
	}

	item, err := h.pipeline.RunOne(r.Context(), req.ToolName)
	if err != nil {
		if errors.Is(err, guidefactory.ErrNoGrounding) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, toGuideFactoryReviewItemResp(item))
}

// handleBatch runs handleRun's pipeline SEQUENTIALLY (never concurrently —
// design decision fixed at grooming) for each tool_names entry, aggregating
// per-item success/error into one summary instead of failing the whole
// batch on the first error.
func (h *GuideFactoryHandlers) handleBatch(w http.ResponseWriter, r *http.Request) {
	var req guideFactoryBatchReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.ToolNames) == 0 {
		writeError(w, http.StatusBadRequest, "tool_names is required")
		return
	}

	resp := guideFactoryBatchResp{}
	for _, name := range req.ToolNames {
		resp.Processed++
		if _, err := h.pipeline.RunOne(r.Context(), name); err != nil {
			resp.Errors = append(resp.Errors, guideFactoryBatchErr{ToolName: name, Error: err.Error()})
			continue
		}
		resp.Enqueued++
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleApprove transitions a ReviewItem to approved. It does NOTHING else:
// no docs/oracle-guides/<tool>.md write, no oracle.reindex call — that
// indexing hand-off is orchestrated manually, later, via the pre-existing
// rag_oracle-index/oracle.reindex tools (see the package doc comment).
func (h *GuideFactoryHandlers) handleApprove(w http.ResponseWriter, r *http.Request) {
	var req guideFactoryApproveReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.ID) == "" {
		writeError(w, http.StatusBadRequest, "id is required")
		return
	}

	if err := h.queue.Approve(r.Context(), req.ID); err != nil {
		if errors.Is(err, guidefactory.ErrLintFailed) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": req.ID, "status": string(guidefactory.StatusApproved)})
}

// handleReject transitions a ReviewItem to rejected with reason, regardless
// of its lint outcome (a reviewer can reject correct-format content that is
// simply wrong).
func (h *GuideFactoryHandlers) handleReject(w http.ResponseWriter, r *http.Request) {
	var req guideFactoryRejectReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.ID) == "" {
		writeError(w, http.StatusBadRequest, "id is required")
		return
	}

	if err := h.queue.Reject(r.Context(), req.ID, req.Reason); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": req.ID, "status": string(guidefactory.StatusRejected)})
}

// handleList lists ReviewItems by status (default pending_review — the
// queue a human reviewer checks first).
func (h *GuideFactoryHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	status := guidefactory.ReviewStatus(r.URL.Query().Get("status"))
	if status == "" {
		status = guidefactory.StatusPendingReview
	}

	items, err := h.queue.List(r.Context(), status)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	resp := make([]guideFactoryReviewItemResp, 0, len(items))
	for _, it := range items {
		resp = append(resp, toGuideFactoryReviewItemResp(it))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": resp})
}

