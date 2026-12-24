package depapp

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// ProjectGuard validates workspace pre-conditions before any deploy operation.
type ProjectGuard struct {
	graph *GraphBuilder
}

// NewProjectGuard returns a ProjectGuard backed by the given GraphBuilder.
func NewProjectGuard(graph *GraphBuilder) *ProjectGuard {
	return &ProjectGuard{graph: graph}
}

// GuardViolation describes a single pre-condition failure.
type GuardViolation struct {
	Rule     string
	EntityID string
	Message  string
	Fatal    bool
}

// Check runs all pre-condition checks against workspaceDir. An empty slice
// means the workspace is clear for deploy.
func (g *ProjectGuard) Check(workspaceDir string) ([]GuardViolation, error) {
	var violations []GuardViolation

	manifestPath := filepath.Join(workspaceDir, deployFileName)
	if _, err := os.Stat(manifestPath); errors.Is(err, os.ErrNotExist) {
		return []GuardViolation{{
			Rule:    "missing-manifest",
			Message: "deploy.ukar.yaml not found in workspace",
			Fatal:   true,
		}}, nil
	}

	graph, err := g.graph.Load(workspaceDir)
	if err != nil {
		return nil, err
	}

	if _, err := graph.TopologicalSort(); errors.Is(err, deploy.ErrCyclicDependency) {
		violations = append(violations, GuardViolation{
			Rule:    "cyclic-dependency",
			Message: "dependency cycle detected in entity graph",
			Fatal:   true,
		})
		return violations, nil
	}

	for _, ve := range g.graph.Validate(graph) {
		violations = append(violations, GuardViolation{
			Rule:     ve.Code,
			EntityID: ve.EntityID,
			Message:  ve.Message,
			Fatal:    true,
		})
	}

	for _, id := range graph.IDs() {
		entity, _ := graph.GetEntity(id)
		switch entity.Kind {
		case deploy.KindService:
			if _, ok := entity.Attributes["image"]; !ok {
				violations = append(violations, GuardViolation{
					Rule:     "missing-required-attr",
					EntityID: entity.ID,
					Message:  "service entity is missing required attribute \"image\"",
					Fatal:    true,
				})
			}
		case deploy.KindServiceAccount:
			if _, ok := entity.Attributes["display_name"]; !ok {
				violations = append(violations, GuardViolation{
					Rule:     "missing-required-attr",
					EntityID: entity.ID,
					Message:  "service-account entity is missing attribute \"display_name\"",
					Fatal:    false,
				})
			}
		}
	}

	return violations, nil
}
