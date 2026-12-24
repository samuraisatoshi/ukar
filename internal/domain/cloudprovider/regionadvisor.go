package cloudprovider

import (
	"context"
	"errors"
	"sort"
)

// ErrUnknownProvider is returned by MultiCloudAdvisorService.Recommend when the
// requested provider is not supported.
var ErrUnknownProvider = errors.New("cloudprovider: unknown provider")

// ErrNoCompliantRegion is returned when RequireEUCompliance is set but no
// candidate region satisfies EU data-residency requirements.
var ErrNoCompliantRegion = errors.New("cloudprovider: no EU-compliant region available")

// ProviderName identifies a supported cloud provider for multi-cloud region
// advice.
type ProviderName string

const (
	// ProviderGCP is Google Cloud Platform.
	ProviderGCP ProviderName = "gcp"
	// ProviderAzure is Microsoft Azure.
	ProviderAzure ProviderName = "azure"
)

// Valid reports whether p is a recognised provider.
func (p ProviderName) Valid() bool {
	switch p {
	case ProviderGCP, ProviderAzure:
		return true
	default:
		return false
	}
}

// RegionCriteria expresses what the caller optimises for when choosing a
// region. Weights are relative; they are normalised by the scorer so callers
// may pass any non-negative magnitudes. A zero-value criteria yields equal
// weighting across the three dimensions with no EU constraint.
type RegionCriteria struct {
	// RequireEUCompliance, when true, filters out non-EU-compliant regions
	// entirely rather than merely scoring them lower — a hard GDPR gate.
	RequireEUCompliance bool
	// OriginRegion is the region latency is measured from. Empty means the
	// adapter uses its default reference hub.
	OriginRegion string
	// WeightLatency, WeightCost, WeightCompliance bias the composite score.
	WeightLatency    float64
	WeightCost       float64
	WeightCompliance float64
	// TopN caps the number of recommendations returned. <=0 means DefaultTopN.
	TopN int
}

// DefaultTopN is the recommendation count used when RegionCriteria.TopN <= 0.
const DefaultTopN = 3

// normalizedWeights returns the three weights scaled to sum to 1. When all
// weights are zero it falls back to equal thirds so a zero-value criteria is
// still meaningful.
func (c RegionCriteria) normalizedWeights() (lat, cost, comp float64) {
	lat, cost, comp = c.WeightLatency, c.WeightCost, c.WeightCompliance
	sum := lat + cost + comp
	if sum <= 0 {
		return 1.0 / 3, 1.0 / 3, 1.0 / 3
	}
	return lat / sum, cost / sum, comp / sum
}

// RegionRecommendation is a scored placement suggestion. All scores are
// normalised to [0,1] where higher is better, so TotalScore is directly
// comparable across providers.
type RegionRecommendation struct {
	Region          string       `json:"region"`
	Provider        ProviderName `json:"provider"`
	EUCompliance    bool         `json:"euCompliance"`
	LatencyScore    float64      `json:"latencyScore"`
	CostScore       float64      `json:"costScore"`
	ComplianceScore float64      `json:"complianceScore"`
	TotalScore      float64      `json:"totalScore"`
	Rationale       string       `json:"rationale"`
}

// ComposeTotal computes TotalScore from the per-dimension scores and the
// criteria weights. It is pure domain logic shared by every adapter so scoring
// stays consistent regardless of provider.
func (r *RegionRecommendation) ComposeTotal(c RegionCriteria) {
	lat, cost, comp := c.normalizedWeights()
	r.TotalScore = lat*r.LatencyScore + cost*r.CostScore + comp*r.ComplianceScore
}

// RankTopN sorts recommendations by TotalScore descending (ties broken by
// region name for determinism) and truncates to n. n<=0 uses DefaultTopN.
func RankTopN(recs []RegionRecommendation, n int) []RegionRecommendation {
	if n <= 0 {
		n = DefaultTopN
	}
	sort.SliceStable(recs, func(i, j int) bool {
		if recs[i].TotalScore != recs[j].TotalScore {
			return recs[i].TotalScore > recs[j].TotalScore
		}
		return recs[i].Region < recs[j].Region
	})
	if len(recs) > n {
		recs = recs[:n]
	}
	return recs
}

// RegionAdvisorService recommends provider regions for a single (implied)
// provider, ranked by the supplied criteria. Implemented in the infra layer
// against static latency/cost tables.
type RegionAdvisorService interface {
	// Recommend returns up to criteria.TopN scored regions, best first.
	Recommend(ctx context.Context, criteria RegionCriteria) ([]RegionRecommendation, error)
}

// MultiCloudAdvisorService recommends regions across multiple cloud providers,
// enabling a comparative GCP-vs-Azure placement decision.
type MultiCloudAdvisorService interface {
	// Recommend returns scored regions for the named provider. An unrecognised
	// provider yields ErrUnknownProvider.
	Recommend(ctx context.Context, provider ProviderName, criteria RegionCriteria) ([]RegionRecommendation, error)
}
