package vaulthttp

// vaultdedup_async.go — POST /tools/vault.dedup-async, /vault.dedup-status
// and /vault.dedup-apply (CT-DEDUP-2, CD-VAULT-DEDUP-TOOL). A NEW file,
// deliberately separate from vaultcompress.go and every other vault handler
// file — go-vault-compress works on vaultcompress.go/endpoints in parallel
// on the same checkout.
//
// propose/apply split: vault.dedup-async/-status run the mechanical engine
// (internal/app/vaultdedup.Engine) plus, when configured, the two-tier LLM
// judgment (internal/app/vaultdedup.LLMJudge) over needs_judgment pairs —
// nothing here ever touches a vault file. vault.dedup-apply is the ONLY
// endpoint that mutates vault files, gated on job_id + confirm=true (422
// without). Every file it touches is backed up via a scoped git commit
// (dedupGitBackup.CommitBackup, one commit per path) IMMEDIATELY BEFORE that
// path is overwritten — never one big upfront commit for the whole vault —
// so every apply is trivially revertible via git (AC4).

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	vaultdedup "github.com/samuraisatoshi/ukar/internal/app/vaultdedup"
	"github.com/samuraisatoshi/ukar/internal/domain/vault"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// minJudgeConcurrencyReq/maxJudgeConcurrencyReq bound the HTTP-facing
// judge_concurrency field (CT-DEDUPFIX-2 AC1). Mirrors
// vaultdedup.maxJudgeConcurrency (unexported in that package) — kept as a
// literal here rather than exported cross-package, since this is purely an
// HTTP input-validation concern; vaultdedup.DedupJobManager.Start clamps to
// the same ceiling independently regardless of what reaches it.
const (
	minJudgeConcurrencyReq = 1
	maxJudgeConcurrencyReq = 8
)

// dedupJobPort is the minimal surface consumed by VaultDedupHandlers.
// Satisfied by *vaultdedup.DedupJobManager; an interface (not the concrete
// type) so handler tests can inject a fake — same convention as
// analyzeAllJobPort in internal/infra/httpapi/rag/domainmap_analyzeall_async.go.
type dedupJobPort interface {
	// Start's judgeConcurrency <= 0 means "use the manager's default"; a
	// positive value overrides it for this one job. handleAsync validates
	// and clamps the HTTP-facing judge_concurrency field before calling
	// this, but Start re-clamps defensively regardless (see its own doc
	// comment) — this port signature mirrors that contract exactly.
	Start(ctx context.Context, workspaceID string, judgeConcurrency int) (vaultdedup.DedupJobView, bool)
	Status(jobID, workspaceID string) (vaultdedup.DedupJobView, bool)
	// Cancel requests cancellation of a running batch (CT-DEDUPFIX-2 AC2).
	// ok=false only when jobID is unknown; cancelling an already-finished
	// batch is a harmless idempotent no-op.
	Cancel(jobID string) (vaultdedup.DedupJobView, bool)
}

// dedupRawIO is the minimal vault file I/O surface vault.dedup-apply needs —
// satisfied by *vaultapp.VaultService (already constructed for the other
// vault handlers), reused rather than a new abstraction.
type dedupRawIO interface {
	ReadRaw(cmd vault.ReadRawCmd) (string, error)
	WriteRaw(cmd vault.WriteRawCmd) error
}

// dedupGitBackup commits the CURRENT on-disk content of one vault-relative
// path before the caller overwrites it. Satisfied by
// *vaultgit.GitBackupCommitter (internal/infra/vaultgit) — the same
// committer vault_compress's apply stage already uses (CT-COMPRESS-2), reused
// here rather than re-implemented: it scopes each commit to exactly the one
// path being touched (`git commit --only -- <path>`), which matters because
// the vault typically lives inside the same repo ukar-core does and other
// sessions may have unrelated changes checked out concurrently — a bare
// `git add -A` would sweep those in. An interface so tests never shell out
// to git.
type dedupGitBackup interface {
	CommitBackup(ctx context.Context, docRelPath, message string) error
}

// VaultDedupHandlers dispatches vault.dedup-async, vault.dedup-status and
// vault.dedup-apply.
type VaultDedupHandlers struct {
	jobs   dedupJobPort
	rawIO  dedupRawIO
	backup dedupGitBackup
}

// NewVaultDedupHandlers constructs VaultDedupHandlers. All three arguments
// are required.
func NewVaultDedupHandlers(jobs dedupJobPort, rawIO dedupRawIO, backup dedupGitBackup) *VaultDedupHandlers {
	return &VaultDedupHandlers{jobs: jobs, rawIO: rawIO, backup: backup}
}

// Register attaches all four dedup endpoints to mux.
func (h *VaultDedupHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/vault.dedup-async", h.handleAsync)
	mux.HandleFunc("POST /tools/vault.dedup-status", h.handleStatus)
	mux.HandleFunc("POST /tools/vault.dedup-apply", h.handleApply)
	mux.HandleFunc("POST /tools/vault.dedup-cancel", h.handleCancel)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type vaultDedupAsyncReq struct {
	WorkspaceID string `json:"workspace_id"`
	// JudgeConcurrency optionally overrides how many needs_judgment pairs
	// are judged concurrently for THIS batch (default 2, hard max 8 —
	// CT-DEDUPFIX-2: concurrency 8 previously saturated the shared local
	// Ollama instance and stalled unrelated tasks from other sessions).
	// Omitted or 0 uses the manager default; out-of-range values are
	// rejected with 400 rather than silently clamped, so a caller notices
	// their request was misconfigured instead of silently getting a
	// different concurrency than asked for.
	JudgeConcurrency int `json:"judge_concurrency,omitempty"`
}

type vaultDedupAsyncResp struct {
	WorkspaceID string `json:"workspace_id"`
	JobID       string `json:"job_id"`
	// Status is "started" for a newly created batch, "running" when one was
	// already active for the workspace.
	Status string `json:"status"`
}

type vaultDedupStatusReq struct {
	JobID       string `json:"job_id"`
	WorkspaceID string `json:"workspace_id"`
}

type vaultDedupProgress struct {
	ChunksScanned int `json:"chunks_scanned"`
	DocsScanned   int `json:"docs_scanned"`
}

type vaultDedupStatusResp struct {
	JobID       string                     `json:"job_id"`
	WorkspaceID string                     `json:"workspace_id"`
	Status      string                     `json:"status"`
	Progress    vaultDedupProgress         `json:"progress"`
	Proposals   []vaultdedup.DedupProposal `json:"proposals"`
	Error       string                     `json:"error,omitempty"`
	StartedAt   time.Time                  `json:"started_at"`
	FinishedAt  *time.Time                 `json:"finished_at,omitempty"`
}

type vaultDedupCancelReq struct {
	JobID string `json:"job_id"`
}

type vaultDedupApplyReq struct {
	JobID   string `json:"job_id"`
	Confirm bool   `json:"confirm"`
}

type vaultDedupApplyResult struct {
	DocA   string `json:"doc_a"`
	DocB   string `json:"doc_b"`
	Action string `json:"action"`
	Status string `json:"status"` // "applied" | "skipped" | "error"
	Error  string `json:"error,omitempty"`
}

type vaultDedupApplyResp struct {
	JobID   string                  `json:"job_id"`
	Applied int                     `json:"applied"`
	Skipped int                     `json:"skipped"`
	Results []vaultDedupApplyResult `json:"results"`
}

// ── Handlers ─────────────────────────────────────────────────────────────────

// handleAsync starts (or reports the already-running) background dedup
// batch. judge_concurrency, when provided, must be within
// [minJudgeConcurrencyReq, maxJudgeConcurrencyReq] — 400 otherwise
// (CT-DEDUPFIX-2 AC1); omitted (0) uses the manager's default.
func (h *VaultDedupHandlers) handleAsync(w http.ResponseWriter, r *http.Request) {
	var req vaultDedupAsyncReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if req.JudgeConcurrency != 0 && (req.JudgeConcurrency < minJudgeConcurrencyReq || req.JudgeConcurrency > maxJudgeConcurrencyReq) {
		httputil.WriteError(w, http.StatusBadRequest, fmt.Sprintf(
			"judge_concurrency must be between %d and %d (or omitted)", minJudgeConcurrencyReq, maxJudgeConcurrencyReq))
		return
	}

	view, created := h.jobs.Start(r.Context(), req.WorkspaceID, req.JudgeConcurrency)
	status := "running"
	if created {
		status = "started"
	}
	httputil.WriteJSON(w, http.StatusAccepted, vaultDedupAsyncResp{
		WorkspaceID: view.WorkspaceID,
		JobID:       view.JobID,
		Status:      status,
	})
}

// handleStatus returns the current snapshot of a batch — mechanical and
// (when configured) LLM-judged proposals alike, fully recoverable from the
// job's in-memory view (AC3), including a cancelled batch's partial results.
func (h *VaultDedupHandlers) handleStatus(w http.ResponseWriter, r *http.Request) {
	var req vaultDedupStatusReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.JobID == "" && req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "job_id or workspace_id is required")
		return
	}

	view, ok := h.jobs.Status(req.JobID, req.WorkspaceID)
	if !ok {
		httputil.WriteError(w, http.StatusNotFound, "job not found")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, viewToStatusResp(view))
}

// handleCancel requests cancellation of a running batch (CT-DEDUPFIX-2 AC2).
// 400 when job_id is missing; 404 when it does not resolve to any batch.
// Cancelling an already-finished batch is a harmless no-op — the response
// simply reflects its actual (unchanged) status. Progress scanned so far and
// any proposals already computed/judged before cancellation took effect are
// preserved and returned here exactly as handleStatus would show them.
func (h *VaultDedupHandlers) handleCancel(w http.ResponseWriter, r *http.Request) {
	var req vaultDedupCancelReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.JobID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "job_id is required")
		return
	}

	view, ok := h.jobs.Cancel(req.JobID)
	if !ok {
		httputil.WriteError(w, http.StatusNotFound, "job not found")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, viewToStatusResp(view))
}

// viewToStatusResp maps a DedupJobView to its wire representation, shared by
// handleStatus and handleCancel (both return the same shape).
func viewToStatusResp(view vaultdedup.DedupJobView) vaultDedupStatusResp {
	resp := vaultDedupStatusResp{
		JobID:       view.JobID,
		WorkspaceID: view.WorkspaceID,
		Status:      string(view.Status),
		Progress: vaultDedupProgress{
			ChunksScanned: view.Progress.ChunksScanned,
			DocsScanned:   view.Progress.DocsScanned,
		},
		Proposals: view.Proposals,
		Error:     view.Error,
		StartedAt: view.StartedAt,
	}
	if !view.FinishedAt.IsZero() {
		t := view.FinishedAt
		resp.FinishedAt = &t
	}
	return resp
}

// handleApply mutates real vault files for a completed batch's decided
// proposals. Requires confirm=true (422 otherwise) and a resolvable job_id
// (404 otherwise); takes a git backup commit of the whole vault BEFORE
// touching any file (AC4) — if the backup itself fails, nothing is mutated
// and 500 is returned.
//
// Mutation semantics per acao_sugerida (never destructive at the filesystem
// level — WriteRaw only, no file deletion, so every change is a single git
// commit away from being undone regardless of the backup):
//   - "drop": doc_b's raw content is replaced with a tombstone note pointing
//     at doc_a (the surviving duplicate).
//   - "merge": doc_a's raw content is appended with doc_b's, under a
//     "Mesclado de" marker; doc_b is then tombstoned like "drop".
//   - "keep", any still-needs_judgment pair, or a proposal with no resolvable
//     source path: skipped (status "skipped"), never treated as an error.
func (h *VaultDedupHandlers) handleApply(w http.ResponseWriter, r *http.Request) {
	var req vaultDedupApplyReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.JobID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "job_id is required")
		return
	}
	if !req.Confirm {
		httputil.WriteError(w, http.StatusUnprocessableEntity, "confirm must be true to apply")
		return
	}

	view, ok := h.jobs.Status(req.JobID, "")
	if !ok {
		httputil.WriteError(w, http.StatusNotFound, "job not found")
		return
	}

	results := make([]vaultDedupApplyResult, 0, len(view.Proposals))
	applied, skipped := 0, 0
	for _, p := range view.Proposals {
		res := vaultDedupApplyResult{DocA: p.DocA, DocB: p.DocB, Action: string(p.AcaoSugerida)}
		if p.NeedsJudgment || p.AcaoSugerida == vaultdedup.ActionKeep || p.AcaoSugerida == "" {
			res.Status = "skipped"
			skipped++
			results = append(results, res)
			continue
		}
		if p.SourceA == "" || p.SourceB == "" {
			res.Status = "skipped"
			res.Error = "no resolvable file path (source_a/source_b empty)"
			skipped++
			results = append(results, res)
			continue
		}

		if err := h.applyOne(r.Context(), view.JobID, p); err != nil {
			res.Status = "error"
			res.Error = err.Error()
		} else {
			res.Status = "applied"
			applied++
		}
		results = append(results, res)
	}

	httputil.WriteJSON(w, http.StatusOK, vaultDedupApplyResp{
		JobID: view.JobID, Applied: applied, Skipped: skipped, Results: results,
	})
}

// applyOne performs the file mutation for one decided (non-keep,
// non-needs_judgment) proposal. Every path is backed up (CommitBackup, which
// scopes the commit to that single path) IMMEDIATELY BEFORE it is
// overwritten — never once upfront for the whole batch — so a failure
// partway through an apply run leaves every already-touched file, and only
// those, individually revertible via git.
func (h *VaultDedupHandlers) applyOne(ctx context.Context, jobID string, p vaultdedup.DedupProposal) error {
	tombstone := fmt.Sprintf(
		"> [!note] Removido por vault.dedup-apply — duplicata de `%s`.\n",
		p.SourceA,
	)

	switch p.AcaoSugerida {
	case vaultdedup.ActionDrop:
		msg := fmt.Sprintf("backup: vault.dedup-apply drop job=%s doc_b=%s", jobID, p.SourceB)
		if err := h.backup.CommitBackup(ctx, p.SourceB, msg); err != nil {
			return fmt.Errorf("backup %s: %w", p.SourceB, err)
		}
		return h.rawIO.WriteRaw(vault.WriteRawCmd{Path: p.SourceB, Content: tombstone})

	case vaultdedup.ActionMerge:
		contentA, err := h.rawIO.ReadRaw(vault.ReadRawCmd{Path: p.SourceA})
		if err != nil {
			return fmt.Errorf("read %s: %w", p.SourceA, err)
		}
		contentB, err := h.rawIO.ReadRaw(vault.ReadRawCmd{Path: p.SourceB})
		if err != nil {
			return fmt.Errorf("read %s: %w", p.SourceB, err)
		}
		merged := strings.TrimRight(contentA, "\n") +
			fmt.Sprintf("\n\n---\n\n> [!note] Mesclado de `%s` via vault.dedup-apply.\n\n", p.SourceB) +
			contentB

		msgA := fmt.Sprintf("backup: vault.dedup-apply merge job=%s doc_a=%s", jobID, p.SourceA)
		if err := h.backup.CommitBackup(ctx, p.SourceA, msgA); err != nil {
			return fmt.Errorf("backup %s: %w", p.SourceA, err)
		}
		if err := h.rawIO.WriteRaw(vault.WriteRawCmd{Path: p.SourceA, Content: merged}); err != nil {
			return fmt.Errorf("write %s: %w", p.SourceA, err)
		}

		msgB := fmt.Sprintf("backup: vault.dedup-apply merge job=%s doc_b=%s", jobID, p.SourceB)
		if err := h.backup.CommitBackup(ctx, p.SourceB, msgB); err != nil {
			return fmt.Errorf("backup %s: %w", p.SourceB, err)
		}
		return h.rawIO.WriteRaw(vault.WriteRawCmd{Path: p.SourceB, Content: tombstone})

	default:
		return fmt.Errorf("vault.dedup-apply: unexpected action %q", p.AcaoSugerida)
	}
}
