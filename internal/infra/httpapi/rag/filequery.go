package raghttp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/prompts"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

const (
	fileQueryOllamaDefault = "http://localhost:11434/api/generate"
	fileQueryRagThreshold  = float32(0.65)
	fileQueryMaxLines      = 200
	fileQueryOllamaTimeout = 60 * time.Second
)

// FileQueryHandlers dispatches POST /tools/file.query.
type FileQueryHandlers struct {
	svc           RAGService
	ollamaURL     string
	modelResolver func() (string, error)
	completer     func(ctx context.Context, prompt string) (string, error)
	httpClient    *http.Client
}

// WithModelResolver injects a config-driven model resolver from the composition root.
func (h *FileQueryHandlers) WithModelResolver(fn func() (string, error)) *FileQueryHandlers {
	h.modelResolver = fn
	return h
}

// WithCompleter injects any declarative completion function (non-Ollama protocols included).
func (h *FileQueryHandlers) WithCompleter(fn func(ctx context.Context, prompt string) (string, error)) *FileQueryHandlers {
	h.completer = fn
	return h
}

// NewFileQueryHandlers constructs the handler.
func NewFileQueryHandlers(svc RAGService, ollamaURL string) *FileQueryHandlers {
	if ollamaURL == "" {
		ollamaURL = fileQueryOllamaDefault
	}
	return &FileQueryHandlers{
		svc:        svc,
		ollamaURL:  ollamaURL,
		httpClient: &http.Client{Timeout: fileQueryOllamaTimeout},
	}
}

// Register attaches the endpoint to mux.
func (h *FileQueryHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/file.query", h.handle)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type fileQueryReq struct {
	Path        string `json:"path"`
	Prompt      string `json:"prompt"`
	WorkspaceID string `json:"workspace_id"`
	K           int    `json:"k"`
}

type fileQuerySourceLine struct {
	Line    int    `json:"line"`
	Content string `json:"content"`
}

type fileQueryResp struct {
	Answer      string                `json:"answer"`
	SourceLines []fileQuerySourceLine `json:"source_lines"`
	Method      string                `json:"method"` // "rag" | "ollama" | "read"
	Confidence  float32               `json:"confidence"`
}

// ── Handler ──────────────────────────────────────────────────────────────────

func (h *FileQueryHandlers) handle(w http.ResponseWriter, r *http.Request) {
	var req fileQueryReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.Contains(req.Path, "..") {
		httputil.WriteError(w, http.StatusBadRequest, "invalid path")
		return
	}
	if req.Path == "" {
		httputil.WriteError(w, http.StatusBadRequest, "path is required")
		return
	}
	if req.Prompt == "" {
		httputil.WriteError(w, http.StatusBadRequest, "prompt is required")
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = effectiveWS(r)
	}
	k := req.K
	if k <= 0 {
		k = 5
	}

	// ── Tier 1: RAG ─────────────────────────────────────────────────────────
	results, _, stale, err := h.svc.SearchByFile(r.Context(), req.WorkspaceID, req.Path, req.Prompt, k)
	if err == nil && !stale && len(results) > 0 && results[0].Score >= fileQueryRagThreshold {
		var sb strings.Builder
		var srcLines []fileQuerySourceLine
		for _, res := range results {
			sb.WriteString(res.Chunk.Text)
			sb.WriteString("\n")
			if ls := res.Chunk.Metadata["line_start"]; ls != "" {
				srcLines = append(srcLines, fileQuerySourceLine{Content: res.Chunk.Text})
			}
		}
		httputil.WriteJSON(w, http.StatusOK, fileQueryResp{
			Answer:      strings.TrimSpace(sb.String()),
			SourceLines: srcLines,
			Method:      "rag",
			Confidence:  results[0].Score,
		})
		return
	}

	// ── Tier 2: Ollama ───────────────────────────────────────────────────────
	fileBytes, readErr := os.ReadFile(req.Path) //nolint:gosec
	if readErr == nil {
		content := truncateLines(string(fileBytes), fileQueryMaxLines)
		answer, ollamaErr := h.callOllama(r.Context(), req.Prompt, req.Path, content)
		if ollamaErr == nil {
			srcLines := extractMatchingLines(string(fileBytes), req.Prompt, 5)
			httputil.WriteJSON(w, http.StatusOK, fileQueryResp{
				Answer:      answer,
				SourceLines: srcLines,
				Method:      "ollama",
				Confidence:  0.7,
			})
			return
		}
	}

	// ── Tier 3: file.read partial ────────────────────────────────────────────
	if readErr != nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, fmt.Sprintf("cannot read file: %v", readErr))
		return
	}
	lines := readFirstNLines(string(fileBytes), fileQueryMaxLines)
	srcLines := make([]fileQuerySourceLine, 0, len(lines))
	for i, l := range lines {
		srcLines = append(srcLines, fileQuerySourceLine{Line: i + 1, Content: l})
	}
	httputil.WriteJSON(w, http.StatusOK, fileQueryResp{
		Answer:      strings.Join(lines, "\n"),
		SourceLines: srcLines,
		Method:      "read",
		Confidence:  0.3,
	})
}

// ── Ollama client ─────────────────────────────────────────────────────────────

type ollamaGenerateReq struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
	Stream bool   `json:"stream"`
}

type ollamaGenerateResp struct {
	Response string `json:"response"`
}

func (h *FileQueryHandlers) callOllama(ctx context.Context, prompt, path, content string) (string, error) {
	rendered, renderErr := prompts.DefaultRegistry.Render("filequery/ollama", map[string]any{
		"Path": path, "Content": content, "Question": prompt,
	})
	var full string
	if renderErr == nil && rendered.User != "" {
		full = rendered.User
	} else {
		full = fmt.Sprintf("File: %s\n\n```\n%s\n```\n\nQuestion: %s\n\nAnswer concisely:", path, content, prompt)
	}
	if h.completer != nil {
		out, err := h.completer(ctx, full)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(out), nil
	}
	if h.modelResolver == nil {
		return "", errors.New("file.query: model is not configured (set roles.file_query.model in config/ai-providers.yaml)")
	}
	modelName, err := h.modelResolver()
	if err != nil {
		return "", err
	}
	body, _ := json.Marshal(ollamaGenerateReq{Model: modelName, Prompt: full, Stream: false})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.ollamaURL, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := h.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ollama returned HTTP %d", resp.StatusCode)
	}
	var out ollamaGenerateResp
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	return strings.TrimSpace(out.Response), nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

func truncateLines(content string, max int) string {
	lines := strings.Split(content, "\n")
	if len(lines) <= max {
		return content
	}
	return strings.Join(lines[:max], "\n")
}

func readFirstNLines(content string, n int) []string {
	sc := bufio.NewScanner(strings.NewReader(content))
	var out []string
	for sc.Scan() && len(out) < n {
		out = append(out, sc.Text())
	}
	return out
}

func extractMatchingLines(content, query string, max int) []fileQuerySourceLine {
	lower := strings.ToLower(query)
	words := strings.Fields(lower)
	var out []fileQuerySourceLine
	sc := bufio.NewScanner(strings.NewReader(content))
	lineNum := 0
	for sc.Scan() && len(out) < max {
		lineNum++
		line := sc.Text()
		lineLower := strings.ToLower(line)
		for _, w := range words {
			if strings.Contains(lineLower, w) {
				out = append(out, fileQuerySourceLine{Line: lineNum, Content: strings.TrimSpace(line)})
				break
			}
		}
	}
	return out
}
