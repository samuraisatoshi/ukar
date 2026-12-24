package raghttp

import (
	"github.com/samuraisatoshi/ukar/internal/domain/filemanager"
	"github.com/samuraisatoshi/ukar/internal/infra/fsconfine"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/wire"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"context"
	"errors"
	"io/fs"
	"math"
	"net/http"
	"path/filepath"
	"strings"
)

// SnippetRootsResolver gives the roots a request's workspace may read; a file
// ref is read only inside them. Satisfied by app/workspace.GroupRootsResolver.
type SnippetRootsResolver interface {
	RootsForWorkspace(ctx context.Context, workspaceID string) ([]string, error)
}

// RAGSnippetHandlers dispatches POST /tools/rag.snippet.
type RAGSnippetHandlers struct {
	svc   RAGService           // optional — nil disables topology lookup
	roots SnippetRootsResolver // optional — nil refuses ref reads
	refs  RefReader            // optional — nil refuses oracle refs
}

// NewRAGSnippetHandlers constructs the handler without topology lookup.
func NewRAGSnippetHandlers() *RAGSnippetHandlers { return &RAGSnippetHandlers{} }

// NewRAGSnippetHandlersWithTopology constructs the handler with RAG-backed topology lookup.
func NewRAGSnippetHandlersWithTopology(svc RAGService) *RAGSnippetHandlers {
	return &RAGSnippetHandlers{svc: svc}
}

// WithGroupRoots wires the workspace roots used to confine ref reads.
func (h *RAGSnippetHandlers) WithGroupRoots(r SnippetRootsResolver) *RAGSnippetHandlers {
	h.roots = r
	return h
}

// Register attaches the endpoint to mux.
func (h *RAGSnippetHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/rag.snippet", h.handleSnippet)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type ragSnippetReq struct {
	Path         string `json:"path"`
	StartLine    int    `json:"start_line"`
	EndLine      int    `json:"end_line"`
	ContextLines int    `json:"context_lines"`
	Ref          string `json:"ref,omitempty"`
	wire.Opts
}

type ragSnippetLine struct {
	Line int    `json:"line"`
	Text string `json:"text"`
}

type ragSnippetTopology struct {
	EntityFQN      string   `json:"entity_fqn,omitempty"`
	Kind           string   `json:"kind,omitempty"`
	BoundedContext string   `json:"bounded_context,omitempty"`
	Calls          []string `json:"calls,omitempty"`
	CalledBy       []string `json:"called_by,omitempty"`
}

type ragSnippetResp struct {
	Path         string              `json:"path"`
	Lines        []ragSnippetLine    `json:"lines"`
	ContextLines int                 `json:"context_lines"`
	Topology     *ragSnippetTopology `json:"topology,omitempty"`
}

// parseRef turns a ref:file ref into the path and range it names.
// Returns the HTTP status and message on failure (status 0 means ok).
func parseRef(req *ragSnippetReq) (int, string) {
	path, from, to, err := wire.ParseFileRef(req.Ref)
	if err != nil {
		return http.StatusBadRequest, err.Error()
	}
	req.Path, req.StartLine, req.EndLine = path, from, to
	return 0, ""
}

// snippetRoots gives the roots of the header workspace group. It fails closed: no
// header, no wired resolver or an unknown workspace gives no roots (no FILE_BASE_PATH).
func (h *RAGSnippetHandlers) snippetRoots(r *http.Request) ([]string, string) {
	wsID := strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
	if wsID == "" {
		return nil, "X-Ukar-Workspace header is required"
	}
	if h.roots == nil {
		return nil, "rag.snippet has no workspace roots wired"
	}
	roots, err := h.roots.RootsForWorkspace(r.Context(), wsID)
	if err != nil || len(roots) == 0 {
		return nil, "workspace " + wsID + " is unknown or has no roots to read from"
	}
	return roots, ""
}

// readLines reads lines 1..last of path through os.Root on its workspace root (links
// followed only inside it, size capped) and returns them split as strings.Split does.
func (h *RAGSnippetHandlers) readLines(r *http.Request, path string, last int) ([]string, int, string) {
	roots, msg := h.snippetRoots(r)
	if msg != "" {
		return nil, http.StatusBadRequest, msg
	}
	f, err := fsconfine.OpenRegular(roots, path, fsconfine.MaxReadBytes, filemanager.IsSensitive)
	if err != nil {
		status, msg := snippetOpenErr(path, err)
		return nil, status, msg
	}
	defer f.Close()
	raw, eof, err := fsconfine.ReadLineRange(f, 1, last)
	if err != nil {
		return nil, http.StatusInternalServerError, err.Error()
	}
	all := make([]string, 0, len(raw)+1)
	for _, l := range raw {
		all = append(all, strings.TrimSuffix(l, "\n"))
	}
	if eof && (len(raw) == 0 || strings.HasSuffix(raw[len(raw)-1], "\n")) {
		all = append(all, "") // strings.Split keeps the empty tail after a final "\n"
	}
	return all, 0, ""
}

// snippetOpenErr maps a confined-open error to the status and text rag.snippet returns.
func snippetOpenErr(path string, err error) (int, string) {
	switch {
	case errors.Is(err, fsconfine.ErrSensitive):
		return http.StatusForbidden, "reading '" + filepath.Base(path) + "' is blocked: sensitive file type"
	case errors.Is(err, fsconfine.ErrOutsideRoots):
		return http.StatusBadRequest, "invalid or unsafe path: " + filepath.Base(path) + " is outside the workspace roots"
	case errors.Is(err, fsconfine.ErrNotRegular):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, fsconfine.ErrTooLarge):
		return http.StatusRequestEntityTooLarge, err.Error()
	case errors.Is(err, fs.ErrNotExist):
		return http.StatusNotFound, "file not found: " + filepath.Base(path)
	}
	return http.StatusInternalServerError, err.Error()
}

// ── Handler ──────────────────────────────────────────────────────────────────

func (h *RAGSnippetHandlers) handleSnippet(w http.ResponseWriter, r *http.Request) {
	var req ragSnippetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	f, ok := wireFormat(w, req.Opts)
	if !ok {
		return
	}
	if id, isOracle := oracleRefID(req.Ref); isOracle {
		h.oracleSnippet(w, r, id, req, f)
		return
	}
	if req.Ref != "" {
		if status, msg := parseRef(&req); status != 0 {
			httputil.WriteError(w, status, msg)
			return
		}
	}
	if req.Path == "" {
		httputil.WriteError(w, http.StatusBadRequest, "path is required")
		return
	}
	if req.StartLine < 1 || req.EndLine < req.StartLine {
		httputil.WriteError(w, http.StatusBadRequest, "start_line must be ≥1 and ≤ end_line")
		return
	}
	ctx := req.ContextLines
	if ctx < 0 {
		ctx = 0
	}
	last := req.EndLine
	if ctx > 0 && last <= math.MaxInt-ctx {
		last += ctx
	}
	all, status, msg := h.readLines(r, req.Path, last)
	if status != 0 {
		httputil.WriteError(w, status, msg)
		return
	}
	total := len(all)

	from := req.StartLine - 1 - ctx
	if from < 0 {
		from = 0
	}
	to := req.EndLine - 1 + ctx
	if to >= total {
		to = total - 1
	}
	if req.StartLine-1 >= total {
		httputil.WriteError(w, http.StatusBadRequest, "start_line exceeds file length")
		return
	}
	if f != wire.FormatFull {
		wire.Write(w, http.StatusOK, buildSnippetBrief(req.Path, all[from:to+1], from+1, req.Opts), req.Fields)
		return
	}

	lines := make([]ragSnippetLine, 0, to-from+1)
	for i := from; i <= to; i++ {
		lines = append(lines, ragSnippetLine{Line: i + 1, Text: all[i]})
	}

	resp := ragSnippetResp{Path: req.Path, Lines: lines, ContextLines: ctx}

	// Best-effort topology lookup: search by filename, filter by source path.
	if h.svc != nil {
		if results, err := h.svc.Search(r.Context(), filepath.Base(req.Path), 10); err == nil {
			base := filepath.Base(req.Path)
			for _, res := range results {
				src := res.Chunk.Metadata["source"]
				if src == req.Path || strings.HasSuffix(req.Path, "/"+src) || strings.HasSuffix(src, "/"+base) {
					if res.Chunk.EntityFQN != "" || res.Chunk.Kind != "" || res.Chunk.BoundedContext != "" {
						resp.Topology = &ragSnippetTopology{
							EntityFQN:      res.Chunk.EntityFQN,
							Kind:           res.Chunk.Kind,
							BoundedContext: res.Chunk.BoundedContext,
							Calls:          res.Chunk.Calls,
							CalledBy:       res.Chunk.CalledBy,
						}
						break
					}
				}
			}
		}
	}

	httputil.WriteJSON(w, http.StatusOK, resp)
}
