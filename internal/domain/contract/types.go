package contract

// ContractType classifies the kind of canonical contract being governed —
// deliberately generic from the start (user decision, EP-CONTRACT-GOV design):
// not just REST APIs, but event schemas, gRPC, SDK packages, and data
// taxonomies (e.g. FinOps label taxonomies) all fit the same registry shape.
type ContractType string

const (
	ContractTypeRESTAPI      ContractType = "rest-api"
	ContractTypeEventSchema  ContractType = "event-schema"
	ContractTypeGRPC         ContractType = "grpc"
	ContractTypeSDKPackage   ContractType = "sdk-package"
	ContractTypeDataTaxonomy ContractType = "data-taxonomy"
)

// Valid reports whether t is one of the recognised contract types.
func (t ContractType) Valid() bool {
	switch t {
	case ContractTypeRESTAPI, ContractTypeEventSchema, ContractTypeGRPC, ContractTypeSDKPackage, ContractTypeDataTaxonomy:
		return true
	}
	return false
}

// ContractStatus is the lifecycle state of a canonical contract.
type ContractStatus string

const (
	// StatusDraft is the initial state — the contract is being formed and has
	// no committed dependents yet.
	StatusDraft ContractStatus = "draft"
	// StatusStable means the contract is the authoritative, consumable surface.
	StatusStable ContractStatus = "stable"
	// StatusDeprecated means the contract still works but consumers should
	// migrate away before StatusSunset.
	StatusDeprecated ContractStatus = "deprecated"
	// StatusSunset is terminal — the contract is no longer honoured.
	StatusSunset ContractStatus = "sunset"
)

// statusTransitions is the canonical Contract lifecycle FSM. Strictly forward
// (draft->stable->deprecated->sunset) — no backward transitions permitted
// (CD-CONTRACT-A1 scope doc: skipping to sunset from anything but deprecated,
// or moving backward, is a domain error).
var statusTransitions = map[ContractStatus][]ContractStatus{
	StatusDraft:      {StatusStable},
	StatusStable:     {StatusDeprecated},
	StatusDeprecated: {StatusSunset},
	StatusSunset:     nil,
}

// Valid reports whether s is one of the recognised statuses.
func (s ContractStatus) Valid() bool {
	_, ok := statusTransitions[s]
	return ok
}

// CanTransitionTo reports whether moving from s to next is permitted by the FSM.
func (s ContractStatus) CanTransitionTo(next ContractStatus) bool {
	for _, allowed := range statusTransitions[s] {
		if allowed == next {
			return true
		}
	}
	return false
}
