// Package httputil provides shared HTTP response helpers for httpapi sub-packages.
package httputil

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
)

// MaxRequestBodyBytes caps the size of any decoded request body (defence-in-depth
// against request-smuggling and OOM; see OWASP A05).
const MaxRequestBodyBytes = 8 << 20 // 8 MiB

// DecodeJSON decodes the request body into dst, enforcing MaxRequestBodyBytes.
// An over-limit body yields 413, any other parse failure yields 400.
// Returns false (after writing the error) so handlers can return immediately.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, MaxRequestBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			WriteError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return false
		}
		WriteError(w, http.StatusBadRequest, fmt.Sprintf("invalid JSON: %s", err.Error()))
		return false
	}
	return true
}

// WriteJSON encodes v as JSON with the given status code.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError writes {"error": msg} as JSON. 5xx detail is replaced with
// "internal error" before crossing the wire (OWASP A09/A05, CWE-209).
func WriteError(w http.ResponseWriter, status int, msg string) {
	if status >= http.StatusInternalServerError {
		slog.Error("request failed", "status", status, "detail", msg)
		msg = "internal error"
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Error string `json:"error"`
	}{Error: msg})
}
