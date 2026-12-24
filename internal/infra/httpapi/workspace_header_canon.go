package httpapi

import (
	"context"
	"net/http"
)

// WorkspaceHeaderName is the header every handler reads to scope a request
// to a workspace. Centralised here so CanonicalizeWorkspaceHeader and
// callers agree on the exact header key.
const WorkspaceHeaderName = "X-Ukar-Workspace"

// CanonicalizeWorkspaceHeader returns middleware that rewrites an incoming
// X-Ukar-Workspace header to its stored canonical casing before the request
// reaches any handler (CD-UKAR-WS-ID-NORMALIZATION). Dozens of handler
// structs across kanban/cardtask/roadmap/etc. each resolve the workspace
// from this header independently (effectiveWS, requireWS and their many
// per-package copies); patching every one of them individually is how a
// roster alias or a stale UKAR_WORKSPACE_ID env var ("AGENT-C") ends up
// resolving to a DIFFERENT literal string than the workspace's own
// canonically-stored id ("agent-c"), silently scoping queries to the wrong
// (empty) row. Rewriting once, here, means every handler downstream sees
// the real stored casing without being individually aware of normalization.
//
// resolve looks up the canonical id for a raw, possibly-mis-cased identity;
// it returns ok=false on no match (unknown workspace, or a header that was
// never a workspace id to begin with), in which case the header is left
// untouched — fail-open, matching every handler's existing behavior for an
// unresolvable workspace.
func CanonicalizeWorkspaceHeader(resolve func(ctx context.Context, raw string) (string, bool)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if raw := r.Header.Get(WorkspaceHeaderName); raw != "" {
				if canonical, ok := resolve(r.Context(), raw); ok && canonical != raw {
					r.Header.Set(WorkspaceHeaderName, canonical)
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
