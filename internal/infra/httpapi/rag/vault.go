package raghttp

import (
	"context"
	"fmt"
	"math/rand"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// reindexJob tracks the state of an async vault reindex job (CD-958).
type reindexJob struct {
	Status  string `json:"status"` // running | done | failed
	Indexed int    `json:"indexed"`
	Error   string `json:"error,omitempty"`
}

// reindexJobs is the in-memory job store for async reindex operations.
var reindexJobs sync.Map // map[string]*reindexJob

// RagVaultHandlers dispatches rag.vault-index, rag.vault-search and rag.vault-reindex.
// workspaceID is resolved per-request from the X-Ukar-Workspace header (CD-689).
type RagVaultHandlers struct {
	svc    RAGService
	wsRepo wsdomain.WorkspaceRepository // optional — resolves workspace.directory for reindex
}

// repoRoot is resolved at init time as fallback when workspace directory is unavailable.
var repoRoot string

func init() {
	if wd, err := os.Getwd(); err == nil {
		repoRoot = wd
	}
}

// NewRagVaultHandlers returns handlers backed by svc and an optional wsRepo (CD-910).
func NewRagVaultHandlers(svc RAGService, wsRepo wsdomain.WorkspaceRepository) *RagVaultHandlers {
	return &RagVaultHandlers{svc: svc, wsRepo: wsRepo}
}

// Register attaches vault RAG endpoints to mux.
func (h *RagVaultHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/rag.vault-index", h.handleIndex)
	mux.HandleFunc("POST /tools/rag.vault-search", h.handleSearch)
	mux.HandleFunc("POST /tools/rag.vault-reindex", h.handleReindex)
	mux.HandleFunc("POST /tools/rag.vault-reindex-status", h.handleReindexStatus)
}

// handleReindexStatus returns the status of an async reindex job (CD-958).
func (h *RagVaultHandlers) handleReindexStatus(w http.ResponseWriter, r *http.Request) {
	var req struct {
		JobID string `json:"job_id"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.JobID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "job_id is required")
		return
	}
	val, ok := reindexJobs.Load(req.JobID)
	if !ok {
		httputil.WriteError(w, http.StatusNotFound, "job not found")
		return
	}
	job := val.(*reindexJob)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"job_id":  req.JobID,
		"status":  job.Status,
		"indexed": job.Indexed,
		"error":   job.Error,
	})
}

// effectiveWS extracts the workspace from X-Ukar-Workspace header.
func effectiveWS(r *http.Request) string {
	return r.Header.Get("X-Ukar-Workspace")
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type ragVaultIndexReq struct {
	Documents []domrag.Document `json:"documents"`
}

type ragVaultSearchReq struct {
	Query string `json:"query"`
	TopK  int    `json:"top_k"`
	// DocClass optionally narrows results to a single doc_class value
	// (scope-doc, kb, architecture, deploy, formal-spec, reference, note —
	// CD-VAULT-CHUNKER-DOCCLASS). Omitted/empty = no filter, identical to
	// pre-existing behavior (chunks indexed before doc_class existed remain
	// fully searchable when no filter is active).
	DocClass string `json:"doc_class,omitempty"`
}

// ── Handlers ─────────────────────────────────────────────────────────────────

func (h *RagVaultHandlers) handleIndex(w http.ResponseWriter, r *http.Request) {
	var req ragVaultIndexReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if len(req.Documents) == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "documents must not be empty")
		return
	}
	workspaceID := effectiveWS(r)
	if err := h.svc.IndexVault(r.Context(), workspaceID, req.Documents...); err != nil {
		httputil.WriteError(w, ragErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"indexed": len(req.Documents), "workspace_id": workspaceID})
}

// handleSearch runs a semantic search over the vault namespace. When
// req.DocClass is set, the candidate pool is widened (widenPoolForFilter)
// before the vector search, results are narrowed with filterByMetadata,
// then truncated back to k — so k counts already-filtered results
// (CT-CHUNKER-2). Omitting doc_class is byte-for-byte the pre-existing
// behavior: same k passed straight through, no filter step.
func (h *RagVaultHandlers) handleSearch(w http.ResponseWriter, r *http.Request) {
	var req ragVaultSearchReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Query == "" {
		httputil.WriteError(w, http.StatusBadRequest, "query is required")
		return
	}
	k := req.TopK
	if k <= 0 {
		k = 5
	}
	workspaceID := effectiveWS(r)

	searchK := k
	if req.DocClass != "" {
		searchK = widenPoolForFilter(k)
	}
	results, err := h.svc.SearchVault(r.Context(), workspaceID, req.Query, searchK)
	if err != nil {
		httputil.WriteError(w, ragErr(err), err.Error())
		return
	}
	if req.DocClass != "" {
		results = filterByMetadata(results, map[string]string{"doc_class": req.DocClass})
		if len(results) > k {
			results = results[:k]
		}
	}
	if results == nil {
		results = nil
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"results": results, "workspace_id": workspaceID})
}

// ragVaultReindexReq is the payload for rag.vault-reindex (CD-909).
// files is an optional comma-separated list of vault-relative paths for delta
// reindex; omit to reindex the full vault.
type ragVaultReindexReq struct {
	Files []string `json:"files,omitempty"`
}

// handleReindex runs the vault-index script.
// Delta reindex (files provided, ≤100 files): synchronous, returns {indexed} — backward compatible.
// Full walk (no files): async, returns HTTP 202 {job_id, status:"running"} immediately (CD-958).
// Root is resolved from workspace.Directory plus VaultRel. Reindex never falls
// back to Core's repository when a workspace-specific vault is unresolved.
// buildReindexArgs assembles the `go run ./scripts/vault-index` CLI args
// (CD-WORKSPACE-VAULTREL-FIELD): --vault-rel is only appended when vaultRel
// is set, so a workspace without one keeps the script's own legacy default
// ("obsidian-vault") — never overridden with an empty string.
func buildReindexArgs(workspaceID, root, vaultRel string, files []string) []string {
	args := []string{
		"run", "-mod=mod", "./scripts/vault-index/",
		"--root", root,
		"--workspace", workspaceID,
	}
	if vaultRel != "" {
		args = append(args, "--vault-rel", vaultRel)
	}
	if len(files) > 0 {
		args = append(args, "--files", strings.Join(files, ","))
	}
	return args
}

func resolveVaultRoot(ctx context.Context, repo wsdomain.WorkspaceRepository, workspaceID string) (string, string, error) {
	remediation := fmt.Sprintf("configure workspace %q with an absolute Directory and relative VaultRel", workspaceID)
	if workspaceID == "" {
		return "", "", fmt.Errorf("vault reindex requires a workspace ID; configure X-Ukar-Workspace")
	}
	if repo == nil {
		return "", "", fmt.Errorf("workspace %q cannot resolve vault: workspace repository unavailable; %s", workspaceID, remediation)
	}

	ws, err := repo.FindByID(ctx, workspaceID)
	if err != nil || ws == nil {
		return "", "", fmt.Errorf("workspace %q cannot resolve vault; %s", workspaceID, remediation)
	}

	root := filepath.Clean(strings.TrimSpace(ws.Directory))
	if ws.Directory == "" || !filepath.IsAbs(root) {
		return "", "", fmt.Errorf("workspace %q has invalid Directory; %s", workspaceID, remediation)
	}
	vaultRel := strings.TrimSpace(ws.VaultRel)
	cleanRel := filepath.Clean(vaultRel)
	if vaultRel == "" || filepath.IsAbs(vaultRel) || cleanRel == "." || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("workspace %q has invalid VaultRel; %s", workspaceID, remediation)
	}

	vaultRoot := filepath.Join(root, cleanRel)
	rel, err := filepath.Rel(root, vaultRoot)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("workspace %q VaultRel escapes Directory; %s", workspaceID, remediation)
	}
	info, err := os.Stat(vaultRoot)
	if err != nil || !info.IsDir() {
		return "", "", fmt.Errorf("workspace %q vault directory %q is unavailable; %s", workspaceID, vaultRoot, remediation)
	}
	return root, cleanRel, nil
}

func (h *RagVaultHandlers) handleReindex(w http.ResponseWriter, r *http.Request) {
	var req ragVaultReindexReq
	_ = httputil.DecodeJSON(w, r, &req) // optional body

	workspaceID := effectiveWS(r)
	root, vaultRel, err := resolveVaultRoot(r.Context(), h.wsRepo, workspaceID)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Script and cmd.Dir always point to repoRoot (UKAR repo where go.mod + script live).
	// --root passes ws.Directory so the walker indexes the correct corpus (CD-910 fix).
	args := buildReindexArgs(workspaceID, root, vaultRel, req.Files)

	script := filepath.Join(repoRoot, "scripts", "vault-index")
	if _, err := os.Stat(script); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError,
			fmt.Sprintf("vault-index script not found at %s", script))
		return
	}

	// CD-958: full walk (no files) → async to avoid HTTP client timeout on large vaults.
	// Delta reindex (files provided) → sync for backward compat (returns {indexed}).
	isFullWalk := len(req.Files) == 0
	if isFullWalk {
		jobID := fmt.Sprintf("reindex-%d", rand.Int63()) //nolint:gosec
		job := &reindexJob{Status: "running"}
		reindexJobs.Store(jobID, job)

		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, "go", args...) //nolint:gosec
			cmd.Dir = repoRoot
			out, runErr := cmd.CombinedOutput()
			job.Status, job.Indexed, job.Error = classifyReindexOutput(out, runErr)
		}()

		httputil.WriteJSON(w, http.StatusAccepted, map[string]any{
			"job_id":       jobID,
			"status":       "running",
			"workspace_id": workspaceID,
		})
		return
	}

	// Synchronous path for delta reindex (files provided).
	reindexCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(reindexCtx, "go", args...) //nolint:gosec
	cmd.Dir = repoRoot

	out, err := cmd.CombinedOutput()
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError,
			fmt.Sprintf("vault reindex failed: %v — %s", err, string(out)))
		return
	}

	// Parse "vault-index: N documents indexed" from stdout.
	indexed := 0
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "documents indexed") {
			fmt.Sscanf(line, "vault-index: %d documents indexed", &indexed)
			break
		}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"indexed":      indexed,
		"workspace_id": workspaceID,
		"output":       string(out),
	})
}

// classifyReindexOutput parses vault-index subprocess output for the
// completion marker ("vault-index: N documents indexed"), trusting it over
// runErr — CD-VAULT-REINDEX-JOB-FALSE-FAIL, root-caused via CD-VAULT-REINDEX-
// EOF-DIAGNOSE: the subprocess can finish indexing every document and print
// its completion line, then still be killed (deadline, signal) before a
// clean exit is observed by the parent process. Only report "failed" when
// the marker is genuinely absent — the exit status alone is not reliable
// proof that indexing didn't complete.
func classifyReindexOutput(out []byte, runErr error) (status string, indexed int, errMsg string) {
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "documents indexed") {
			fmt.Sscanf(line, "vault-index: %d documents indexed", &indexed)
			if runErr != nil {
				return "done", indexed, fmt.Sprintf("indexing completed but subprocess reported: %v", runErr)
			}
			return "done", indexed, ""
		}
	}
	if runErr != nil {
		return "failed", 0, fmt.Sprintf("%v — %s", runErr, string(out))
	}
	return "failed", 0, "no completion marker in subprocess output"
}
