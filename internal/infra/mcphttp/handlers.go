package mcphttp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	apppolicy "github.com/samuraisatoshi/ukar/internal/app/mcppolicy"
	domainpolicy "github.com/samuraisatoshi/ukar/internal/domain/mcppolicy"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp/catalog"
)

type rpcReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (s *Server) handlePost(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	profile, ok := s.authorizeProfile(w, r)
	if !ok {
		return
	}
	if !s.checkRateLimit(w, r, profile, start) {
		return
	}
	var req rpcReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON-RPC body")
		s.auditLog(r, profile, "", "", "", http.StatusBadRequest, time.Since(start))
		return
	}
	if len(bytes.TrimSpace(req.ID)) == 0 || string(bytes.TrimSpace(req.ID)) == "null" {
		w.WriteHeader(http.StatusAccepted)
		s.auditLog(r, profile, req.Method, "", "", http.StatusAccepted, time.Since(start))
		return
	}

	var sess *Session
	if sid := strings.TrimSpace(r.Header.Get("Mcp-Session-Id")); sid != "" {
		found, exists := s.Sessions.GetIfAuthorized(sid, profile, func(cand Session) bool { return s.sessionOwnerMatches(r, cand) })
		if !exists {
			httputil.WriteError(w, http.StatusNotFound, "unknown or expired MCP session")
			s.auditLog(r, profile, req.Method, "", "", http.StatusNotFound, time.Since(start))
			return
		}
		sess = &found
		w.Header().Set("Mcp-Session-Id", found.ID)
	}

	toolStyle, styleOK := parseToolStyle(r, sess)
	if !styleOK {
		httputil.WriteError(w, http.StatusBadRequest, "invalid tool_style: expected dot or underscore")
		s.auditLog(r, profile, req.Method, "", "", http.StatusBadRequest, time.Since(start))
		return
	}

	toolName := ""
	auditWS := ""
	if sess != nil {
		auditWS = sess.WorkspaceID
	}
	if req.Method == "tools/call" {
		var p struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(req.Params, &p) == nil {
			rawName := strings.TrimSpace(p.Name)
			if td, found := s.Catalog.ResolveTool(profile, rawName, toolStyle); found {
				toolName = td.Name
			} else {
				toolName = rawName
			}
		}
	}

	var resp rpcResp
	switch req.Method {
	case "initialize":
		if err := detectWorkspaceConflict(r, "", nil, nil); err != nil {
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
			s.auditLog(r, profile, req.Method, "", "", http.StatusBadRequest, time.Since(start))
			return
		}
		initialWS := strings.TrimSpace(r.Header.Get(httpapi.WorkspaceHeaderName))
		if initialWS == "" {
			if qVals := distinctFolded(queryWorkspaceValues(r)); len(qVals) > 0 {
				initialWS = qVals[0]
			}
		}
		auditWS = initialWS
		if err := s.authorizeWorkspace(r, initialWS); err != nil {
			httputil.WriteError(w, http.StatusForbidden, err.Error())
			s.auditLog(r, profile, req.Method, "", auditWS, http.StatusForbidden, time.Since(start))
			return
		}
		resp = s.handleInitialize(w, r, profile, toolStyle, req)
	case "ping":
		resp = rpcResp{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		resp = s.handleToolsList(r, profile, toolStyle, sess, req)
	case "tools/call":
		resp = s.handleToolsCall(r, profile, toolStyle, sess, req)
	case "resources/list":
		resp = s.handleResourcesList(req)
	case "resources/templates/list":
		resp = s.handleResourceTemplatesList(req)
	case "resources/read":
		resp = s.handleResourcesRead(r, sess, req)
	case "prompts/list":
		resp = s.handlePromptsList(req)
	case "prompts/get":
		resp = s.handlePromptsGet(r, sess, req)
	default:
		resp = rpcErr(req.ID, -32601, fmt.Sprintf("unsupported method %q", req.Method))
	}

	writeRPCResponse(w, r, resp)
	s.auditLog(r, profile, req.Method, toolName, auditWS, http.StatusOK, time.Since(start))
}

func (s *Server) handleInitialize(w http.ResponseWriter, r *http.Request, profile, toolStyle string, req rpcReq) rpcResp {
	var params struct {
		Capabilities struct {
			Roots *struct{} `json:"roots"`
		} `json:"capabilities"`
	}
	_ = json.Unmarshal(req.Params, &params)
	initialWS := strings.TrimSpace(r.Header.Get(httpapi.WorkspaceHeaderName))
	if initialWS == "" {
		if qVals := distinctFolded(queryWorkspaceValues(r)); len(qVals) > 0 {
			initialWS = qVals[0]
		}
	}
	sess := s.Sessions.CreateWithKey(profile, initialWS, s.callerKeyID(r), params.Capabilities.Roots != nil)
	s.Sessions.SetToolStyle(sess.ID, toolStyle)
	w.Header().Set("Mcp-Session-Id", sess.ID)
	serverName, _ := s.Catalog.ServerName(profile)
	return rpcResp{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result: map[string]any{
			"protocolVersion": ProtocolVersion,
			"serverInfo": map[string]string{
				"name":    serverName,
				"version": s.Catalog.ServerVersion,
			},
			"instructions": s.Catalog.Instructions,
			"capabilities": map[string]any{
				"tools":     map[string]bool{"listChanged": false},
				"resources": map[string]bool{"subscribe": false, "listChanged": false},
				"prompts":   map[string]bool{"listChanged": false},
			},
		},
	}
}

func (s *Server) requiresExplicitWorkspaceSchema(r *http.Request, sess *Session) bool {
	if r != nil {
		if strings.TrimSpace(r.Header.Get(httpapi.WorkspaceHeaderName)) != "" {
			return false
		}
		if len(distinctFolded(queryWorkspaceValues(r))) > 0 {
			return false
		}
		if claims, ok := httpapi.APIKeyClaimsFromContext(r.Context()); ok && !claims.IsAdmin && len(claims.AllowedWorkspaces) == 1 {
			return false
		}
	}
	if sess != nil && strings.TrimSpace(sess.WorkspaceID) != "" {
		return false
	}
	return true
}

func (s *Server) handleToolsList(r *http.Request, profile, toolStyle string, sess *Session, req rpcReq) rpcResp {
	defs, ok := s.Catalog.ProfileTools(profile)
	if !ok {
		return rpcErr(req.ID, -32602, "unknown profile")
	}
	extend := s.Policy.EffectiveProfile() == domainpolicy.ProfileLean
	requireExplicit := s.requiresExplicitWorkspaceSchema(r, sess)
	tools := make([]map[string]any, 0, len(defs))
	for _, td := range defs {
		schema := td.InputSchema
		if extend {
			schema, _, _ = domainpolicy.ExtendInputSchema(schema, td.Name)
		}
		schema = injectWorkspaceIDSchema(schema, td.Name, requireExplicit)
		tools = append(tools, map[string]any{
			"name":        catalog.FormatToolName(td.Name, toolStyle),
			"description": td.Description,
			"inputSchema": json.RawMessage(schema),
		})
	}
	return rpcResp{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": tools}}
}

func (s *Server) handleToolsCall(r *http.Request, profile, toolStyle string, sess *Session, req rpcReq) rpcResp {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return rpcErr(req.ID, -32602, "invalid tools/call params")
	}
	rawName := strings.TrimSpace(params.Name)
	td, ok := s.Catalog.ResolveTool(profile, rawName, toolStyle)
	if !ok {
		return rpcErr(req.ID, -32602, fmt.Sprintf("unknown tool %q in profile %q", rawName, profile))
	}
	name := td.Name

	argsMap := decodeObject(params.Arguments)
	ws := s.resolveWorkspaceForTool(r, name, argsMap, sess)
	if err := s.authorizeAllWorkspaces(r, name, ws, argsMap); err != nil {
		return callToolError(req.ID, err.Error())
	}
	if claims, hasClaims := httpapi.APIKeyClaimsFromContext(r.Context()); hasClaims && !claims.IsAdmin {
		if ws == "" && !httpapi.IsWorkspaceFreeTool(name) && len(claims.AllowedWorkspaces) > 0 {
			return callToolError(req.ID, "rbac: workspace_id is required for scoped API key")
		}
	}
	if err := detectWorkspaceConflict(r, name, argsMap, sess); err != nil {
		return callToolError(req.ID, err.Error())
	}
	if !httpapi.IsWorkspaceFreeTool(name) && ws == "" {
		return callToolError(req.ID, fmt.Sprintf("workspace not resolved: explicit workspace_id is required for scoped tool %s", name))
	}
	if _, has := argsMap["workspace_id"]; has &&
		!schemaDeclaresProperty(td.InputSchema, "workspace_id") &&
		td.Dispatch.Kind != catalog.DispatchActionMap &&
		td.Dispatch.Kind != catalog.DispatchUnwrapArgs {
		delete(argsMap, "workspace_id")
	}

	ownKeys := domainpolicy.InspectOwnKeys(td.InputSchema)
	sessionID := strings.TrimSpace(r.Header.Get("X-Ukar-Session-ID"))
	if sessionID == "" && sess != nil {
		sessionID = sess.ID
	}
	policyParams := make(map[string]any)
	for _, k := range domainpolicy.CommonParamKeys {
		if v, exists := argsMap[k]; exists {
			policyParams[k] = v
		}
	}

	res := s.Policy.Run(r.Context(), apppolicy.Request{
		Tool:        name,
		WorkspaceID: ws,
		SessionID:   sessionID,
		Body:        argsMap,
		OwnKeys:     ownKeys,
		Params:      policyParams,
	}, func(ctx context.Context, adjusted map[string]any) apppolicy.ExecResult {
		rawAdjusted, err := json.Marshal(adjusted)
		if err != nil {
			return apppolicy.ExecResult{IsError: true, ErrorText: err.Error()}
		}
		plan, err := catalog.BuildHTTPRequest(td.Dispatch, rawAdjusted)
		if err != nil {
			return apppolicy.ExecResult{IsError: true, ErrorText: err.Error()}
		}
		return s.dispatchInternal(ctx, r, plan, ws, sessionID)
	})

	if res.IsError {
		return callToolError(req.ID, res.ErrorText)
	}
	raw, _ := json.Marshal(res.Value)
	return rpcResp{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result: map[string]any{
			"content": []map[string]string{{"type": "text", "text": string(raw)}},
		},
	}
}

func (s *Server) dispatchInternal(ctx context.Context, orig *http.Request, plan catalog.DispatchPlan, ws, sessionID string) apppolicy.ExecResult {
	if s.ToolPipeline == nil {
		return apppolicy.ExecResult{IsError: true, ErrorText: "mcphttp: tool pipeline is not configured"}
	}
	target := "/tools/" + plan.Endpoint
	if len(plan.Query) > 0 {
		target += "?" + plan.Query.Encode()
	}
	var bodyReader io.Reader
	if plan.Method == http.MethodPost {
		bodyReader = bytes.NewReader(plan.Body)
	}
	inner, err := http.NewRequestWithContext(ctx, plan.Method, target, bodyReader)
	if err != nil {
		return apppolicy.ExecResult{IsError: true, ErrorText: err.Error()}
	}
	if plan.Method == http.MethodPost {
		inner.Header.Set("Content-Type", "application/json")
	}
	if ws != "" {
		inner.Header.Set(httpapi.WorkspaceHeaderName, ws)
	}
	if sessionID != "" {
		inner.Header.Set("X-Ukar-Session-ID", sessionID)
	}
	if orig != nil {
		if sec := strings.TrimSpace(orig.Header.Get("X-Ukar-Identity-Secret")); sec != "" {
			inner.Header.Set("X-Ukar-Identity-Secret", sec)
		}
	}
	for k, v := range plan.ExtraHeaders {
		inner.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.ToolPipeline.ServeHTTP(rec, inner)
	res := rec.Result()
	defer res.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if res.StatusCode >= 400 {
		return apppolicy.ExecResult{IsError: true, ErrorText: extractErrorText(res.StatusCode, out)}
	}
	var parsed any
	if err := json.Unmarshal(out, &parsed); err != nil {
		return apppolicy.ExecResult{Value: string(out)}
	}
	return apppolicy.ExecResult{Value: parsed}
}

func profileContainsTool(cat *catalog.Catalog, profile, want string) bool {
	for _, n := range cat.Profiles[profile] {
		if n == want {
			return true
		}
	}
	return false
}

func decodeObject(raw json.RawMessage) map[string]any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return map[string]any{}
	}
	var m map[string]any
	if err := json.Unmarshal(trimmed, &m); err != nil || m == nil {
		return map[string]any{}
	}
	return m
}

func extractErrorText(status int, raw []byte) string {
	var parsed struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &parsed) == nil && parsed.Error != "" {
		return parsed.Error
	}
	msg := strings.TrimSpace(string(raw))
	if msg == "" {
		return fmt.Sprintf("HTTP %d", status)
	}
	return msg
}

func callToolError(id json.RawMessage, text string) rpcResp {
	return rpcResp{
		JSONRPC: "2.0",
		ID:      id,
		Result: map[string]any{
			"isError": true,
			"content": []map[string]string{{"type": "text", "text": text}},
		},
	}
}

func rpcErr(id json.RawMessage, code int, message string) rpcResp {
	return rpcResp{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &rpcError{Code: code, Message: message},
	}
}
