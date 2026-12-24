package deploy

import "sort"

// EntityKind classifies a deployable resource in the deploy entity graph. The
// string values are the stable identifiers shared with the CD-357 UKAR model
// so ported manifests round-trip without translation.
type EntityKind string

const (
	KindService        EntityKind = "service"
	KindEnvVar         EntityKind = "env-var"
	KindSecret         EntityKind = "secret"
	KindServiceAccount EntityKind = "service-account"
	KindIAMBinding     EntityKind = "iam-binding"
	KindTopic          EntityKind = "topic"
	KindSubscription   EntityKind = "subscription"
	KindBucket         EntityKind = "bucket"
	KindIACDomain      EntityKind = "iac-domain"
)

// EntitySource records which authoring surface declared an entity. The same
// logical resource may be referenced from more than one source; Source records
// the authority that owns its definition.
type EntitySource string

const (
	SourceDeploy        EntitySource = "deploy"
	SourceEventWorkflow EntitySource = "event-workflow"
	SourceIAC           EntitySource = "iac"
)

// DependencyRef is a directed edge from the owning entity to another entity it
// depends on. RequiredAttribute, when non-nil, asserts that the target entity
// must expose the named attribute (checked at validation time, not ordering).
type DependencyRef struct {
	// Kind is the kind of the referenced entity.
	Kind EntityKind
	// ID is the canonical "kind:name" identifier of the referenced entity.
	ID string
	// RequiredAttribute, when set, names an attribute the target must expose.
	RequiredAttribute *string
	// Optional marks a soft dependency: a missing target is tolerated and does
	// not contribute an ordering edge.
	Optional bool
}

// DeployEntity is a single node in the deploy entity graph.
type DeployEntity struct {
	// Kind classifies the resource.
	Kind EntityKind
	// ID is the canonical "kind:name" identifier, unique within a graph.
	ID string
	// Source records the authoring surface that owns this definition.
	Source EntitySource
	// Attributes carries kind-specific configuration (region, image, etc.).
	Attributes map[string]interface{}
	// RequiredAttributes lists attribute keys that must be present for the
	// entity to be considered structurally complete.
	RequiredAttributes []string
	// Dependencies are the directed edges to entities this one depends on.
	Dependencies []DependencyRef
}

// DeployEntityGraph is an immutable collection of deploy entities keyed by ID.
// All mutating operations return a new graph; the receiver is never modified,
// which lets callers share a graph value freely across goroutines.
type DeployEntityGraph struct {
	entities map[string]DeployEntity
}

// NewDeployEntityGraph returns an empty graph ready to accept entities.
func NewDeployEntityGraph() DeployEntityGraph {
	return DeployEntityGraph{entities: map[string]DeployEntity{}}
}

// AddEntity returns a new graph containing e in addition to the receiver's
// entities. The receiver is left unchanged (immutability); an existing entity
// with the same ID is replaced in the returned copy.
func (g DeployEntityGraph) AddEntity(e DeployEntity) DeployEntityGraph {
	next := make(map[string]DeployEntity, len(g.entities)+1)
	for id, ent := range g.entities {
		next[id] = ent
	}
	next[e.ID] = e
	return DeployEntityGraph{entities: next}
}

// GetEntity returns the entity with the given ID and whether it was found.
func (g DeployEntityGraph) GetEntity(id string) (DeployEntity, bool) {
	e, ok := g.entities[id]
	return e, ok
}

// Len reports how many entities the graph contains.
func (g DeployEntityGraph) Len() int { return len(g.entities) }

// IDs returns every entity ID in sorted order, giving callers a deterministic
// view independent of map iteration order.
func (g DeployEntityGraph) IDs() []string {
	ids := make([]string, 0, len(g.entities))
	for id := range g.entities {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// GetDependencies returns the resolved entities that id directly depends on, in
// sorted-ID order. References that do not resolve to a node in the graph are
// skipped; use Validate (via EntityGraphRepo) to surface unresolved references.
func (g DeployEntityGraph) GetDependencies(id string) []DeployEntity {
	owner, ok := g.entities[id]
	if !ok {
		return nil
	}
	seen := map[string]struct{}{}
	deps := make([]DeployEntity, 0, len(owner.Dependencies))
	for _, ref := range owner.Dependencies {
		if _, dup := seen[ref.ID]; dup {
			continue
		}
		if target, found := g.entities[ref.ID]; found {
			seen[ref.ID] = struct{}{}
			deps = append(deps, target)
		}
	}
	sort.Slice(deps, func(i, j int) bool { return deps[i].ID < deps[j].ID })
	return deps
}

// GetDependents returns the entities that directly depend on id (the reverse
// edges), in sorted-ID order.
func (g DeployEntityGraph) GetDependents(id string) []DeployEntity {
	dependents := make([]DeployEntity, 0)
	for _, ent := range g.entities {
		for _, ref := range ent.Dependencies {
			if ref.ID == id {
				dependents = append(dependents, ent)
				break
			}
		}
	}
	sort.Slice(dependents, func(i, j int) bool { return dependents[i].ID < dependents[j].ID })
	return dependents
}

// TopologicalSort returns the entity IDs ordered so that every dependency
// precedes the entities that depend on it (a valid deploy order). It uses
// Kahn's algorithm and returns ErrCyclicDependency when a cycle prevents a
// complete ordering. Optional dependencies and references to entities absent
// from the graph contribute no ordering edge.
func (g DeployEntityGraph) TopologicalSort() ([]string, error) {
	inDegree := make(map[string]int, len(g.entities))
	adjacency := make(map[string][]string, len(g.entities))
	for id := range g.entities {
		inDegree[id] = 0
	}
	for _, ent := range g.entities {
		for _, ref := range ent.Dependencies {
			if ref.Optional {
				continue
			}
			if _, exists := g.entities[ref.ID]; !exists {
				continue
			}
			// Edge dependency -> dependent: the dependency must come first.
			adjacency[ref.ID] = append(adjacency[ref.ID], ent.ID)
			inDegree[ent.ID]++
		}
	}

	queue := make([]string, 0)
	for id, deg := range inDegree {
		if deg == 0 {
			queue = append(queue, id)
		}
	}
	sort.Strings(queue)

	order := make([]string, 0, len(g.entities))
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		order = append(order, node)

		freed := make([]string, 0)
		for _, dependent := range adjacency[node] {
			inDegree[dependent]--
			if inDegree[dependent] == 0 {
				freed = append(freed, dependent)
			}
		}
		if len(freed) > 0 {
			sort.Strings(freed)
			queue = append(queue, freed...)
			sort.Strings(queue)
		}
	}

	if len(order) != len(g.entities) {
		return nil, ErrCyclicDependency
	}
	return order, nil
}

// HasCycle reports whether the graph contains a dependency cycle.
func (g DeployEntityGraph) HasCycle() bool {
	_, err := g.TopologicalSort()
	return err == ErrCyclicDependency
}
