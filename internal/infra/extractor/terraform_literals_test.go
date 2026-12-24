package extractor

import (
	"encoding/json"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// tfLiteralSample is synthetic. It holds a literal, an interpolated and a nested name.
const tfLiteralSample = `resource "google_service_account" "api" {
  account_id   = "api-sa"
  display_name = "API"
  project      = "proj-1"
}

resource "google_storage_bucket" "assets" {
  name     = "${var.prefix}-assets"
  location = "EU"
  lifecycle_rule {
    name = "nested-not-the-bucket"
  }
}

resource "google_pubsub_topic" "orders" {
  name = "orders"
}
`

func TestTerraformLiteralNamesGiveTheICGKey(t *testing.T) {
	res, err := NewTerraformFileExtractor().ExtractFile("infra/main.tf", []byte(tfLiteralSample), "WS")
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	meta := map[string]map[string]string{}
	for _, e := range res.Entities {
		meta[e.Name] = e.Metadata
	}

	sa := meta["google_service_account.api"]
	if sa["tf_block"] != "resource" || sa["tf_type"] != "google_service_account" {
		t.Fatalf("the old keys must stay: %v", sa)
	}
	if sa["tf_attr_display_name"] != "" {
		t.Errorf("a non-identity attribute must not be kept: %v", sa)
	}
	wantSA, _ := icgapp.EntityResourceKey(icg.Entity{TypeID: "service_account", Name: "api-sa@proj-1.iam.gserviceaccount.com", Metadata: json.RawMessage(`{}`)}, nil)
	if got, reason := icgapp.TerraformResourceKey(sa, ""); got == "" || got != wantSA {
		t.Errorf("service account: got %q (%s), want %q", got, reason, wantSA)
	}

	bucket := meta["google_storage_bucket.assets"]
	if _, ok := bucket["tf_attr_name"]; ok {
		t.Errorf("an interpolated or nested name must not be kept: %v", bucket)
	}
	if got, reason := icgapp.TerraformResourceKey(bucket, "proj-1"); got != "" || reason != icgapp.KeyNoName {
		t.Errorf("bucket: got %q (%s), want no key and %s", got, reason, icgapp.KeyNoName)
	}

	topic := meta["google_pubsub_topic.orders"]
	if got, _ := icgapp.TerraformResourceKey(topic, "proj-1"); got != "gcp/proj-1/pubsub_topic/orders" {
		t.Errorf("topic: got %q", got)
	}
	if got, reason := icgapp.TerraformResourceKey(topic, ""); got != "" || reason != icg.KeyNoScope {
		t.Errorf("topic without scope: got %q (%s)", got, reason)
	}
	if got, reason := icgapp.TerraformResourceKey(map[string]string{"tf_type": "aws_s3_bucket", "tf_attr_bucket": "b"}, "1"); got != "" || reason != icgapp.KeyNoType {
		t.Errorf("unmapped tf_type: got %q (%s)", got, reason)
	}
}
