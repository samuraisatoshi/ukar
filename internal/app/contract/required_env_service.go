package contract

import (
	"context"

	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
)

// required_env_service.go — CD-CONTRACT-REQUIRED-ENV. Resolves the env keys
// canonical contracts demand of a logical service, consumed by
// deploy_preflight as the blocking `contract-required-env` check.

// RequiredEnvService looks up required_env declarations for a service across
// the contracts owned by the deploy's governance group. v1 scope: contracts
// owned by the requestor and/or its governance scope (component→orchestrator)
// — dependents/subscription expansion is a tracked follow-up, not silently
// implied.
type RequiredEnvService struct {
	repo domain.ContractRepository
}

// NewRequiredEnvService wires the lookup service.
func NewRequiredEnvService(repo domain.ContractRepository) *RequiredEnvService {
	return &RequiredEnvService{repo: repo}
}

// RequiredEnvFor returns contractID → required env keys for service, scanning
// contracts owned by each workspace in owners (deduplicated). Deprecated
// contracts still count — retiring a requirement is a contract change, not a
// status flip.
func (s *RequiredEnvService) RequiredEnvFor(ctx context.Context, owners []string, service string) (map[string][]string, error) {
	out := map[string][]string{}
	seen := map[string]bool{}
	for _, ws := range owners {
		if ws == "" || seen[ws] {
			continue
		}
		seen[ws] = true
		cs, err := s.repo.ListByOwner(ctx, ws)
		if err != nil {
			return nil, err
		}
		for _, c := range cs {
			if keys := c.RequiredEnv[service]; len(keys) > 0 {
				out[c.ID] = keys
			}
		}
	}
	return out, nil
}
