package gcp

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	iachttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/iac"
)

// GcpParamSeeder provisions GCP Parameter Manager parameters from declared ConfigKeys.
// Uses gcloud CLI with ADC — no service account key file required.
type GcpParamSeeder struct{ project string }

// NewGcpParamSeeder returns a seeder bound to project.
func NewGcpParamSeeder(project string) (*GcpParamSeeder, error) {
	if strings.TrimSpace(project) == "" {
		return nil, fmt.Errorf("gcp: GOOGLE_CLOUD_PROJECT is required for param seeding")
	}
	return &GcpParamSeeder{project: project}, nil
}

// SeedParams checks each name for existence in GCP Parameter Manager and creates
// any that are absent, storing the supplied plaintext value. When dryRun is true,
// missing params are reported as SeedWouldCreate without being created.
func (s *GcpParamSeeder) SeedParams(ctx context.Context, pairs []iachttp.NameValue, dryRun bool) ([]iachttp.SeedResult, error) {
	results := make([]iachttp.SeedResult, 0, len(pairs))
	for _, p := range pairs {
		results = append(results, s.seed(ctx, p, dryRun))
	}
	return results, nil
}

func (s *GcpParamSeeder) seed(ctx context.Context, p iachttp.NameValue, dryRun bool) iachttp.SeedResult {
	proj := "--project=" + s.project
	// Check existence — exit 0 means already present.
	_, err := exec.CommandContext(ctx, "gcloud", "parametermanager", "parameters", "describe",
		p.Name, proj, "--location=global", "--format=value(name)").Output()
	if err == nil {
		return iachttp.SeedResult{Name: p.Name, Status: iachttp.SeedAlreadyExists}
	}
	if dryRun {
		return iachttp.SeedResult{Name: p.Name, Status: iachttp.SeedWouldCreate}
	}
	// Create the parameter, then add version with the value.
	out, err := exec.CommandContext(ctx, "gcloud", "parametermanager", "parameters", "create",
		p.Name, proj, "--location=global", "--parameter-format=unformatted").CombinedOutput()
	if err != nil {
		return iachttp.SeedResult{Name: p.Name, Status: iachttp.SeedError, Error: trimOutput(out)}
	}
	out, err = exec.CommandContext(ctx, "gcloud", "parametermanager", "parameters", "versions", "create",
		"latest", "--parameter="+p.Name, proj, "--location=global",
		"--payload-data="+p.Value).CombinedOutput()
	if err != nil {
		return iachttp.SeedResult{Name: p.Name, Status: iachttp.SeedError, Error: trimOutput(out)}
	}
	return iachttp.SeedResult{Name: p.Name, Status: iachttp.SeedCreated}
}

func trimOutput(out []byte) string {
	msg := strings.TrimSpace(string(out))
	if len(msg) > 200 {
		return msg[:200]
	}
	return msg
}
