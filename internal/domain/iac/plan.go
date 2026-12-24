package iac

// Plan is the proposed change-set that would bring an IaC domain from its
// current observed state to the desired state declared in the domain aggregate.
// Plans are computed by the application layer and stored as plain data here.
type Plan struct {
	// Domain is the name of the IaC domain this plan targets.
	Domain string `json:"domain"`
	// Adds is the list of resources that will be created.
	Adds []Resource `json:"adds"`
	// Changes is the list of resources that will be updated in-place.
	Changes []Resource `json:"changes"`
	// Deletes is the list of resources that will be destroyed.
	Deletes []Resource `json:"deletes"`
}

// BillOfMaterials returns the count of resources in the plan grouped by
// ResourceKind. The count spans Adds, Changes, and Deletes so the caller gets
// the full picture of which resource types are touched regardless of operation.
// An empty plan returns a non-nil empty map.
func (p Plan) BillOfMaterials() map[ResourceKind]int {
	bom := make(map[ResourceKind]int)
	for _, r := range p.Adds {
		bom[r.Kind]++
	}
	for _, r := range p.Changes {
		bom[r.Kind]++
	}
	for _, r := range p.Deletes {
		bom[r.Kind]++
	}
	return bom
}
