package icg

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// PolicyDomain classifies the infrastructure area a policy governs.
type PolicyDomain string

const (
	DomainIAM        PolicyDomain = "iam"
	DomainNetworking PolicyDomain = "networking"
	DomainSecrets    PolicyDomain = "secrets"
	DomainConfig     PolicyDomain = "config"
	DomainStorage    PolicyDomain = "storage"
	DomainCompute    PolicyDomain = "compute"
)

// PolicySeverity classifies the impact of a policy failure.
type PolicySeverity string

const (
	SeverityViolation PolicySeverity = "violation"
	SeverityWarning   PolicySeverity = "warning"
)

// Policy is a compliance rule applied to the ICG graph.
// The rule JSONB supports two evaluation patterns:
//
//	{for_type: "service", condition: "metadata.service_account != null", message: "..."}
//	{check: "must_have_relation", must_have_relation: "deployed_to", message: "..."}
type Policy struct {
	ID          string          `json:"id"`
	Domain      PolicyDomain    `json:"domain"`
	Severity    PolicySeverity  `json:"severity"`
	Rule        json.RawMessage `json:"rule"`
	Description string          `json:"description"`
	Active      bool            `json:"active"`
	CreatedAt   time.Time       `json:"created_at"`
}

// PolicyStore is the domain port for policy persistence.
type PolicyStore interface {
	AddPolicy(ctx context.Context, p Policy) error
	GetPolicy(ctx context.Context, id string) (Policy, error)
	ListPolicies(ctx context.Context, domain PolicyDomain, severity PolicySeverity, activeOnly bool) ([]Policy, error)
	DeactivatePolicy(ctx context.Context, id string) error
}

var (
	ErrPolicyNotFound  = errors.New("icg: policy not found")
	ErrDuplicatePolicy = errors.New("icg: policy already exists with this id")
	// ErrUnknownPolicyRef is returned when a policy rule references a type or
	// relation that is not present in the ICG catalog (silent false-negative guard).
	ErrUnknownPolicyRef = errors.New("icg: policy rule references unknown type or relation")
)
