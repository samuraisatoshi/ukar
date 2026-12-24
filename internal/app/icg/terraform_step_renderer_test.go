package icgapp_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func planFor(refs ...string) icg.ExecutionPlan {
	return icg.ExecutionPlan{ID: "icg-plan-test-prod", Scope: "test", Env: "prod", EntityRefs: refs}
}

func TestTerraformStepRenderer_Bucket(t *testing.T) {
	store := newFakeStore()
	store.addEntity(icg.Entity{ID: "e-bucket", TypeID: "bucket", Name: "my-bucket",
		Metadata: mustJSON(t, map[string]string{"location": "us-central1", "storage_class": "STANDARD"})})
	r := icgapp.NewTerraformStepRenderer(store)

	steps, err := r.Render(context.Background(), planFor("e-bucket"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(steps) != 1 {
		t.Fatalf("expected 1 step, got %d", len(steps))
	}
	cmd := steps[0].Command
	if !strings.Contains(cmd, "gcloud storage buckets create gs://my-bucket") {
		t.Errorf("command missing bucket create: %s", cmd)
	}
	if !strings.Contains(cmd, "--location=us-central1") {
		t.Errorf("command missing location: %s", cmd)
	}
	if !strings.HasPrefix(cmd, "export GOOGLE_OAUTH_ACCESS_TOKEN=$(gcloud auth application-default print-access-token) && ") {
		t.Errorf("command missing credential preamble as a prefix: %s", cmd)
	}
}

func TestTerraformStepRenderer_ServiceAccount(t *testing.T) {
	store := newFakeStore()
	store.addEntity(icg.Entity{ID: "e-sa", TypeID: "service_account", Name: "my-sa",
		Metadata: mustJSON(t, map[string]string{"display_name": "My SA"})})
	r := icgapp.NewTerraformStepRenderer(store)

	steps, err := r.Render(context.Background(), planFor("e-sa"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	cmd := steps[0].Command
	if !strings.Contains(cmd, "gcloud iam service-accounts create my-sa") {
		t.Errorf("command missing sa create: %s", cmd)
	}
	if !strings.Contains(cmd, "export GOOGLE_OAUTH_ACCESS_TOKEN=") {
		t.Errorf("command missing credential preamble: %s", cmd)
	}
}

func TestTerraformStepRenderer_IAMBinding(t *testing.T) {
	store := newFakeStore()
	store.addEntity(icg.Entity{ID: "e-iam", TypeID: "iam_binding", Name: "grant-reader",
		Metadata: mustJSON(t, map[string]string{
			"resource_type": "bucket", "resource": "my-bucket",
			"role": "roles/storage.objectViewer", "member": "user:a@example.com",
		})})
	r := icgapp.NewTerraformStepRenderer(store)

	steps, err := r.Render(context.Background(), planFor("e-iam"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	cmd := steps[0].Command
	if !strings.Contains(cmd, "gcloud storage buckets add-iam-policy-binding gs://my-bucket") {
		t.Errorf("command missing iam binding: %s", cmd)
	}
	if !strings.Contains(cmd, "--role=roles/storage.objectViewer") || !strings.Contains(cmd, "--member=user:a@example.com") {
		t.Errorf("command missing role/member: %s", cmd)
	}
}

func TestTerraformStepRenderer_IAMBinding_BadResourceType(t *testing.T) {
	store := newFakeStore()
	store.addEntity(icg.Entity{ID: "e-iam", TypeID: "iam_binding", Name: "grant-reader",
		Metadata: mustJSON(t, map[string]string{
			"resource_type": "bogus", "resource": "my-bucket",
			"role": "roles/storage.objectViewer", "member": "user:a@example.com",
		})})
	r := icgapp.NewTerraformStepRenderer(store)

	if _, err := r.Render(context.Background(), planFor("e-iam")); err == nil {
		t.Fatal("expected error for unknown resource_type, got nil")
	}
}

func TestTerraformStepRenderer_PubsubSubscription(t *testing.T) {
	store := newFakeStore()
	store.addEntity(icg.Entity{ID: "e-sub", TypeID: "pubsub_subscription", Name: "my-sub",
		Metadata: mustJSON(t, map[string]string{"topic": "my-topic"})})
	r := icgapp.NewTerraformStepRenderer(store)

	steps, err := r.Render(context.Background(), planFor("e-sub"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	cmd := steps[0].Command
	if !strings.Contains(cmd, "gcloud pubsub subscriptions create my-sub --topic=my-topic") {
		t.Errorf("command missing subscription create: %s", cmd)
	}
}

func TestTerraformStepRenderer_MultipleEntities_IndexesSequentially(t *testing.T) {
	store := newFakeStore()
	store.addEntity(icg.Entity{ID: "e-bucket", TypeID: "bucket", Name: "b1",
		Metadata: mustJSON(t, map[string]string{"location": "us-central1"})})
	store.addEntity(icg.Entity{ID: "e-sa", TypeID: "service_account", Name: "sa1"})
	r := icgapp.NewTerraformStepRenderer(store)

	steps, err := r.Render(context.Background(), planFor("e-bucket", "e-sa"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(steps) != 2 || steps[0].Index != 0 || steps[1].Index != 1 {
		t.Fatalf("expected sequential indexes 0,1 — got %+v", steps)
	}
}

func TestTerraformStepRenderer_UnsupportedEntityType(t *testing.T) {
	store := newFakeStore()
	store.addEntity(icg.Entity{ID: "e-x", TypeID: "vpc_network", Name: "my-vpc"})
	r := icgapp.NewTerraformStepRenderer(store)

	_, err := r.Render(context.Background(), planFor("e-x"))
	if !errors.Is(err, icgapp.ErrUnsupportedEntityType) {
		t.Fatalf("err = %v, want ErrUnsupportedEntityType", err)
	}
}

func TestTerraformStepRenderer_EntityNotFound(t *testing.T) {
	store := newFakeStore()
	r := icgapp.NewTerraformStepRenderer(store)

	if _, err := r.Render(context.Background(), planFor("missing")); err == nil {
		t.Fatal("expected error for missing entity, got nil")
	}
}

func TestTerraformStepRenderer_BadIdentifier_Name(t *testing.T) {
	store := newFakeStore()
	store.addEntity(icg.Entity{ID: "e-bad", TypeID: "bucket", Name: "; rm -rf /",
		Metadata: mustJSON(t, map[string]string{"location": "us-central1"})})
	r := icgapp.NewTerraformStepRenderer(store)

	if _, err := r.Render(context.Background(), planFor("e-bad")); err == nil {
		t.Fatal("expected error for unsafe entity name, got nil")
	}
}

func TestTerraformStepRenderer_BadIdentifier_Location(t *testing.T) {
	store := newFakeStore()
	store.addEntity(icg.Entity{ID: "e-bad", TypeID: "bucket", Name: "my-bucket",
		Metadata: mustJSON(t, map[string]string{"location": "us-central1; echo pwned"})})
	r := icgapp.NewTerraformStepRenderer(store)

	if _, err := r.Render(context.Background(), planFor("e-bad")); err == nil {
		t.Fatal("expected error for unsafe location, got nil")
	}
}

func TestTerraformStepRenderer_ZeroEntityRefs_ProducesZeroSteps(t *testing.T) {
	store := newFakeStore()
	r := icgapp.NewTerraformStepRenderer(store)

	steps, err := r.Render(context.Background(), planFor())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(steps) != 0 {
		t.Fatalf("expected 0 steps, got %d", len(steps))
	}
}
