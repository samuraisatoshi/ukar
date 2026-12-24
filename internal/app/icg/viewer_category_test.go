package icgapp

import "testing"

func TestCategoryKnownTypesPerGroup(t *testing.T) {
	cases := map[string]string{
		"service":               "compute",
		"bucket":                "storage",
		"vpc":                   "network",
		"service_account":       "iam",
		"bigquery_dataset":      "data",
		"pubsub_topic":          "messaging",
		"waf_policy":            "security",
		"environment":           CategoryOther,
		"firebase_hosting_site": "storage",
		"nat":                   "network",
	}
	for typeID, want := range cases {
		if got := Category(typeID); got != want {
			t.Errorf("Category(%q) = %q, want %q", typeID, got, want)
		}
	}
}

func TestCategoryUnknownTypeFallsBackToOther(t *testing.T) {
	for _, typeID := range []string{"", "some_future_gcp_kind", "cloud_sql_instance"} {
		if got := Category(typeID); got != CategoryOther {
			t.Errorf("Category(%q) = %q, want fallback %q", typeID, got, CategoryOther)
		}
	}
}
