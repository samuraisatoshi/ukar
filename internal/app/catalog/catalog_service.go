package catalogapp

import (
	"context"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/catalog"
)

// CatalogPorts bundles the dependencies required by CatalogService.
type CatalogPorts struct {
	Repo catalog.CatalogRepo
}

// CatalogService implements catalog use cases: register, list, audit, and
// dependency-map. It enforces the UKAR governance gate: every infrastructure
// object must have a catalog entry with non-empty description, owner, and
// justification before it may be referenced in code or manifests.
type CatalogService struct {
	ports CatalogPorts
}

// NewCatalogService wires a CatalogService with the given ports.
func NewCatalogService(ports CatalogPorts) *CatalogService {
	return &CatalogService{ports: ports}
}

// Register validates e and persists it (idempotent on name+env+service).
// Returns catalog.ErrMissingDescription, ErrMissingOwner, or
// ErrMissingJustification when the governance invariant is violated.
func (s *CatalogService) Register(ctx context.Context, e catalog.CatalogEntry) error {
	if err := e.Validate(); err != nil {
		return err
	}
	return s.ports.Repo.Upsert(ctx, e)
}

// Get returns the CatalogEntry identified by id, or catalog.ErrNotFound.
func (s *CatalogService) Get(ctx context.Context, id string) (catalog.CatalogEntry, error) {
	return s.ports.Repo.Get(ctx, id)
}

// GetByKey returns the entry for the (name, env, service) natural key, or catalog.ErrNotFound.
func (s *CatalogService) GetByKey(
	ctx context.Context, name string, env catalog.CatalogEnv, service string,
) (catalog.CatalogEntry, error) {
	return s.ports.Repo.GetByKey(ctx, name, env, service)
}

// List returns all entries that match the non-zero fields of f.
func (s *CatalogService) List(ctx context.Context, f catalog.Filter) ([]catalog.CatalogEntry, error) {
	return s.ports.Repo.List(ctx, f)
}

// Delete removes the CatalogEntry identified by id, or catalog.ErrNotFound.
func (s *CatalogService) Delete(ctx context.Context, id string) error {
	return s.ports.Repo.Delete(ctx, id)
}

// Audit returns entries that require attention:
//   - deprecated lifecycle: resource is scheduled for removal but still registered.
//   - planned lifecycle: resource declared but not yet live.
//
// The caller can use this list to drive cleanup sprints or flag stale entries.
func (s *CatalogService) Audit(ctx context.Context) ([]catalog.CatalogEntry, error) {
	deprecated, err := s.ports.Repo.List(ctx, catalog.Filter{Lifecycle: catalog.LifecycleDeprecated})
	if err != nil {
		return nil, fmt.Errorf("catalog audit: deprecated: %w", err)
	}
	planned, err := s.ports.Repo.List(ctx, catalog.Filter{Lifecycle: catalog.LifecyclePlanned})
	if err != nil {
		return nil, fmt.Errorf("catalog audit: planned: %w", err)
	}
	return append(deprecated, planned...), nil
}

// DependencyMap returns a Mermaid flowchart string representing the
// dependency graph for the given service. When service is empty, all
// services in the workspace are included.
//
// Each node is a service; each edge represents a dependency (env_var, secret,
// parameter, credential, service_dep, infra_dep).
func (s *CatalogService) DependencyMap(ctx context.Context, service string) (string, error) {
	f := catalog.Filter{Service: service}
	entries, err := s.ports.Repo.List(ctx, f)
	if err != nil {
		return "", fmt.Errorf("catalog dependency-map: %w", err)
	}

	var sb strings.Builder
	sb.WriteString("graph LR\n")

	for _, e := range entries {
		switch e.Type {
		case catalog.EntryTypeServiceDep, catalog.EntryTypeInfraDep:
			// Draw an edge from the service to the dependency target (Name).
			srcID := mermaidID(e.Service)
			dstID := mermaidID(e.Name)
			fmt.Fprintf(&sb, "  %s[\"%s\"] -->|\"%s\"| %s[\"%s\"]\n",
				srcID, e.Service,
				string(e.Type),
				dstID, e.Name,
			)
		default:
			// Non-graph dependency types: show as a labeled annotation node.
			srcID := mermaidID(e.Service)
			depID := mermaidID(e.Service + "_" + e.Name)
			fmt.Fprintf(&sb, "  %s[\"%s\"] -.->|\"%s\"| %s((\"%s\"))\n",
				srcID, e.Service,
				string(e.Type),
				depID, e.Name,
			)
		}
	}

	return sb.String(), nil
}

// mermaidID converts a human-readable label into a Mermaid-safe node identifier
// by replacing characters that are illegal in unquoted Mermaid IDs with underscores.
func mermaidID(s string) string {
	var sb strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			sb.WriteRune(r)
		default:
			sb.WriteRune('_')
		}
	}
	return sb.String()
}
