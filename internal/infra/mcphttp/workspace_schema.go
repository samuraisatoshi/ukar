package mcphttp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

func isOptionalWorkspaceRefTool(toolName string) bool {
	return toolName == "ref.put" || toolName == "ref.read"
}

func isAdminOnlyGlobalTool(toolName string) bool {
	switch toolName {
	case "oracle.guide-factory-run",
		"oracle.guide-factory-batch",
		"oracle.guide-factory-approve",
		"oracle.guide-factory-reject",
		"config.set",
		"config.reset":
		return true
	default:
		return false
	}
}

func injectWorkspaceIDSchema(raw json.RawMessage, toolName string, requireExplicit bool) json.RawMessage {
	optionalRef := isOptionalWorkspaceRefTool(toolName)
	if httpapi.IsWorkspaceFreeTool(toolName) && !optionalRef {
		return raw
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil || obj["type"] != "object" {
		return raw
	}
	props, ok := obj["properties"].(map[string]any)
	if !ok || props == nil {
		props = make(map[string]any)
		obj["properties"] = props
	}
	_, hasSnake := props["workspace_id"]
	_, hasCamel := props["workspaceId"]
	wsKey := "workspace_id"
	changed := false
	if hasCamel {
		wsKey = "workspaceId"
	} else if !hasSnake {
		props["workspace_id"] = map[string]any{
			"type":        "string",
			"description": "Target workspace ID",
		}
		changed = true
	}
	if requireExplicit && !optionalRef && httpapi.ImplicitWorkspaceField(toolName) == "" {
		reqList, _ := obj["required"].([]any)
		alreadyRequired := false
		for _, item := range reqList {
			if s, ok := item.(string); ok && (s == "workspace_id" || s == "workspaceId") {
				alreadyRequired = true
				break
			}
		}
		if !alreadyRequired {
			obj["required"] = append(reqList, wsKey)
			changed = true
		}
	}
	if !changed {
		return raw
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return out
}

func distinctFolded(vals []string) []string {
	seen := make(map[string]struct{}, len(vals))
	var out []string
	for _, v := range vals {
		t := strings.TrimSpace(v)
		if t == "" {
			continue
		}
		k := strings.ToLower(t)
		if _, exists := seen[k]; exists {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, t)
	}
	return out
}

func queryWorkspaceValues(r *http.Request) []string {
	if r == nil || r.URL == nil {
		return nil
	}
	q := r.URL.Query()
	keys := make([]string, 0, len(q))
	for k := range q {
		if strings.EqualFold(k, "workspace_id") || strings.EqualFold(k, "workspaceId") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var out []string
	for _, k := range keys {
		out = append(out, q[k]...)
	}
	return out
}

func detectWorkspaceConflict(r *http.Request, toolName string, args map[string]any, sess *Session) error {
	var argCandidates []string
	argCandidates = append(argCandidates, foldedStringValues(args, "workspace_id")...)
	argCandidates = append(argCandidates, foldedStringValues(args, "workspaceId")...)
	argVals := distinctFolded(argCandidates)
	if len(argVals) > 1 {
		return fmt.Errorf("workspace conflict: conflicting workspace_id values in arguments")
	}

	var pinCandidates []string
	if r != nil {
		pinCandidates = append(pinCandidates, r.Header.Values(httpapi.WorkspaceHeaderName)...)
		pinCandidates = append(pinCandidates, queryWorkspaceValues(r)...)
	}
	if sess != nil {
		pinCandidates = append(pinCandidates, sess.WorkspaceID)
	}
	pinVals := distinctFolded(pinCandidates)
	if len(pinVals) > 1 {
		return fmt.Errorf("workspace conflict: conflicting connection workspace values")
	}

	if len(pinVals) == 1 && len(argVals) == 1 && !strings.EqualFold(pinVals[0], argVals[0]) {
		return fmt.Errorf("workspace conflict: connection workspace %q does not match argument workspace_id %q", pinVals[0], argVals[0])
	}

	if field := httpapi.ImplicitWorkspaceField(toolName); field != "" {
		impVals := distinctFolded(foldedStringValues(args, field))
		if len(impVals) > 1 {
			return fmt.Errorf("workspace conflict: conflicting %s values in arguments", field)
		}
		boundWS := ""
		if len(argVals) == 1 {
			boundWS = argVals[0]
		} else if len(pinVals) == 1 {
			boundWS = pinVals[0]
		}
		if len(impVals) == 1 && boundWS != "" && !strings.EqualFold(boundWS, impVals[0]) {
			return fmt.Errorf("workspace conflict: target %s %q does not match workspace %q", field, impVals[0], boundWS)
		}
	}
	return nil
}

func schemaDeclaresProperty(raw json.RawMessage, key string) bool {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return false
	}
	props, ok := obj["properties"].(map[string]any)
	if !ok {
		return false
	}
	_, exists := props[key]
	return exists
}

func foldedStringValues(args map[string]any, key string) []string {
	var out []string
	for k, v := range args {
		if !strings.EqualFold(k, key) {
			continue
		}
		if s, ok := v.(string); ok {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				out = append(out, trimmed)
			}
		}
	}
	sort.Strings(out)
	return out
}

func implicitWorkspaceArg(toolName string, args map[string]any) string {
	field := httpapi.ImplicitWorkspaceField(toolName)
	if field == "" {
		return ""
	}
	if s, ok := args[field].(string); ok {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			return trimmed
		}
	}
	if vals := foldedStringValues(args, field); len(vals) > 0 {
		return vals[0]
	}
	return ""
}

func extraAuthorizedWorkspaces(toolName string, args map[string]any) []string {
	var out []string
	if field := httpapi.ImplicitWorkspaceField(toolName); field != "" {
		out = append(out, foldedStringValues(args, field)...)
	}
	if toolName == "workspace.rename" {
		out = append(out, foldedStringValues(args, "newId")...)
	}
	return out
}
