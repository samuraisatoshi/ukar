package obshttp

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// MaxRequestBodyBytes re-exports the shared request body limit so handlers in
// this package do not need to import httputil directly.
const MaxRequestBodyBytes = httputil.MaxRequestBodyBytes

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	return httputil.DecodeJSON(w, r, dst)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	httputil.WriteJSON(w, status, v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	httputil.WriteError(w, status, msg)
}
