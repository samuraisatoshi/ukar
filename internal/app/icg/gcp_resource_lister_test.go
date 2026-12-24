package icgapp

import (
	"context"
	"errors"
	"testing"
)

func TestGcpResourceLister_ListsAndNormalizes(t *testing.T) {
	fake := func(_ context.Context, args ...string) (string, error) {
		switch {
		case contains(args, "print-access-token"):
			return "ya29.token", nil
		case contains(args, "buckets"):
			return `[{"name":"my-assets-bucket","location":"US","labels":{"team":"data"},"selfLink":"https://storage/my-assets-bucket"}]`, nil
		case contains(args, "service-accounts"):
			return `[{"email":"runner@proj-x.iam.gserviceaccount.com","uniqueId":"12345"}]`, nil
		case contains(args, "topics"):
			return `[{"name":"projects/proj-x/topics/events"}]`, nil
		default:
			return "[]", nil
		}
	}
	l := &GcpResourceLister{run: fake}
	res, err := l.ListResources(context.Background(), "proj-x", []string{KindBucket, KindServiceAccount, KindPubSubTopic})
	if err != nil {
		t.Fatalf("ListResources: %v", err)
	}
	if len(res) != 3 {
		t.Fatalf("want 3 resources, got %d: %+v", len(res), res)
	}

	byKind := map[string]CloudResource{}
	for _, r := range res {
		byKind[r.Kind] = r
	}

	b := byKind[KindBucket]
	if b.Name != "my-assets-bucket" || b.Region != "US" || b.Project != "proj-x" {
		t.Errorf("bucket normalization = %+v", b)
	}
	if b.Labels["team"] != "data" {
		t.Errorf("bucket labels = %+v", b.Labels)
	}
	if b.ID == "" {
		t.Error("bucket id must not be empty")
	}

	if sa := byKind[KindServiceAccount]; sa.Name != "runner@proj-x.iam.gserviceaccount.com" {
		t.Errorf("service_account name = %q", sa.Name)
	}
	if topic := byKind[KindPubSubTopic]; topic.Name != "events" {
		t.Errorf("topic name = %q, want events", topic.Name)
	}
}

func TestGcpResourceLister_APIBuildLoggingKinds(t *testing.T) {
	fake := func(_ context.Context, args ...string) (string, error) {
		switch {
		case contains(args, "print-access-token"):
			return "t", nil
		case contains(args, "services") && contains(args, "--enabled"):
			return `[{"name":"projects/123/services/run.googleapis.com","state":"ENABLED"}]`, nil
		case contains(args, "triggers"):
			return `[{"name":"deploy-main","id":"abc"}]`, nil
		case contains(args, "sinks"):
			return `[{"name":"audit-to-bq","destination":"bigquery.googleapis.com/projects/p/datasets/audit"}]`, nil
		default:
			return "[]", nil
		}
	}
	l := &GcpResourceLister{run: fake}
	res, err := l.ListResources(context.Background(), "p", []string{KindAPIService, KindCloudBuildTrigger, KindLogSink})
	if err != nil {
		t.Fatalf("ListResources: %v", err)
	}
	byKind := map[string]CloudResource{}
	for _, r := range res {
		byKind[r.Kind] = r
	}
	if api := byKind[KindAPIService]; api.Name != "run.googleapis.com" {
		t.Errorf("api_service name = %q, want run.googleapis.com", api.Name)
	}
	if trg := byKind[KindCloudBuildTrigger]; trg.Name != "deploy-main" {
		t.Errorf("cloud_build_trigger name = %q, want deploy-main", trg.Name)
	}
	if sink := byKind[KindLogSink]; sink.Name != "audit-to-bq" {
		t.Errorf("log_sink name = %q, want audit-to-bq", sink.Name)
	}
}

func TestGcpSupportedKinds_IncludesSupportWave(t *testing.T) {
	set := map[string]bool{}
	for _, k := range gcpSupportedKinds {
		set[k] = true
	}
	for _, k := range []string{KindAPIService, KindCloudBuildTrigger, KindLogSink, KindFirestoreDatabase} {
		if !set[k] {
			t.Errorf("gcpSupportedKinds missing %q", k)
		}
	}
	// vertex/bigquery/atlas are intentionally NOT live-listed (import/CAI only).
	for _, k := range []string{KindVertexEndpoint, KindBigQueryDataset, KindAtlasCluster} {
		if set[k] {
			t.Errorf("%q must be excluded from the live lister (import/CAI only)", k)
		}
	}
}

func TestGcpResourceLister_Firestore(t *testing.T) {
	fake := func(_ context.Context, args ...string) (string, error) {
		switch {
		case contains(args, "print-access-token"):
			return "t", nil
		case contains(args, "firestore"):
			return `[{"name":"projects/p/databases/(default)","type":"FIRESTORE_NATIVE"}]`, nil
		default:
			return "[]", nil
		}
	}
	l := &GcpResourceLister{run: fake}
	res, err := l.ListResources(context.Background(), "p", []string{KindFirestoreDatabase})
	if err != nil {
		t.Fatalf("ListResources: %v", err)
	}
	if len(res) != 1 || res[0].Name != "(default)" {
		t.Fatalf("firestore db = %+v, want name '(default)'", res)
	}
}

func TestGcpResourceLister_UnknownKindIgnored(t *testing.T) {
	fake := func(_ context.Context, args ...string) (string, error) {
		if contains(args, "print-access-token") {
			return "t", nil
		}
		return "[]", nil
	}
	l := &GcpResourceLister{run: fake}
	res, err := l.ListResources(context.Background(), "p", []string{"nonsense_kind"})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(res) != 0 {
		t.Errorf("unknown kind should yield nothing, got %d", len(res))
	}
}

func TestGcpResourceLister_NoCredentials(t *testing.T) {
	fake := func(_ context.Context, args ...string) (string, error) {
		if contains(args, "print-access-token") {
			return "", errors.New("no adc")
		}
		return "[]", nil
	}
	l := &GcpResourceLister{run: fake}
	if _, err := l.ListResources(context.Background(), "p", nil); !errors.Is(err, ErrNoGCPCredentials) {
		t.Fatalf("want ErrNoGCPCredentials, got %v", err)
	}
}

func TestGcpResourceLister_RequiresProject(t *testing.T) {
	if _, err := NewGcpResourceLister().ListResources(context.Background(), "", nil); err == nil {
		t.Fatal("want error for empty project")
	}
}

func TestGcpResourceLister_Provider(t *testing.T) {
	if p := NewGcpResourceLister().Provider(); p != "gcp" {
		t.Errorf("provider = %q, want gcp", p)
	}
}
