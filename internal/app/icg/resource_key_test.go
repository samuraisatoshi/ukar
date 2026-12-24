package icgapp

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

func TestResourceKeyServiceAccountForms(t *testing.T) {
	const sa = "gcp/global/service_account/"
	cases := []struct {
		name   string
		in     icg.KeyInput
		key    string
		reason string
	}{
		{"short name with project", icg.KeyInput{TypeID: "service_account", Name: "api-sa", Scope: "Proj-1"},
			sa + "api-sa@proj-1.iam.gserviceaccount.com", icg.KeyFromShortNameProject},
		{"e-mail in name", icg.KeyInput{TypeID: "service_account", Name: "API-SA@proj-1.iam.gserviceaccount.com"},
			sa + "api-sa@proj-1.iam.gserviceaccount.com", icg.KeyFromEmail},
		{"e-mail in field wins", icg.KeyInput{TypeID: "service_account", Name: "api-sa", Email: "api-sa@proj-1.iam.gserviceaccount.com", Scope: "other"},
			sa + "api-sa@proj-1.iam.gserviceaccount.com", icg.KeyFromEmail},
		{"compute default", icg.KeyInput{TypeID: "service_account", Name: "123-compute@developer.gserviceaccount.com"},
			sa + "123-compute@developer.gserviceaccount.com", icg.KeyFromEmail},
		{"app engine default", icg.KeyInput{TypeID: "service_account", Email: "proj-1@appspot.gserviceaccount.com"},
			sa + "proj-1@appspot.gserviceaccount.com", icg.KeyFromEmail},
		{"google managed", icg.KeyInput{TypeID: "service_account", Name: "service-123@gcp-sa-pubsub.iam.gserviceaccount.com"},
			sa + "service-123@gcp-sa-pubsub.iam.gserviceaccount.com", icg.KeyFromEmail},
		{"short name alone", icg.KeyInput{TypeID: "service_account", Name: "api-sa"}, "", icg.KeyNoScope},
		{"name keeps its case", icg.KeyInput{TypeID: "bucket", Name: "Assets", Scope: "Proj-1"}, "gcp/proj-1/bucket/Assets", icg.KeyFromScope},
		{"bucket without scope", icg.KeyInput{TypeID: "bucket", Name: "assets"}, "", icg.KeyNoScope},
		{"same name, other type", icg.KeyInput{TypeID: "firestore_database", Name: "assets", Scope: "proj-1"}, "gcp/proj-1/firestore_database/assets", icg.KeyFromScope},
		{"unmapped type", icg.KeyInput{TypeID: "x_type", Name: "a", Scope: "p"}, "", icg.KeyNoProvider},
		{"atlas provider", icg.KeyInput{TypeID: "atlas_cluster", Name: "c", Scope: "org-1"}, "mongodb_atlas/org-1/atlas_cluster/c", icg.KeyFromScope},
	}
	for _, c := range cases {
		key, reason := defaultTBox.ResourceKey(c.in)
		if key != c.key || reason != c.reason {
			t.Errorf("%s: got %q (%s), want %q (%s)", c.name, key, reason, c.key, c.reason)
		}
	}
}

func TestProvidersRefuseBadFiles(t *testing.T) {
	base := "version: 1\nclasses: {r: {}}\ntypes: {bucket: r, secret: r}\n"
	for name, tc := range map[string]struct{ tail, want string }{
		"no provider":      {"providers: {gcp: [bucket]}\n", `type "secret" has no provider`},
		"two providers":    {"providers: {gcp: [bucket, secret], aws: [bucket]}\n", `type "bucket" has providers`},
		"unknown provider": {"providers: {heroku: [bucket, secret]}\n", `unknown provider "heroku"`},
		"unknown type":     {"providers: {gcp: [bucket, secret, blob]}\n", `unknown type "blob"`},
	} {
		_, err := ParseTBox([]byte(base + tc.tail))
		if !errors.Is(err, icg.ErrTBoxInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want ErrTBoxInvalid with %q, got %v", name, tc.want, err)
		}
	}
}

// TestResourceKeyNeverMergesOnPartialEvidence: a case fold or a display name must not join two resources.
func TestResourceKeyNeverMergesOnPartialEvidence(t *testing.T) {
	upper, _ := defaultTBox.ResourceKey(icg.KeyInput{TypeID: "secret", Name: "DB_PASS", Scope: "p-1"})
	lower, _ := defaultTBox.ResourceKey(icg.KeyInput{TypeID: "secret", Name: "db_pass", Scope: "p-1"})
	if upper == lower {
		t.Errorf("names that differ in case must give two keys: %q", upper)
	}
	meta := json.RawMessage(`{}`)
	for name, want := range map[string]string{"proj-one": "gcp/proj-one/bucket/b", "My Project": ""} {
		parent := &icg.Entity{TypeID: "project", Name: name, Metadata: meta}
		if got, _ := EntityResourceKey(icg.Entity{TypeID: "bucket", Name: "b", Metadata: meta}, parent); got != want {
			t.Errorf("parent name %q: got %q, want %q", name, got, want)
		}
	}
}
