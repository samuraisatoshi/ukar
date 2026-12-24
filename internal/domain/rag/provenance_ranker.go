package rag

import (
	"math"
	"sort"
)

// ProvenanceMultiplier weights evidence strictly by verification trust:
// drifted (0.50) < inferred (0.85) < extracted (1.00) < authored (1.10) < verified (1.25).
func ProvenanceMultiplier(tier ProvenanceTier, drifted bool) float64 {
	if drifted || tier == ProvenanceDrifted {
		return 0.50
	}
	switch tier {
	case ProvenanceVerified:
		return 1.25
	case ProvenanceAuthored:
		return 1.10
	case ProvenanceExtracted:
		return 1.00
	case ProvenanceInferred:
		return 0.85
	default:
		return 0.85
	}
}

// StalenessMultiplier applies smooth hyperbolic decay with a 90-day half-life.
func StalenessMultiplier(ageDays float64) float64 {
	if ageDays <= 0 || math.IsNaN(ageDays) {
		return 1.0
	}
	return 1.0 / (1.0 + ageDays/90.0)
}

// RankByProvenance applies provenance weighting and staleness decay, attaches
// explicit warnings to drifted nodes, and returns a deterministically sorted copy.
func RankByProvenance(nodes []EvidenceNode) []EvidenceNode {
	out := make([]EvidenceNode, len(nodes))
	for i, n := range nodes {
		if n.Drifted && n.DriftWarning == "" {
			n.DriftWarning = "drifted evidence: " + n.ID
		}
		n.Score = n.Score * ProvenanceMultiplier(n.Provenance, n.Drifted) * StalenessMultiplier(n.AgeDays)
		out[i] = n
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		if out[i].Provenance != out[j].Provenance {
			return out[i].Provenance > out[j].Provenance
		}
		if out[i].Hop != out[j].Hop {
			return out[i].Hop < out[j].Hop
		}
		return out[i].ID < out[j].ID
	})
	return out
}
