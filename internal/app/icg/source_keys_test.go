package icgapp

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/ontology"
)

// TestSourceKeysMatchTheICGEntity proves that each model gives the same key as the ICG entity of the same resource.
func TestSourceKeysMatchTheICGEntity(t *testing.T) {
	project := &icg.Entity{ID: "qa:project:proj-1", TypeID: "project", Name: "proj-1", Metadata: json.RawMessage(`{}`)}
	entity := func(typeID, name string) string {
		key, _ := EntityResourceKey(icg.Entity{TypeID: typeID, Name: name, Metadata: json.RawMessage(`{}`)}, project)
		return key
	}
	cases := []struct {
		source, kind, name, wantFrom string
	}{
		{KeySourceManifest, "service", "api", entity("service", "api")},
		{KeySourceManifest, "service_account", "api-sa@proj-1.iam.gserviceaccount.com", entity("service_account", "api-sa")},
		{KeySourceEventWorkflow, "oidc_service_account", "api-sa", entity("service_account", "api-sa")},
		{KeySourceEventWorkflow, "topic", "orders", entity("pubsub_topic", "orders")},
		{KeySourceIbom, "secret", "DB_PASS", entity("secret", "DB_PASS")},
		{KeySourceIbom, "bucket", "assets", entity("bucket", "assets")},
		{KeySourceTerraform, "google_storage_bucket", "assets", entity("bucket", "assets")},
	}
	for _, c := range cases {
		got, reason := SourceResourceKey(c.source, c.kind, c.name, "proj-1")
		if got == "" || got != c.wantFrom {
			t.Errorf("%s %s %q: got %q (%s), want %q", c.source, c.kind, c.name, got, reason, c.wantFrom)
		}
	}
	if key, reason := SourceResourceKey(KeySourceIbom, "env_var", "PORT", "proj-1"); key != "" || reason != KeyNoType {
		t.Errorf("an unmapped kind must give no key: got %q (%s)", key, reason)
	}
	if key, reason := SourceResourceKey(KeySourceTerraform, "aws_s3_bucket", "assets", "123"); key != "" || reason != KeyNoType {
		t.Errorf("a kind with no ICG type yet must give no key: got %q (%s)", key, reason)
	}
	if key, reason := SourceResourceKey(KeySourceManifest, "service", "api", ""); key != "" || reason != icg.KeyNoScope {
		t.Errorf("an unknown scope must give no key: got %q (%s)", key, reason)
	}
}

func TestParseSourceTypesRefusesBadFiles(t *testing.T) {
	if _, err := ParseSourceTypes(ontology.SourceTypesYAML, defaultTBox); err != nil {
		t.Fatalf("embedded source types: %v", err)
	}
	for name, raw := range map[string]string{
		"unknown source": "version: 1\nsources: {crm: {a: bucket}}\n",
		"unknown type":   "version: 1\nsources: {ibom: {blob: blob_store}}\n",
		"unknown key":    "version: 1\nsources: {}\nextra: 1\n",
		"unmapped attr":  "version: 1\nsources: {terraform: {google_x: bucket}}\nterraform_name_attrs: {google_y: name}\n",
	} {
		if _, err := ParseSourceTypes([]byte(raw), defaultTBox); !errors.Is(err, icg.ErrTBoxInvalid) || !strings.Contains(err.Error(), "source") {
			t.Errorf("%s: want ErrTBoxInvalid, got %v", name, err)
		}
	}
}
