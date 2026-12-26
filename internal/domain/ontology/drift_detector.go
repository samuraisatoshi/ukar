package ontology

import (
	"fmt"
	"sort"
	"time"
)

// DriftFinding records an ontology edge whose linked code entity hash changed
// without revalidation.
type DriftFinding struct {
	EdgeID      string          `json:"edge_id"`
	WorkspaceID string          `json:"workspace_id"`
	FromID      string          `json:"from_id"`
	ToID        string          `json:"to_id"`
	EdgeKind    RelationKind    `json:"edge_kind"`
	OldHash     string          `json:"old_hash"`
	NewHash     string          `json:"new_hash"`
	PrevStatus  LifecycleStatus `json:"prev_status"`
	Reason      string          `json:"reason"`
	DetectedAt  time.Time       `json:"detected_at"`
}

// DetectHashDrift inspects realized_by, enforced_by, and verified_by edges targeting code
// entities and returns sorted DriftFindings for every implemented or verified
// edge whose stored TargetHash mismatches currentHashes[ToID].
func DetectHashDrift(edges []OntologyEdge, currentHashes map[string]string, now time.Time) []DriftFinding {
	if len(edges) == 0 || len(currentHashes) == 0 {
		return nil
	}
	var out []DriftFinding
	for _, e := range edges {
		if e.ToKind != EndpointCodeEntity {
			continue
		}
		if e.Kind != RelRealizedBy && e.Kind != RelEnforcedBy && e.Kind != RelVerifiedBy {
			continue
		}
		if e.Status != StatusImplemented && e.Status != StatusVerified {
			continue
		}
		if e.TargetHash == "" {
			continue
		}
		newHash, ok := currentHashes[e.ToID]
		if !ok || newHash == "" || newHash == e.TargetHash {
			continue
		}
		out = append(out, DriftFinding{
			EdgeID:      e.ID,
			WorkspaceID: e.WorkspaceID,
			FromID:      e.FromID,
			ToID:        e.ToID,
			EdgeKind:    e.Kind,
			OldHash:     e.TargetHash,
			NewHash:     newHash,
			PrevStatus:  e.Status,
			Reason:      fmt.Sprintf("code entity %s changed hash from %s to %s without revalidation", e.ToID, e.TargetHash, newHash),
			DetectedAt:  now,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EdgeID < out[j].EdgeID })
	return out
}
