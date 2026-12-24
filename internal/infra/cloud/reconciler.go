package cloud

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/cloudprovider"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// Config holds configuration for CloudReconciler.
type Config struct {
	// Binary is the cloud CLI binary name (e.g. "gcloud"). Defaults to "gcloud".
	Binary string
	// Region overrides the GCP region. When empty, GCP_REGION env is used;
	// final fallback is "us-central1".
	Region string
}

// CloudReconciler implements deploy.Reconciler against GCP Cloud Run.
// Real apply is executed via gcloud CLI using Application Default Credentials.
//
// Security: deploy.Manifest EnvVar values where Secret==true are NEVER
// included in any error string returned by this adapter.
type CloudReconciler struct {
	cfg      Config
	lookPath func(string) (string, error)
	// run is an injectable seam for exec.CommandContext; tests override this.
	run func(ctx context.Context, name string, args ...string) ([]byte, error)
}

// Compile-time interface conformance assertion.
var _ deploy.Reconciler = (*CloudReconciler)(nil)

// NewCloudReconciler constructs a CloudReconciler with the real exec.LookPath.
func NewCloudReconciler(cfg Config) *CloudReconciler {
	if cfg.Binary == "" {
		cfg.Binary = "gcloud"
	}
	r := &CloudReconciler{cfg: cfg, lookPath: exec.LookPath}
	r.run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, name, args...).CombinedOutput()
	}
	return r
}

// credentialEnvs lists environment variables checked for a GCP credential.
var credentialEnvs = []string{
	cloudprovider.GCPCredentialsEnvVar,
	"CLOUDSDK_CORE_PROJECT",
	"GCLOUD_PROJECT",
}

// Reconcile applies the manifest to GCP Cloud Run via gcloud CLI.
// Only WorkloadCloudRun is supported; other workload types return
// ErrReconcilerUnavailable immediately.
//
// Secret EnvVar values are never written to any error string; they appear
// only as Secret Manager resource references in --update-secrets flags.
func (r *CloudReconciler) Reconcile(ctx context.Context, m deploy.Manifest) (deploy.ReconcileResult, error) {
	// AC5: guard non-cloud-run workloads immediately.
	if m.EffectiveWorkloadType() != deploy.WorkloadCloudRun {
		return deploy.ReconcileResult{}, fmt.Errorf(
			"cloud reconciler: workload_type %q not supported (only cloud-run): %w",
			m.EffectiveWorkloadType(), deploy.ErrReconcilerUnavailable)
	}

	// AC1: image is required for Cloud Run.
	if strings.TrimSpace(m.Image) == "" {
		return deploy.ReconcileResult{}, fmt.Errorf(
			"cloud reconciler: image must be set for service %q: %w",
			m.Service, deploy.ErrReconcilerUnavailable)
	}

	// Pre-flight: binary on PATH.
	if _, err := r.lookPath(r.cfg.Binary); err != nil {
		return deploy.ReconcileResult{}, fmt.Errorf(
			"cloud reconciler: binary %q not found in PATH: %w",
			r.cfg.Binary, deploy.ErrReconcilerUnavailable)
	}

	// Pre-flight: credential configured.
	project := os.Getenv(cloudprovider.GCPProjectEnvVar)
	if project == "" && !hasCloudCredential() {
		return deploy.ReconcileResult{}, fmt.Errorf(
			"cloud reconciler: no GCP credential env found "+
				"(GOOGLE_APPLICATION_CREDENTIALS / GOOGLE_CLOUD_PROJECT): %w",
			deploy.ErrReconcilerUnavailable)
	}

	args := r.buildArgs(m, project)
	out, err := r.run(ctx, r.cfg.Binary, args...)
	if err != nil {
		detail := strings.TrimSpace(string(out))
		if len(detail) > 500 {
			detail = detail[:500]
		}
		return deploy.ReconcileResult{}, fmt.Errorf(
			"cloud reconciler: gcloud run deploy %q: %s", m.Service, detail)
	}

	detail := strings.TrimSpace(string(out))
	if len(detail) > 500 {
		detail = detail[:500]
	}
	return deploy.ReconcileResult{
		Applied: true,
		Changed: []string{m.Service},
		Detail:  detail,
	}, nil
}

// buildArgs assembles the gcloud run deploy argument list from the manifest.
// Secret EnvVar values are passed as SM references via --update-secrets and
// never appear as literal values in the argument list.
func (r *CloudReconciler) buildArgs(m deploy.Manifest, project string) []string {
	region := r.region()
	args := []string{
		"run", "deploy", m.Service,
		"--image=" + m.Image,
		"--region=" + region,
		"--platform=managed",
		"--quiet",
	}
	if project != "" {
		args = append(args, "--project="+project)
	}

	// AC2: non-secret env vars via --set-env-vars.
	var plain []string
	for _, ev := range m.EnvVars {
		if !ev.Secret {
			plain = append(plain, ev.Key+"="+ev.Value)
		}
	}
	if len(plain) > 0 {
		args = append(args, "--set-env-vars="+strings.Join(plain, ","))
	}

	// AC3: secret env vars as SM references (Value = secret resource name).
	var secrets []string
	for _, ev := range m.EnvVars {
		if ev.Secret && ev.Value != "" {
			secrets = append(secrets, ev.Key+"="+ev.Value+":latest")
		}
	}
	if len(secrets) > 0 {
		args = append(args, "--update-secrets="+strings.Join(secrets, ","))
	}

	// Service account (first entry only — Cloud Run accepts one SA).
	if len(m.ServiceAccounts) > 0 {
		args = append(args, "--service-account="+m.ServiceAccounts[0])
	}

	// Workload sizing.
	if m.Workload.CPU != "" {
		args = append(args, "--cpu="+m.Workload.CPU)
	}
	if m.Workload.Memory != "" {
		args = append(args, "--memory="+m.Workload.Memory)
	}
	if m.Workload.MinInstances > 0 {
		args = append(args, "--min-instances="+strconv.Itoa(m.Workload.MinInstances))
	}
	if m.Workload.MaxInstances > 0 {
		args = append(args, "--max-instances="+strconv.Itoa(m.Workload.MaxInstances))
	}

	return args
}

// region returns the effective GCP region: Config.Region → GCP_REGION env → default.
func (r *CloudReconciler) region() string {
	if r.cfg.Region != "" {
		return r.cfg.Region
	}
	if v := os.Getenv("GCP_REGION"); v != "" {
		return v
	}
	return "us-central1"
}

// hasCloudCredential reports whether any recognised GCP credential env is set.
func hasCloudCredential() bool {
	for _, key := range credentialEnvs {
		if os.Getenv(key) != "" {
			return true
		}
	}
	return false
}
