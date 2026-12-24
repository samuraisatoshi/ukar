// Package domain holds the UKAR core entities and ports (interfaces).
//
// Architectural rule (Dependency Inversion): this package and its
// sub-packages MUST NOT import internal/infra or internal/app. Dependencies
// point inward — the domain knows nothing about Ollama, Postgres, HTTP, or
// any concrete adapter. Ports are defined here; implementations live in
// internal/infra and are wired in internal/app (the composition root).
package domain
