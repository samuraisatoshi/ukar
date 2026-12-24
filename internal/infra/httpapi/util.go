package httpapi

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// MaxRequestBodyBytes re-exports the limit so existing callers in this package
// (e.g. gctools.go) do not need to import httputil directly.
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
