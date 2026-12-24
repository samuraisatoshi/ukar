package deploy

import (
	"errors"
	"strings"
)

// Pure rules of the retire of a manifest (CD-DEPLOY-MANIFEST-RETIRE).
// Spec: 11-Domain-Reference/CD-DEPLOY-MANIFEST-RETIRE-spec.

// MaxRetireReasonLength is the longest reason, in bytes. The graph applies the same
// limit to the reason of an entity removal, so a reason that passes here cannot fail there.
const MaxRetireReasonLength = 500

// ErrRetireReasonRequired is returned when the reason is empty or too long.
var ErrRetireReasonRequired = errors.New("deploy: a retire needs a reason of 1 to 500 bytes")

// RetireStep names one step of a retire.
type RetireStep string

const (
	// RetireStepArchive saves the full copy of the manifest.
	RetireStepArchive RetireStep = "archive"
	// RetireStepDeleteManifest deletes the manifest.
	RetireStepDeleteManifest RetireStep = "delete-manifest"
	// RetireStepRemoveEntity removes the graph entity of the service and its edges.
	RetireStepRemoveEntity RetireStep = "remove-entity"
	// RetireStepAudit writes the audit entry.
	RetireStepAudit RetireStep = "audit"
)

// RetirePlan is the ordered list of steps of one retire. The order is the rule: the copy
// goes first, and the manifest goes before the entity, so no derivation can make the
// entity again between the two steps.
type RetirePlan struct {
	Service string
	Env     Env
	Reason  string
	Steps   []RetireStep
}

// CleanRetireReason trims the reason and checks its length.
func CleanRetireReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || len(reason) > MaxRetireReasonLength {
		return "", ErrRetireReasonRequired
	}
	return reason, nil
}

// PlanRetire builds the plan for a manifest. A service with no graph entity has no
// remove-entity step.
func PlanRetire(m Manifest, reason string, hasEntity bool) (RetirePlan, error) {
	clean, err := CleanRetireReason(reason)
	if err != nil {
		return RetirePlan{}, err
	}
	steps := []RetireStep{RetireStepArchive, RetireStepDeleteManifest}
	if hasEntity {
		steps = append(steps, RetireStepRemoveEntity)
	}
	steps = append(steps, RetireStepAudit)
	return RetirePlan{Service: m.Service, Env: m.Env, Reason: clean, Steps: steps}, nil
}

// MaskedManifest returns a copy of m with the value of each secret env var replaced by
// the mask. The env var list of m is not changed.
func MaskedManifest(m Manifest) Manifest {
	if len(m.EnvVars) == 0 {
		return m
	}
	vars := make([]EnvVar, len(m.EnvVars))
	for i, ev := range m.EnvVars {
		vars[i] = ev.Masked()
	}
	m.EnvVars = vars
	return m
}
