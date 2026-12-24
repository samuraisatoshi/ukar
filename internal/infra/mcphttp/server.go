package mcphttp

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	apppolicy "github.com/samuraisatoshi/ukar/internal/app/mcppolicy"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp/catalog"
)

// ProtocolVersion is the MCP Streamable HTTP specification version served here.
const ProtocolVersion = "2025-03-26"

// Server exposes every catalog profile at /mcp/{profile} over Streamable HTTP.
type Server struct {
	Catalog           *catalog.Catalog
	Policy            *apppolicy.Service
	ToolPipeline      http.Handler
	Sessions          *SessionStore
	Limiter           *RateLimiter
	Logger            *slog.Logger
	KeepaliveInterval time.Duration
}

// NewServer constructs a Streamable HTTP MCP Server using safe defaults.
func NewServer(cat *catalog.Catalog, pol *apppolicy.Service, pipeline http.Handler) *Server {
	if pol == nil {
		pol = apppolicy.NewService(apppolicy.Options{})
	}
	return &Server{
		Catalog:           cat,
		Policy:            pol,
		ToolPipeline:      pipeline,
		Sessions:          NewSessionStore(nil),
		KeepaliveInterval: 25 * time.Second,
	}
}

// Register mounts POST, GET, and DELETE /mcp/{profile} on mux.
func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /mcp/{profile}", s.handlePost)
	mux.HandleFunc("GET /mcp/{profile}", s.handleGet)
	mux.HandleFunc("DELETE /mcp/{profile}", s.handleDelete)
}

func (s *Server) authorizeProfile(w http.ResponseWriter, r *http.Request) (string, bool) {
	profile := strings.TrimSpace(r.PathValue("profile"))
	if _, ok := s.Catalog.ServerName(profile); !ok {
		httputil.WriteError(w, http.StatusNotFound, "unknown MCP profile")
		return "", false
	}
	if claims, ok := httpapi.APIKeyClaimsFromContext(r.Context()); ok && !claims.AllowsProfile(profile) {
		httputil.WriteError(w, http.StatusForbidden, "rbac: API key is not authorized for profile "+profile)
		return "", false
	}
	return profile, true
}

// ToolStyle header name for strict-regex MCP clients that reject dots in tool names.
const ToolStyleHeaderName = "X-Ukar-Tool-Style"

func parseToolStyle(r *http.Request, sess *Session) (string, bool) {
	raw := strings.TrimSpace(r.URL.Query().Get("tool_style"))
	if raw == "" {
		raw = strings.TrimSpace(r.Header.Get(ToolStyleHeaderName))
	}
	if raw != "" {
		switch strings.ToLower(raw) {
		case catalog.ToolStyleDot:
			return catalog.ToolStyleDot, true
		case catalog.ToolStyleUnderscore:
			return catalog.ToolStyleUnderscore, true
		default:
			return "", false
		}
	}
	if sess != nil && sess.ToolStyle != "" {
		return sess.ToolStyle, true
	}
	return catalog.ToolStyleDot, true
}

func (s *Server) callerKeyID(r *http.Request) string {
	if claims, ok := httpapi.APIKeyClaimsFromContext(r.Context()); ok && !claims.IsAdmin {
		return claims.KeyID
	}
	return ""
}

func (s *Server) sessionOwnerMatches(r *http.Request, sess Session) bool {
	claims, hasClaims := httpapi.APIKeyClaimsFromContext(r.Context())
	if hasClaims && claims.IsAdmin {
		return true
	}
	if hasClaims && !claims.IsAdmin {
		if claims.KeyID == "" || sess.KeyID != claims.KeyID {
			return false
		}
		if sess.WorkspaceID != "" && !claims.AllowsWorkspace(sess.WorkspaceID) {
			return false
		}
		return true
	}
	return sess.KeyID == ""
}

func (s *Server) checkRateLimit(w http.ResponseWriter, r *http.Request, profile string, start time.Time) bool {
	if s.Limiter == nil {
		return true
	}
	claims, ok := httpapi.APIKeyClaimsFromContext(r.Context())
	if !ok || claims.IsAdmin || claims.KeyID == "" {
		return true
	}
	allowed, retryAfter := s.Limiter.Allow(claims.KeyID)
	if allowed {
		return true
	}
	w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	httputil.WriteError(w, http.StatusTooManyRequests, "mcphttp: rate limit exceeded for API key")
	s.auditLog(r, profile, "", "", "", http.StatusTooManyRequests, time.Since(start))
	return false
}

func (s *Server) auditLog(r *http.Request, profile, rpcMethod, toolName, ws string, status int, dur time.Duration) {
	if s.Logger == nil {
		return
	}
	actor := "loopback"
	if claims, ok := httpapi.APIKeyClaimsFromContext(r.Context()); ok {
		if claims.IsAdmin {
			actor = "admin"
		} else if claims.KeyID != "" {
			actor = claims.KeyID
		}
	}
	s.Logger.Info("mcp_audit",
		"key_id", actor,
		"profile", profile,
		"http_method", r.Method,
		"rpc_method", rpcMethod,
		"tool", toolName,
		"workspace_id", ws,
		"status", status,
		"duration_ms", dur.Milliseconds(),
		"forwarded_host", r.Header.Get("X-Forwarded-Host"),
		"host", r.Host,
	)
}

func (s *Server) authorizeWorkspace(r *http.Request, ws string) error {
	if claims, ok := httpapi.APIKeyClaimsFromContext(r.Context()); ok && !claims.IsAdmin && ws != "" && !claims.AllowsWorkspace(ws) {
		return fmt.Errorf("rbac: API key is not authorized for workspace %q", ws)
	}
	return nil
}

func (s *Server) authorizeAllWorkspaces(r *http.Request, toolName, primaryWS string, args map[string]any) error {
	claims, ok := httpapi.APIKeyClaimsFromContext(r.Context())
	if !ok || claims.IsAdmin {
		return nil
	}
	if isAdminOnlyGlobalTool(toolName) {
		return fmt.Errorf("rbac: %s requires an admin API key", toolName)
	}
	if primaryWS != "" && !claims.AllowsWorkspace(primaryWS) {
		return fmt.Errorf("rbac: API key is not authorized for workspace %q", primaryWS)
	}
	for _, ws := range extraAuthorizedWorkspaces(toolName, args) {
		if !claims.AllowsWorkspace(ws) {
			return fmt.Errorf("rbac: API key is not authorized for workspace %q", ws)
		}
	}
	var nested []string
	collectWorkspaceIDs(args, &nested)
	for _, ws := range nested {
		if !claims.AllowsWorkspace(ws) {
			return fmt.Errorf("rbac: API key is not authorized for workspace %q", ws)
		}
	}
	return nil
}

func collectWorkspaceIDs(v any, out *[]string) {
	switch cur := v.(type) {
	case map[string]any:
		for k, val := range cur {
			if strings.EqualFold(k, "workspace_id") || strings.EqualFold(k, "workspaceId") {
				if s, ok := val.(string); ok {
					if trimmed := strings.TrimSpace(s); trimmed != "" {
						*out = append(*out, trimmed)
					}
				}
			}
			collectWorkspaceIDs(val, out)
		}
	case []any:
		for _, item := range cur {
			collectWorkspaceIDs(item, out)
		}
	}
}

func (s *Server) resolveWorkspace(r *http.Request, args map[string]any, sess *Session) string {
	return s.resolveWorkspaceForTool(r, "", args, sess)
}

func (s *Server) resolveWorkspaceForTool(r *http.Request, toolName string, args map[string]any, sess *Session) string {
	for _, k := range []string{"workspace_id", "workspaceId"} {
		if v, ok := args[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	if ws := strings.TrimSpace(r.Header.Get(httpapi.WorkspaceHeaderName)); ws != "" {
		return ws
	}
	if ws := strings.TrimSpace(r.URL.Query().Get("workspace_id")); ws != "" {
		return ws
	}
	if sess != nil && strings.TrimSpace(sess.WorkspaceID) != "" {
		return strings.TrimSpace(sess.WorkspaceID)
	}
	if toolName != "" {
		return implicitWorkspaceArg(toolName, args)
	}
	return ""
}

func writeRPCResponse(w http.ResponseWriter, r *http.Request, resp rpcResp) {
	accept := strings.ToLower(r.Header.Get("Accept"))
	wantsSSEOnly := strings.Contains(accept, "text/event-stream") && !strings.Contains(accept, "application/json")
	if wantsSSEOnly {
		raw, _ := json.Marshal(resp)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("event: message\ndata: " + string(raw) + "\n\n"))
		return
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}
