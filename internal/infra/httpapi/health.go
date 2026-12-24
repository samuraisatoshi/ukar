// Package httpapi holds HTTP handlers for ukar-core's transport layer.
package httpapi

import (
	"encoding/json"
	"net/http"
)

// HealthHandler reports service liveness and build version as JSON.
func HealthHandler(version string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status":  "ok",
			"version": version,
		})
	}
}
