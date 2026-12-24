package deploy

import "testing"

// CD-DEPLOY-SA-DRIFT-GATE, task T01: the live account goes to the graph metadata as observed_service_account.

func TestLiveConfigFields_CarriesTheLiveServiceAccount(t *testing.T) {
	f := LiveConfigFields(LiveServiceConfig{Found: true, ServiceAccount: "api-sa@p.iam.gserviceaccount.com"})
	if got := f["observed_service_account"]; got != "api-sa@p.iam.gserviceaccount.com" {
		t.Errorf("observed_service_account = %q, want the live account", got)
	}
}

// An empty value is a real answer: the revision names no account, so it runs as the default account.
func TestLiveConfigFields_KeepsTheKeyWhenTheLiveAccountIsEmpty(t *testing.T) {
	f := LiveConfigFields(LiveServiceConfig{Found: true})
	got, ok := f["observed_service_account"]
	if !ok {
		t.Fatalf("the key observed_service_account is missing: %v", f)
	}
	if got != "" {
		t.Errorf("observed_service_account = %q, want an empty string", got)
	}
}

func TestLiveConfigFields_ServiceAccountDoesNotChangeTheOtherFields(t *testing.T) {
	with := LiveConfigFields(LiveServiceConfig{Found: true, ServiceAccount: "a@p.iam.gserviceaccount.com", VPCConnector: "c", VPCEgress: "e"})
	without := LiveConfigFields(LiveServiceConfig{Found: true, VPCConnector: "c", VPCEgress: "e"})
	for k, v := range without {
		if k == "observed_service_account" {
			continue
		}
		if with[k] != v {
			t.Errorf("field %s = %q with an account, %q without", k, with[k], v)
		}
	}
}
