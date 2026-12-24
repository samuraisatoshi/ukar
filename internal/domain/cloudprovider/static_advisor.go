package cloudprovider

import "sort"

// CostTier is an ordinal cost classification for a cloud region (lower = cheaper).
type CostTier int

const (
	CostTierLow    CostTier = 1
	CostTierMedium CostTier = 2
	CostTierHigh   CostTier = 3
)

// CloudProvider is an alias for ProviderName kept for readability in the static advisor API.
type CloudProvider = ProviderName

// ProviderAWS identifies Amazon Web Services.
const ProviderAWS CloudProvider = "aws"

// AdviseCriteria expresses filtering and ranking preferences for the static advisor.
type AdviseCriteria struct {
	EURequired     bool
	MaxCostTier    CostTier      // 0 means no cost filter
	PreferProvider CloudProvider // boost regions of this provider; empty = no boost
	TopN           int           // 0 means return all
}

// StaticRegion is a region record in the static advisor table.
type StaticRegion struct {
	Name        string
	Provider    CloudProvider
	EUCompliant bool
	CostTier    CostTier
	LatencyMs   int // approximate inter-region p50 latency from EU hub
}

// StaticRecommendation is a scored entry returned by StaticRegionAdvisor.Recommend.
type StaticRecommendation struct {
	Region StaticRegion
	Score  float64
}

// StaticRegionAdvisor is an in-memory region advisor backed by a hardcoded table.
// It satisfies SEC-G05..G08 without any I/O.
type StaticRegionAdvisor struct{ regions []StaticRegion }

// NewStaticRegionAdvisor returns an advisor pre-loaded with the canonical region table.
func NewStaticRegionAdvisor() *StaticRegionAdvisor {
	return &StaticRegionAdvisor{regions: staticRegionTable}
}

// Recommend filters and ranks regions by AdviseCriteria.
// Scores are in [0,1]; a provider preference adds a 0.2 bonus (capped at 1.0).
func (a *StaticRegionAdvisor) Recommend(c AdviseCriteria) []StaticRecommendation {
	var out []StaticRecommendation
	for _, r := range a.regions {
		if c.EURequired && !r.EUCompliant {
			continue
		}
		if c.MaxCostTier > 0 && r.CostTier > c.MaxCostTier {
			continue
		}
		score := 1.0 - float64(r.CostTier-1)/3.0
		if c.PreferProvider != "" && r.Provider == c.PreferProvider {
			score += 0.2
		}
		if score > 1.0 {
			score = 1.0
		}
		out = append(out, StaticRecommendation{Region: r, Score: score})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Region.Name < out[j].Region.Name
	})
	if c.TopN > 0 && len(out) > c.TopN {
		out = out[:c.TopN]
	}
	return out
}

// staticRegionTable is the canonical multi-cloud region list (>= 15 entries, 3 providers).
var staticRegionTable = []StaticRegion{
	// GCP — EU-compliant
	{Name: "europe-west1", Provider: ProviderGCP, EUCompliant: true, CostTier: CostTierLow, LatencyMs: 5},
	{Name: "europe-west2", Provider: ProviderGCP, EUCompliant: true, CostTier: CostTierMedium, LatencyMs: 10},
	{Name: "europe-west3", Provider: ProviderGCP, EUCompliant: true, CostTier: CostTierMedium, LatencyMs: 8},
	{Name: "europe-west4", Provider: ProviderGCP, EUCompliant: true, CostTier: CostTierLow, LatencyMs: 7},
	{Name: "europe-west9", Provider: ProviderGCP, EUCompliant: true, CostTier: CostTierMedium, LatencyMs: 6},
	// GCP — non-EU
	{Name: "us-central1", Provider: ProviderGCP, EUCompliant: false, CostTier: CostTierLow, LatencyMs: 110},
	{Name: "us-east1", Provider: ProviderGCP, EUCompliant: false, CostTier: CostTierLow, LatencyMs: 115},
	{Name: "asia-southeast1", Provider: ProviderGCP, EUCompliant: false, CostTier: CostTierMedium, LatencyMs: 180},
	// AWS — EU-compliant
	{Name: "eu-west-1", Provider: ProviderAWS, EUCompliant: true, CostTier: CostTierMedium, LatencyMs: 12},
	{Name: "eu-central-1", Provider: ProviderAWS, EUCompliant: true, CostTier: CostTierMedium, LatencyMs: 9},
	// AWS — non-EU
	{Name: "us-east-1", Provider: ProviderAWS, EUCompliant: false, CostTier: CostTierLow, LatencyMs: 120},
	{Name: "ap-southeast-1", Provider: ProviderAWS, EUCompliant: false, CostTier: CostTierMedium, LatencyMs: 175},
	// Azure — EU-compliant
	{Name: "westeurope", Provider: ProviderAzure, EUCompliant: true, CostTier: CostTierMedium, LatencyMs: 8},
	{Name: "northeurope", Provider: ProviderAzure, EUCompliant: true, CostTier: CostTierMedium, LatencyMs: 14},
	// Azure — non-EU
	{Name: "eastus", Provider: ProviderAzure, EUCompliant: false, CostTier: CostTierLow, LatencyMs: 118},
	{Name: "southeastasia", Provider: ProviderAzure, EUCompliant: false, CostTier: CostTierHigh, LatencyMs: 170},
}
