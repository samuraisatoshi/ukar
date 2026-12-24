package terraform

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
)

// sampleTFState is a minimal but representative terraform show -json output
// containing one cloud resource with string-valued attributes.
const sampleTFState = `{
  "format_version": "1.0",
  "values": {
    "root_module": {
      "resources": [
        {
          "address": "google_cloud_run_service.main",
          "mode": "managed",
          "type": "google_cloud_run_service",
          "name": "main",
          "provider_name": "registry.terraform.io/hashicorp/google",
          "schema_version": 0,
          "values": {
            "location": "us-central1",
            "name": "my-cloud-run-svc",
            "project": "my-project",
            "min_instances": 1
          }
        }
      ]
    }
  }
}`

// sampleTFStateMulti has two resources, used to verify multi-resource parsing.
const sampleTFStateMulti = `{
  "format_version": "1.0",
  "values": {
    "root_module": {
      "resources": [
        {
          "type": "google_cloud_run_service",
          "name": "svc",
          "values": {"region": "us-central1"}
        },
        {
          "type": "google_pubsub_topic",
          "name": "events",
          "values": {"name": "my-topic"}
        }
      ]
    }
  }
}`

// ---------------------------------------------------------------------------
// Fake seams
// ---------------------------------------------------------------------------

func fakeLookFound(_ string) (string, error)    { return "/usr/bin/terraform", nil }
func fakeLookNotFound(_ string) (string, error) { return "", fmt.Errorf("executable file not found in $PATH") }

func fakeRunnerOK(_ context.Context, _ string, _ ...string) ([]byte, error) {
	return []byte(sampleTFState), nil
}

func fakeRunnerMulti(_ context.Context, _ string, _ ...string) ([]byte, error) {
	return []byte(sampleTFStateMulti), nil
}

// fakeRunnerCredErr returns an error whose message looks like a cloud
// credential failure. The message deliberately contains a fake "token" to
// verify our implementation never echoes it.
func fakeRunnerCredErr(_ context.Context, _ string, _ ...string) ([]byte, error) {
	return nil, fmt.Errorf(
		"exit status 1; stderr: Error: No valid credential found. Token: SENTINEL_SECRET_VALUE",
	)
}

// fakeRunnerNullState simulates a workspace with no applied state.
func fakeRunnerNullState(_ context.Context, _ string, _ ...string) ([]byte, error) {
	return []byte(`null`), nil
}

// fakeRunnerEmptyValues simulates a state blob with no values key.
func fakeRunnerEmptyValues(_ context.Context, _ string, _ ...string) ([]byte, error) {
	return []byte(`{}`), nil
}

// fakeRunnerEmptyStdout simulates exit 0 with no stdout at all.
func fakeRunnerEmptyStdout(_ context.Context, _ string, _ ...string) ([]byte, error) {
	return []byte{}, nil
}

// fakeRunnerWhitespaceStdout simulates exit 0 with whitespace-only stdout.
func fakeRunnerWhitespaceStdout(_ context.Context, _ string, _ ...string) ([]byte, error) {
	return []byte("  \n\t "), nil
}

// fakeRunnerGenericErrWithStderr simulates a non-credential exec failure that
// carries terraform stderr (as defaultRunner would embed it). The stderr holds
// a sentinel that MUST NOT be forwarded by Observe.
func fakeRunnerGenericErrWithStderr(_ context.Context, _ string, _ ...string) ([]byte, error) {
	return nil, fmt.Errorf(
		"exit status 1; stderr: Error: invalid resource attribute db_password = STDERR_SENTINEL_VALUE",
	)
}

// fakeRunnerGenericErr simulates a non-credential exec failure.
func fakeRunnerGenericErr(_ context.Context, _ string, _ ...string) ([]byte, error) {
	return nil, fmt.Errorf("exit status 1: some generic terraform error")
}

// ---------------------------------------------------------------------------
// Binary-not-found → ErrInspectorUnavailable
// ---------------------------------------------------------------------------

func TestObserveBinaryNotFound(t *testing.T) {
	insp := newTestInspector(Config{}, fakeRunnerOK, fakeLookNotFound)
	_, err := insp.Observe(context.Background(), "infra")
	if !errors.Is(err, iac.ErrInspectorUnavailable) {
		t.Errorf("want ErrInspectorUnavailable when binary absent, got %v", err)
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("error should mention 'not found': %v", err)
	}
}

// ---------------------------------------------------------------------------
// Parsing a sample state blob
// ---------------------------------------------------------------------------

func TestObserveParsesSingleResource(t *testing.T) {
	insp := newTestInspector(Config{}, fakeRunnerOK, fakeLookFound)
	domain, err := insp.Observe(context.Background(), "my-infra")
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if domain.Name != "my-infra" {
		t.Errorf("domain.Name: want 'my-infra', got %q", domain.Name)
	}
	if domain.Status != iac.DomainStatusApplied {
		t.Errorf("domain.Status: want applied, got %q", domain.Status)
	}
	if len(domain.Resources) != 1 {
		t.Fatalf("want 1 resource, got %d: %v", len(domain.Resources), domain.Resources)
	}
	r := domain.Resources[0]
	if r.Kind != iac.ResourceKind("google_cloud_run_service") {
		t.Errorf("Kind: want 'google_cloud_run_service', got %q", r.Kind)
	}
	if r.Name != "main" {
		t.Errorf("Name: want 'main', got %q", r.Name)
	}
	if r.Attrs["location"] != "us-central1" {
		t.Errorf("Attrs[location]: want 'us-central1', got %q", r.Attrs["location"])
	}
	if r.Attrs["project"] != "my-project" {
		t.Errorf("Attrs[project]: want 'my-project', got %q", r.Attrs["project"])
	}
	// Non-string attribute (min_instances is numeric) must be absent from Attrs.
	if _, ok := r.Attrs["min_instances"]; ok {
		t.Error("numeric attribute 'min_instances' must not be included in Attrs")
	}
}

func TestObserveParsesMultipleResources(t *testing.T) {
	insp := newTestInspector(Config{}, fakeRunnerMulti, fakeLookFound)
	domain, err := insp.Observe(context.Background(), "infra")
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if len(domain.Resources) != 2 {
		t.Fatalf("want 2 resources, got %d", len(domain.Resources))
	}
	kinds := make(map[iac.ResourceKind]bool)
	for _, r := range domain.Resources {
		kinds[r.Kind] = true
	}
	if !kinds["google_cloud_run_service"] || !kinds["google_pubsub_topic"] {
		t.Errorf("unexpected kinds: %v", kinds)
	}
}

// ---------------------------------------------------------------------------
// Credential error → ErrInspectorUnavailable, no token in message
// ---------------------------------------------------------------------------

func TestObserveCredentialErrorWrapped(t *testing.T) {
	insp := newTestInspector(Config{}, fakeRunnerCredErr, fakeLookFound)
	_, err := insp.Observe(context.Background(), "infra")

	if !errors.Is(err, iac.ErrInspectorUnavailable) {
		t.Errorf("want ErrInspectorUnavailable for credential error, got %v", err)
	}
	// The returned error must not echo the raw stderr (which contained a fake token).
	msg := err.Error()
	if strings.Contains(msg, "SENTINEL_SECRET_VALUE") {
		t.Errorf("error MUST NOT echo raw stderr/token value: %v", err)
	}
	if strings.Contains(msg, "Token:") {
		t.Errorf("error MUST NOT include 'Token:' from stderr: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Null / empty state → ErrNotFound
// ---------------------------------------------------------------------------

func TestObserveNullStateReturnsNotFound(t *testing.T) {
	insp := newTestInspector(Config{}, fakeRunnerNullState, fakeLookFound)
	_, err := insp.Observe(context.Background(), "infra")
	if !errors.Is(err, iac.ErrNotFound) {
		t.Errorf("want ErrNotFound for null state, got %v", err)
	}
}

func TestObserveEmptyValuesReturnsNotFound(t *testing.T) {
	insp := newTestInspector(Config{}, fakeRunnerEmptyValues, fakeLookFound)
	_, err := insp.Observe(context.Background(), "infra")
	if !errors.Is(err, iac.ErrNotFound) {
		t.Errorf("want ErrNotFound for empty-values state, got %v", err)
	}
}

// CD-097: empty or whitespace-only stdout on exit 0 must map to ErrNotFound
// (domain never applied) rather than a json "unexpected end of input" error.
func TestObserveEmptyStdoutReturnsNotFound(t *testing.T) {
	insp := newTestInspector(Config{}, fakeRunnerEmptyStdout, fakeLookFound)
	_, err := insp.Observe(context.Background(), "infra")
	if !errors.Is(err, iac.ErrNotFound) {
		t.Errorf("want ErrNotFound for empty stdout, got %v", err)
	}
}

func TestObserveWhitespaceStdoutReturnsNotFound(t *testing.T) {
	insp := newTestInspector(Config{}, fakeRunnerWhitespaceStdout, fakeLookFound)
	_, err := insp.Observe(context.Background(), "infra")
	if !errors.Is(err, iac.ErrNotFound) {
		t.Errorf("want ErrNotFound for whitespace-only stdout, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// Generic (non-credential) exec error propagates without wrapping
// ---------------------------------------------------------------------------

func TestObserveGenericErrorPropagates(t *testing.T) {
	insp := newTestInspector(Config{}, fakeRunnerGenericErr, fakeLookFound)
	_, err := insp.Observe(context.Background(), "infra")
	if err == nil {
		t.Fatal("expected an error for generic exec failure")
	}
	if errors.Is(err, iac.ErrInspectorUnavailable) {
		t.Errorf("generic error must NOT be wrapped as ErrInspectorUnavailable: %v", err)
	}
}

// CD-068: a non-credential failure must not forward the raw terraform stderr,
// which can echo resource attributes / variable values. The error stays a
// generic error (not ErrInspectorUnavailable).
func TestObserveGenericErrorSanitisesStderr(t *testing.T) {
	insp := newTestInspector(Config{}, fakeRunnerGenericErrWithStderr, fakeLookFound)
	_, err := insp.Observe(context.Background(), "infra")
	if err == nil {
		t.Fatal("expected an error for generic exec failure")
	}
	if strings.Contains(err.Error(), "STDERR_SENTINEL_VALUE") {
		t.Errorf("error MUST NOT echo raw terraform stderr: %v", err)
	}
	if strings.Contains(err.Error(), "db_password") {
		t.Errorf("error MUST NOT echo stderr resource attributes: %v", err)
	}
	if errors.Is(err, iac.ErrInspectorUnavailable) {
		t.Errorf("non-credential error must NOT be wrapped as ErrInspectorUnavailable: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Config defaults
// ---------------------------------------------------------------------------

func TestDefaultBinaryName(t *testing.T) {
	insp := newTestInspector(Config{}, fakeRunnerOK, fakeLookFound)
	if insp.cfg.Binary != "terraform" {
		t.Errorf("default Binary must be 'terraform', got %q", insp.cfg.Binary)
	}
}

func TestWorkDirPassedAsChdir(t *testing.T) {
	var capturedArgs []string
	captureRunner := func(_ context.Context, _ string, args ...string) ([]byte, error) {
		capturedArgs = args
		return []byte(sampleTFState), nil
	}
	insp := newTestInspector(Config{WorkDir: "/my/workspace"}, captureRunner, fakeLookFound)
	_, err := insp.Observe(context.Background(), "infra")
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	found := false
	for _, a := range capturedArgs {
		if a == "-chdir=/my/workspace" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected '-chdir=/my/workspace' in args, got %v", capturedArgs)
	}
}

func TestNoWorkDirOmitsChdir(t *testing.T) {
	var capturedArgs []string
	captureRunner := func(_ context.Context, _ string, args ...string) ([]byte, error) {
		capturedArgs = args
		return []byte(sampleTFState), nil
	}
	insp := newTestInspector(Config{WorkDir: ""}, captureRunner, fakeLookFound)
	_, err := insp.Observe(context.Background(), "infra")
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	for _, a := range capturedArgs {
		if strings.HasPrefix(a, "-chdir=") {
			t.Errorf("empty WorkDir must not produce a -chdir arg, got %v", capturedArgs)
		}
	}
}
