package mcphttp

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

func injectWorkspaceIDSchema(raw json.RawMessage, toolName string) json.RawMessage {
	if httpapi.IsWorkspaceFreeTool(toolName) {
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
	if _, hasSnake := props["workspace_id"]; hasSnake {
		return raw
	}
	if _, hasCamel := props["workspaceId"]; hasCamel {
		return raw
	}
	props["workspace_id"] = map[string]any{
		"type":        "string",
		"description": "Target workspace ID",
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return out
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
