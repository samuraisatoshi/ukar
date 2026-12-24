package catalog

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// DispatchPlan is the resolved internal HTTP request for one MCP tool call.
type DispatchPlan struct {
	Method       string
	Endpoint     string
	Query        url.Values
	Body         []byte
	ExtraHeaders map[string]string
}

// BuildHTTPRequest applies spec to rawArgs and returns the HTTP dispatch plan.
func BuildHTTPRequest(spec DispatchSpec, rawArgs json.RawMessage) (DispatchPlan, error) {
	input, err := decodeArgs(rawArgs)
	if err != nil {
		return DispatchPlan{}, err
	}
	switch spec.Kind {
	case DispatchActionMap:
		return buildActionMap(spec, input)
	case DispatchUnwrapArgs:
		return buildUnwrapArgs(spec, input)
	case DispatchGet:
		return buildGet(spec, input), nil
	case DispatchPost, "":
		return buildPost(spec, input)
	default:
		return DispatchPlan{}, fmt.Errorf("mcphttp/catalog: unsupported dispatch kind %q", spec.Kind)
	}
}

func decodeArgs(raw json.RawMessage) (map[string]any, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return map[string]any{}, nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("mcphttp/catalog: arguments must be a JSON object: %w", err)
	}
	if out == nil {
		return map[string]any{}, nil
	}
	return out, nil
}

func buildActionMap(spec DispatchSpec, input map[string]any) (DispatchPlan, error) {
	action, _ := input["action"].(string)
	endpoint, ok := spec.ActionMap[action]
	if !ok || endpoint == "" {
		return DispatchPlan{}, fmt.Errorf("unsupported action: %q", action)
	}
	body := copyMapObject(input["payload"])
	applyWorkspaceFallback(body, input)
	return marshalPost(endpoint, body, nil)
}

func buildUnwrapArgs(spec DispatchSpec, input map[string]any) (DispatchPlan, error) {
	field := spec.UnwrapField
	if field == "" {
		field = "args"
	}
	body := copyMapObject(input[field])
	applyWorkspaceFallback(body, input)
	return marshalPost(spec.Endpoint, body, nil)
}

func buildGet(spec DispatchSpec, input map[string]any) DispatchPlan {
	q := url.Values{}
	if len(spec.QueryPriority) > 0 {
		for _, k := range spec.QueryPriority {
			if s, ok := input[k].(string); ok {
				q.Set(k, s)
				break
			}
		}
	} else {
		for _, k := range spec.QueryFields {
			if v, ok := input[k]; ok && v != nil {
				q.Set(k, stringifyQueryValue(v))
			}
		}
	}
	return DispatchPlan{
		Method:   http.MethodGet,
		Endpoint: spec.Endpoint,
		Query:    q,
	}
}

func buildPost(spec DispatchSpec, input map[string]any) (DispatchPlan, error) {
	if spec.FixedEmptyBody {
		return marshalPost(spec.Endpoint, map[string]any{}, nil)
	}
	var headers map[string]string
	if len(spec.HeaderFromField) > 0 {
		headers = make(map[string]string, len(spec.HeaderFromField))
		for field, hdr := range spec.HeaderFromField {
			if s, ok := input[field].(string); ok {
				headers[hdr] = s
			} else {
				headers[hdr] = ""
			}
		}
	}
	body := make(map[string]any, len(input))
	if len(spec.AllowFields) > 0 {
		for _, k := range spec.AllowFields {
			if v, ok := input[k]; ok {
				body[k] = v
			}
		}
	} else {
		for k, v := range input {
			body[k] = v
		}
	}
	for from, to := range spec.RenameFields {
		if v, ok := body[from]; ok {
			body[to] = v
			delete(body, from)
		}
	}
	for k, v := range spec.Defaults {
		if _, exists := body[k]; !exists {
			body[k] = cloneJSONValue(v)
		}
	}
	for _, k := range spec.OmitBlankFields {
		if s, ok := body[k].(string); ok && strings.TrimSpace(s) == "" {
			delete(body, k)
		}
	}
	return marshalPost(spec.Endpoint, body, headers)
}

func marshalPost(endpoint string, body map[string]any, headers map[string]string) (DispatchPlan, error) {
	if endpoint == "" {
		return DispatchPlan{}, fmt.Errorf("mcphttp/catalog: empty target endpoint")
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return DispatchPlan{}, fmt.Errorf("mcphttp/catalog: encode body for %s: %w", endpoint, err)
	}
	return DispatchPlan{
		Method:       http.MethodPost,
		Endpoint:     endpoint,
		Body:         raw,
		ExtraHeaders: headers,
	}, nil
}

func copyMapObject(v any) map[string]any {
	src, ok := v.(map[string]any)
	if !ok || src == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(src))
	for k, val := range src {
		out[k] = val
	}
	return out
}

func applyWorkspaceFallback(body, input map[string]any) {
	ws, ok := input["workspace_id"].(string)
	if !ok || ws == "" {
		return
	}
	if _, exists := body["workspace_id"]; !exists {
		body["workspace_id"] = ws
	}
}

func stringifyQueryValue(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return fmt.Sprint(t)
		}
		return string(b)
	}
}

func cloneJSONValue(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return v
	}
	return out
}
