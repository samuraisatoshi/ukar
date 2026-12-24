package mcphttp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp/catalog"
)

func (s *Server) handleResourcesList(req rpcReq) rpcResp {
	resources := make([]map[string]any, 0, len(s.Catalog.StaticResources)+len(s.Catalog.Playbooks)+len(s.Catalog.Principles))
	for _, r := range s.Catalog.StaticResources {
		resources = append(resources, map[string]any{
			"uri":         r.URI,
			"name":        r.Name,
			"title":       r.Title,
			"description": r.Description,
			"mimeType":    r.MimeType,
		})
	}
	for _, key := range sortedKeys(s.Catalog.Playbooks) {
		resources = append(resources, map[string]any{
			"uri":      "ukar://playbooks/" + key,
			"name":     "playbook-" + key,
			"mimeType": "text/markdown",
		})
	}
	for _, key := range sortedKeys(s.Catalog.Principles) {
		resources = append(resources, map[string]any{
			"uri":      "ukar://principles/" + key,
			"name":     "principle-" + key,
			"mimeType": "text/markdown",
		})
	}
	return rpcResp{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"resources": resources}}
}

func (s *Server) handleResourceTemplatesList(req rpcReq) rpcResp {
	templates := make([]map[string]any, 0, len(s.Catalog.ResourceTemplates))
	for _, tpl := range s.Catalog.ResourceTemplates {
		templates = append(templates, map[string]any{
			"name":        tpl.Name,
			"uriTemplate": tpl.URITemplate,
			"title":       tpl.Title,
			"description": tpl.Description,
			"mimeType":    tpl.MimeType,
		})
	}
	return rpcResp{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"resourceTemplates": templates}}
}

func (s *Server) handleResourcesRead(r *http.Request, sess *Session, req rpcReq) rpcResp {
	var params struct {
		URI string `json:"uri"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.URI) == "" {
		return rpcErr(req.ID, -32602, "uri is required")
	}
	uri := strings.TrimSpace(params.URI)

	for _, res := range s.Catalog.StaticResources {
		if res.URI == uri {
			return resourceText(req.ID, uri, res.MimeType, res.Text)
		}
	}
	if rest, ok := strings.CutPrefix(uri, "ukar://playbooks/"); ok {
		key := strings.ToLower(strings.TrimSpace(rest))
		if doc, found := s.Catalog.Playbooks[key]; found {
			return resourceText(req.ID, uri, "text/markdown", doc)
		}
		valid := strings.Join(sortedKeys(s.Catalog.Playbooks), ", ")
		return resourceText(req.ID, uri, "text/markdown", fmt.Sprintf("Unknown playbook type: %s. Valid: %s.", key, valid))
	}
	if rest, ok := strings.CutPrefix(uri, "ukar://principles/"); ok {
		key := strings.ToLower(strings.TrimSpace(rest))
		if doc, found := s.Catalog.Principles[key]; found {
			return resourceText(req.ID, uri, "text/markdown", doc)
		}
		valid := strings.Join(sortedKeys(s.Catalog.Principles), ", ")
		return resourceText(req.ID, uri, "text/markdown", fmt.Sprintf("Unknown principle id: %s. Valid: %s.", key, valid))
	}
	if rest, ok := strings.CutPrefix(uri, "ukar://"); ok {
		parts := strings.Split(rest, "/")
		if len(parts) == 4 && parts[1] == "agent-context" && (parts[2] == "epic" || parts[2] == "card") {
			ws, kind, id := parts[0], parts[2], parts[3]
			if claims, hasClaims := httpapi.APIKeyClaimsFromContext(r.Context()); hasClaims && !claims.AllowsWorkspace(ws) {
				return rpcErr(req.ID, -32003, fmt.Sprintf("rbac: API key is not authorized for workspace %q", ws))
			}
			body := map[string]string{"kind": kind, "workspace_id": ws}
			if kind == "epic" {
				body["epic_id"] = id
			} else {
				body["card_id"] = id
			}
			rawBody, _ := json.Marshal(body)
			execRes := s.dispatchInternal(r.Context(), r, catalog.DispatchPlan{
				Method:   http.MethodPost,
				Endpoint: "kanban.agent-context-resolve",
				Body:     rawBody,
			}, ws, "")
			if execRes.IsError {
				return rpcErr(req.ID, -32000, execRes.ErrorText)
			}
			formatted, _ := json.MarshalIndent(execRes.Value, "", "  ")
			return resourceText(req.ID, uri, "application/json", string(formatted))
		}
	}
	return rpcErr(req.ID, -32002, fmt.Sprintf("resource not found: %s", uri))
}

func (s *Server) handlePromptsList(req rpcReq) rpcResp {
	prompts := make([]map[string]any, 0, len(s.Catalog.Prompts))
	for _, p := range s.Catalog.Prompts {
		args := make([]map[string]any, 0, len(p.Arguments))
		for _, a := range p.Arguments {
			args = append(args, map[string]any{
				"name":        a.Name,
				"description": a.Description,
				"required":    a.Required,
			})
		}
		prompts = append(prompts, map[string]any{
			"name":        p.Name,
			"title":       p.Title,
			"description": p.Description,
			"arguments":   args,
		})
	}
	return rpcResp{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"prompts": prompts}}
}

func (s *Server) handlePromptsGet(r *http.Request, sess *Session, req rpcReq) rpcResp {
	var params struct {
		Name      string            `json:"name"`
		Arguments map[string]string `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return rpcErr(req.ID, -32602, "invalid prompts/get params")
	}
	var spec *catalog.PromptDef
	for i := range s.Catalog.Prompts {
		if s.Catalog.Prompts[i].Name == params.Name {
			spec = &s.Catalog.Prompts[i]
			break
		}
	}
	if spec == nil {
		return rpcErr(req.ID, -32602, fmt.Sprintf("unknown prompt %q", params.Name))
	}
	cardID := strings.TrimSpace(params.Arguments["card_id"])
	if spec.RequireCard && cardID == "" {
		return rpcErr(req.ID, -32602, fmt.Sprintf("prompt %q requires card_id", spec.Name))
	}
	ws := strings.TrimSpace(params.Arguments["workspace_id"])
	if ws == "" {
		ws = s.resolveWorkspace(r, nil, sess)
	}
	if err := s.authorizeWorkspace(r, ws); err != nil {
		return rpcErr(req.ID, -32003, err.Error())
	}
	wsDisplay := ws
	if wsDisplay == "" {
		wsDisplay = "<workspace_id>"
	}
	lines := []string{
		"Stage prompt: " + spec.Name,
		"Workspace: " + wsDisplay,
	}
	if cardID != "" {
		lines = append(lines, "Card: "+cardID)
		lines = append(lines, fmt.Sprintf("Agent context URI: ukar://%s/agent-context/card/%s", wsDisplay, cardID))
	}
	lines = append(lines, "Playbook URI: ukar://playbooks/"+spec.PlaybookType)
	if cardID != "" && s.ToolPipeline != nil && ws != "" {
		if summary := s.fetchNextStepSummary(r, cardID, ws); summary != "" {
			lines = append(lines, summary)
		}
	}
	lines = append(lines, "Steps:")
	for i, step := range spec.Steps {
		lines = append(lines, fmt.Sprintf("%d. %s", i+1, step))
	}
	lines = append(lines, "Rules: Use ASD-STE100 English. Label evidence as measured, inferred, or guess.")
	return rpcResp{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result: map[string]any{
			"description": spec.Description,
			"messages": []map[string]any{
				{
					"role": "user",
					"content": map[string]string{
						"type": "text",
						"text": strings.Join(lines, "\n"),
					},
				},
			},
		},
	}
}

func (s *Server) fetchNextStepSummary(r *http.Request, cardID, ws string) string {
	raw, _ := json.Marshal(map[string]string{"card_id": cardID, "workspace_id": ws})
	res := s.dispatchInternal(r.Context(), r, catalog.DispatchPlan{
		Method:   http.MethodPost,
		Endpoint: "kanban.next-step",
		Body:     raw,
	}, ws, "")
	if res.IsError {
		return ""
	}
	m, ok := res.Value.(map[string]any)
	if !ok {
		return ""
	}
	intent, _ := m["Intent"].(string)
	if intent == "" {
		intent, _ = m["intent"].(string)
	}
	wt, _ := m["work_type"].(string)
	blocked, _ := m["Blocked"].(bool)
	if !blocked {
		blocked, _ = m["blocked"].(bool)
	}
	if intent == "" && wt == "" {
		return ""
	}
	if intent == "" {
		intent = "unknown"
	}
	if wt == "" {
		wt = "unspecified"
	}
	return fmt.Sprintf("Live next-step: intent=%s work_type=%s blocked=%v.", intent, wt, blocked)
}

func resourceText(id json.RawMessage, uri, mimeType, text string) rpcResp {
	return rpcResp{
		JSONRPC: "2.0",
		ID:      id,
		Result: map[string]any{
			"contents": []map[string]string{
				{
					"uri":      uri,
					"mimeType": mimeType,
					"text":     text,
				},
			},
		},
	}
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
