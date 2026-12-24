package mcppolicy

import (
	"encoding/json"
)

// CommonParamKeys lists keys the policy reads from tool inputs when present.
var CommonParamKeys = []string{"format", "fields", "full", "fresh", "max_chars", "cursor"}

// AgentParamKeys lists policy parameters added to hot read and search tool schemas.
var AgentParamKeys = []string{"full", "fresh", "cursor", "max_chars"}

// HotParamTools lists the 11 normalized tool names that receive agent parameter extensions.
var HotParamTools = map[string]bool{
	"file_read":            true,
	"file_read-section":    true,
	"file_search":          true,
	"rag_oracle-search":    true,
	"domainmap_rag-search": true,
	"domainmap_query":      true,
	"kanban_card-get":      true,
	"cardtask_get":         true,
	"kanban_card-list":     true,
	"kanban_sprint-list":   true,
	"cardtask_list":        true,
}

func agentParamSchemas() map[string]map[string]any {
	return map[string]map[string]any{
		"full": {
			"type":        "boolean",
			"description": "Return the whole result, no cut",
		},
		"fresh": {
			"type":        "boolean",
			"description": "Skip dedupe; use after compaction or outside change",
		},
		"cursor": {
			"type":        "integer",
			"minimum":     0,
			"description": "Continue a cut result from this item",
		},
		"max_chars": {
			"type":        "integer",
			"minimum":     1,
			"description": "Return up to this many characters",
		},
	}
}

// InspectOwnKeys returns the CommonParamKeys already declared by raw object JSON Schema.
func InspectOwnKeys(raw json.RawMessage) map[string]bool {
	own := make(map[string]bool)
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return own
	}
	props, ok := obj["properties"].(map[string]any)
	if !ok {
		return own
	}
	for _, k := range CommonParamKeys {
		if _, exists := props[k]; exists {
			own[k] = true
		}
	}
	return own
}

// ExtendInputSchema adds missing agent parameters to hot tool schemas without overwriting existing keys.
func ExtendInputSchema(raw json.RawMessage, toolName string) (json.RawMessage, map[string]bool, bool) {
	own := InspectOwnKeys(raw)
	if !HotParamTools[NormalizeToolName(toolName)] {
		return raw, own, false
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil || obj["type"] != "object" {
		return raw, own, false
	}
	props, ok := obj["properties"].(map[string]any)
	if !ok || props == nil {
		props = make(map[string]any)
		obj["properties"] = props
	}
	defs := agentParamSchemas()
	changed := false
	for _, k := range AgentParamKeys {
		if _, exists := props[k]; !exists {
			props[k] = defs[k]
			changed = true
		}
	}
	if !changed {
		return raw, own, false
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return raw, own, false
	}
	return out, own, true
}
