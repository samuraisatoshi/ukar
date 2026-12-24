package icgapp_test

import (
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
)

const tfStateFixture = `{
  "version": 4,
  "resources": [
    {"mode":"managed","type":"google_storage_bucket","name":"assets","instances":[{"attributes":{"name":"my-assets-bucket","project":"proj-x","location":"US"}}]},
    {"mode":"managed","type":"google_service_account","name":"runner","instances":[{"attributes":{"email":"runner@proj-x.iam.gserviceaccount.com","account_id":"runner"}}]},
    {"mode":"managed","type":"google_secret_manager_secret","name":"dbpass","instances":[{"attributes":{"secret_id":"projects/proj-x/secrets/db-password"}}]},
    {"mode":"data","type":"google_project","name":"cur","instances":[{"attributes":{"name":"proj-x"}}]},
    {"mode":"managed","type":"google_bigquery_dataset","name":"warehouse","instances":[{"attributes":{"dataset_id":"warehouse"}}]},
    {"mode":"managed","type":"google_compute_instance","name":"legacy","instances":[{"attributes":{"name":"legacy-vm"}}]}
  ]
}`

func TestTerraformParser_MapsManagedResources(t *testing.T) {
	entities, skipped, err := icgapp.TerraformParser{}.Parse([]byte(tfStateFixture), "prod")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(entities) != 4 {
		t.Fatalf("want 4 entities, got %d: %+v", len(entities), entities)
	}

	byType := map[string]string{}
	for _, e := range entities {
		byType[e.TypeID] = e.Name
		if e.Env != "prod" {
			t.Errorf("entity %s env = %q, want prod", e.ID, e.Env)
		}
		if e.ID == "" {
			t.Errorf("entity %s has empty ID", e.Name)
		}
	}
	if got := byType["bucket"]; got != "my-assets-bucket" {
		t.Errorf("bucket name = %q", got)
	}
	if got := byType["service_account"]; got != "runner@proj-x.iam.gserviceaccount.com" {
		t.Errorf("service_account name = %q", got)
	}
	// Secret path must be normalized to its last segment.
	if got := byType["secret"]; got != "db-password" {
		t.Errorf("secret name = %q, want db-password", got)
	}
	// bigquery_dataset is now a mapped type (CD-1127).
	if got := byType["bigquery_dataset"]; got != "warehouse" {
		t.Errorf("bigquery_dataset name = %q, want warehouse", got)
	}

	if len(skipped) != 1 || skipped[0] != "google_compute_instance" {
		t.Errorf("skipped = %v, want [google_compute_instance]", skipped)
	}
}

const tfFirebaseFixture = `{
  "version": 4,
  "resources": [
    {"mode":"managed","type":"google_firebase_web_app","name":"web","instances":[{"attributes":{"display_name":"menu-web"}}]},
    {"mode":"managed","type":"google_firebase_android_app","name":"android","instances":[{"attributes":{"display_name":"menu-android"}}]},
    {"mode":"managed","type":"google_firebase_apple_app","name":"ios","instances":[{"attributes":{"display_name":"menu-ios"}}]},
    {"mode":"managed","type":"google_firebase_hosting_site","name":"site","instances":[{"attributes":{"site_id":"acme-api"}}]},
    {"mode":"managed","type":"google_identity_platform_config","name":"auth","instances":[{"attributes":{"name":"default"}}]}
  ]
}`

func TestTerraformParser_MapsFirebase(t *testing.T) {
	entities, skipped, err := icgapp.TerraformParser{}.Parse([]byte(tfFirebaseFixture), "prod")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(skipped) != 0 {
		t.Errorf("nothing should be skipped, got %v", skipped)
	}
	byType := map[string]int{}
	for _, e := range entities {
		byType[e.TypeID]++
	}
	if byType["firebase_app"] != 3 {
		t.Errorf("firebase_app count = %d, want 3 (web/android/ios aggregate to one type)", byType["firebase_app"])
	}
	if byType["firebase_hosting_site"] != 1 {
		t.Errorf("firebase_hosting_site count = %d, want 1", byType["firebase_hosting_site"])
	}
	if byType["firebase_auth"] != 1 {
		t.Errorf("firebase_auth count = %d, want 1", byType["firebase_auth"])
	}
}

func TestTerraformParser_InvalidJSON(t *testing.T) {
	if _, _, err := (icgapp.TerraformParser{}).Parse([]byte("not json"), "prod"); err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}
