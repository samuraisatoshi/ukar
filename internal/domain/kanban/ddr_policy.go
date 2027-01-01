package kanban

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ReviewPolicyRule maps optional reversibility and blast-radius filters to a
// required review tier.
type ReviewPolicyRule struct {
	Name          string           `json:"name"`
	Reversibility DDRReversibility `json:"reversibility,omitempty"`
	BlastRadius   DDRBlastRadius   `json:"blast_radius,omitempty"`
	Tier          DDRReviewTier    `json:"tier"`
}

// ReviewPolicy defines the workspace-scoped rules that determine the minimum
// review authority required before a DDR can move to live.
type ReviewPolicy struct {
	WorkspaceID string             `json:"workspace_id"`
	Rules       []ReviewPolicyRule `json:"rules"`
	PolicyHash  string             `json:"policy_hash"`
	UpdatedBy   string             `json:"updated_by,omitempty"`
	UpdatedAt   time.Time          `json:"updated_at"`
}

// DDRPolicyRepo persists executable workspace review policies in PostgreSQL.
type DDRPolicyRepo interface {
	GetPolicy(ctx context.Context, workspaceID string) (ReviewPolicy, bool, error)
	SavePolicy(ctx context.Context, p ReviewPolicy) error
}

// DefaultReviewPolicy returns the baseline review policy for a workspace.
func DefaultReviewPolicy(workspaceID string) ReviewPolicy {
	p := ReviewPolicy{
		WorkspaceID: workspaceID,
		Rules: []ReviewPolicyRule{
			{Name: "one-way-door", Reversibility: DDROneWayDoor, Tier: DDRTierHumanRequired},
			{Name: "infra-blast", BlastRadius: DDRBlastInfra, Tier: DDRTierHumanRequired},
			{Name: "cross-domain-blast", BlastRadius: DDRBlastCrossDomain, Tier: DDRTierHumanRequired},
			{Name: "module-blast", BlastRadius: DDRBlastModule, Tier: DDRTierPeerAgent},
		},
	}
	p.PolicyHash = p.ComputeHash()
	return p
}

// ComputeHash returns the SHA-256 hex digest of the policy rules.
func (p ReviewPolicy) ComputeHash() string {
	rules := p.Rules
	if rules == nil {
		rules = []ReviewPolicyRule{}
	}
	raw, _ := json.Marshal(rules)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func tierRank(t DDRReviewTier) int {
	switch t {
	case DDRTierHumanRequired:
		return 3
	case DDRTierPeerAgent:
		return 2
	default:
		return 1
	}
}

// EvaluateTier computes the strictest review tier required for d.
// Forced overrides (for example from Parabok --force) ALWAYS require human
// review regardless of custom workspace rules.
func (p ReviewPolicy) EvaluateTier(d DDR) DDRReviewTier {
	if d.ForcedOverride {
		return DDRTierHumanRequired
	}
	best := DDRTierAuto
	for _, r := range p.Rules {
		if r.Reversibility != "" && r.Reversibility != d.Reversibility {
			continue
		}
		if r.BlastRadius != "" && r.BlastRadius != d.BlastRadius {
			continue
		}
		if tierRank(r.Tier) > tierRank(best) {
			best = r.Tier
		}
	}
	return best
}

// RenderMarkdown produces a read-only human summary of the executable policy.
func (p ReviewPolicy) RenderMarkdown() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# Review Policy (%s)\n\n", p.WorkspaceID)
	fmt.Fprintf(&sb, "- Policy hash: `%s`\n", p.ComputeHash())
	fmt.Fprintf(&sb, "- Hard floor: `forced_override=true` always requires `human_required`.\n\n")
	sb.WriteString("| Rule | Reversibility | Blast Radius | Required Tier |\n")
	sb.WriteString("| --- | --- | --- | --- |\n")
	for _, r := range p.Rules {
		rev := string(r.Reversibility)
		if rev == "" {
			rev = "any"
		}
		br := string(r.BlastRadius)
		if br == "" {
			br = "any"
		}
		fmt.Fprintf(&sb, "| %s | %s | %s | %s |\n", r.Name, rev, br, r.Tier)
	}
	return sb.String()
}
