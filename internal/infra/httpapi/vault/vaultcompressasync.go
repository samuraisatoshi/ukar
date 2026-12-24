package vaulthttp

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/app/vaultcompress"
	"github.com/samuraisatoshi/ukar/internal/app/vaultops"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// VaultCompressAsyncHandlers dispatches the async vault_compress surface:
// vault.compress-async (submit), vault.compress-async-status (poll), and
// vault.compress-apply (confirm-gated write). Fully separate from
// VaultCompressHandlers' synchronous vault.compress-folder, which stays
// intact (CT-COMPRESS-2 AC5).
type VaultCompressAsyncHandlers struct {
	jobs    *vaultcompress.CompressJobManager
	applier *vaultcompress.Applier
}

// NewVaultCompressAsyncHandlers constructs handlers. Both arguments are
// required.
func NewVaultCompressAsyncHandlers(jobs *vaultcompress.CompressJobManager, applier *vaultcompress.Applier) *VaultCompressAsyncHandlers {
	return &VaultCompressAsyncHandlers{jobs: jobs, applier: applier}
}

// Register attaches the endpoints to mux.
func (h *VaultCompressAsyncHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/vault.compress-async", h.handleCompressAsync)
	mux.HandleFunc("POST /tools/vault.compress-async-status", h.handleCompressAsyncStatus)
	mux.HandleFunc("POST /tools/vault.compress-apply", h.handleCompressApply)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type vaultCompressAsyncReq struct {
	Folder string `json:"folder"`
}

type vaultCompressAsyncStatusReq struct {
	JobID  string `json:"job_id"`
	Folder string `json:"folder"`
}

type vaultCompressApplyReq struct {
	JobID   string `json:"job_id"`
	Confirm bool   `json:"confirm"`
}

type evidenceDTO struct {
	CardID           string  `json:"card_id"`
	MatchedCriterion string  `json:"matched_criterion,omitempty"`
	OverlapScore     float64 `json:"overlap_score"`
	Rationale        string  `json:"rationale,omitempty"`
}

type proposalItemDTO struct {
	Heading     string      `json:"heading"`
	StartLine   int         `json:"start_line"`
	EndLine     int         `json:"end_line"`
	Reason      string      `json:"reason"`
	Text        string      `json:"text"`
	Replacement string      `json:"replacement,omitempty"`
	Evidence    evidenceDTO `json:"evidence"`
}

type docProposalDTO struct {
	Path   string            `json:"path"`
	CardID string            `json:"card_id,omitempty"`
	Status string            `json:"status"`
	Error  string            `json:"error,omitempty"`
	Items  []proposalItemDTO `json:"items"`
}

type compressJobViewResp struct {
	JobID      string           `json:"job_id"`
	Folder     string           `json:"folder"`
	Status     string           `json:"status"`
	Docs       []docProposalDTO `json:"docs"`
	StartedAt  string           `json:"started_at,omitempty"`
	FinishedAt string           `json:"finished_at,omitempty"`
}

func toItemDTO(it vaultops.ProposalItem) proposalItemDTO {
	return proposalItemDTO{
		Heading: it.Heading, StartLine: it.StartLine, EndLine: it.EndLine,
		Reason: string(it.Reason), Text: it.Text, Replacement: it.Replacement,
		Evidence: evidenceDTO{
			CardID: it.Evidence.CardID, MatchedCriterion: it.Evidence.MatchedCriterion,
			OverlapScore: it.Evidence.OverlapScore, Rationale: it.Evidence.Rationale,
		},
	}
}

func toDocDTO(d vaultcompress.DocProposal) docProposalDTO {
	dto := docProposalDTO{Path: d.Path, CardID: d.CardID, Status: string(d.Status), Error: d.Error}
	for _, it := range d.Items {
		dto.Items = append(dto.Items, toItemDTO(it))
	}
	return dto
}

func toViewResp(v vaultcompress.CompressJobView) compressJobViewResp {
	resp := compressJobViewResp{JobID: v.JobID, Folder: v.Folder, Status: string(v.Status)}
	for _, d := range v.Docs {
		resp.Docs = append(resp.Docs, toDocDTO(d))
	}
	if !v.StartedAt.IsZero() {
		resp.StartedAt = v.StartedAt.Format("2006-01-02T15:04:05Z07:00")
	}
	if !v.FinishedAt.IsZero() {
		resp.FinishedAt = v.FinishedAt.Format("2006-01-02T15:04:05Z07:00")
	}
	return resp
}

// ── Handlers ─────────────────────────────────────────────────────────────────

func (h *VaultCompressAsyncHandlers) handleCompressAsync(w http.ResponseWriter, r *http.Request) {
	var req vaultCompressAsyncReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Folder == "" {
		httputil.WriteError(w, http.StatusBadRequest, "folder is required")
		return
	}

	view, _, err := h.jobs.Start(r.Context(), req.Folder)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, toViewResp(view))
}

func (h *VaultCompressAsyncHandlers) handleCompressAsyncStatus(w http.ResponseWriter, r *http.Request) {
	var req vaultCompressAsyncStatusReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.JobID == "" && req.Folder == "" {
		httputil.WriteError(w, http.StatusBadRequest, "job_id or folder is required")
		return
	}

	view, ok := h.jobs.Status(req.JobID, req.Folder)
	if !ok {
		httputil.WriteError(w, http.StatusNotFound, "vault_compress job not found")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, toViewResp(view))
}

type applyResultDTO struct {
	Path         string `json:"path"`
	Applied      bool   `json:"applied"`
	ItemsApplied int    `json:"items_applied"`
	Error        string `json:"error,omitempty"`
}

type applyJobResultResp struct {
	JobID string           `json:"job_id"`
	Docs  []applyResultDTO `json:"docs"`
}

func (h *VaultCompressAsyncHandlers) handleCompressApply(w http.ResponseWriter, r *http.Request) {
	var req vaultCompressApplyReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.JobID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "job_id is required")
		return
	}
	if !req.Confirm {
		httputil.WriteError(w, http.StatusUnprocessableEntity, "confirm must be true to apply a vault_compress proposal")
		return
	}

	result, err := h.applier.Apply(r.Context(), req.JobID)
	if err != nil {
		switch err {
		case vaultcompress.ErrJobNotFound:
			httputil.WriteError(w, http.StatusNotFound, err.Error())
		case vaultcompress.ErrJobNotDone:
			httputil.WriteError(w, http.StatusConflict, err.Error())
		default:
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	resp := applyJobResultResp{JobID: result.JobID}
	for _, d := range result.Docs {
		resp.Docs = append(resp.Docs, applyResultDTO{Path: d.Path, Applied: d.Applied, ItemsApplied: d.ItemsApplied, Error: d.Error})
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}
