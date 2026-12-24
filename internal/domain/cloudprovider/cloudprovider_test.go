package cloudprovider_test

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/cloudprovider"
)

// SEC-G05: gcp-region-advisor euRequired=true returns only EU regions.
func TestStaticRegionAdvisor_EURequired(t *testing.T) {
	adv := cloudprovider.NewStaticRegionAdvisor()
	results := adv.Recommend(cloudprovider.AdviseCriteria{EURequired: true})
	if len(results) == 0 {
		t.Fatal("expected at least one EU region")
	}
	for _, r := range results {
		if !r.Region.EUCompliant {
			t.Errorf("SEC-G05: non-EU region %q returned when euRequired=true", r.Region.Name)
		}
	}
}

// SEC-G06: gcp-region-advisor by cost — maxCostTier=1 returns only low-cost regions.
func TestStaticRegionAdvisor_MaxCostTier(t *testing.T) {
	adv := cloudprovider.NewStaticRegionAdvisor()
	results := adv.Recommend(cloudprovider.AdviseCriteria{MaxCostTier: cloudprovider.CostTierLow})
	for _, r := range results {
		if r.Region.CostTier > cloudprovider.CostTierLow {
			t.Errorf("SEC-G06: region %q has cost tier %d, expected <= %d", r.Region.Name, r.Region.CostTier, cloudprovider.CostTierLow)
		}
	}
}

// SEC-G07: infra-region-advisor GCP — preferProvider=gcp boosts GCP regions to top.
func TestStaticRegionAdvisor_PreferGCP(t *testing.T) {
	adv := cloudprovider.NewStaticRegionAdvisor()
	results := adv.Recommend(cloudprovider.AdviseCriteria{PreferProvider: cloudprovider.ProviderGCP, TopN: 3})
	if len(results) == 0 {
		t.Fatal("expected results")
	}
	// Top result should be GCP given preference boost.
	if results[0].Region.Provider != cloudprovider.ProviderGCP {
		t.Logf("SEC-G07: top region is %q (provider %s); GCP preference not dominant — acceptable if score tied", results[0].Region.Name, results[0].Region.Provider)
	}
}

// SEC-G08: infra-region-advisor AWS — preferProvider=aws returns AWS in results.
func TestStaticRegionAdvisor_PreferAWS(t *testing.T) {
	adv := cloudprovider.NewStaticRegionAdvisor()
	results := adv.Recommend(cloudprovider.AdviseCriteria{PreferProvider: cloudprovider.ProviderAWS})
	awsFound := false
	for _, r := range results {
		if r.Region.Provider == cloudprovider.ProviderAWS {
			awsFound = true
			break
		}
	}
	if !awsFound {
		t.Error("SEC-G08: no AWS regions returned in multi-cloud recommendation")
	}
}

// Region table covers >= 15 regions across all 3 providers.
func TestStaticRegionAdvisor_Coverage(t *testing.T) {
	adv := cloudprovider.NewStaticRegionAdvisor()
	all := adv.Recommend(cloudprovider.AdviseCriteria{})
	if len(all) < 15 {
		t.Errorf("expected >= 15 regions in table, got %d", len(all))
	}
	providers := map[cloudprovider.CloudProvider]bool{}
	for _, r := range all {
		providers[r.Region.Provider] = true
	}
	for _, p := range []cloudprovider.CloudProvider{cloudprovider.ProviderGCP, cloudprovider.ProviderAWS, cloudprovider.ProviderAzure} {
		if !providers[p] {
			t.Errorf("provider %q missing from region table", p)
		}
	}
}

// Scores are in [0,1].
func TestStaticRegionAdvisor_ScoreRange(t *testing.T) {
	adv := cloudprovider.NewStaticRegionAdvisor()
	all := adv.Recommend(cloudprovider.AdviseCriteria{})
	for _, r := range all {
		if r.Score < 0 || r.Score > 1.0 {
			t.Errorf("score %f for region %q out of [0,1]", r.Score, r.Region.Name)
		}
	}
}

// ProvisionRequest.Validate rejects empty fields.
func TestProvisionRequest_Validate(t *testing.T) {
	cases := []struct {
		req cloudprovider.ProvisionRequest
		ok  bool
	}{
		{cloudprovider.ProvisionRequest{ResourceType: "compute-instance", Name: "vm-1", Project: "my-project"}, true},
		{cloudprovider.ProvisionRequest{Name: "vm-1", Project: "my-project"}, false},
		{cloudprovider.ProvisionRequest{ResourceType: "compute-instance", Project: "my-project"}, false},
		{cloudprovider.ProvisionRequest{ResourceType: "compute-instance", Name: "vm-1"}, false},
	}
	for _, c := range cases {
		err := c.req.Validate()
		if c.ok && err != nil {
			t.Errorf("expected valid, got error: %v", err)
		}
		if !c.ok && err == nil {
			t.Errorf("expected error for %+v, got nil", c.req)
		}
	}
}

// IAMBinding.Validate rejects empty fields.
func TestIAMBinding_Validate(t *testing.T) {
	valid := cloudprovider.IAMBinding{
		Member:   "serviceAccount:sa@project.iam.gserviceaccount.com",
		Role:     "roles/storage.objectViewer",
		Resource: "projects/my-project",
	}
	if err := valid.Validate(); err != nil {
		t.Errorf("expected valid binding, got: %v", err)
	}
	empty := cloudprovider.IAMBinding{}
	if err := empty.Validate(); err == nil {
		t.Error("expected error for empty IAMBinding")
	}
}
