package iacapp

import (
	"context"
	"sort"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
)

// DomainPorts bundles the domain-related ports DomainService depends on.
type DomainPorts struct {
	Domains iac.DomainRepo
}

// DomainService implements IaC domain lifecycle use cases: init, list, get,
// plan diffing, and dependency-order computation.
type DomainService struct {
	ports DomainPorts
	clock iac.Clock
}

// NewDomainService wires a DomainService with the given ports and clock.
func NewDomainService(ports DomainPorts, clock iac.Clock) *DomainService {
	return &DomainService{ports: ports, clock: clock}
}

// Init constructs a new IaCDomain in the planned state via iac.NewIaCDomain and
// persists it. Returns iac.ErrEmptyName if name is empty.
// description, owner, justification default to "UNSET" when empty.
func (s *DomainService) Init(
	ctx context.Context,
	name string,
	dependsOn []string,
	resources []iac.Resource,
	description, owner, justification string,
) (iac.IaCDomain, error) {
	d, err := iac.NewIaCDomain(name, dependsOn, resources)
	if err != nil {
		return iac.IaCDomain{}, err
	}
	d.Description = description
	d.Owner = owner
	d.Justification = justification
	if err := s.ports.Domains.Save(ctx, d); err != nil {
		return iac.IaCDomain{}, err
	}
	return d, nil
}

// List returns all known IaC domains from the repository.
func (s *DomainService) List(ctx context.Context) ([]iac.IaCDomain, error) {
	return s.ports.Domains.List(ctx)
}

// Get returns the IaCDomain by name. Returns iac.ErrNotFound if absent.
func (s *DomainService) Get(ctx context.Context, name string) (iac.IaCDomain, error) {
	return s.ports.Domains.Get(ctx, name)
}

// Plan computes the change-set that would bring the named domain from its
// current observed state (from the repo) to the desired state. Resources are
// keyed by Resource.Name:
//
//   - Adds: present in desired, absent in current.
//   - Changes: present in both but Attrs differ.
//   - Deletes: present in current, absent in desired.
//
// Returns iac.ErrNotFound if the named domain does not exist in the repo.
// The caller may call plan.BillOfMaterials() for a kind-level summary.
func (s *DomainService) Plan(ctx context.Context, name string, desired iac.IaCDomain) (iac.Plan, error) {
	current, err := s.ports.Domains.Get(ctx, name)
	if err != nil {
		return iac.Plan{}, err
	}

	currentMap := make(map[string]iac.Resource, len(current.Resources))
	for _, r := range current.Resources {
		currentMap[r.Name] = r
	}
	desiredMap := make(map[string]iac.Resource, len(desired.Resources))
	for _, r := range desired.Resources {
		desiredMap[r.Name] = r
	}

	plan := iac.Plan{Domain: name}

	// Adds: in desired, not in current.
	for rName, r := range desiredMap {
		if _, exists := currentMap[rName]; !exists {
			plan.Adds = append(plan.Adds, r)
		}
	}

	// Changes: in both, Attrs differ.
	for rName, dr := range desiredMap {
		if cr, exists := currentMap[rName]; exists && !attrsEqual(cr.Attrs, dr.Attrs) {
			plan.Changes = append(plan.Changes, dr)
		}
	}

	// Deletes: in current, not in desired.
	for rName, r := range currentMap {
		if _, exists := desiredMap[rName]; !exists {
			plan.Deletes = append(plan.Deletes, r)
		}
	}

	// Sort for deterministic output (map iteration order is not guaranteed).
	sortResources(plan.Adds)
	sortResources(plan.Changes)
	sortResources(plan.Deletes)

	return plan, nil
}

// DependencyOrder returns all domain names in a topological order (dependencies
// before dependents) using Kahn's algorithm. Returns iac.ErrDomainCycle if the
// dependency graph contains a cycle.
//
// Dependencies that reference domain names not present in the repository are
// treated as already-satisfied externals and do not contribute to in-degree
// counts.
func (s *DomainService) DependencyOrder(ctx context.Context) ([]string, error) {
	domains, err := s.ports.Domains.List(ctx)
	if err != nil {
		return nil, err
	}

	known := make(map[string]struct{}, len(domains))
	for _, d := range domains {
		known[d.Name] = struct{}{}
	}

	// inDegree counts how many known predecessors each domain has.
	// successors maps a domain name to the list of domains that depend on it.
	inDegree := make(map[string]int, len(domains))
	successors := make(map[string][]string, len(domains))
	for _, d := range domains {
		if _, ok := inDegree[d.Name]; !ok {
			inDegree[d.Name] = 0
		}
		for _, dep := range d.DependsOn {
			if _, ok := known[dep]; !ok {
				continue // external / unknown dependency — treat as satisfied
			}
			inDegree[d.Name]++
			successors[dep] = append(successors[dep], d.Name)
		}
	}

	// Seed the queue with zero in-degree nodes, sorted for determinism.
	queue := make([]string, 0, len(domains))
	for name, deg := range inDegree {
		if deg == 0 {
			queue = append(queue, name)
		}
	}
	sort.Strings(queue)

	order := make([]string, 0, len(domains))
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		order = append(order, node)

		newZeros := make([]string, 0)
		for _, succ := range successors[node] {
			inDegree[succ]--
			if inDegree[succ] == 0 {
				newZeros = append(newZeros, succ)
			}
		}
		sort.Strings(newZeros)
		queue = append(queue, newZeros...)
	}

	if len(order) != len(domains) {
		return nil, iac.ErrDomainCycle
	}
	return order, nil
}

// attrsEqual reports whether two resource attribute maps have identical
// contents. Both nil maps compare as equal (len 0 == len 0).
func attrsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

// sortResources sorts a slice of Resources by Name for deterministic output.
func sortResources(rs []iac.Resource) {
	sort.Slice(rs, func(i, j int) bool { return rs[i].Name < rs[j].Name })
}
