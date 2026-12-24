package contract

import (
	"context"
	"fmt"

	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
)

// ConsumerAnalyzer answers "who consumes fqn within workspaceID" — i.e. the
// REVERSE of a dependency traversal. The real adapter (CD-CONTRACT-D1/C2)
// MUST wrap a reverse relation query — e.g.
// RelationQuerier.Query(ctx, ws, "to:"+fqn) (internal/infra/postgres/
// pg_relation_repo.go) — taking each returned relation's From field as the
// consumer FQN. It must NOT wrap dmapp.ImpactService.Impact/Descendants:
// those walk from_fqn->To and return what fqn itself DEPENDS ON, the
// opposite direction (confirmed against QueryService.Implementors, which
// correctly filters rel.To==fqn and hydrates From — CD-CONTRACT-C1 review
// finding). Getting this backwards makes the gate block on a symbol's own
// dependencies instead of its actual consumers.
type ConsumerAnalyzer interface {
	Consumers(ctx context.Context, workspaceID, fqn string) ([]string, error)
}

// GateDecision is the outcome of evaluating a contract change. Modelled as an
// enum (not two independent bools) so an unhandled zero value is visibly
// neither decision, rather than a silently "safe" false/false pair.
type GateDecision string

const (
	// GateBlocked means the evidence proves a real consumer is affected by a
	// change the author declared as non-breaking — the one case the gate
	// exists to catch (an under-declared severity).
	GateBlocked GateDecision = "blocked"
	// GateAdvisory means either no evidence was found, there was nothing to
	// evaluate (no-op), or the author already correctly declared the change
	// as breaking (the evidence is still surfaced, just not blocking).
	GateAdvisory GateDecision = "advisory"
)

// GateResult is the outcome of evaluating a contract change against the
// domain map and the registered dependents.
type GateResult struct {
	Decision GateDecision
	// Evidence lists consumers found affected: registered dependents
	// ("workspace:<id> domain:<domain>", authoritative — CD-CONTRACT-A2/
	// CD-CONTRACT-DOMAIN-REF) and/or
	// domain-map FQNs consuming LinkedSymbolFQN within the owner's workspace
	// (best-effort; cross-workspace consumers are NOT visible to the domain
	// map, which is workspace-scoped — the registered-dependent list is what
	// covers that gap).
	Evidence []string
	// SuggestedVersion is the concrete next version to bump to. Set only
	// when Decision == GateBlocked.
	SuggestedVersion string
	// ConsumerCount is len(Evidence), surfaced separately so callers don't
	// need to re-derive it for structured display.
	ConsumerCount int
	Plan          string
}

// EvolutionGateService evaluates whether a contract change is provably
// risky, using the domain map and registered dependents as the
// deterministic evidence source rather than an LLM judgment call
// (consistent with EP-078's governance-determinism posture).
type EvolutionGateService struct {
	dependents domain.ContractDependentRepository
	analyzer   ConsumerAnalyzer
}

// NewEvolutionGateService constructs an EvolutionGateService. Both
// dependencies are mandatory.
func NewEvolutionGateService(dependents domain.ContractDependentRepository, analyzer ConsumerAnalyzer) *EvolutionGateService {
	if dependents == nil {
		panic("contract: NewEvolutionGateService: dependents repository must not be nil")
	}
	if analyzer == nil {
		panic("contract: NewEvolutionGateService: analyzer must not be nil")
	}
	return &EvolutionGateService{dependents: dependents, analyzer: analyzer}
}

// Evaluate classifies a contract change (design fixed with the user for
// EP-CONTRACT-GOV: "se o domain map não provar que algo quebra, advisory; do
// contrário, apontar o que quebra e o plano" — refined during review to also
// weigh what the author declared, otherwise the gate cannot discriminate a
// harmless no-op from a real removal):
//
//   - result.Changed == false (idempotent no-op, CD-CONTRACT-B1) -> always
//     Advisory; there is nothing to evaluate.
//   - no evidence of any consumer (registered dependent or domain-map
//     consumer) -> Advisory; no proof is possible.
//   - evidence found AND result.Breaking == false -> Blocked: the author
//     under-declared severity and the domain map/dependents prove a real
//     consumer exists. This is the gate's central value.
//   - evidence found AND result.Breaking == true -> Advisory: the author
//     already declared this correctly; the evidence is surfaced for
//     visibility but does not block (dependents are notified via
//     CD-CONTRACT-B2 regardless).
func (s *EvolutionGateService) Evaluate(ctx context.Context, c domain.Contract, result ChangeResult) (GateResult, error) {
	if !result.Changed {
		return GateResult{Decision: GateAdvisory}, nil
	}

	registered, err := s.dependents.ListByContract(ctx, c.ID)
	if err != nil {
		return GateResult{}, err
	}
	evidence := make([]string, 0, len(registered))
	for _, d := range registered {
		evidence = append(evidence, "workspace:"+d.DependentWorkspaceID+" domain:"+d.DependentDomain)
	}

	if c.LinkedSymbolFQN != "" {
		consumers, err := s.analyzer.Consumers(ctx, c.OwnerWorkspaceID, c.LinkedSymbolFQN)
		if err != nil {
			return GateResult{}, err
		}
		evidence = append(evidence, consumers...)
	}

	if len(evidence) == 0 {
		return GateResult{Decision: GateAdvisory}, nil
	}
	if result.Breaking {
		return GateResult{Decision: GateAdvisory, Evidence: evidence, ConsumerCount: len(evidence)}, nil
	}

	suggested, bumpErr := c.Version.Bump(domain.BumpMajor)
	if bumpErr != nil {
		return GateResult{}, bumpErr
	}
	return GateResult{
		Decision:         GateBlocked,
		Evidence:         evidence,
		ConsumerCount:    len(evidence),
		SuggestedVersion: suggested.String(),
		Plan: fmt.Sprintf(
			"%d consumidor(es) conhecido(s) de %s (%s) seriam afetados, mas a mudanca foi declarada nao-breaking. "+
				"Se a mudanca realmente quebra retrocompatibilidade: registre com breaking=true e declared_bump=major "+
				"(proxima versao seria %s), mantenha a versao atual disponivel ate uma janela de deprecation, e notifique "+
				"os dependentes antes do sunset. Se a mudanca e mesmo segura, verifique se LinkedSymbolFQN ainda aponta "+
				"pro simbolo certo.",
			len(evidence), c.ID, c.ContractType, suggested.String(),
		),
	}, nil
}
