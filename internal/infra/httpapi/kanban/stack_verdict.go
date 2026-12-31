package kbhttp

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// StackVerdictRunner abstracts the stack verdict recording and verification service.
type StackVerdictRunner interface {
	RecordVerdict(ctx context.Context, input kanban.StackVerdict) (kanban.StackVerdict, error)
	VerifyStack(ctx context.Context, workspaceID, repoDir, baseRef, headRef string) (kanban.StackEvaluation, error)
}

// StackVerdictHandlers exposes POST /tools/kanban.patch-verdict-record and /tools/kanban.stack-verify.
type StackVerdictHandlers struct {
	svc       StackVerdictRunner
	onVerdict func(ctx context.Context, wsID string, v kanban.StackVerdict)
}

// WithOnVerdict attaches an optional callback invoked after a verdict is persisted.
func (h *StackVerdictHandlers) WithOnVerdict(fn func(ctx context.Context, wsID string, v kanban.StackVerdict)) *StackVerdictHandlers {
	h.onVerdict = fn
	return h
}

// NewStackVerdictHandlers constructs StackVerdictHandlers backed by svc.
func NewStackVerdictHandlers(svc *kbapp.StackVerdictService) *StackVerdictHandlers {
	return &StackVerdictHandlers{svc: svc}
}

// NewStackVerdictHandlersWithRunner constructs StackVerdictHandlers with a custom runner (tests).
func NewStackVerdictHandlersWithRunner(svc StackVerdictRunner) *StackVerdictHandlers {
	return &StackVerdictHandlers{svc: svc}
}

// Register mounts the stack verdict routes on mux.
func (h *StackVerdictHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/kanban.patch-verdict-record", h.handleRecord)
	mux.HandleFunc("POST /tools/kanban.stack-verify", h.handleVerify)
}

func (h *StackVerdictHandlers) handleRecord(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID  string `json:"workspace_id"`
		CardID       string `json:"card_id"`
		CommitSHA    string `json:"commit_sha"`
		PatchID      string `json:"patch_id"`
		AuthorID     string `json:"author_id"`
		JudgeID      string `json:"judge_id"`
		AuthorVendor string `json:"author_vendor"`
		JudgeVendor  string `json:"judge_vendor"`
		Verdict      string `json:"verdict"`
		LiveProof    string `json:"live_proof"`
		EvidenceRef  string `json:"evidence_ref"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws := resolveStackWS(r, req.WorkspaceID)
	saved, err := h.svc.RecordVerdict(r.Context(), kanban.StackVerdict{
		WorkspaceID:  ws,
		CardID:       req.CardID,
		CommitSHA:    req.CommitSHA,
		PatchID:      req.PatchID,
		AuthorID:     req.AuthorID,
		JudgeID:      req.JudgeID,
		AuthorVendor: req.AuthorVendor,
		JudgeVendor:  req.JudgeVendor,
		Verdict:      kanban.VerdictStatus(req.Verdict),
		LiveProof:    req.LiveProof,
		EvidenceRef:  req.EvidenceRef,
	})
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, kanban.ErrSelfVerificationForbidden) ||
			errors.Is(err, kanban.ErrLiveProofRequired) ||
			errors.Is(err, kanban.ErrInvalidVerdict) ||
			strings.Contains(err.Error(), "required") {
			status = http.StatusUnprocessableEntity
		}
		httputil.WriteError(w, status, err.Error())
		return
	}
	if h.onVerdict != nil {
		h.onVerdict(r.Context(), ws, saved)
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"ack":      true,
		"id":       saved.ID,
		"patch_id": saved.PatchID,
		"verdict":  saved.Verdict,
	})
}

func (h *StackVerdictHandlers) handleVerify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		Base        string `json:"base"`
		Head        string `json:"head"`
		RepoDir     string `json:"repo_dir"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	ws := resolveStackWS(r, req.WorkspaceID)
	head := strings.TrimSpace(req.Head)
	if head == "" {
		head = "HEAD"
	}
	repoDir, ok := resolveStackRepoDir(req.RepoDir)
	if !ok {
		httputil.WriteError(w, http.StatusForbidden, "kanban: repo_dir escapes REPO_ROOT")
		return
	}
	eval, err := h.svc.VerifyStack(r.Context(), ws, repoDir, req.Base, head)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "invalid ") || strings.Contains(err.Error(), "required") || strings.Contains(err.Error(), "git ") {
			status = http.StatusUnprocessableEntity
		}
		httputil.WriteError(w, status, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, eval)
}

func resolveStackRepoDir(requested string) (string, bool) {
	root := strings.TrimSpace(os.Getenv("REPO_ROOT"))
	reqDir := strings.TrimSpace(requested)
	if root == "" {
		if reqDir == "" {
			return ".", true
		}
		return reqDir, true
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", false
	}
	if reqDir == "" {
		return absRoot, true
	}
	candidate := reqDir
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(absRoot, candidate)
	}
	absCand, err := filepath.Abs(candidate)
	if err != nil {
		return "", false
	}
	evalRoot, err := evalSymlinksDeep(absRoot)
	if err != nil {
		return "", false
	}
	evalCand, err := evalSymlinksDeep(absCand)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(evalRoot, evalCand)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return evalCand, true
}

func evalSymlinksDeep(p string) (string, error) {
	cur := p
	var suffix []string
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			return resolved, nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", err
		}
		suffix = append(suffix, filepath.Base(cur))
		cur = parent
	}
}

func resolveStackWS(r *http.Request, bodyWS string) string {
	if ws := strings.TrimSpace(r.Header.Get("X-Ukar-Workspace")); ws != "" {
		return ws
	}
	return strings.TrimSpace(bodyWS)
}
