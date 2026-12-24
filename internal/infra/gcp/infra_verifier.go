package gcp

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/ibom"
)

// GcpInfraVerifier implements ibom.InfraVerifier using the gcloud CLI.
// Fail-fast: NewGcpInfraVerifier returns an error if required credentials
// env vars are absent.
type GcpInfraVerifier struct {
	project string
}

// NewGcpInfraVerifier constructs a verifier. Returns a non-nil error if
// GOOGLE_CLOUD_PROJECT is empty — callers must not proceed without a project.
func NewGcpInfraVerifier(project string) (*GcpInfraVerifier, error) {
	if strings.TrimSpace(project) == "" {
		return nil, fmt.Errorf("gcp: GOOGLE_CLOUD_PROJECT is required for infra verification")
	}
	return &GcpInfraVerifier{project: project}, nil
}

// Provider returns "gcp".
func (v *GcpInfraVerifier) Provider() string { return "gcp" }

// Verify checks each declaration against GCP via gcloud CLI.
func (v *GcpInfraVerifier) Verify(project string, declarations []ibom.InfraVerifyDeclaration) (ibom.InfraVerifyResult, error) {
	if project == "" {
		project = v.project
	}

	var verifications []ibom.ResourceVerification
	for _, decl := range declarations {
		res := v.checkResource(project, decl)
		verifications = append(verifications, res)
	}

	var exists, missing, errCount int
	for _, res := range verifications {
		switch res.Status {
		case ibom.ResourceExists:
			exists++
		case ibom.ResourceMissing:
			missing++
		case ibom.ResourceError:
			errCount++
		}
	}

	status := ibom.VerifyPass
	if missing > 0 {
		status = ibom.VerifyFail
	}

	return ibom.InfraVerifyResult{
		Provider:      "gcp",
		Project:       project,
		Verifications: verifications,
		ExistsCount:   exists,
		MissingCount:  missing,
		ErrorCount:    errCount,
		Status:        status,
	}, nil
}

func (v *GcpInfraVerifier) checkResource(project string, decl ibom.InfraVerifyDeclaration) ibom.ResourceVerification {
	args := v.gcloudArgs(project, decl)
	if args == nil {
		return ibom.ResourceVerification{
			Type:   decl.Type,
			Name:   decl.Name,
			Status: ibom.ResourceError,
			Detail: fmt.Sprintf("unknown resource type: %s", decl.Type),
		}
	}

	ctx := context.Background()
	out, err := exec.CommandContext(ctx, args[0], args[1:]...).CombinedOutput()
	if err == nil {
		return ibom.ResourceVerification{Type: decl.Type, Name: decl.Name, Status: ibom.ResourceExists, Detail: "OK"}
	}

	msg := strings.TrimSpace(string(out))
	if strings.Contains(msg, "NOT_FOUND") || strings.Contains(msg, "does not exist") || strings.Contains(msg, "404") {
		return ibom.ResourceVerification{Type: decl.Type, Name: decl.Name, Status: ibom.ResourceMissing, Detail: "Resource not found"}
	}
	if len(msg) > 200 {
		msg = msg[:200]
	}
	return ibom.ResourceVerification{Type: decl.Type, Name: decl.Name, Status: ibom.ResourceError, Detail: msg}
}

func (v *GcpInfraVerifier) gcloudArgs(project string, decl ibom.InfraVerifyDeclaration) []string {
	proj := "--project=" + project
	switch decl.Type {
	case "secret":
		return []string{"gcloud", "secrets", "describe", decl.Name, proj, "--format=value(name)"}
	case "parameter":
		return []string{"gcloud", "parametermanager", "parameters", "describe", decl.Name, proj, "--format=value(name)"}
	case "bucket":
		return []string{"gcloud", "storage", "buckets", "describe", "gs://" + decl.Name, "--format=value(name)"}
	case "queue":
		return []string{"gcloud", "tasks", "queues", "describe", decl.Name, proj, "--format=value(name)"}
	case "pubsub":
		return []string{"gcloud", "pubsub", "topics", "describe", decl.Name, proj, "--format=value(name)"}
	}
	return nil
}
