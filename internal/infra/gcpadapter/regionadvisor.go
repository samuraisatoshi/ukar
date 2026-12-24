package gcpadapter

import (
	"context"
	"fmt"
	"math"

	"github.com/samuraisatoshi/ukar/internal/domain/cloudprovider"
)

// regionStat is the static, hardcoded placement profile for one region. These
// figures are deliberately compile-time constants: deriving them from a live
// pricing/latency API at runtime would make a compliance/cost decision depend
// on an external call that can fail silently. Adjust here in code review.
type regionStat struct {
	// latencyMs is the estimated round-trip latency from the EU reference hub
	// (europe-west3 / Frankfurt). Lower is better.
	latencyMs float64
	// costIndex is the relative monthly cost, 1.00 = EU baseline. Lower is better.
	costIndex float64
	// euCompliant marks GDPR/EU data-residency suitability.
	euCompliant bool
	// display is a human-friendly location label used in rationale text.
	display string
}

// gcpRegionTable is the authoritative static GCP placement table. EU compliance
// is cross-checked against the domain's hardcoded set at construction time so
// the two sources can never silently diverge.
var gcpRegionTable = map[string]regionStat{
	"europe-west1":    {latencyMs: 8, costIndex: 1.00, euCompliant: true, display: "Belgium"},
	"europe-west2":    {latencyMs: 12, costIndex: 1.10, euCompliant: true, display: "London"},
	"europe-west3":    {latencyMs: 5, costIndex: 1.05, euCompliant: true, display: "Frankfurt"},
	"europe-west4":    {latencyMs: 7, costIndex: 1.02, euCompliant: true, display: "Netherlands"},
	"europe-west6":    {latencyMs: 10, costIndex: 1.15, euCompliant: true, display: "Zurich"},
	"europe-west9":    {latencyMs: 9, costIndex: 1.08, euCompliant: true, display: "Paris"},
	"us-central1":     {latencyMs: 95, costIndex: 0.90, euCompliant: false, display: "Iowa"},
	"us-east1":        {latencyMs: 85, costIndex: 0.92, euCompliant: false, display: "South Carolina"},
	"asia-southeast1": {latencyMs: 170, costIndex: 1.05, euCompliant: false, display: "Singapore"},
}

// azureRegionTable is the authoritative static Azure placement table for
// multi-cloud comparison. Azure region names differ from GCP, so EU compliance
// is declared explicitly here.
var azureRegionTable = map[string]regionStat{
	"westeurope":         {latencyMs: 7, costIndex: 1.03, euCompliant: true, display: "Netherlands"},
	"northeurope":        {latencyMs: 10, costIndex: 1.00, euCompliant: true, display: "Ireland"},
	"francecentral":      {latencyMs: 9, costIndex: 1.07, euCompliant: true, display: "Paris"},
	"germanywestcentral": {latencyMs: 5, costIndex: 1.06, euCompliant: true, display: "Frankfurt"},
	"uksouth":            {latencyMs: 12, costIndex: 1.09, euCompliant: true, display: "London"},
	"eastus":             {latencyMs: 88, costIndex: 0.91, euCompliant: false, display: "Virginia"},
	"southeastasia":      {latencyMs: 175, costIndex: 1.04, euCompliant: false, display: "Singapore"},
}

// MultiCloudRegionAdvisor implements cloudprovider.MultiCloudAdvisorService and
// is the single owner of the static scoring tables. The GCP single-provider
// advisor delegates to it, so scoring logic exists exactly once.
type MultiCloudRegionAdvisor struct {
	tables map[cloudprovider.ProviderName]map[string]regionStat
}

// NewMultiCloudRegionAdvisor constructs the advisor and validates that every
// GCP region the table marks EU-compliant agrees with the domain's hardcoded
// EU set — a mismatch is a programming error and panics at startup rather than
// shipping a silent compliance bug.
func NewMultiCloudRegionAdvisor() *MultiCloudRegionAdvisor {
	for name, stat := range gcpRegionTable {
		r, err := cloudprovider.NewRegion(name)
		if err != nil {
			panic(fmt.Sprintf("gcpadapter: invalid region in table %q: %v", name, err))
		}
		if r.EUCompliant() != stat.euCompliant {
			panic(fmt.Sprintf("gcpadapter: EU-compliance mismatch for %q (table=%v domain=%v)",
				name, stat.euCompliant, r.EUCompliant()))
		}
	}
	return &MultiCloudRegionAdvisor{
		tables: map[cloudprovider.ProviderName]map[string]regionStat{
			cloudprovider.ProviderGCP:   gcpRegionTable,
			cloudprovider.ProviderAzure: azureRegionTable,
		},
	}
}

// Recommend scores the named provider's regions against the criteria.
func (a *MultiCloudRegionAdvisor) Recommend(_ context.Context, provider cloudprovider.ProviderName, criteria cloudprovider.RegionCriteria) ([]cloudprovider.RegionRecommendation, error) {
	table, ok := a.tables[provider]
	if !ok {
		return nil, fmt.Errorf("%w: %q", cloudprovider.ErrUnknownProvider, provider)
	}
	return scoreTable(provider, table, criteria)
}

// GCPRegionAdvisorAdapter implements cloudprovider.RegionAdvisorService for GCP
// by delegating to the shared multi-cloud advisor with a fixed GCP provider.
type GCPRegionAdvisorAdapter struct {
	multi *MultiCloudRegionAdvisor
}

// NewGCPRegionAdvisorAdapter constructs a GCP-only region advisor.
func NewGCPRegionAdvisorAdapter() *GCPRegionAdvisorAdapter {
	return &GCPRegionAdvisorAdapter{multi: NewMultiCloudRegionAdvisor()}
}

// Recommend scores GCP regions against the criteria.
func (a *GCPRegionAdvisorAdapter) Recommend(ctx context.Context, criteria cloudprovider.RegionCriteria) ([]cloudprovider.RegionRecommendation, error) {
	return a.multi.Recommend(ctx, cloudprovider.ProviderGCP, criteria)
}

// scoreTable is the pure scoring kernel: filter by compliance, min-max normalise
// latency and cost across the candidate set (inverted so lower is better), apply
// the criteria weights, and return the ranked top-N.
func scoreTable(provider cloudprovider.ProviderName, table map[string]regionStat, criteria cloudprovider.RegionCriteria) ([]cloudprovider.RegionRecommendation, error) {
	type candidate struct {
		name    string
		stat    regionStat
		latency float64
	}
	originOffset := 0.0
	if criteria.OriginRegion != "" {
		if o, ok := table[criteria.OriginRegion]; ok {
			originOffset = o.latencyMs
		}
	}

	var cands []candidate
	for name, stat := range table {
		if criteria.RequireEUCompliance && !stat.euCompliant {
			continue
		}
		// Effective latency: distance from the origin's own hub latency when an
		// origin is supplied, else the region's base latency. abs keeps it >= 0.
		eff := stat.latencyMs
		if criteria.OriginRegion != "" {
			eff = math.Abs(stat.latencyMs-originOffset) + 1
		}
		cands = append(cands, candidate{name: name, stat: stat, latency: eff})
	}
	if len(cands) == 0 {
		return nil, cloudprovider.ErrNoCompliantRegion
	}

	minLat, maxLat := cands[0].latency, cands[0].latency
	minCost, maxCost := cands[0].stat.costIndex, cands[0].stat.costIndex
	for _, c := range cands {
		minLat, maxLat = math.Min(minLat, c.latency), math.Max(maxLat, c.latency)
		minCost, maxCost = math.Min(minCost, c.stat.costIndex), math.Max(maxCost, c.stat.costIndex)
	}

	recs := make([]cloudprovider.RegionRecommendation, 0, len(cands))
	for _, c := range cands {
		compliance := 0.0
		if c.stat.euCompliant {
			compliance = 1.0
		}
		rec := cloudprovider.RegionRecommendation{
			Region:          c.name,
			Provider:        provider,
			EUCompliance:    c.stat.euCompliant,
			LatencyScore:    invNormalize(c.latency, minLat, maxLat),
			CostScore:       invNormalize(c.stat.costIndex, minCost, maxCost),
			ComplianceScore: compliance,
		}
		rec.ComposeTotal(criteria)
		rec.Rationale = fmt.Sprintf("%s (%s): ~%.0fms latency, cost index %.2f, EU-compliant=%t",
			c.name, c.stat.display, c.latency, c.stat.costIndex, c.stat.euCompliant)
		recs = append(recs, rec)
	}
	return cloudprovider.RankTopN(recs, criteria.TopN), nil
}

// invNormalize maps v into [0,1] where the minimum of the range scores 1.0 and
// the maximum scores 0.0 (lower-is-better). A degenerate range scores 1.0.
func invNormalize(v, min, max float64) float64 {
	if max == min {
		return 1.0
	}
	return (max - v) / (max - min)
}
