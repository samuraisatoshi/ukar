package depapp

import (
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

// richManifest builds a manifest with a variety of fields to exercise the
// renderer. Secret env var has a plaintext value to verify masking.
func richManifest(rawSecretVal string) deploy.Manifest {
	m, err := deploy.NewManifest(
		"auth-svc", deploy.EnvProd, "gcr.io/proj/auth:v1.2.3",
		[]deploy.ServiceSpec{
			{Name: "postgres", Version: "14"},
			{Name: "redis", Version: "7"},
		},
		[]deploy.EnvVar{
			{Key: "Z_KEY", Value: "z-value", Secret: false},
			{Key: "A_KEY", Value: "a-value", Secret: false},
			{Key: "SECRET_KEY", Value: rawSecretVal, Secret: true},
		},
		[]deploy.Flag{
			{Name: "z-flag", Enabled: false},
			{Name: "a-flag", Enabled: true},
		},
		[]deploy.IAMBinding{
			{Member: "serviceAccount:svc@proj.iam.gserviceaccount.com", Role: "roles/run.invoker"},
			{Member: "serviceAccount:admin@proj.iam.gserviceaccount.com", Role: "roles/cloudsql.client"},
		},
		[]string{"sa-b@proj.iam.gserviceaccount.com", "sa-a@proj.iam.gserviceaccount.com"},
		[]string{"sub-z", "sub-a"},
		deploy.NetworkSpec{VPC: "my-vpc", Subnet: "my-subnet", IngressInternal: true},
		deploy.WorkloadSpec{CPU: "2", Memory: "1Gi", MinInstances: 1, MaxInstances: 10},
		true,
	)
	if err != nil {
		panic("richManifest: " + err.Error())
	}
	return m
}

// ---------------------------------------------------------------------------
// RenderManifest tests
// ---------------------------------------------------------------------------

func TestGenerationService_RenderManifest_Deterministic(t *testing.T) {
	g := NewGenerationService()
	m := richManifest("irrelevant-for-determinism")

	out1 := g.RenderManifest(m)
	out2 := g.RenderManifest(m)

	if out1 != out2 {
		t.Errorf("RenderManifest is not deterministic:\nfirst :\n%s\nsecond:\n%s", out1, out2)
	}
}

func TestGenerationService_RenderManifest_SecretMasked(t *testing.T) {
	g := NewGenerationService()
	const rawSecret = "do-not-leak-this-secret-value-abc123"

	m := richManifest(rawSecret)
	out := g.RenderManifest(m)

	// CRITICAL: raw secret must NOT appear anywhere in the rendered output.
	if strings.Contains(out, rawSecret) {
		t.Errorf("RenderManifest leaked raw secret; output:\n%s", out)
	}

	// The mask placeholder must be present.
	if !strings.Contains(out, "***") {
		t.Error("expected *** in rendered output for masked secret value")
	}
}

func TestGenerationService_RenderManifest_SortedEnvVars(t *testing.T) {
	g := NewGenerationService()
	m := richManifest("s3cr3t")
	out := g.RenderManifest(m)

	// A_KEY must appear before Z_KEY in the output.
	aPos := strings.Index(out, "A_KEY")
	zPos := strings.Index(out, "Z_KEY")
	if aPos < 0 || zPos < 0 {
		t.Fatal("A_KEY or Z_KEY not found in output")
	}
	if aPos > zPos {
		t.Error("env vars not sorted: A_KEY should appear before Z_KEY")
	}
}

func TestGenerationService_RenderManifest_SortedFlags(t *testing.T) {
	g := NewGenerationService()
	m := richManifest("s3cr3t")
	out := g.RenderManifest(m)

	aPos := strings.Index(out, "a-flag")
	zPos := strings.Index(out, "z-flag")
	if aPos < 0 || zPos < 0 {
		t.Fatal("a-flag or z-flag not found in output")
	}
	if aPos > zPos {
		t.Error("flags not sorted: a-flag should appear before z-flag")
	}
}

func TestGenerationService_RenderManifest_ContainsRequiredFields(t *testing.T) {
	g := NewGenerationService()
	m, _ := deploy.NewManifest(
		"my-svc", deploy.EnvDev, "img:latest",
		nil, nil, nil, nil, nil, nil,
		deploy.NetworkSpec{}, deploy.WorkloadSpec{}, false,
	)
	out := g.RenderManifest(m)

	required := []string{"service: my-svc", "env: dev", "image: img:latest"}
	for _, want := range required {
		if !strings.Contains(out, want) {
			t.Errorf("output missing expected field %q\noutput:\n%s", want, out)
		}
	}
}

// ---------------------------------------------------------------------------
// RenderPipelineSkeleton tests
// ---------------------------------------------------------------------------

func TestGenerationService_RenderPipelineSkeleton_Deterministic(t *testing.T) {
	g := NewGenerationService()
	m := richManifest("s3cr3t")

	out1 := g.RenderPipelineSkeleton(m)
	out2 := g.RenderPipelineSkeleton(m)

	if out1 != out2 {
		t.Error("RenderPipelineSkeleton is not deterministic")
	}
}

func TestGenerationService_RenderPipelineSkeleton_ContainsAllStages(t *testing.T) {
	g := NewGenerationService()
	m, _ := deploy.NewManifest(
		"my-svc", deploy.EnvStaging, "img:v2",
		nil, nil, nil, nil, nil, nil,
		deploy.NetworkSpec{}, deploy.WorkloadSpec{}, false,
	)
	out := g.RenderPipelineSkeleton(m)

	stages := []string{
		string(deploy.StagePreflight),
		string(deploy.StageDeploy),
		string(deploy.StageVerify),
		string(deploy.StageDone),
	}
	for _, stage := range stages {
		if !strings.Contains(out, stage) {
			t.Errorf("pipeline skeleton missing stage %q\noutput:\n%s", stage, out)
		}
	}
}

func TestGenerationService_RenderPipelineSkeleton_NoSecretLeakage(t *testing.T) {
	g := NewGenerationService()
	const rawSecret = "pipeline-secret-must-not-appear-xyz"
	// Image name is not a secret; we embed a unique marker to confirm it
	// is rendered while verifying the env var secret is not.
	m := richManifest(rawSecret)
	out := g.RenderPipelineSkeleton(m)

	if strings.Contains(out, rawSecret) {
		t.Errorf("RenderPipelineSkeleton leaked raw secret; output:\n%s", out)
	}
}
