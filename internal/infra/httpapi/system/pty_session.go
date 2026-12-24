package syshttp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// PtySessionHandlers exposes interactive PTY session tools over HTTP.
type PtySessionHandlers struct {
	mgr        domainpty.SessionManagerPort
	summarizer domainpty.PTYSummarizerPort // nil-safe: summarize requests return raw only when absent
}

func NewPtySessionHandlers(mgr domainpty.SessionManagerPort, summarizer domainpty.PTYSummarizerPort) *PtySessionHandlers {
	return &PtySessionHandlers{mgr: mgr, summarizer: summarizer}
}

func (h *PtySessionHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/pty.session-start", h.handleStart)
	mux.HandleFunc("POST /tools/pty.session-write", h.handleWrite)
	mux.HandleFunc("POST /tools/pty.session-read", h.handleRead)
	mux.HandleFunc("POST /tools/pty.session-close", h.handleClose)
	mux.HandleFunc("POST /tools/pty.session-list", h.handleList)
}

func ptyCallerWorkspace(r *http.Request) string {
	return strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
}

func (h *PtySessionHandlers) authorizeSession(ctx context.Context, callerWS, sessionID string) (*domainpty.PTYSession, int, string) {
	if callerWS == "" {
		return nil, http.StatusBadRequest, "workspace not resolved: X-Ukar-Workspace is required"
	}
	sess, err := h.mgr.Get(ctx, sessionID)
	if err != nil {
		if errors.Is(err, domainpty.ErrSessionNotFound) {
			return nil, http.StatusNotFound, err.Error()
		}
		return nil, http.StatusBadRequest, err.Error()
	}
	if !strings.EqualFold(strings.TrimSpace(sess.WorkspaceID), callerWS) {
		return nil, http.StatusForbidden, fmt.Sprintf("workspace isolation: session %q does not belong to workspace %q", sessionID, callerWS)
	}
	return sess, 0, ""
}

type ptyStartReq struct {
	WorkspaceID    string `json:"workspace_id"`
	Command        string `json:"command"`
	Context        string `json:"context"`
	ExpectedResult string `json:"expected_result"`
	TTLMinutes     int    `json:"ttl_minutes"` // 0 = use global default
}

func (h *PtySessionHandlers) handleStart(w http.ResponseWriter, r *http.Request) {
	callerWS := ptyCallerWorkspace(r)
	if callerWS == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace not resolved: X-Ukar-Workspace is required")
		return
	}
	var req ptyStartReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if reqWS := strings.TrimSpace(req.WorkspaceID); reqWS != "" && !strings.EqualFold(reqWS, callerWS) {
		httputil.WriteError(w, http.StatusForbidden, fmt.Sprintf("workspace isolation: workspace_id %q does not match caller workspace %q", reqWS, callerWS))
		return
	}
	if req.Command == "" {
		httputil.WriteError(w, http.StatusBadRequest, "command is required")
		return
	}
	var ttl time.Duration
	if req.TTLMinutes > 0 {
		ttl = time.Duration(req.TTLMinutes) * time.Minute
	}
	id, err := h.mgr.Start(r.Context(), callerWS, req.Command, req.Context, req.ExpectedResult, ttl)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"session_id": id})
}

type ptyWriteReq struct {
	SessionID string `json:"session_id"`
	Data      string `json:"data"`
}

func (h *PtySessionHandlers) handleWrite(w http.ResponseWriter, r *http.Request) {
	callerWS := ptyCallerWorkspace(r)
	if callerWS == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace not resolved: X-Ukar-Workspace is required")
		return
	}
	var req ptyWriteReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.SessionID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "session_id is required")
		return
	}
	if _, status, msg := h.authorizeSession(r.Context(), callerWS, req.SessionID); status != 0 {
		httputil.WriteError(w, status, msg)
		return
	}
	if err := h.mgr.Write(r.Context(), req.SessionID, req.Data); err != nil {
		httputil.WriteError(w, ptyErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

type ptyReadReq struct {
	SessionID string `json:"session_id"`
	Summarize bool   `json:"summarize"`
}

func (h *PtySessionHandlers) handleRead(w http.ResponseWriter, r *http.Request) {
	callerWS := ptyCallerWorkspace(r)
	if callerWS == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace not resolved: X-Ukar-Workspace is required")
		return
	}
	var req ptyReadReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.SessionID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "session_id is required")
		return
	}
	session, status, msg := h.authorizeSession(r.Context(), callerWS, req.SessionID)
	if status != 0 {
		httputil.WriteError(w, status, msg)
		return
	}
	out, err := h.mgr.Read(r.Context(), req.SessionID)
	if err != nil {
		httputil.WriteError(w, ptyErr(err), err.Error())
		return
	}
	if req.Summarize && h.summarizer != nil {
		result, sumErr := h.summarizer.Summarize(r.Context(), out, session.Context, session.ExpectedResult)
		if sumErr != nil {
			httputil.WriteJSON(w, http.StatusOK, domainpty.PTYReadResult{Raw: out, Verdict: "warn", Summary: "summarization failed: " + sumErr.Error()})
			return
		}
		httputil.WriteJSON(w, http.StatusOK, result)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"output": out})
}

type ptyCloseReq struct {
	SessionID string `json:"session_id"`
}

func (h *PtySessionHandlers) handleClose(w http.ResponseWriter, r *http.Request) {
	callerWS := ptyCallerWorkspace(r)
	if callerWS == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace not resolved: X-Ukar-Workspace is required")
		return
	}
	var req ptyCloseReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.SessionID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "session_id is required")
		return
	}
	if _, status, msg := h.authorizeSession(r.Context(), callerWS, req.SessionID); status != 0 {
		if status == http.StatusNotFound {
			httputil.WriteJSON(w, http.StatusOK, true)
			return
		}
		httputil.WriteError(w, status, msg)
		return
	}
	if err := h.mgr.Close(r.Context(), req.SessionID); err != nil && !errors.Is(err, domainpty.ErrSessionNotFound) {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, true)
}

type ptyListReq struct {
	WorkspaceID string `json:"workspace_id"`
}

func (h *PtySessionHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	callerWS := ptyCallerWorkspace(r)
	if callerWS == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace not resolved: X-Ukar-Workspace is required")
		return
	}
	var req ptyListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if reqWS := strings.TrimSpace(req.WorkspaceID); reqWS != "" && !strings.EqualFold(reqWS, callerWS) {
		httputil.WriteError(w, http.StatusForbidden, fmt.Sprintf("workspace isolation: workspace_id %q does not match caller workspace %q", reqWS, callerWS))
		return
	}
	sessions, err := h.mgr.List(r.Context(), callerWS)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func ptyErr(err error) int {
	if errors.Is(err, domainpty.ErrSessionNotFound) {
		return http.StatusNotFound
	}
	return http.StatusBadRequest
}
