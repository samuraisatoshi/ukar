// Package mcpgateway exposes an authenticated Streamable HTTP and SSE MCP
// transport gateway for remote cloud bots with fail-closed scoped RBAC.
package mcpgateway

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	apppolicy "github.com/samuraisatoshi/ukar/internal/app/mcppolicy"
	rbacapp "github.com/samuraisatoshi/ukar/internal/app/rbac"
	domainpolicy "github.com/samuraisatoshi/ukar/internal/domain/mcppolicy"
	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp/catalog"
)

// ToolForwarder dispatches an authorized remote MCP tool call into ukar-core.
type ToolForwarder func(ctx context.Context, workspaceID, toolName string, args json.RawMessage) (json.RawMessage, error)

type rpcReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcResp struct {
	JSONRPC string `json:"jsonrpc"`
	ID      any    `json:"id"`
	Result  any    `json:"result,omitempty"`
	Error   any    `json:"error,omitempty"`
}

// Gateway serves /mcp/v1/stream and bot token issuance/revocation endpoints.
type Gateway struct {
	tokens    *rbacapp.BotTokenService
	forwarder ToolForwarder
	catalog   *catalog.Catalog
	policy    *apppolicy.Service
	mu        sync.Mutex
	sessions  map[string]string // sessionID -> tokenID
}

// SetCatalog attaches the embedded MCP tool catalog for schema-enriched tools/list responses.
func (g *Gateway) SetCatalog(cat *catalog.Catalog) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.catalog = cat
}

// SetPolicy attaches the native Go ToolPolicy service for swarm bot tools/call execution.
func (g *Gateway) SetPolicy(pol *apppolicy.Service) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.policy = pol
}

// NewGateway constructs a Gateway backed by tokens and an optional tool forwarder.
func NewGateway(tokens *rbacapp.BotTokenService, forwarder ToolForwarder) *Gateway {
	if tokens == nil {
		tokens = rbacapp.NewBotTokenService(nil)
	}
	return &Gateway{
		tokens:    tokens,
		forwarder: forwarder,
		sessions:  make(map[string]string),
	}
}

// Register mounts the Streamable HTTP MCP gateway and bot token endpoints on mux.
func (g *Gateway) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /mcp/v1/stream", g.handlePostStream)
	mux.HandleFunc("GET /mcp/v1/stream", g.handleGetStream)
	mux.HandleFunc("DELETE /mcp/v1/stream", g.handleDeleteStream)
	mux.HandleFunc("POST /tools/swarm.bot-token-issue", g.handleIssueToken)
	mux.HandleFunc("POST /tools/swarm.bot-token-revoke", g.handleRevokeToken)
}

func (g *Gateway) handlePostStream(w http.ResponseWriter, r *http.Request) {
	rawToken := extractBearer(r)
	var req rpcReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON-RPC body")
		return
	}
	reqWS := strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
	reqTask := strings.TrimSpace(r.Header.Get("X-Ukar-CardTask-ID"))
	var toolName string
	var toolArgs json.RawMessage

	if req.Method == "tools/call" {
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			httputil.WriteError(w, http.StatusBadRequest, "invalid tools/call params")
			return
		}
		toolName = strings.TrimSpace(p.Name)
		toolArgs = p.Arguments
		argWS, argTask := extractArgScope(toolArgs)
		if reqWS == "" {
			reqWS = argWS
		}
		if reqTask == "" {
			reqTask = argTask
		}
	}

	claims, err := g.tokens.Authorize(rawToken, rbac.ScopedAccessRequest{
		WorkspaceID: reqWS,
		CardTaskID:  reqTask,
		ToolName:    toolName,
	})
	if err != nil {
		writeRBACError(w, err)
		return
	}

	sessionID := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
	if sessionID == "" {
		sessionID = newSessionID()
		g.mu.Lock()
		g.sessions[sessionID] = claims.TokenID
		g.mu.Unlock()
	}
	w.Header().Set("Mcp-Session-Id", sessionID)

	var resp rpcResp
	switch req.Method {
	case "initialize":
		resp = rpcResp{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": "2025-03-26",
				"serverInfo":      map[string]string{"name": "ukar-mcp-gateway", "version": "1.0.0"},
				"capabilities":    map[string]any{"tools": map[string]bool{"listChanged": false}},
			},
		}
	case "tools/list":
		g.mu.Lock()
		cat := g.catalog
		g.mu.Unlock()
		tools := make([]map[string]any, 0, len(claims.AllowedTools))
		for _, t := range claims.AllowedTools {
			entry := map[string]any{"name": t}
			if cat != nil {
				if td, ok := lookupAnyProfile(cat, t); ok {
					entry["description"] = td.Description
					entry["inputSchema"] = json.RawMessage(td.InputSchema)
				}
			}
			tools = append(tools, entry)
		}
		resp = rpcResp{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": tools}}
	case "tools/call":
		if g.forwarder == nil {
			resp = rpcResp{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   map[string]any{"code": -32603, "message": "gateway forwarder not configured"},
			}
			break
		}
		g.mu.Lock()
		pol := g.policy
		g.mu.Unlock()
		if pol != nil {
			var bodyMap map[string]any
			_ = json.Unmarshal(toolArgs, &bodyMap)
			if bodyMap == nil {
				bodyMap = map[string]any{}
			}
			res := pol.Run(r.Context(), apppolicy.Request{
				Tool:        toolName,
				WorkspaceID: claims.WorkspaceID,
				SessionID:   sessionID,
				Body:        bodyMap,
			}, func(ctx context.Context, adjusted map[string]any) apppolicy.ExecResult {
				rawAdj, _ := json.Marshal(adjusted)
				out, ferr := g.forwarder(ctx, claims.WorkspaceID, toolName, rawAdj)
				if ferr != nil {
					return apppolicy.ExecResult{IsError: true, ErrorText: ferr.Error()}
				}
				var parsed any
				if json.Unmarshal(out, &parsed) != nil {
					return apppolicy.ExecResult{Value: string(out)}
				}
				return apppolicy.ExecResult{Value: parsed}
			})
			if res.IsError {
				resp = rpcResp{
					JSONRPC: "2.0",
					ID:      req.ID,
					Error:   map[string]any{"code": -32000, "message": res.ErrorText},
				}
				break
			}
			rawOut, _ := json.Marshal(res.Value)
			resp = rpcResp{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: map[string]any{
					"content": []map[string]string{{"type": "text", "text": string(rawOut)}},
				},
			}
			break
		}
		out, ferr := g.forwarder(r.Context(), claims.WorkspaceID, toolName, toolArgs)
		if ferr != nil {
			resp = rpcResp{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   map[string]any{"code": -32000, "message": ferr.Error()},
			}
			break
		}
		resp = rpcResp{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]string{{"type": "text", "text": string(out)}},
			},
		}
	default:
		resp = rpcResp{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   map[string]any{"code": -32601, "message": fmt.Sprintf("unsupported method %q", req.Method)},
		}
	}

	writeMCPResponse(w, r, resp)
}

func (g *Gateway) handleGetStream(w http.ResponseWriter, r *http.Request) {
	claims, err := g.tokens.Authorize(extractBearer(r), rbac.ScopedAccessRequest{
		WorkspaceID: strings.TrimSpace(r.Header.Get("X-Ukar-Workspace")),
		CardTaskID:  strings.TrimSpace(r.Header.Get("X-Ukar-CardTask-ID")),
	})
	if err != nil {
		writeRBACError(w, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		httputil.WriteError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	sessionID := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
	if sessionID == "" {
		sessionID = newSessionID()
	}
	g.mu.Lock()
	g.sessions[sessionID] = claims.TokenID
	g.mu.Unlock()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Mcp-Session-Id", sessionID)
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, "event: ready\ndata: {\"session_id\":%q,\"worker_id\":%q}\n\n", sessionID, claims.WorkerID)
	flusher.Flush()
}

func (g *Gateway) handleDeleteStream(w http.ResponseWriter, r *http.Request) {
	claims, err := g.tokens.Authorize(extractBearer(r), rbac.ScopedAccessRequest{
		WorkspaceID: strings.TrimSpace(r.Header.Get("X-Ukar-Workspace")),
	})
	if err != nil {
		writeRBACError(w, err)
		return
	}
	sessionID := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
	if sessionID != "" {
		g.mu.Lock()
		delete(g.sessions, sessionID)
		g.mu.Unlock()
	}
	g.tokens.RevokeToken(claims.TokenID)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"status": "revoked", "token_id": claims.TokenID})
}

func (g *Gateway) handleIssueToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID  string   `json:"workspace_id"`
		WorkerID     string   `json:"worker_id"`
		RunID        string   `json:"run_id"`
		CardID       string   `json:"card_id"`
		CardTaskID   string   `json:"card_task_id"`
		TTLSeconds   int      `json:"ttl_seconds"`
		AllowedTools []string `json:"allowed_tools"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
	}
	issued, err := g.tokens.Issue(rbacapp.IssueBotTokenRequest{
		WorkspaceID:  req.WorkspaceID,
		WorkerID:     req.WorkerID,
		RunID:        req.RunID,
		CardID:       req.CardID,
		CardTaskID:   req.CardTaskID,
		TTL:          time.Duration(req.TTLSeconds) * time.Second,
		AllowedTools: req.AllowedTools,
	})
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, issued)
}

func (g *Gateway) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TokenID  string `json:"token_id"`
		WorkerID string `json:"worker_id"`
		RunID    string `json:"run_id"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	revoked := 0
	switch {
	case req.TokenID != "":
		if g.tokens.RevokeToken(req.TokenID) {
			revoked = 1
		}
	case req.WorkerID != "":
		revoked = g.tokens.RevokeWorker(req.WorkerID)
	case req.RunID != "":
		revoked = g.tokens.RevokeRun(req.RunID)
	default:
		httputil.WriteError(w, http.StatusBadRequest, "token_id, worker_id, or run_id is required")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"status": "ok", "revoked": revoked})
}

func writeMCPResponse(w http.ResponseWriter, r *http.Request, resp rpcResp) {
	if strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		raw, _ := json.Marshal(resp)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, "event: message\ndata: %s\n\n", raw)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

func writeRBACError(w http.ResponseWriter, err error) {
	if rbac.IsAuthError(err) {
		httputil.WriteError(w, http.StatusUnauthorized, err.Error())
		return
	}
	httputil.WriteError(w, http.StatusForbidden, err.Error())
}

func extractBearer(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	}
	return ""
}

func extractArgScope(raw json.RawMessage) (ws, task string) {
	if len(raw) == 0 {
		return "", ""
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", ""
	}
	for _, k := range []string{"workspace_id", "workspaceId"} {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			ws = strings.TrimSpace(v)
			break
		}
	}
	for _, k := range []string{"card_task_id", "cardTaskId", "id"} {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			task = strings.TrimSpace(v)
			break
		}
	}
	return ws, task
}

func newSessionID() string {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	return "mcp-" + hex.EncodeToString(buf)
}

func lookupAnyProfile(cat *catalog.Catalog, name string) (catalog.ToolDef, bool) {
	if td, ok := cat.Tools[name]; ok {
		if len(td.InputSchema) > 0 {
			td.InputSchema, _, _ = domainpolicy.ExtendInputSchema(td.InputSchema, name)
		}
		return td, true
	}
	return catalog.ToolDef{}, false
}
