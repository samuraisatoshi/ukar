package icgapp_test

// CD-DEPLOY-DERIVE-STATIC-SITE: the rule that gives a manifest its entity type, and the ids that follow from it.

import (
	"reflect"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
)

func TestManifestEntityType(t *testing.T) {
	tests := []struct {
		workload string
		want     string
	}{
		{"static-site", "firebase_hosting_site"},
		{"", "service"},
		{"cloud-run", "service"},
		{"go-binary", "service"},
		{"unknown-workload", "service"},
		{"Static-Site", "service"},
		{" static-site", "service"},
		{"static-sites", "service"},
		{"static_site", "service"},
	}
	for _, tt := range tests {
		if got := icgapp.ManifestEntityType(tt.workload); got != tt.want {
			t.Errorf("ManifestEntityType(%q) = %q, want %q", tt.workload, got, tt.want)
		}
	}
}

func TestTheConstantsHoldTheValuesOfTheRegistry(t *testing.T) {
	if icgapp.TypeFirebaseHostingSite != "firebase_hosting_site" || icgapp.TypeService != "service" || icgapp.WorkloadStaticSite != "static-site" {
		t.Errorf("constants = %q %q %q", icgapp.TypeFirebaseHostingSite, icgapp.TypeService, icgapp.WorkloadStaticSite)
	}
}

func TestManifestEntityID(t *testing.T) {
	tests := []struct{ env, workload, service, want string }{
		{"dev", "static-site", "client-portal", "dev:firebase_hosting_site:client-portal"},
		{"prod", "static-site", "client-portal", "prod:firebase_hosting_site:client-portal"},
		{"dev", "cloud-run", "core-api", "dev:service:core-api"},
		{"dev", "", "core-api", "dev:service:core-api"},
	}
	for _, tt := range tests {
		if got := icgapp.ManifestEntityID(tt.env, tt.workload, tt.service); got != tt.want {
			t.Errorf("ManifestEntityID(%q, %q, %q) = %q, want %q", tt.env, tt.workload, tt.service, got, tt.want)
		}
	}
}

// A static site may also have the legacy service entity. Any other workload has one id only.
func TestManifestEntityIDs(t *testing.T) {
	if got, want := icgapp.ManifestEntityIDs("dev", "static-site", "client-portal"), []string{"dev:firebase_hosting_site:client-portal", "dev:service:client-portal"}; !reflect.DeepEqual(got, want) {
		t.Errorf("static site ids = %v, want %v", got, want)
	}
	for _, workload := range []string{"", "cloud-run", "go-binary", "unknown-workload"} {
		if got, want := icgapp.ManifestEntityIDs("dev", workload, "core-api"), []string{"dev:service:core-api"}; !reflect.DeepEqual(got, want) {
			t.Errorf("workload %q ids = %v, want %v", workload, got, want)
		}
	}
}
