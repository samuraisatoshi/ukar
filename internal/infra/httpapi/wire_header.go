package httpapi

import "net/http"

const (
	// WireHeader tells the MCP proxy which wire contract the core speaks (format, if_hash, ref.read).
	WireHeader = "X-Ukar-Wire"
	// WireVersion is the wire contract version (CD-UKAR-RECEIPT-REFERENCE-CONTRACT).
	WireVersion = "v1"
)

// WithWireHeader sets X-Ukar-Wire on every response before the inner handler runs, so errors carry it too.
func WithWireHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(WireHeader, WireVersion)
		next.ServeHTTP(w, r)
	})
}
