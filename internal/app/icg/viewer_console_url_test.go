package icgapp

import "testing"

func meta(t *testing.T, kv ...string) []byte {
	t.Helper()
	if len(kv)%2 != 0 {
		t.Fatal("meta: odd number of key/value args")
	}
	out := []byte("{")
	for i := 0; i < len(kv); i += 2 {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(out, []byte(`"`+kv[i]+`":"`+kv[i+1]+`"`)...)
	}
	return append(out, '}')
}

func TestConsoleURLCoveredTypes(t *testing.T) {
	cases := []struct {
		typeID   string
		metadata []byte
		name     string
		wantURL  string
	}{
		{"service", meta(t, "project", "p1", "region", "us-central1"), "svc1",
			"https://console.cloud.google.com/run/detail/us-central1/svc1/metrics?project=p1"},
		{"cloud_function", meta(t, "project", "p1", "region", "us-central1"), "fn1",
			"https://console.cloud.google.com/functions/details/us-central1/fn1?project=p1"},
		{"bucket", meta(t, "project", "p1"), "my-bucket",
			"https://console.cloud.google.com/storage/browser/my-bucket?project=p1"},
		{"pubsub_topic", meta(t, "project", "p1"), "topic1",
			"https://console.cloud.google.com/cloudpubsub/topic/detail/topic1?project=p1"},
		{"pubsub_subscription", meta(t, "project", "p1"), "sub1",
			"https://console.cloud.google.com/cloudpubsub/subscription/detail/sub1?project=p1"},
		{"cloud_tasks_queue", meta(t, "project", "p1", "location", "us-central1"), "q1",
			"https://console.cloud.google.com/cloudtasks/queue/us-central1/q1?project=p1"},
		{"bigquery_dataset", meta(t, "project", "p1"), "ds1",
			"https://console.cloud.google.com/bigquery?project=p1&p=p1&d=ds1&page=dataset"},
		{"vpc", meta(t, "project", "p1"), "vpc1",
			"https://console.cloud.google.com/networking/networks/details/vpc1?project=p1"},
		{"firestore_database", meta(t, "project", "p1"), "(default)",
			"https://console.cloud.google.com/firestore/databases/%28default%29/data?project=p1"},
		{"redis", meta(t, "project", "p1", "region", "us-central1"), "cache1",
			"https://console.cloud.google.com/memorystore/redis/locations/us-central1/instances/cache1/details?project=p1"},
	}
	for _, c := range cases {
		gotURL, ok := ConsoleURL(c.typeID, c.metadata, c.name)
		if !ok {
			t.Errorf("ConsoleURL(%q, ...): ok=false, want true", c.typeID)
			continue
		}
		if gotURL != c.wantURL {
			t.Errorf("ConsoleURL(%q, ...) = %q, want %q", c.typeID, gotURL, c.wantURL)
		}
	}
}

func TestConsoleURLDegradesGracefully(t *testing.T) {
	cases := []struct {
		name     string
		typeID   string
		metadata []byte
		entName  string
	}{
		{"unmodeled type", "service_account", meta(t, "project", "p1"), "sa1"},
		{"list-only console", "cloud_scheduler_job", meta(t, "project", "p1"), "job1"},
		{"repo-format-dependent", "artifact_registry", meta(t, "project", "p1"), "repo1"},
		{"unknown type entirely", "cloud_sql_instance", meta(t, "project", "p1", "region", "us-central1"), "db1"},
		{"missing project", "bucket", meta(t), "my-bucket"},
		{"missing region for region-scoped type", "service", meta(t, "project", "p1"), "svc1"},
		{"empty metadata", "bucket", nil, "my-bucket"},
		{"empty name", "bucket", meta(t, "project", "p1"), ""},
	}
	for _, c := range cases {
		if gotURL, ok := ConsoleURL(c.typeID, c.metadata, c.entName); ok {
			t.Errorf("%s: ConsoleURL(%q, ...) = (%q, true), want ok=false", c.name, c.typeID, gotURL)
		}
	}
}
