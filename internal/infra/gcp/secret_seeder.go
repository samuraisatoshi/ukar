package gcp

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	iachttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/iac"
)

// GcpSecretSeeder provisions GCP Secret Manager entries from declared ConfigKeys.
// Uses gcloud CLI with ADC — no service account key file required.
type GcpSecretSeeder struct{ project string }

// NewGcpSecretSeeder returns a seeder bound to project.
// Returns an error when project is empty so the caller fails fast.
func NewGcpSecretSeeder(project string) (*GcpSecretSeeder, error) {
	if strings.TrimSpace(project) == "" {
		return nil, fmt.Errorf("gcp: GOOGLE_CLOUD_PROJECT is required for secret seeding")
	}
	return &GcpSecretSeeder{project: project}, nil
}

// SeedSecrets checks each name for existence in GCP Secret Manager and creates
// any that are absent. When dryRun is true, missing secrets are reported as
// SeedWouldCreate without actually being created.
func (s *GcpSecretSeeder) SeedSecrets(ctx context.Context, names []string, dryRun bool) ([]iachttp.SeedResult, error) {
	results := make([]iachttp.SeedResult, 0, len(names))
	for _, name := range names {
		results = append(results, s.seed(ctx, name, dryRun))
	}
	return results, nil
}

func (s *GcpSecretSeeder) seed(ctx context.Context, name string, dryRun bool) iachttp.SeedResult {
	proj := "--project=" + s.project
	// Check existence — exit 0 means already present.
	_, err := exec.CommandContext(ctx, "gcloud", "secrets", "describe", name, proj,
		"--format=value(name)").Output()
	if err == nil {
		return iachttp.SeedResult{Name: name, Status: iachttp.SeedAlreadyExists}
	}
	if dryRun {
		return iachttp.SeedResult{Name: name, Status: iachttp.SeedWouldCreate}
	}
	out, err := exec.CommandContext(ctx, "gcloud", "secrets", "create", name, proj,
		"--replication-policy=automatic").CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return iachttp.SeedResult{Name: name, Status: iachttp.SeedError, Error: msg}
	}
	return iachttp.SeedResult{Name: name, Status: iachttp.SeedCreated}
}
