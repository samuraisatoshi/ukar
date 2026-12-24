package mcphttp

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	profile, ok := s.authorizeProfile(w, r)
	if !ok {
		return
	}
	if !s.checkRateLimit(w, r, profile, start) {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		httputil.WriteError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	sid := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
	ws := ""
	if sid != "" {
		found, exists := s.Sessions.GetIfAuthorized(sid, profile, func(cand Session) bool { return s.sessionOwnerMatches(r, cand) })
		if !exists {
			httputil.WriteError(w, http.StatusNotFound, "unknown or expired MCP session")
			s.auditLog(r, profile, "sse", "", "", http.StatusNotFound, time.Since(start))
			return
		}
		if _, styleOK := parseToolStyle(r, &found); !styleOK {
			httputil.WriteError(w, http.StatusBadRequest, "invalid tool_style: expected dot or underscore")
			s.auditLog(r, profile, "sse", "", "", http.StatusBadRequest, time.Since(start))
			return
		}
		ws = found.WorkspaceID
	} else {
		toolStyle, styleOK := parseToolStyle(r, nil)
		if !styleOK {
			httputil.WriteError(w, http.StatusBadRequest, "invalid tool_style: expected dot or underscore")
			s.auditLog(r, profile, "sse", "", "", http.StatusBadRequest, time.Since(start))
			return
		}
		ws = strings.TrimSpace(r.Header.Get(httpapi.WorkspaceHeaderName))
		if ws == "" {
			ws = strings.TrimSpace(r.URL.Query().Get("workspace_id"))
		}
		if err := s.authorizeWorkspace(r, ws); err != nil {
			httputil.WriteError(w, http.StatusForbidden, err.Error())
			s.auditLog(r, profile, "sse", "", ws, http.StatusForbidden, time.Since(start))
			return
		}
		created := s.Sessions.CreateWithKey(profile, ws, s.callerKeyID(r), false)
		s.Sessions.SetToolStyle(created.ID, toolStyle)
		sid = created.ID
	}
	s.auditLog(r, profile, "sse", "", ws, http.StatusOK, time.Since(start))

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Mcp-Session-Id", sid)
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, "event: ready\ndata: {\"session_id\":%q,\"profile\":%q}\n\n", sid, profile)
	flusher.Flush()

	interval := s.KeepaliveInterval
	if interval <= 0 {
		interval = 25 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if _, err := w.Write([]byte(": keepalive\n\n")); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	profile, ok := s.authorizeProfile(w, r)
	if !ok {
		return
	}
	if !s.checkRateLimit(w, r, profile, start) {
		return
	}
	sid := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
	if sid == "" || !s.Sessions.DeleteIfAuthorized(sid, profile, func(sess Session) bool { return s.sessionOwnerMatches(r, sess) }) {
		httputil.WriteError(w, http.StatusNotFound, "unknown or expired MCP session")
		s.auditLog(r, profile, "delete", "", "", http.StatusNotFound, time.Since(start))
		return
	}
	s.auditLog(r, profile, "delete", "", "", http.StatusOK, time.Since(start))
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"status":     "closed",
		"session_id": sid,
	})
}
