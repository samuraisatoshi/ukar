package raghttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"bufio"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/lsp"
)

// lspPosition is a line+character cursor per LSP spec (both 1-based in our API).
type lspPosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// lspRange is a [start, end) span per LSP spec.
type lspRange struct {
	Start lspPosition `json:"start"`
	End   lspPosition `json:"end"`
}

// lspLocation is a URI + range per LSP spec.
type lspLocation struct {
	URI   string   `json:"uri"`
	Range lspRange `json:"range"`
}

// LspHandlers dispatches POST /tools/lsp.* requests.
// All operations are stateless — no repository required.
type LspHandlers struct{}

// NewLspHandlers constructs LspHandlers.
func NewLspHandlers() *LspHandlers { return &LspHandlers{} }

// Register attaches every lsp endpoint to mux.
func (h *LspHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/lsp.document-symbols", h.handleDocumentSymbols)
	mux.HandleFunc("POST /tools/lsp.find-references", h.handleFindReferences)
	mux.HandleFunc("POST /tools/lsp.goto-definition", h.handleGotoDefinition)
	mux.HandleFunc("POST /tools/lsp.workspace-symbols", h.handleWorkspaceSymbols)
}

// ── Request DTOs ──────────────────────────────────────────────────────

type lspDocumentSymbolsReq struct {
	FilePath string `json:"file_path"`
}

type lspFindReferencesReq struct {
	Symbol    string `json:"symbol,omitempty"`
	FilePath  string `json:"file_path"`
	Line      int    `json:"line,omitempty"`
	Character int    `json:"character,omitempty"`
}

type lspFindReferencesResp struct {
	Symbol     string        `json:"symbol"`
	References []lspLocation `json:"references"`
	Count      int           `json:"count"`
}

type lspGotoDefinitionReq struct {
	Symbol    string `json:"symbol,omitempty"`
	FilePath  string `json:"file_path"`
	Line      int    `json:"line,omitempty"`
	Character int    `json:"character,omitempty"`
}

type lspGotoDefinitionResp struct {
	Symbol   string       `json:"symbol"`
	Found    bool         `json:"found"`
	Location *lspLocation `json:"location,omitempty"`
}

type lspWorkspaceSymbolsReq struct {
	Query         string `json:"query"`
	WorkspaceRoot string `json:"workspace_root"`
}

// ── Handlers ──────────────────────────────────────────────────────────

func (h *LspHandlers) handleDocumentSymbols(w http.ResponseWriter, r *http.Request) {
	var req lspDocumentSymbolsReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.Contains(req.FilePath, "..") {
		httputil.WriteError(w, http.StatusBadRequest, "invalid file_path")
		return
	}
	if strings.TrimSpace(req.FilePath) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "file_path is required")
		return
	}
	result, err := lsp.DocumentSymbols(r.Context(), req.FilePath)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *LspHandlers) handleFindReferences(w http.ResponseWriter, r *http.Request) {
	var req lspFindReferencesReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.Contains(req.FilePath, "..") {
		httputil.WriteError(w, http.StatusBadRequest, "invalid file_path")
		return
	}
	if strings.TrimSpace(req.FilePath) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "file_path is required")
		return
	}
	sym := strings.TrimSpace(req.Symbol)
	if sym == "" {
		if req.Line == 0 {
			httputil.WriteError(w, http.StatusBadRequest, "symbol or line+character is required")
			return
		}
		resolved, err := resolveSymbolAtPosition(req.FilePath, req.Line, req.Character)
		if err != nil {
			httputil.WriteError(w, http.StatusUnprocessableEntity, fmt.Sprintf("resolve position: %v", err))
			return
		}
		sym = resolved
	}
	result, err := lsp.FindReferences(r.Context(), sym, req.FilePath)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	locs := make([]lspLocation, 0, len(result.References))
	for _, ref := range result.References {
		end := lspPosition{Line: ref.Line, Character: len(ref.Context)}
		locs = append(locs, lspLocation{
			URI:   "file://" + ref.File,
			Range: lspRange{Start: lspPosition{Line: ref.Line, Character: 0}, End: end},
		})
	}
	httputil.WriteJSON(w, http.StatusOK, lspFindReferencesResp{Symbol: sym, References: locs, Count: len(locs)})
}

func (h *LspHandlers) handleGotoDefinition(w http.ResponseWriter, r *http.Request) {
	var req lspGotoDefinitionReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.Contains(req.FilePath, "..") {
		httputil.WriteError(w, http.StatusBadRequest, "invalid file_path")
		return
	}
	if strings.TrimSpace(req.FilePath) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "file_path is required")
		return
	}
	sym := strings.TrimSpace(req.Symbol)
	if sym == "" {
		if req.Line == 0 {
			httputil.WriteError(w, http.StatusBadRequest, "symbol or line+character is required")
			return
		}
		resolved, err := resolveSymbolAtPosition(req.FilePath, req.Line, req.Character)
		if err != nil {
			httputil.WriteError(w, http.StatusUnprocessableEntity, fmt.Sprintf("resolve position: %v", err))
			return
		}
		sym = resolved
	}
	result, err := lsp.GotoDefinition(r.Context(), sym, req.FilePath)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	resp := lspGotoDefinitionResp{Symbol: sym, Found: result.Found}
	if result.Found && result.Definition != nil {
		def := result.Definition
		resp.Location = &lspLocation{
			URI: "file://" + def.File,
			Range: lspRange{
				Start: lspPosition{Line: def.Line, Character: 0},
				End:   lspPosition{Line: def.Line, Character: len(def.Preview)},
			},
		}
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

func (h *LspHandlers) handleWorkspaceSymbols(w http.ResponseWriter, r *http.Request) {
	var req lspWorkspaceSymbolsReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.Contains(req.WorkspaceRoot, "..") {
		httputil.WriteError(w, http.StatusBadRequest, "invalid workspace_root")
		return
	}
	if strings.TrimSpace(req.WorkspaceRoot) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_root is required")
		return
	}
	result, err := lsp.WorkspaceSymbols(r.Context(), req.Query, req.WorkspaceRoot)
	if err != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

// ── position helpers ──────────────────────────────────────────────────

// resolveSymbolAtPosition reads filePath and extracts the identifier word
// at the given 1-based line and 0-based character offset.
func resolveSymbolAtPosition(filePath string, line, char int) (string, error) {
	f, err := os.Open(filePath) //nolint:gosec
	if err != nil {
		return "", err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	cur := 0
	for sc.Scan() {
		cur++
		if cur == line {
			l := sc.Text()
			if char < 0 {
				char = 0
			}
			if char >= len(l) {
				char = len(l) - 1
			}
			start, end := char, char
			for start > 0 && isLSPIdentChar(l[start-1]) {
				start--
			}
			for end < len(l) && isLSPIdentChar(l[end]) {
				end++
			}
			word := l[start:end]
			if word == "" {
				return "", fmt.Errorf("no identifier at line %d character %d", line, char)
			}
			return word, nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("line %d out of range in %s", line, filePath)
}

func isLSPIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}
