package icgapp

import (
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// InvalidEntity is one entity that must not count as compliant, and why.
type InvalidEntity struct {
	EntityID string   `json:"entity_id"`
	TypeID   string   `json:"type_id"`
	Env      string   `json:"env"`
	Reasons  []string `json:"reasons"`
}

// invalidReasons lists why an entity is not a sound record. Only env:type:name ids are compared
// and only invalid=true declares invalidity, so legacy ids and free-text notes are left alone.
func invalidReasons(ent icg.Entity) []string {
	var reasons []string
	if seg, ok := icg.IDTypeSegment(ent.ID); ok && seg != ent.TypeID {
		reasons = append(reasons, fmt.Sprintf("id %q says type %q but the entity is of type %q", ent.ID, seg, ent.TypeID))
	}
	if strings.EqualFold(metaField(ent.Metadata, icg.MetadataInvalidKey), "true") {
		reasons = append(reasons, "metadata declares the entity invalid (invalid=true)")
	}
	return reasons
}

// validityResults turns each unsound entity into a warning result. Sound
// entities add nothing, so a large env does not gain one run per entity.
func validityResults(entities []icg.Entity) []RuleResult {
	var out []RuleResult
	for _, ent := range entities {
		if reasons := invalidReasons(ent); len(reasons) > 0 {
			out = append(out, RuleResult{
				EntityID: ent.ID, PolicyID: icg.EntityValidityPolicyID, Severity: icg.SeverityWarning,
				Detail: fmt.Sprintf("entity %q is not a sound record: %s", ent.ID, strings.Join(reasons, "; ")),
			})
		}
	}
	return out
}

// invalidEntities lists the unsound entities with their reasons.
func invalidEntities(entities []icg.Entity) []InvalidEntity {
	out := []InvalidEntity{}
	for _, ent := range entities {
		if reasons := invalidReasons(ent); len(reasons) > 0 {
			out = append(out, InvalidEntity{EntityID: ent.ID, TypeID: ent.TypeID, Env: ent.Env, Reasons: reasons})
		}
	}
	return out
}
