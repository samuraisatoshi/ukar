package contract

import (
	"context"
	"fmt"

	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
)

// WorkspaceGateFinding reports one contract's evolution-gate visibility
// status for CD-CONTRACT-C2's deploy_preflight hook.
type WorkspaceGateFinding struct {
	ContractID       string
	Decision         GateDecision
	ConsumerCount    int
	SuggestedVersion string
	Plan             string
}

// WorkspaceGateService reports, for every contract owned by a workspace,
// whether a NEW dependent registered after the contract's last published
// version — the one condition worth re-surfacing on every preflight run.
//
// This deliberately does NOT reuse EvolutionGateService.Evaluate (CD-
// CONTRACT-C1): Evaluate answers "is THIS in-flight change under-declared",
// a question that only makes sense once, at registration time. Naively
// replaying it against a contract's last recorded entry on every preflight
// call would flag any contract with an existing consumer and a (normal,
// common) non-breaking last version as permanently Blocked forever — a
// standing false alarm with no new information on each run (CD-CONTRACT-C2
// review finding). Gating on RegisteredAt > last version's CreatedAt makes
// the check answer something that actually changes over time: "has a
// consumer shown up since we last touched this contract that nobody has
// vetted the last change against yet".
//
// Domain-map consumers (ConsumerAnalyzer) have no registration timestamp, so
// they cannot by themselves prove "new" — they still count toward the
// visible ConsumerCount once a finding is Blocked, but only a newly
// registered ContractDependent can trigger Blocked.
type WorkspaceGateService struct {
	contracts  domain.ContractRepository
	dependents domain.ContractDependentRepository
	analyzer   ConsumerAnalyzer
}

// NewWorkspaceGateService constructs a WorkspaceGateService. All three
// dependencies are mandatory.
func NewWorkspaceGateService(contracts domain.ContractRepository, dependents domain.ContractDependentRepository, analyzer ConsumerAnalyzer) *WorkspaceGateService {
	if contracts == nil {
		panic("contract: NewWorkspaceGateService: contracts repository must not be nil")
	}
	if dependents == nil {
		panic("contract: NewWorkspaceGateService: dependents repository must not be nil")
	}
	if analyzer == nil {
		panic("contract: NewWorkspaceGateService: analyzer must not be nil")
	}
	return &WorkspaceGateService{contracts: contracts, dependents: dependents, analyzer: analyzer}
}

// CheckWorkspace evaluates every contract owned by ownerWorkspaceID. A
// contract with no version history (should not happen — Register always
// writes an initial entry via SaveWithVersion, CD-CONTRACT-B1) is skipped
// rather than treated as an error: this is a best-effort visibility check,
// not an authoritative gate.
func (s *WorkspaceGateService) CheckWorkspace(ctx context.Context, ownerWorkspaceID string) ([]WorkspaceGateFinding, error) {
	owned, err := s.contracts.ListByOwner(ctx, ownerWorkspaceID)
	if err != nil {
		return nil, err
	}
	findings := make([]WorkspaceGateFinding, 0, len(owned))
	for _, c := range owned {
		versions, err := s.contracts.ListVersions(ctx, c.ID)
		if err != nil {
			return nil, err
		}
		if len(versions) == 0 {
			continue
		}
		last := versions[len(versions)-1]

		registered, err := s.dependents.ListByContract(ctx, c.ID)
		if err != nil {
			return nil, err
		}
		var newSinceLast int
		for _, d := range registered {
			if d.RegisteredAt.After(last.CreatedAt) {
				newSinceLast++
			}
		}

		var consumerFQNs []string
		if c.LinkedSymbolFQN != "" {
			consumerFQNs, err = s.analyzer.Consumers(ctx, c.OwnerWorkspaceID, c.LinkedSymbolFQN)
			if err != nil {
				return nil, err
			}
		}

		finding := WorkspaceGateFinding{
			ContractID:    c.ID,
			Decision:      GateAdvisory,
			ConsumerCount: len(registered) + len(consumerFQNs),
		}
		if !last.Breaking && newSinceLast > 0 {
			suggested, bumpErr := c.Version.Bump(domain.BumpMajor)
			if bumpErr != nil {
				return nil, bumpErr
			}
			finding.Decision = GateBlocked
			finding.SuggestedVersion = suggested.String()
			finding.Plan = fmt.Sprintf(
				"%d dependente(s) novo(s) registrado(s) apos a ultima versao publicada (%s, declarada nao-breaking) — "+
					"confirme que a mudanca nao afeta esses consumidores; se afetar, publique %s com breaking=true.",
				newSinceLast, last.Version.String(), suggested.String(),
			)
		}
		findings = append(findings, finding)
	}
	return findings, nil
}
