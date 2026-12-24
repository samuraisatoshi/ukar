package deploy

// RBACPolicy declares which actions a subject is permitted to perform on a
// given resource. It is intentionally simple: the domain layer carries no
// policy engine; enforcement is delegated to the application layer which
// consults this value object.
type RBACPolicy struct {
	// Subject is the principal whose permissions are described (e.g.
	// "serviceAccount:sa@project.iam.gserviceaccount.com" or a role name).
	Subject string
	// Resource is the resource this policy applies to (e.g. a service name or
	// a glob pattern).
	Resource string
	// Actions is the set of permitted action verbs (e.g. "deploy", "rollback",
	// "promote"). Defensive copies are made in NewRBACPolicy.
	Actions []string
}

// NewRBACPolicy constructs an RBACPolicy with a defensive copy of the actions
// slice.
func NewRBACPolicy(subject, resource string, actions []string) RBACPolicy {
	cp := make([]string, len(actions))
	copy(cp, actions)
	return RBACPolicy{
		Subject:  subject,
		Resource: resource,
		Actions:  cp,
	}
}

// Allows reports whether this policy permits `action` on `resource`.
// The resource check is an exact match; wildcard expansion is not performed at
// the domain layer.
func (p RBACPolicy) Allows(resource, action string) bool {
	if p.Resource != resource {
		return false
	}
	for _, a := range p.Actions {
		if a == action {
			return true
		}
	}
	return false
}
