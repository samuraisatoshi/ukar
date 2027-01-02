package swarm

import (
	"fmt"
	"strings"
)

// OrgTrack separates Strategy/Specification work from Delivery/Landing work.
type OrgTrack string

const (
	TrackStrategy OrgTrack = "strategy"
	TrackDelivery OrgTrack = "delivery"
)

// OrgRole classifies a worker inside the two-pillar org-chart topology (EP-ORG-CHART-LANDER-01).
type OrgRole string

const (
	OrgRoleBacklog    OrgRole = "backlog"
	OrgRoleResearch   OrgRole = "research"
	OrgRoleFormalizer OrgRole = "formalizer"
	OrgRoleExecutor   OrgRole = "executor"
	OrgRolePerfDemon  OrgRole = "perf_demon"
	OrgRoleLander     OrgRole = "lander"
)

// NormalizeOrgRole normalizes raw role text. Empty defaults to OrgRoleExecutor.
// Accepts "perf-demon" as an alias for OrgRolePerfDemon.
func NormalizeOrgRole(raw string) (OrgRole, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return OrgRoleExecutor, nil
	}
	if v == "perf-demon" {
		return OrgRolePerfDemon, nil
	}
	r := OrgRole(v)
	if !r.Valid() {
		return "", fmt.Errorf("%w: %q", ErrInvalidOrgRole, raw)
	}
	return r, nil
}

// Valid reports whether r is a supported org-chart role.
func (r OrgRole) Valid() bool {
	switch r {
	case OrgRoleBacklog, OrgRoleResearch, OrgRoleFormalizer, OrgRoleExecutor, OrgRolePerfDemon, OrgRoleLander:
		return true
	}
	return false
}

// Track returns the pillar (strategy or delivery) that owns role r.
func (r OrgRole) Track() OrgTrack {
	switch r {
	case OrgRoleBacklog, OrgRoleResearch, OrgRoleFormalizer:
		return TrackStrategy
	default:
		return TrackDelivery
	}
}

// CanMutateCode reports whether role r may modify production source files.
func (r OrgRole) CanMutateCode() bool {
	return r == OrgRoleExecutor || r == OrgRolePerfDemon || r == OrgRoleLander
}

// CanLandToMain reports whether role r may acquire and finish landing requests targeting main.
func (r OrgRole) CanLandToMain() bool {
	return r == OrgRoleLander
}

// RequiresMeasuredBenchmark reports whether role r must attach measured benchmark evidence before landing.
func (r OrgRole) RequiresMeasuredBenchmark() bool {
	return r == OrgRolePerfDemon
}

// ContractGuidance returns concise role instructions appended to native worker briefs.
func (r OrgRole) ContractGuidance() string {
	switch r {
	case OrgRoleBacklog:
		return "Org Role: backlog (strategy). Triage issues, groom acceptance criteria, and gate claims before edits start."
	case OrgRoleResearch:
		return "Org Role: research (strategy). Run measured evaluations and record rejected hypotheses before locking a design."
	case OrgRoleFormalizer:
		return "Org Role: formalizer (strategy). Maintain Domain Ontology rules and Spock/TLA+ specs; do not land directly to main."
	case OrgRolePerfDemon:
		return "Org Role: perf_demon (delivery). Optimize latency, throughput, or resource budgets. Measured benchmark evidence is mandatory before landing."
	case OrgRoleLander:
		return "Org Role: lander (delivery). Sole writer authorized to land verified cards onto main via swarm.land-claim and swarm.land-finish."
	default:
		return "Org Role: executor (delivery). Claim the card first, implement inside an isolated worktree, and submit via swarm.land-submit instead of pushing main."
	}
}
