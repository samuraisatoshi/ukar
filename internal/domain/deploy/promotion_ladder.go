package deploy

import (
	"errors"
	"fmt"
	"strings"
)

// promotion_ladder.go — CD-DEPLOY-ENV-LADDER (EP-DEPLOYMENT-RUNBOOKS W4).
// The env promotion corridor is DATA per workspace (PO decision 2026-07-31:
// acme-api runs dev→prod while the UKAR default remains the full corridor).
// The ladder is the single authority for "what is the next env" and "which
// envs are peers" — promotion enforcement (manifest-target-set) and the
// preflight parity check both consume it.

// Ladder sentinel errors.
var (
	ErrEnvOutsideLadder = errors.New("deploy: env is outside the promotion ladder of the workspace")
	ErrLadderEnd        = errors.New("deploy: last env of the ladder, there is no next one")
)

// PromotionLadder is the ordered corridor of envs a workspace promotes
// through. Always non-empty and deduplicated (construct via
// ParsePromotionLadder or DefaultPromotionLadder).
type PromotionLadder []Env

// DefaultPromotionLadder is the UKAR-wide corridor used when a workspace
// declares none: dev → qa → staging → prod.
func DefaultPromotionLadder() PromotionLadder {
	return PromotionLadder{EnvDev, EnvQA, EnvStaging, EnvProd}
}

// ParsePromotionLadder parses a workspace declaration ("dev,prod"). Empty
// input yields the default corridor. Unknown envs and duplicates are errors
// — a malformed declaration must surface, never silently degrade.
func ParsePromotionLadder(s string) (PromotionLadder, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return DefaultPromotionLadder(), nil
	}
	valid := map[Env]bool{EnvDev: true, EnvQA: true, EnvStaging: true, EnvProd: true}
	seen := map[Env]bool{}
	var out PromotionLadder
	for _, part := range strings.Split(s, ",") {
		e := Env(strings.TrimSpace(part))
		if e == "" {
			continue
		}
		if !valid[e] {
			return nil, fmt.Errorf("deploy: promotion_ladder holds an unknown env %q (valid: dev, qa, staging, prod)", e)
		}
		if seen[e] {
			return nil, fmt.Errorf("deploy: promotion_ladder holds a duplicate env %q", e)
		}
		seen[e] = true
		out = append(out, e)
	}
	if len(out) == 0 {
		return nil, errors.New("deploy: promotion_ladder is empty after parsing")
	}
	return out, nil
}

// Contains reports whether e belongs to the corridor.
func (l PromotionLadder) Contains(e Env) bool {
	for _, le := range l {
		if le == e {
			return true
		}
	}
	return false
}

// Next returns the env after `from` in the corridor. ErrEnvOutsideLadder when
// from is not in the corridor; ErrLadderEnd when from is the last env.
func (l PromotionLadder) Next(from Env) (Env, error) {
	for i, le := range l {
		if le != from {
			continue
		}
		if i == len(l)-1 {
			return "", fmt.Errorf("%w (corredor: %s)", ErrLadderEnd, l)
		}
		return l[i+1], nil
	}
	return "", fmt.Errorf("%w: %q (corredor: %s)", ErrEnvOutsideLadder, from, l)
}

// Filter returns only the manifests whose env belongs to the corridor — the
// peer set the parity check must compare against.
func (l PromotionLadder) Filter(manifests []Manifest) []Manifest {
	out := make([]Manifest, 0, len(manifests))
	for _, m := range manifests {
		if l.Contains(m.Env) {
			out = append(out, m)
		}
	}
	return out
}

// String renders the corridor as "dev→qa→staging→prod" for error messages.
func (l PromotionLadder) String() string {
	parts := make([]string, len(l))
	for i, e := range l {
		parts[i] = string(e)
	}
	return strings.Join(parts, "→")
}
