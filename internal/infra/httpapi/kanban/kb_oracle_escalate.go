package kbhttp

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/kb"
	"github.com/samuraisatoshi/ukar/internal/domain/memory"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// KBOracleEscalatePort is the minimal interface for persisting oracle_guide_path.
type KBOracleEscalatePort interface {
	Get(ctx context.Context, id string) (kb.KBEntry, error)
	SetOracleGuidePath(ctx context.Context, id, path string) error
}

// KBOracleEscalateDeps wires the handler's external collaborators.
type KBOracleEscalateDeps struct {
	KB         KBOracleEscalatePort
	Rag        *ragapp.Service
	Links      memory.SemanticLinkWriter
	LinkReader memory.SemanticLinkReader
	VaultDir   string // base path for docs/oracle-guides/ files
}

// KBOracleEscalateHandlers implements POST /tools/workspace.kb-oracle-escalate.
type KBOracleEscalateHandlers struct {
	deps KBOracleEscalateDeps
}

// NewKBOracleEscalateHandlers constructs the handler.
func NewKBOracleEscalateHandlers(deps KBOracleEscalateDeps) *KBOracleEscalateHandlers {
	return &KBOracleEscalateHandlers{deps: deps}
}

// Register wires the endpoint.
func (h *KBOracleEscalateHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/workspace.kb-oracle-escalate", h.handle)
}

type kbEscalateReq struct {
	KBID        string `json:"kb_id"`
	WorkspaceID string `json:"workspace_id"`
}

type kbEscalateResp struct {
	OracleGuidePath  string `json:"oracle_guide_path"`
	RAGIndexed       bool   `json:"rag_indexed"`
	SemanticLinkID   string `json:"semantic_link_id,omitempty"`
	Warning          string `json:"warning,omitempty"`
}

func (h *KBOracleEscalateHandlers) handle(w http.ResponseWriter, r *http.Request) {
	var req kbEscalateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.KBID == "" || req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "kb_id and workspace_id are required")
		return
	}

	entry, err := h.deps.KB.Get(r.Context(), req.KBID)
	if err != nil {
		httputil.WriteError(w, kbErr(err), err.Error())
		return
	}

	// Validate escalation criteria.
	if entry.Status != kb.KBPublished {
		httputil.WriteError(w, http.StatusUnprocessableEntity, "entry must be published before escalation")
		return
	}
	if entry.Confidence < kb.OracleEscalationMinConfidence {
		httputil.WriteError(w, http.StatusUnprocessableEntity, fmt.Sprintf("confidence %.2f < %.2f required for escalation", entry.Confidence, kb.OracleEscalationMinConfidence))
		return
	}
	if entry.SuccessCount < kb.OracleEscalationMinSuccessCount {
		httputil.WriteError(w, http.StatusUnprocessableEntity, fmt.Sprintf("success_count %d < %d required for escalation", entry.SuccessCount, kb.OracleEscalationMinSuccessCount))
		return
	}
	if entry.NeedsReview {
		httputil.WriteError(w, http.StatusUnprocessableEntity, "entry flagged needs_review — resolve before escalation")
		return
	}

	slug := slugify(entry.Problem)
	guidePath := filepath.Join(h.deps.VaultDir, "docs", "oracle-guides", slug+".md")
	vaultRelative := "docs/oracle-guides/" + slug + ".md"

	// Re-escalation: if oracle_guide_path set but file deleted, clear and re-escalate.
	if entry.OracleGuidePath != "" {
		if _, statErr := os.Stat(filepath.Join(h.deps.VaultDir, entry.OracleGuidePath)); statErr == nil {
			httputil.WriteError(w, http.StatusConflict, "already_escalated: "+entry.OracleGuidePath)
			return
		}
		// File gone — clear and proceed.
		if clearErr := h.deps.KB.SetOracleGuidePath(r.Context(), req.KBID, ""); clearErr != nil {
			httputil.WriteError(w, http.StatusInternalServerError, clearErr.Error())
			return
		}
	}

	// Write oracle guide file.
	content := buildOracleGuide(entry, slug)
	if err := os.MkdirAll(filepath.Dir(guidePath), 0755); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "create oracle guide dir: "+err.Error())
		return
	}
	if err := os.WriteFile(guidePath, []byte(content), 0644); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "write oracle guide: "+err.Error())
		return
	}

	// Index in oracle namespace.
	indexed := false
	if h.deps.Rag != nil {
		doc := domrag.Document{ID: "oracle-" + slug, Text: content}
		if idxErr := h.deps.Rag.IndexOracle(r.Context(), doc); idxErr == nil {
			indexed = true
		}
	}

	// Stamp oracle_guide_path on KB entry.
	if err := h.deps.KB.SetOracleGuidePath(r.Context(), req.KBID, vaultRelative); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Create ESCALATED_TO semantic link.
	var linkID string
	if h.deps.Links != nil {
		link := &memory.SemanticLink{
			WorkspaceID: req.WorkspaceID,
			SourceType:  "kb_entry",
			SourceID:    req.KBID,
			TargetType:  "oracle_guide",
			TargetID:    vaultRelative,
			Kind:        "ESCALATED_TO",
			Weight:      1.0,
			CreatedAt:   time.Now().UTC(),
		}
		_ = h.deps.Links.Save(r.Context(), link)
		linkID = link.ID
	}

	resp := kbEscalateResp{OracleGuidePath: vaultRelative, RAGIndexed: indexed, SemanticLinkID: linkID}

	// Surface CONTRADICTS warning when the entry conflicts with an existing oracle guide.
	if h.deps.LinkReader != nil {
		links, _ := h.deps.LinkReader.ListBySource(r.Context(), req.WorkspaceID, "kb_entry", req.KBID)
		for _, l := range links {
			if l.Kind == "CONTRADICTS" {
				resp.Warning = "this entry CONTRADICTS oracle guide '" + l.TargetID + "' — review for consistency before publishing"
				break
			}
		}
	}

	httputil.WriteJSON(w, http.StatusOK, resp)
}

func buildOracleGuide(e kb.KBEntry, slug string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "---\nid: oracle-%s\nsource_kb_entry: %s\nescalated_at: %s\nconfidence_at_escalation: %.2f\n---\n\n",
		slug, e.ID, time.Now().UTC().Format("2006-01-02"), e.Confidence)
	fmt.Fprintf(&sb, "## Problema\n%s\n\n", e.Problem)
	fmt.Fprintf(&sb, "## Solução\n%s\n\n", e.Solution)
	if e.Context != "" {
		fmt.Fprintf(&sb, "## Quando Aplicar\n%s\n\n", e.Context)
	}
	if e.CounterConditions != "" {
		fmt.Fprintf(&sb, "## Quando NÃO Aplicar\n%s\n\n", e.CounterConditions)
	}
	if len(e.FailedAttempts) > 0 {
		sb.WriteString("## Tentativas que Falharam\n")
		for _, fa := range e.FailedAttempts {
			fmt.Fprintf(&sb, "- **%s**: %s\n", fa.Attempt, fa.TaughtUs)
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(s string) string {
	s = strings.ToLower(s)
	s = slugRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	runes := []rune(s)
	if len(runes) > 60 {
		s = string(runes[:60])
	}
	if s == "" {
		s = "oracle-guide"
	}
	return s
}
