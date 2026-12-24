package icgapp

import (
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// TestEdgeSemanticOfTheEmbeddedTBox covers each live uses pair and the near misses that a class rule would mislabel.
func TestEdgeSemanticOfTheEmbeddedTBox(t *testing.T) {
	cases := map[[2]string]string{
		{"uses", "service_account"}:    "runs_as",
		{"uses", "secret"}:             "reads_secret",
		{"uses", "vpc_connector"}:      "connects_via",
		{"uses", "bucket"}:             "accesses_data",
		{"uses", "bigquery_dataset"}:   "accesses_data",
		{"uses", "firestore_database"}: "accesses_data",
		{"uses", "cloud_sql_instance"}: "accesses_data",
		{"uses", "config_param"}:       "",
		{"uses", "firebase_auth"}:      "",
		{"uses", "kms_key"}:            "",
		{"uses", "kms_keyring"}:        "",
		{"uses", "unmapped_type"}:      "",
		{"depends-on", "secret"}:       "",
		{"stores-in", "bucket"}:        "",
	}
	for pair, want := range cases {
		if got := defaultTBox.EdgeSemantic(pair[0], pair[1]); got != want {
			t.Errorf("EdgeSemantic(%q, %q) = %q, want %q", pair[0], pair[1], got, want)
		}
	}
}

func TestRelationTargetsRefuseBadFiles(t *testing.T) {
	base := "version: 1\nclasses: {r: {}, d: {parent: r}}\ntypes: {bucket: d, secret: r}\nproviders: {gcp: [bucket, secret]}\nrelations: {reads: uses, data: uses}\n"
	for name, tc := range map[string]struct{ tail, want string }{
		"unknown relation class": {"relation_targets: {nope: {types: [bucket]}}\n", "is not a relation class"},
		"unknown type":           {"relation_targets: {reads: {types: [blob]}}\n", `unknown type "blob"`},
		"unknown class":          {"relation_targets: {data: {classes: [x]}}\n", `unknown class "x"`},
		"type with two classes":  {"relation_targets: {reads: {types: [bucket]}, data: {classes: [d]}}\n", `type "bucket" gets two relation classes`},
	} {
		_, err := ParseTBox([]byte(base + tc.tail))
		if !errors.Is(err, icg.ErrTBoxInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want ErrTBoxInvalid with %q, got %v", name, tc.want, err)
		}
	}
}
