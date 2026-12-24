package swarmcli

import (
	"encoding/json"
	"strings"
)

// StreamKind classifies normalized events parsed from CLI streaming output.
type StreamKind string

const (
	StreamProgress StreamKind = "progress"
	StreamResult   StreamKind = "result"
	StreamError    StreamKind = "error"
)

// StreamEvent is the normalized event emitted from Claude, Grok, or OpenCode CLI streams.
type StreamEvent struct {
	Kind    StreamKind
	Text    string
	ErrType string
}

// ParseStreamLine parses one stdout line from Claude stream-json, Grok stream-json,
// OpenCode JSON events, or plain text fallback.
func ParseStreamLine(line string) (StreamEvent, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return StreamEvent{}, false
	}
	if !strings.HasPrefix(trimmed, "{") {
		return StreamEvent{Kind: StreamProgress, Text: trimmed}, true
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return StreamEvent{Kind: StreamProgress, Text: trimmed}, true
	}
	typ := strings.ToLower(stringField(obj, "type"))
	switch typ {
	case "error":
		msg := firstNonEmpty(stringField(obj, "error"), stringField(obj, "message"), trimmed)
		return StreamEvent{Kind: StreamError, ErrType: "cli_error", Text: msg}, true
	case "result":
		if isErr, ok := obj["is_error"].(bool); ok && isErr {
			msg := firstNonEmpty(stringField(obj, "result"), stringField(obj, "message"), "cli returned error")
			return StreamEvent{Kind: StreamError, ErrType: "cli_result_error", Text: msg}, true
		}
		txt := firstNonEmpty(stringField(obj, "result"), stringField(obj, "text"), "completed")
		return StreamEvent{Kind: StreamResult, Text: txt}, true
	case "assistant", "message", "text", "step_finish", "tool_use", "content_block_delta":
		txt := extractNestedText(obj)
		if txt == "" {
			txt = typ
		}
		return StreamEvent{Kind: StreamProgress, Text: txt}, true
	default:
		if txt := firstNonEmpty(stringField(obj, "text"), stringField(obj, "message"), stringField(obj, "result")); txt != "" {
			return StreamEvent{Kind: StreamProgress, Text: txt}, true
		}
		return StreamEvent{Kind: StreamProgress, Text: trimmed}, true
	}
}

func stringField(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func extractNestedText(m map[string]any) string {
	if s := firstNonEmpty(stringField(m, "text"), stringField(m, "content")); s != "" {
		return s
	}
	if delta, ok := m["delta"].(map[string]any); ok {
		if s := stringField(delta, "text"); s != "" {
			return s
		}
	}
	if msg, ok := m["message"].(map[string]any); ok {
		if s := extractNestedText(msg); s != "" {
			return s
		}
		if parts, ok := msg["content"].([]any); ok {
			for _, p := range parts {
				if pm, ok := p.(map[string]any); ok {
					if s := stringField(pm, "text"); s != "" {
						return s
					}
				}
			}
		}
	}
	if part, ok := m["part"].(map[string]any); ok {
		if s := firstNonEmpty(stringField(part, "text"), stringField(part, "reason")); s != "" {
			return s
		}
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
