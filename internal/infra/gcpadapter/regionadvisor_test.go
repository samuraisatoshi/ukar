package gcpadapter

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/cloudprovider"
)

func TestGCPRegionAdvisor_TopNAndOrdering(t *testing.T) {
	adv := NewGCPRegionAdvisorAdapter()
	recs, err := adv.Recommend(context.Background(), cloudprovider.RegionCriteria{
		RequireEUCompliance: true,
		TopN:                3,
	})
	if err != nil {
		t.Fatalf("Recommend: %v", err)
	}
	if len(recs) != 3 {
		t.Fatalf("want top-3, got %d", len(recs))
	}
	for i, r := range recs {
		if !r.EUCompliance {
			t.Errorf("rec %d (%s) is not EU-compliant but EU was required", i, r.Region)
		}
		if i > 0 && recs[i-1].TotalScore < r.TotalScore {
			t.Errorf("not sorted desc: %v < %v at %d", recs[i-1].TotalScore, r.TotalScore, i)
		}
		if r.TotalScore < 0 || r.TotalScore > 1 {
			t.Errorf("score out of [0,1]: %v", r.TotalScore)
		}
	}
}

func TestGCPRegionAdvisor_EUGateExcludesNonEU(t *testing.T) {
	adv := NewGCPRegionAdvisorAdapter()
	recs, err := adv.Recommend(context.Background(), cloudprovider.RegionCriteria{
		RequireEUCompliance: true,
		TopN:                20, // ask for more than the EU set to prove filtering
	})
	if err != nil {
		t.Fatalf("Recommend: %v", err)
	}
	for _, r := range recs {
		if r.Region == "us-central1" || r.Region == "us-east1" || r.Region == "asia-southeast1" {
			t.Errorf("non-EU region %s leaked through EU gate", r.Region)
		}
	}
}

func TestMultiCloud_AzureAndUnknownProvider(t *testing.T) {
	adv := NewMultiCloudRegionAdvisor()

	az, err := adv.Recommend(context.Background(), cloudprovider.ProviderAzure, cloudprovider.RegionCriteria{TopN: 3})
	if err != nil {
		t.Fatalf("azure Recommend: %v", err)
	}
	if len(az) != 3 {
		t.Fatalf("azure want 3, got %d", len(az))
	}
	for _, r := range az {
		if r.Provider != cloudprovider.ProviderAzure {
			t.Errorf("provider mismatch: %s", r.Provider)
		}
	}

	if _, err := adv.Recommend(context.Background(), cloudprovider.ProviderName("oracle"), cloudprovider.RegionCriteria{}); !errors.Is(err, cloudprovider.ErrUnknownProvider) {
		t.Fatalf("want ErrUnknownProvider, got %v", err)
	}
}

func TestMultiCloud_CostWeightFavoursCheapRegion(t *testing.T) {
	adv := NewMultiCloudRegionAdvisor()
	// Pure cost optimisation, no EU constraint → cheapest GCP region (us-central1, 0.90) wins.
	recs, err := adv.Recommend(context.Background(), cloudprovider.ProviderGCP, cloudprovider.RegionCriteria{
		WeightCost: 1.0,
		TopN:       1,
	})
	if err != nil {
		t.Fatalf("Recommend: %v", err)
	}
	if recs[0].Region != "us-central1" {
		t.Errorf("cost-optimised top pick = %s, want us-central1", recs[0].Region)
	}
}
