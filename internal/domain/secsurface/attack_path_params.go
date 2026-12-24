package secsurface

// attack_path_params.go — the params of the attack_path detector (CD-SECSURF-ATTACK-PATHS).

import (
	"fmt"
	"strconv"
)

// The graphs an attack_path check can search.
const (
	AttackGraphInfra = "infra" // the ICG graph of the workspace
	AttackGraphCode  = "code"  // the call graph of the domain map
)

// AttackPathParams gives the graph and the depth limit of a check. Both params are required.
func AttackPathParams(p map[string]string) (graph string, maxDepth int, err error) {
	graph = p["graph"]
	if graph != AttackGraphInfra && graph != AttackGraphCode {
		return "", 0, fmt.Errorf("attack_path needs graph infra or code, not %q", graph)
	}
	maxDepth, err = strconv.Atoi(p["max_depth"])
	if err != nil || maxDepth < 1 || maxDepth > MaxAttackPathDepth {
		return "", 0, fmt.Errorf("attack_path needs max_depth 1..%d, not %q", MaxAttackPathDepth, p["max_depth"])
	}
	return graph, maxDepth, nil
}

func validateAttackPath(id string, p map[string]string) error {
	if _, _, err := AttackPathParams(p); err != nil {
		return fmt.Errorf("%w: check %s: %v", ErrPackInvalid, id, err)
	}
	return nil
}
