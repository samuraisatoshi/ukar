package iac

// Resource is a single infrastructure resource managed by an IaC domain.
type Resource struct {
	// Kind identifies the resource type (e.g. "gcp_cloud_run_service").
	Kind ResourceKind `json:"kind"`
	// Name is the unique name of the resource within its domain.
	Name string `json:"name"`
	// Attrs holds provider-specific configuration attributes
	// (e.g. {"region": "us-central1", "min_instances": "1"}).
	// The map is always non-nil on a value returned by a constructor.
	Attrs map[string]string `json:"attrs"`
}

// IaCDomain is the aggregate root for infrastructure-as-code management. It
// groups a named set of Resources under a lifecycle status and records
// inter-domain dependency constraints. Timestamps are not stored here — they
// are persisted by the application layer alongside the domain record.
//
// The struct carries no behaviour that depends on wall-clock time; all time
// values are supplied by the application layer through the Clock port.
type IaCDomain struct {
	// Name is the stable domain identifier (e.g. "payments-db").
	Name string `json:"name"`
	// Status is the current lifecycle state.
	Status DomainStatus `json:"status"`
	// DependsOn lists the names of other IaC domains that must reach the
	// applied state before this domain may be applied.
	DependsOn []string `json:"depends_on"`
	// Resources is the ordered set of infrastructure resources in this domain.
	Resources []Resource `json:"resources"`
	// Governance context — mandatory on new registrations; legacy rows default to "UNSET".
	Description   string `json:"description"`
	Owner         string `json:"owner"`
	Justification string `json:"justification"`
}

// NewIaCDomain constructs a validated IaCDomain in the planned state.
//
// Validation rules:
//   - name must be non-empty (ErrEmptyName).
//
// Defensive copies: dependsOn is copied so later mutation of the input slice
// does not affect the returned domain. Each resource's Attrs map is deep-copied
// for the same reason.
func NewIaCDomain(name string, dependsOn []string, resources []Resource) (IaCDomain, error) {
	if name == "" {
		return IaCDomain{}, ErrEmptyName
	}

	deps := make([]string, len(dependsOn))
	copy(deps, dependsOn)

	res := make([]Resource, len(resources))
	for i, r := range resources {
		attrs := make(map[string]string, len(r.Attrs))
		for k, v := range r.Attrs {
			attrs[k] = v
		}
		res[i] = Resource{Kind: r.Kind, Name: r.Name, Attrs: attrs}
	}

	return IaCDomain{
		Name:      name,
		Status:    DomainStatusPlanned,
		DependsOn: deps,
		Resources: res,
	}, nil
}
