package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const toolsPathPrefix = "/tools/"

// BindRequestWorkspace refuses a workspace-scoped /tools/ call that names no registered workspace (fail closed).
// Spec: vault 12-Scope-Docs/CD-CORE-WORKSPACE-FAIL-CLOSED.md, section Operation.
func BindRequestWorkspace(resolve func(ctx context.Context, raw string) (string, bool)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tool, ok := toolName(r.URL.Path)
			if !ok {
				next.ServeHTTP(w, r)
				return
			}
			ws := strings.TrimSpace(r.Header.Get(WorkspaceHeaderName))
			if ws == "" {
				r.Header.Del(WorkspaceHeaderName)
				found, err := requestWorkspaceID(r, tool)
				if err != nil {
					writeError(w, http.StatusBadRequest, fmt.Sprintf("cannot read the body of %s: %v", tool, err))
					return
				}
				ws = found
			}
			if IsWorkspaceFreeTool(tool) {
				if ws != "" {
					r.Header.Set(WorkspaceHeaderName, ws)
				}
				next.ServeHTTP(w, r)
				return
			}
			if ws == "" {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("workspace not resolved: the call %s names no workspace and is refused, "+
					"so that it does not write to a different workspace. Send the %s header, give workspace_id, "+
					"or register the folder with workspace_register", tool, WorkspaceHeaderName))
				return
			}
			if _, known := resolve(r.Context(), ws); !known {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("workspace not registered: the call %s names workspace %q, "+
					"which ukar-core does not know. Register it with workspace_register or give a registered workspace_id", tool, ws))
				return
			}
			r.Header.Set(WorkspaceHeaderName, ws)
			next.ServeHTTP(w, r)
		})
	}
}

// toolName returns the <name> of a /tools/<name>[/...] path.
func toolName(path string) (string, bool) {
	rest, ok := strings.CutPrefix(path, toolsPathPrefix)
	if !ok || rest == "" {
		return "", false
	}
	name, _, _ := strings.Cut(rest, "/")
	return name, name != ""
}

// ImplicitWorkspaceField returns the body field that names the target workspace
// for the six workspace-entity mutation tools, or "" for all other tools.
func ImplicitWorkspaceField(tool string) string {
	switch tool {
	case "workspace.update", "workspace.delete", "workspace.set-env", "workspace.unset-env", "workspace.set-active-env":
		return "id"
	case "workspace.rename":
		return "oldId"
	default:
		return ""
	}
}

// requestWorkspaceID reads workspace_id or workspaceId from the query, then from a top-level JSON body, and restores the body.
// For the six workspace-entity mutation tools, it falls back to ImplicitWorkspaceField(tool).
func requestWorkspaceID(r *http.Request, tool string) (string, error) {
	q := r.URL.Query()
	for _, key := range []string{"workspace_id", "workspaceId"} {
		if v := strings.TrimSpace(q.Get(key)); v != "" {
			return v, nil
		}
	}
	if r.Body == nil || r.Body == http.NoBody {
		return "", nil
	}
	raw, err := io.ReadAll(r.Body)
	_ = r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil {
		return "", nil // not a JSON object: the handler reports its own parse error
	}
	for _, key := range []string{"workspace_id", "workspaceId"} {
		var v string
		if msg, ok := top[key]; ok && json.Unmarshal(msg, &v) == nil && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), nil
		}
	}
	if field := ImplicitWorkspaceField(tool); field != "" {
		var v string
		if msg, ok := top[field]; ok && json.Unmarshal(msg, &v) == nil && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), nil
		}
	}
	return "", nil
}
