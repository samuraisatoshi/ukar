package webui

import (
	"encoding/base64"
	"fmt"
	"html/template"
	"net/http"
	"regexp"
	"time"

	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
	infrapty "github.com/samuraisatoshi/ukar/internal/infra/pty"
)

// uuidRE validates session IDs — OWASP A03: prevent path/query injection.
var uuidRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// PTYUIHandlers serves the /ui/pty/* and /ui/api/pty/* sub-trees.
// It manages its own in-memory session pool, independent of the MCP tool API.
type PTYUIHandlers struct {
	mgr  domainpty.SessionManagerPort
	tmpl *template.Template
}

// ptySessionView is the template-safe representation of a PTY session.
type ptySessionView struct {
	ID      string
	ShortID string
	Command string
	Status  string
}

// ptyPageData is the template context shared by the page and partial renders.
type ptyPageData struct {
	Sessions  []ptySessionView
	ActiveID  string // non-empty when a session page is active
	SessionID string // full ID for the xterm-container data attribute
	ShortID   string // first 8 chars for the page title
}

// newPTYUIHandlers constructs PTYUIHandlers with a fresh session manager.
func newPTYUIHandlers() *PTYUIHandlers {
	ptyFuncs := template.FuncMap{
		"inc": func(i int) int { return i + 1 },
		"dec": func(i int) int { return i - 1 },
	}
	tmpl := template.Must(
		template.New("pty.html").Funcs(ptyFuncs).ParseFS(templateFS, "templates/pty.html"),
	)
	return &PTYUIHandlers{
		mgr:  infrapty.NewInMemorySessionManager(),
		tmpl: tmpl,
	}
}

// Register attaches PTY UI routes to mux.
func (h *PTYUIHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /ui/pty", h.withPTYHeaders(h.handlePTYIndex))
	mux.HandleFunc("GET /ui/pty/{session_id}", h.withPTYHeaders(h.handlePTYSession))
	// SSE endpoint: no HTML headers, different Content-Type
	mux.HandleFunc("GET /ui/pty/{session_id}/stream", h.handlePTYStream)
	mux.HandleFunc("GET /ui/api/pty/sessions-partial", h.withPTYHeaders(h.handleSessionsPartial))
	mux.HandleFunc("POST /ui/api/pty/sessions", h.withPTYHeaders(h.handleSessionStart))
	mux.HandleFunc("DELETE /ui/api/pty/sessions/{session_id}", h.withPTYHeaders(h.handleSessionClose))
}

// withPTYHeaders adds OWASP A05 security headers appropriate for the terminal UI.
// style-src includes 'unsafe-inline' because xterm.js uses CSSStyleSheet.insertRule().
func (h *PTYUIHandlers) withPTYHeaders(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; "+
				"script-src 'self'; "+
				"style-src 'self' 'unsafe-inline'; "+
				"font-src 'self' data:")
		next(w, r)
	}
}

// handlePTYIndex renders the PTY landing page (session list + launch form).
func (h *PTYUIHandlers) handlePTYIndex(w http.ResponseWriter, r *http.Request) {
	sessions, err := h.mgr.List(r.Context(), "")
	if err != nil {
		http.Error(w, "failed to list sessions", http.StatusInternalServerError)
		return
	}
	h.renderPage(w, ptyPageData{Sessions: toViews(sessions)})
}

// handlePTYSession renders the terminal viewer for an active session.
func (h *PTYUIHandlers) handlePTYSession(w http.ResponseWriter, r *http.Request) {
	sid := r.PathValue("session_id")
	if !uuidRE.MatchString(sid) {
		http.Error(w, "invalid session_id", http.StatusBadRequest)
		return
	}
	sessions, _ := h.mgr.List(r.Context(), "")
	short := sid
	if len(short) > 8 {
		short = short[:8]
	}
	h.renderPage(w, ptyPageData{
		Sessions:  toViews(sessions),
		ActiveID:  sid,
		SessionID: sid,
		ShortID:   short,
	})
}

// handlePTYStream is the SSE endpoint streaming raw PTY output to xterm.js.
// Data is base64-encoded to safely carry binary VT100 bytes over text/event-stream.
func (h *PTYUIHandlers) handlePTYStream(w http.ResponseWriter, r *http.Request) {
	sid := r.PathValue("session_id")
	if !uuidRE.MatchString(sid) {
		http.Error(w, "invalid session_id", http.StatusBadRequest)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no") // disable nginx buffering

	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			out, err := h.mgr.Read(ctx, sid)
			if err != nil {
				// Session closed or not found — signal client.
				fmt.Fprintf(w, "event: close\ndata: session ended\n\n")
				flusher.Flush()
				return
			}
			if out == "" {
				continue
			}
			// Encode raw PTY bytes as base64 to avoid SSE frame-break on newlines.
			encoded := base64.StdEncoding.EncodeToString([]byte(out))
			fmt.Fprintf(w, "data: %s\n\n", encoded)
			flusher.Flush()
		}
	}
}

// handleSessionsPartial returns just the "session-list" template fragment for htmx.
func (h *PTYUIHandlers) handleSessionsPartial(w http.ResponseWriter, r *http.Request) {
	active := r.URL.Query().Get("active")
	sessions, _ := h.mgr.List(r.Context(), "")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.ExecuteTemplate(w, "session-list", ptyPageData{
		Sessions: toViews(sessions),
		ActiveID: active,
	}); err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
	}
}

// handleSessionStart starts a new PTY session and redirects to its viewer.
func (h *PTYUIHandlers) handleSessionStart(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	cmd := r.FormValue("command")
	if cmd == "" {
		cmd = "bash"
	}
	// Domain layer enforces the AllowedCommands allowlist — returns error if disallowed.
	id, err := h.mgr.Start(r.Context(), "", cmd, "", "", 0)

	if err != nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintf(w, `<span class="text-red-400 text-sm">%s</span>`,
			template.HTMLEscapeString(err.Error()))
		return
	}
	// HX-Redirect navigates the full page to the new session terminal.
	w.Header().Set("HX-Redirect", "/ui/pty/"+id)
	w.WriteHeader(http.StatusOK)
}

// handleSessionClose closes a PTY session and redirects to the PTY index.
func (h *PTYUIHandlers) handleSessionClose(w http.ResponseWriter, r *http.Request) {
	sid := r.PathValue("session_id")
	if !uuidRE.MatchString(sid) {
		http.Error(w, "invalid session_id", http.StatusBadRequest)
		return
	}
	_ = h.mgr.Close(r.Context(), sid) // ignore ErrSessionNotFound — idempotent
	w.Header().Set("HX-Redirect", "/ui/pty")
	w.WriteHeader(http.StatusOK)
}

// renderPage executes the top-level pty.html template.
func (h *PTYUIHandlers) renderPage(w http.ResponseWriter, data ptyPageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpl.Execute(w, data); err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
	}
}

// toViews converts domain sessions to template-safe views with a short ID.
func toViews(sessions []domainpty.PTYSession) []ptySessionView {
	views := make([]ptySessionView, len(sessions))
	for i, s := range sessions {
		short := s.ID
		if len(short) > 8 {
			short = short[:8]
		}
		views[i] = ptySessionView{
			ID:      s.ID,
			ShortID: short,
			Command: s.Command,
			Status:  string(s.Status),
		}
	}
	return views
}
