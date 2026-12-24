// Package terminalhttp exposes console terminal sessions over HTTP: start Claude Code or OpenCode in a workspace's
// directory, type into it, resize it, watch its output and close it (CD-WEB-MC-TERMINAL-PANEL).
//
// A terminal is code execution as the user, so beyond the same-console guard that wraps these routes in the
// composition root, the handlers refuse anything but JSON POSTs, require the API token whenever one is configured
// (even from the loopback), never take the directory or the program from the request, and never log what was typed
// or shown.
package terminalhttp

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

const (
	// maxInputBytes caps one input message (keystrokes or a paste) after base64 decoding.
	maxInputBytes = 32 << 10
	// maxBodyBytes caps any request body of this API; the largest legitimate one is a base64-encoded input.
	maxBodyBytes     = 64 << 10
	defaultKeepAlive = 20 * time.Second

	unsupportedCode = "terminal_unsupported_platform"
)

// DirResolver returns the directory a workspace's terminal starts in. The composition root implements it from the
// workspace registry; the browser never supplies a path.
type DirResolver func(ctx context.Context, workspaceID string) (string, error)

// Handlers serves the terminal routes.
type Handlers struct {
	mgr       domainpty.TerminalPort
	dir       DirResolver
	token     string
	keepAlive time.Duration
	supported bool
}

// NewHandlers builds the handlers. token is the API token (empty when none is configured).
func NewHandlers(mgr domainpty.TerminalPort, dir DirResolver, token string) *Handlers {
	return &Handlers{mgr: mgr, dir: dir, token: token, keepAlive: defaultKeepAlive, supported: runtime.GOOS != "windows"}
}

// WithPlatformSupported overrides whether this operating system can host terminals (tests).
func (h *Handlers) WithPlatformSupported(ok bool) *Handlers {
	h.supported = ok
	return h
}

// WithKeepAlive overrides the interval of the comment lines that keep an idle stream open (tests).
func (h *Handlers) WithKeepAlive(d time.Duration) *Handlers {
	if d > 0 {
		h.keepAlive = d
	}
	return h
}

// Register adds the routes to mux.
func (h *Handlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/terminal.capabilities", h.post(h.handleCapabilities))
	mux.HandleFunc("POST /tools/terminal.session-start", h.post(h.handleStart))
	mux.HandleFunc("POST /tools/terminal.session-list", h.post(h.handleList))
	mux.HandleFunc("POST /tools/terminal.session-input", h.post(h.handleInput))
	mux.HandleFunc("POST /tools/terminal.session-resize", h.post(h.handleResize))
	mux.HandleFunc("POST /tools/terminal.session-close", h.post(h.handleClose))
	mux.HandleFunc("GET /tools/terminal.session-stream", h.get(h.handleStream))
}

// ---------------------------------------------------------------- request gates

func (h *Handlers) authorized(r *http.Request) bool {
	if h.token == "" {
		return true
	}
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(auth, "Bearer ")), []byte(h.token)) == 1
}

func isJSON(r *http.Request) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mediaType == "application/json"
}

func (h *Handlers) get(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.authorized(r) {
			httputil.WriteError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next(w, r)
	}
}

// post additionally requires a JSON body. A cross-site form can send text/plain without a preflight, so refusing
// every other content type closes that door even if the same-console guard were ever bypassed.
func (h *Handlers) post(next http.HandlerFunc) http.HandlerFunc {
	return h.get(func(w http.ResponseWriter, r *http.Request) {
		if !isJSON(r) {
			httputil.WriteError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
			return
		}
		next(w, r)
	})
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	return httputil.DecodeJSON(w, r, dst)
}

// fail maps a domain error to a status the console can show. 5xx detail never crosses the wire (see httputil).
func (h *Handlers) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domainpty.ErrSessionNotFound):
		httputil.WriteError(w, http.StatusNotFound, "terminal session not found")
	case errors.Is(err, workspace.ErrNotFound):
		httputil.WriteError(w, http.StatusNotFound, "workspace not found")
	case errors.Is(err, domainpty.ErrTerminalProfileUnknown):
		httputil.WriteError(w, http.StatusBadRequest, "unknown terminal profile")
	case errors.Is(err, domainpty.ErrTerminalLimit):
		httputil.WriteError(w, http.StatusTooManyRequests, "too many terminals are running; close one first")
	case errors.Is(err, domainpty.ErrTerminalDir):
		httputil.WriteError(w, http.StatusUnprocessableEntity, "the workspace directory is not available on this machine")
	case errors.Is(err, domainpty.ErrTerminalUnsupported):
		h.unsupported(w)
	default:
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
	}
}

// unsupported answers 501 with a readable message and a stable code. It bypasses httputil.WriteError, which would
// replace every 5xx message with "internal error".
func (h *Handlers) unsupported(w http.ResponseWriter) {
	httputil.WriteJSON(w, http.StatusNotImplemented, map[string]string{
		"error": "Terminals are not supported on Windows yet",
		"code":  unsupportedCode,
	})
}

// ---------------------------------------------------------------- JSON shapes

type sessionJSON struct {
	ID           string `json:"id"`
	WorkspaceID  string `json:"workspace_id"`
	Profile      string `json:"profile"`
	Rows         uint16 `json:"rows"`
	Cols         uint16 `json:"cols"`
	CreatedAt    string `json:"created_at"`
	LastActivity string `json:"last_activity"`
	Running      bool   `json:"running"`
}

func toJSON(s domainpty.TerminalSession) sessionJSON {
	return sessionJSON{
		ID: s.ID, WorkspaceID: s.WorkspaceID, Profile: string(s.Profile), Rows: s.Rows, Cols: s.Cols,
		CreatedAt: s.CreatedAt.UTC().Format(time.RFC3339), LastActivity: s.LastActivity.UTC().Format(time.RFC3339), Running: s.Running,
	}
}

// ---------------------------------------------------------------- handlers

func (h *Handlers) handleCapabilities(w http.ResponseWriter, _ *http.Request) {
	profiles := make([]string, 0, 2)
	for _, p := range h.mgr.TerminalProfiles() {
		profiles = append(profiles, string(p))
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"supported":       h.supported,
		"profiles":        profiles,
		"max_input_bytes": maxInputBytes,
	})
}

type startReq struct {
	WorkspaceID string `json:"workspace_id"`
	Profile     string `json:"profile"`
	Rows        uint16 `json:"rows"`
	Cols        uint16 `json:"cols"`
}

func (h *Handlers) handleStart(w http.ResponseWriter, r *http.Request) {
	var req startReq
	if !decode(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if req.Profile == "" {
		httputil.WriteError(w, http.StatusBadRequest, "profile is required")
		return
	}
	if !h.supported {
		h.unsupported(w)
		return
	}
	// The directory comes from the workspace registry and the program from the profile table: nothing else in the
	// request can influence what runs or where.
	dir, err := h.dir(r.Context(), req.WorkspaceID)
	if err != nil {
		h.fail(w, err)
		return
	}
	session, err := h.mgr.StartTerminal(r.Context(), domainpty.TerminalStartRequest{
		WorkspaceID: req.WorkspaceID, Profile: domainpty.TerminalProfile(req.Profile), Dir: dir, Rows: req.Rows, Cols: req.Cols,
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, toJSON(session))
}

func (h *Handlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspace_id"`
	}
	if !decode(w, r, &req) {
		return
	}
	listed, err := h.mgr.ListTerminals(r.Context(), req.WorkspaceID)
	if err != nil {
		h.fail(w, err)
		return
	}
	sessions := make([]sessionJSON, 0, len(listed))
	for _, s := range listed {
		sessions = append(sessions, toJSON(s))
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (h *Handlers) handleInput(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID   string `json:"id"`
		Data string `json:"data"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.ID == "" || req.Data == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and data are required")
		return
	}
	if len(req.Data) > base64.StdEncoding.EncodedLen(maxInputBytes) {
		httputil.WriteError(w, http.StatusRequestEntityTooLarge, "input too large")
		return
	}
	// Keystrokes and pastes are arbitrary bytes (control sequences, non-UTF-8), so they travel as base64.
	data, err := base64.StdEncoding.DecodeString(req.Data)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "data must be base64")
		return
	}
	if len(data) > maxInputBytes {
		httputil.WriteError(w, http.StatusRequestEntityTooLarge, "input too large")
		return
	}
	if err := h.mgr.TerminalInput(r.Context(), req.ID, data); err != nil {
		if errors.Is(err, domainpty.ErrSessionNotFound) {
			h.fail(w, err)
			return
		}
		// The error text is deliberately not forwarded or logged: it is about the program, not the request.
		httputil.WriteError(w, http.StatusConflict, "the terminal is not accepting input; its program may have exited")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handlers) handleResize(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID   string `json:"id"`
		Rows int    `json:"rows"`
		Cols int    `json:"cols"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.ID == "" || req.Rows < 1 || req.Rows > 65535 || req.Cols < 1 || req.Cols > 65535 {
		httputil.WriteError(w, http.StatusBadRequest, "id, rows and cols are required (1 to 65535)")
		return
	}
	if err := h.mgr.ResizeTerminal(r.Context(), req.ID, uint16(req.Rows), uint16(req.Cols)); err != nil {
		h.fail(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handlers) handleClose(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	if err := h.mgr.CloseTerminal(r.Context(), req.ID); err != nil {
		h.fail(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------- stream

// resumeOffset is where the client wants the output to continue from: the from query parameter, else the
// Last-Event-ID header a reconnecting EventSource sends, else the start. Anything unparseable or negative means the
// start.
func resumeOffset(r *http.Request) int64 {
	if v := r.URL.Query().Get("from"); v != "" {
		return parseOffset(v)
	}
	return parseOffset(r.Header.Get("Last-Event-ID"))
}

func parseOffset(s string) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// writeEvent writes one server-sent event. id is the offset to resume from once the event has been applied.
func writeEvent(w io.Writer, flusher http.Flusher, name string, id int64, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\nid: %d\ndata: %s\n\n", name, id, body); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

// handleStream sends the scrollback from the requested offset as one "replay" event, then every chunk of live output
// as an "output" event, in order and without gaps. It ends with "end" when the program exited, or with "lagged" when
// the client fell too far behind, which carries the offset to reconnect from. The token travels in the
// Authorization header only: a URL would leak it into logs.
func (h *Handlers) handleStream(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		httputil.WriteError(w, http.StatusInternalServerError, "streaming is not supported by this connection")
		return
	}
	stream, err := h.mgr.AttachTerminal(r.Context(), id, resumeOffset(r))
	if err != nil {
		h.fail(w, err)
		return
	}
	defer stream.Detach()

	// A stream outlives any server write timeout.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	hdr := w.Header()
	hdr.Set("Content-Type", "text/event-stream")
	hdr.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	next := stream.ReplayFrom + int64(len(stream.Replay))
	if err := writeEvent(w, flusher, "replay", next, map[string]any{
		"from": stream.ReplayFrom, "truncated": stream.Truncated, "data": base64.StdEncoding.EncodeToString(stream.Replay),
	}); err != nil {
		return
	}

	keepAlive := time.NewTicker(h.keepAlive)
	defer keepAlive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case chunk, open := <-stream.Live:
			if !open {
				// Ended is closed before Live on an exit, so open here means the client fell behind.
				select {
				case <-stream.Ended:
					_ = writeEvent(w, flusher, "end", next, map[string]string{"reason": "exited"})
				default:
					_ = writeEvent(w, flusher, "lagged", next, map[string]int64{"next": next})
				}
				return
			}
			next = chunk.Offset + int64(len(chunk.Data))
			if err := writeEvent(w, flusher, "output", next, map[string]any{
				"offset": chunk.Offset, "data": base64.StdEncoding.EncodeToString(chunk.Data),
			}); err != nil {
				return
			}
		case <-keepAlive.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
