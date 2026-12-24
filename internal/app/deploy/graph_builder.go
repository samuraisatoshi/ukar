package depapp

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"

	"gopkg.in/yaml.v3"
)

const (
	deployFileName        = "deploy.ukar.yaml"
	eventWorkflowFileName = "event-workflow.ukar.yaml"
)

// dependencySpec is the YAML form of a single dependency edge. ID is the
// canonical "kind:name" identifier of the target entity.
type dependencySpec struct {
	Kind      string  `yaml:"kind"`
	ID        string  `yaml:"id"`
	Attribute *string `yaml:"attribute"`
	Optional  bool    `yaml:"optional"`
}

// entitySpec is the YAML form shared by every entity kind. Requires lists
// attribute keys that must be present; Attributes carries free-form config.
type entitySpec struct {
	Name       string                 `yaml:"name"`
	Attributes map[string]interface{} `yaml:"attributes"`
	Requires   []string               `yaml:"requires"`
	DependsOn  []dependencySpec       `yaml:"dependsOn"`
}

// deployFile is the YAML schema of deploy.ukar.yaml. Each field groups the
// entities of one kind so the kind is implied by the field, not repeated.
type deployFile struct {
	Services        []entitySpec `yaml:"services"`
	ServiceAccounts []entitySpec `yaml:"serviceAccounts"`
	Secrets         []entitySpec `yaml:"secrets"`
	EnvVars         []entitySpec `yaml:"envVars"`
	IAMBindings     []entitySpec `yaml:"iamBindings"`
	Topics          []entitySpec `yaml:"topics"`
	Subscriptions   []entitySpec `yaml:"subscriptions"`
	Buckets         []entitySpec `yaml:"buckets"`
	IACDomains      []entitySpec `yaml:"iacDomains"`
}

// eventWorkflowFile is the YAML schema of event-workflow.ukar.yaml. It only
// contributes messaging entities; they are merged into the deploy graph.
type eventWorkflowFile struct {
	Topics        []entitySpec `yaml:"topics"`
	Subscriptions []entitySpec `yaml:"subscriptions"`
}

// GraphBuilder constructs a validated deploy.DeployEntityGraph from the YAML
// definition files in a workspace directory. It depends only on the standard
// library and the deploy domain — no infrastructure adapter is involved, so it
// satisfies deploy.EntityGraphRepo and can be injected wherever that port is
// required.
type GraphBuilder struct{}

// NewGraphBuilder returns a ready-to-use GraphBuilder.
func NewGraphBuilder() *GraphBuilder { return &GraphBuilder{} }

// Build parses deploy.ukar.yaml (required) and event-workflow.ukar.yaml
// (optional) from workspaceDir, assembles the entity graph, and validates it.
//
// It returns:
//   - ErrDeployFileNotFound when deploy.ukar.yaml is absent;
//   - ErrYAMLParse (wrapped) when a file cannot be decoded;
//   - ErrGraphValidation (wrapped) when required attributes are missing or a
//     required dependency is unresolved;
//   - deploy.ErrCyclicDependency (wrapped) when the graph contains a cycle.
//
// On success it returns the populated graph.
func (b *GraphBuilder) Build(workspaceDir string) (*deploy.DeployEntityGraph, error) {
	graph, err := b.Load(workspaceDir)
	if err != nil {
		return nil, err
	}

	if problems := b.Validate(graph); len(problems) > 0 {
		return nil, fmt.Errorf("%w: %s", ErrGraphValidation, formatProblems(problems))
	}

	if _, err := graph.TopologicalSort(); err != nil {
		if errors.Is(err, deploy.ErrCyclicDependency) {
			return nil, fmt.Errorf("depapp: graph build failed: %w", err)
		}
		return nil, err
	}

	return &graph, nil
}

// Load reads and parses the workspace YAML files into an entity graph without
// running structural validation or cycle detection. It satisfies the read side
// of deploy.EntityGraphRepo.
func (b *GraphBuilder) Load(workspaceDir string) (deploy.DeployEntityGraph, error) {
	graph := deploy.NewDeployEntityGraph()

	deployRaw, err := os.ReadFile(filepath.Join(workspaceDir, deployFileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return graph, fmt.Errorf("%w: %s", ErrDeployFileNotFound, workspaceDir)
		}
		return graph, fmt.Errorf("depapp: reading %s: %w", deployFileName, err)
	}

	var df deployFile
	if err := yaml.Unmarshal(deployRaw, &df); err != nil {
		return graph, fmt.Errorf("%w: %s: %v", ErrYAMLParse, deployFileName, err)
	}
	graph = appendDeployEntities(graph, df)

	ewGraph, err := b.loadEventWorkflow(workspaceDir, graph)
	if err != nil {
		return graph, err
	}
	return ewGraph, nil
}

// loadEventWorkflow merges event-workflow.ukar.yaml
// entities into graph. An absent file is not an error; any other read or parse failure is.
func (b *GraphBuilder) loadEventWorkflow(workspaceDir string, graph deploy.DeployEntityGraph) (deploy.DeployEntityGraph, error) {
	raw, err := os.ReadFile(filepath.Join(workspaceDir, eventWorkflowFileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return graph, nil
		}
		return graph, fmt.Errorf("depapp: reading %s: %w", eventWorkflowFileName, err)
	}

	var ewf eventWorkflowFile
	if err := yaml.Unmarshal(raw, &ewf); err != nil {
		return graph, fmt.Errorf("%w: %s: %v", ErrYAMLParse, eventWorkflowFileName, err)
	}

	graph = addEntities(graph, deploy.KindTopic, deploy.SourceEventWorkflow, ewf.Topics)
	graph = addEntities(graph, deploy.KindSubscription, deploy.SourceEventWorkflow, ewf.Subscriptions)
	return graph, nil
}

// Validate returns the structural problems in g: missing required attributes
// and unresolved (non-optional) dependency references. It satisfies the
// validation side of deploy.EntityGraphRepo.
func (b *GraphBuilder) Validate(g deploy.DeployEntityGraph) []deploy.ValidationError {
	problems := make([]deploy.ValidationError, 0)
	for _, id := range g.IDs() {
		entity, _ := g.GetEntity(id)
		problems = append(problems, missingAttrProblems(entity)...)
		problems = append(problems, unresolvedRefProblems(g, entity)...)
	}
	return problems
}

func missingAttrProblems(e deploy.DeployEntity) []deploy.ValidationError {
	var out []deploy.ValidationError
	for _, key := range e.RequiredAttributes {
		if _, ok := e.Attributes[key]; !ok {
			out = append(out, deploy.ValidationError{
				EntityID: e.ID,
				Code:     "missing-attr",
				Message:  fmt.Sprintf("required attribute %q is absent", key),
			})
		}
	}
	return out
}

func unresolvedRefProblems(g deploy.DeployEntityGraph, e deploy.DeployEntity) []deploy.ValidationError {
	var out []deploy.ValidationError
	for _, ref := range e.Dependencies {
		target, found := g.GetEntity(ref.ID)
		if !found {
			if ref.Optional {
				continue
			}
			out = append(out, deploy.ValidationError{
				EntityID: e.ID,
				Code:     "unresolved-ref",
				Message:  fmt.Sprintf("dependency %q does not exist in the graph", ref.ID),
			})
			continue
		}
		if ref.RequiredAttribute != nil {
			if _, ok := target.Attributes[*ref.RequiredAttribute]; !ok {
				out = append(out, deploy.ValidationError{
					EntityID: e.ID,
					Code:     "missing-attr",
					Message:  fmt.Sprintf("dependency %q lacks required attribute %q", ref.ID, *ref.RequiredAttribute),
				})
			}
		}
	}
	return out
}

// appendDeployEntities folds every kind section of a deployFile into graph.
func appendDeployEntities(graph deploy.DeployEntityGraph, df deployFile) deploy.DeployEntityGraph {
	graph = addEntities(graph, deploy.KindService, deploy.SourceDeploy, df.Services)
	graph = addEntities(graph, deploy.KindServiceAccount, deploy.SourceDeploy, df.ServiceAccounts)
	graph = addEntities(graph, deploy.KindSecret, deploy.SourceDeploy, df.Secrets)
	graph = addEntities(graph, deploy.KindEnvVar, deploy.SourceDeploy, df.EnvVars)
	graph = addEntities(graph, deploy.KindIAMBinding, deploy.SourceDeploy, df.IAMBindings)
	graph = addEntities(graph, deploy.KindTopic, deploy.SourceDeploy, df.Topics)
	graph = addEntities(graph, deploy.KindSubscription, deploy.SourceDeploy, df.Subscriptions)
	graph = addEntities(graph, deploy.KindBucket, deploy.SourceDeploy, df.Buckets)
	graph = addEntities(graph, deploy.KindIACDomain, deploy.SourceDeploy, df.IACDomains)
	return graph
}

// addEntities converts every spec of the given kind/source into a DeployEntity
// and adds it to the graph, returning the new (immutable) graph.
func addEntities(graph deploy.DeployEntityGraph, kind deploy.EntityKind, source deploy.EntitySource, specs []entitySpec) deploy.DeployEntityGraph {
	for _, spec := range specs {
		graph = graph.AddEntity(toEntity(kind, source, spec))
	}
	return graph
}

func toEntity(kind deploy.EntityKind, source deploy.EntitySource, spec entitySpec) deploy.DeployEntity {
	attrs := spec.Attributes
	if attrs == nil {
		attrs = map[string]interface{}{}
	}
	deps := make([]deploy.DependencyRef, 0, len(spec.DependsOn))
	for _, d := range spec.DependsOn {
		deps = append(deps, deploy.DependencyRef{
			Kind:              deploy.EntityKind(d.Kind),
			ID:                d.ID,
			RequiredAttribute: d.Attribute,
			Optional:          d.Optional,
		})
	}
	return deploy.DeployEntity{
		Kind:               kind,
		ID:                 fmt.Sprintf("%s:%s", kind, spec.Name),
		Source:             source,
		Attributes:         attrs,
		RequiredAttributes: spec.Requires,
		Dependencies:       deps,
	}
}

func formatProblems(problems []deploy.ValidationError) string {
	msgs := make([]string, 0, len(problems))
	for _, p := range problems {
		msgs = append(msgs, fmt.Sprintf("%s [%s]: %s", p.EntityID, p.Code, p.Message))
	}
	sort.Strings(msgs)
	return strings.Join(msgs, "; ")
}

var _ deploy.EntityGraphRepo = (*GraphBuilder)(nil)
