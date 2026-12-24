package icgapp

import "testing"

// CD-1139: mapper entries for TF/CAI resource types whose ICG target type already
// exists in the catalog (nat, secret, artifact_registry). Reported by acme-api as
// types_skipped in icg_import-from-state.
func TestTFTypeToICG_CD1139Additions(t *testing.T) {
	cases := map[string]string{
		"google_compute_router_nat":            "nat",
		"google_compute_address":               "nat",
		"google_compute_global_address":        "nat",
		"google_secret_manager_secret_version": "secret",
		"google_artifact_registry_repository":  "artifact_registry",
	}
	for tf, want := range cases {
		if got := tfTypeToICG[tf]; got != want {
			t.Errorf("tfTypeToICG[%q] = %q, want %q", tf, got, want)
		}
	}
}

func TestCAITypeToICG_CD1139Additions(t *testing.T) {
	cases := map[string]string{
		"compute.googleapis.com/Address":             "nat",
		"compute.googleapis.com/GlobalAddress":       "nat",
		"secretmanager.googleapis.com/SecretVersion": "secret",
		"artifactregistry.googleapis.com/Repository": "artifact_registry",
	}
	for cai, want := range cases {
		if got := caiTypeToICG[cai]; got != want {
			t.Errorf("caiTypeToICG[%q] = %q, want %q", cai, got, want)
		}
	}
}
