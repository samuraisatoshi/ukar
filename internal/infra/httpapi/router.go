package httpapi

import "net/http"

// RouteRegistrar is implemented by each sub-package's primary handler type.
// Sub-packages: httpapi/kanban, httpapi/deploy, httpapi/iac, httpapi/agents, httpapi/rag.
type RouteRegistrar interface {
	RegisterRoutes(mux *http.ServeMux)
}

// RegisterAll delegates route registration to each sub-package registrar.
// Called from cmd/ukar-core/register_*.go after constructing domain handlers.
func RegisterAll(mux *http.ServeMux, registrars ...RouteRegistrar) {
	for _, r := range registrars {
		r.RegisterRoutes(mux)
	}
}
