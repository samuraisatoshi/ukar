package wshttp

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// Thin re-exports of the shared HTTP helpers so the workspace handlers do not
// need to qualify httputil at every call site. These mirror the wrappers that
// live in the parent httpapi package.

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	return httputil.DecodeJSON(w, r, dst)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	httputil.WriteJSON(w, status, v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	httputil.WriteError(w, status, msg)
}
