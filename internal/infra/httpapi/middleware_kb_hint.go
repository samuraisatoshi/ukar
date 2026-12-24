package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"

	"gopkg.in/yaml.v3"
)

// errorPattern is a single pattern loaded from config/kb-error-patterns.yaml.
type errorPattern struct {
	ID            string `yaml:"id"`
	Regex         string `yaml:"regex"`
	QueryTemplate string `yaml:"query_template"`

	compiled *regexp.Regexp
}

// kbHintConfig holds all patterns loaded from YAML.
type kbHintConfig struct {
	Patterns []errorPattern `yaml:"patterns"`
}

const (
	repetitionThreshold = 3
	repetitionWindow    = 5 * time.Minute
)

// callEntry tracks how many times a session has called a specific tool path.
type callEntry struct {
	count     int
	firstSeen time.Time
}

// KBHintMiddleware wraps an HTTP handler: after the inner handler writes its
// response, if the response body matches a known error pattern, it performs an
// async kb_search (timeout 100ms) and re-writes the response with an injected
// "kb_hint" field. Only JSON responses are enriched. Non-JSON or non-error
// responses pass through unchanged.
//
// CD-1003: also tracks per-session tool-call repetition via X-Ukar-Session-ID.
// When the same mutating tool (edit/write/create/bash/delete/append) is called
// ≥repetitionThreshold times within repetitionWindow, a kb_hint is injected
// into the 200 success response to nudge the agent to consult KB.
type KBHintMiddleware struct {
	next     http.Handler
	patterns []errorPattern
	rag      *ragapp.Service
	ws       string // workspaceID for kb_search scope

	mu       sync.Mutex
	sessions map[string]map[string]*callEntry // sessionID → toolPath → entry
}

// NewKBHintMiddleware loads patterns from configPath and returns the middleware.
// Returns next unchanged when configPath is empty, patterns are unreadable, or
// rag is nil — fail-open, never blocks the server from starting.
func NewKBHintMiddleware(next http.Handler, rag *ragapp.Service, workspaceID, configPath string) http.Handler {
	if next == nil || rag == nil || configPath == "" {
		return next
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return next
	}
	var cfg kbHintConfig
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return next
	}
	patterns := make([]errorPattern, 0, len(cfg.Patterns))
	for _, p := range cfg.Patterns {
		re, err := regexp.Compile(p.Regex)
		if err != nil {
			continue
		}
		p.compiled = re
		patterns = append(patterns, p)
	}
	if len(patterns) == 0 {
		return next
	}
	return &KBHintMiddleware{
		next:     next,
		patterns: patterns,
		rag:      rag,
		ws:       workspaceID,
		sessions: make(map[string]map[string]*callEntry),
	}
}

// kbHintResult is injected into error responses when KB context is found.
type kbHintResult struct {
	Query         string               `json:"query_used"`
	ConfidenceMax float64              `json:"confidence_max"`
	Matches       []kbHintMatchSummary `json:"matches"`
}

type kbHintMatchSummary struct {
	EntryID    string  `json:"entry_id"`
	Title      string  `json:"title"`
	Confidence float32 `json:"confidence"`
}

func (m *KBHintMiddleware) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Only inspect POST responses: all MCP tool calls that can return errors are
	// POST. GET, SSE and streaming endpoints require http.Flusher/Hijacker —
	// never buffer them regardless of path.
	if r.Method != http.MethodPost {
		m.next.ServeHTTP(w, r)
		return
	}

	rec := &responseRecorder{ResponseWriter: w, buf: &bytes.Buffer{}, code: http.StatusOK}
	m.next.ServeHTTP(rec, r)

	body := rec.buf.Bytes()

	// Error path: pattern-match and inject kb_hint on 4xx/5xx (existing behaviour).
	if rec.code >= 400 {
		if len(body) > 0 {
			if query := m.matchPattern(string(body)); query != "" {
				if hint := m.searchHint(r.Context(), query); hint != nil {
					if enriched := injectHint(body, hint); enriched != nil {
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(rec.code)
						w.Write(enriched) //nolint:errcheck
						return
					}
				}
			}
		}
		w.WriteHeader(rec.code)
		w.Write(body) //nolint:errcheck
		return
	}

	// Success path (200): detect repetition loops and inject kb_hint when looping.
	// Only mutating tools (edit/write/create/bash/delete/append) are tracked to
	// avoid false positives on read-only queries.
	if rec.code == http.StatusOK && len(body) > 0 && isMutatingTool(r.URL.Path) {
		if sessionID := r.Header.Get("X-Ukar-Session-ID"); sessionID != "" {
			if m.recordCall(sessionID, r.URL.Path) {
				query := toolNameFromPath(r.URL.Path) + " loop repetição consultar kb workspace"
				if hint := m.searchHint(r.Context(), query); hint != nil {
					if enriched := injectHint(body, hint); enriched != nil {
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(rec.code)
						w.Write(enriched) //nolint:errcheck
						return
					}
				}
			}
		}
	}

	w.WriteHeader(rec.code)
	w.Write(body) //nolint:errcheck
}

// recordCall increments the call counter for (sessionID, path). Returns true
// exactly when count reaches repetitionThreshold (first crossing only).
// Lazy eviction: entries older than repetitionWindow are reset on access.
func (m *KBHintMiddleware) recordCall(sessionID, path string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	paths, ok := m.sessions[sessionID]
	if !ok {
		paths = make(map[string]*callEntry)
		m.sessions[sessionID] = paths
	}

	now := time.Now()
	entry, ok := paths[path]
	if !ok || now.Sub(entry.firstSeen) > repetitionWindow {
		paths[path] = &callEntry{count: 1, firstSeen: now}
		return false
	}
	entry.count++
	return entry.count == repetitionThreshold
}

// isMutatingTool returns true when the tool path modifies files or executes code.
func isMutatingTool(path string) bool {
	for _, kw := range []string{"edit", "write", "create", "bash", "delete", "append"} {
		if strings.Contains(path, kw) {
			return true
		}
	}
	return false
}

// toolNameFromPath extracts the tool name from "/tools/file_edit-symbol" → "file_edit-symbol".
func toolNameFromPath(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) > 0 {
		return parts[len(parts)-1]
	}
	return path
}

// injectHint inserts a kb_hint field into an existing JSON body.
// Returns nil when body is not valid JSON or marshalling fails (fail-open).
func injectHint(body []byte, hint *kbHintResult) []byte {
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil
	}
	payload["kb_hint"] = hint
	enriched, err := json.Marshal(payload)
	if err != nil {
		// Fail-open: the response goes out with no hint, but the error stays visible (CD-SEC-UI-ROUTES-TOKEN-BYPASS-T04).
		slog.Warn("kb hint: cannot marshal the body with the hint; the response has no hint", "err", err)
		return nil
	}
	return enriched
}

func (m *KBHintMiddleware) matchPattern(body string) string {
	for _, p := range m.patterns {
		if p.compiled.MatchString(body) {
			return p.QueryTemplate
		}
	}
	return ""
}

func (m *KBHintMiddleware) searchHint(ctx context.Context, query string) *kbHintResult {
	tctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()

	res, err := m.rag.SearchWithVaultHits(tctx, m.ws, query, 3)
	if err != nil || len(res.Results) == 0 {
		return nil
	}
	var maxConf float64
	matches := make([]kbHintMatchSummary, 0, len(res.Results))
	for _, r := range res.Results {
		conf := float64(r.Score)
		if conf < 0.60 {
			continue
		}
		if conf > maxConf {
			maxConf = conf
		}
		snippet := r.Chunk.Text
		if len([]rune(snippet)) > 80 {
			snippet = string([]rune(snippet)[:80]) + "..."
		}
		matches = append(matches, kbHintMatchSummary{
			EntryID:    r.Chunk.DocID,
			Title:      snippet,
			Confidence: r.Score,
		})
	}
	if len(matches) == 0 {
		return nil
	}
	return &kbHintResult{Query: query, ConfidenceMax: maxConf, Matches: matches}
}

// responseRecorder buffers the response body so the middleware can inspect it.
type responseRecorder struct {
	http.ResponseWriter
	buf  *bytes.Buffer
	code int
}

func (r *responseRecorder) WriteHeader(code int) { r.code = code }

func (r *responseRecorder) Write(b []byte) (int, error) {
	return r.buf.Write(b)
}
