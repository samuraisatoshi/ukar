package icgapp_test

import (
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
)

// CAI NDJSON: one asset per line, plus a blank line and an unmapped asset_type.
const caiNDJSONFixture = "" +
	`{"name":"//storage.googleapis.com/my-assets-bucket","asset_type":"storage.googleapis.com/Bucket","resource":{"data":{"name":"my-assets-bucket","location":"US"}}}` + "\n" +
	`{"name":"//iam.googleapis.com/projects/proj-x/serviceAccounts/runner@proj-x.iam.gserviceaccount.com","asset_type":"iam.googleapis.com/ServiceAccount","resource":{"data":{"email":"runner@proj-x.iam.gserviceaccount.com"}}}` + "\n" +
	"\n" +
	`{"name":"//bigquery.googleapis.com/projects/proj-x/datasets/warehouse","asset_type":"bigquery.googleapis.com/Dataset","resource":{"data":{"id":"warehouse"}}}` + "\n" +
	`{"name":"//compute.googleapis.com/projects/proj-x/zones/z/instances/legacy","asset_type":"compute.googleapis.com/Instance","resource":{"data":{"name":"legacy"}}}` + "\n" +
	`{"name":"//secretmanager.googleapis.com/projects/proj-x/secrets/db-password","asset_type":"secretmanager.googleapis.com/Secret","resource":{"data":{"name":"projects/proj-x/secrets/db-password"}}}` + "\n"

func TestCAIParser_MapsAssets(t *testing.T) {
	entities, skipped, err := icgapp.CAIParser{}.Parse([]byte(caiNDJSONFixture), "prod")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(entities) != 4 {
		t.Fatalf("want 4 entities, got %d: %+v", len(entities), entities)
	}
	byType := map[string]string{}
	for _, e := range entities {
		byType[e.TypeID] = e.Name
	}
	if byType["bucket"] != "my-assets-bucket" {
		t.Errorf("bucket = %q", byType["bucket"])
	}
	if byType["service_account"] != "runner@proj-x.iam.gserviceaccount.com" {
		t.Errorf("service_account = %q", byType["service_account"])
	}
	if byType["secret"] != "db-password" {
		t.Errorf("secret = %q, want db-password", byType["secret"])
	}
	if byType["bigquery_dataset"] != "warehouse" {
		t.Errorf("bigquery_dataset = %q, want warehouse", byType["bigquery_dataset"])
	}
	if len(skipped) != 1 || skipped[0] != "compute.googleapis.com/Instance" {
		t.Errorf("skipped = %v", skipped)
	}
}

func TestCAIParser_InvalidLine(t *testing.T) {
	bad := `{"asset_type":"storage.googleapis.com/Bucket","resource":{"data":{"name":"ok"}}}` + "\n{ broken\n"
	if _, _, err := (icgapp.CAIParser{}).Parse([]byte(bad), "prod"); err == nil {
		t.Fatal("expected error for malformed NDJSON line")
	}
}
