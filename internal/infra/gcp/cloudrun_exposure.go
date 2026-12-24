package gcp

// cloudrun_exposure.go — the Cloud Run adapter of the cloud-neutral exposure fields (CD-DEPLOY-LIVE-INGRESS-AUTH).
// Rules: obsidian-vault/12-Scope-Docs/CD-DEPLOY-LIVE-INGRESS-AUTH.md. Each call is read only.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

const (
	annIngress            = "run.googleapis.com/ingress"
	annIngressStatus      = "run.googleapis.com/ingress-status"
	annInvokerIAMDisabled = "run.googleapis.com/invoker-iam-disabled"
)

// ingressRank orders the known ingress values from closed to open. A value not listed is unknown.
var ingressRank = map[string]struct {
	rank     int
	exposure deploy.Exposure
}{
	"internal":                          {1, deploy.ExposureInternal},
	"internal-and-cloud-load-balancing": {2, deploy.ExposureLoadBalancer},
	"all":                               {3, deploy.ExposureInternet},
}

// exposureOf maps the service-level ingress annotations. When ingress and ingress-status differ, the more open
// value wins. A missing or unknown value gives unknown.
func exposureOf(ann map[string]string) deploy.Exposure {
	set, ok := ingressRank[strings.TrimSpace(ann[annIngress])]
	if !ok {
		return deploy.ExposureUnknown
	}
	status, has := ann[annIngressStatus]
	if !has {
		return set.exposure
	}
	st, ok := ingressRank[strings.TrimSpace(status)]
	if !ok {
		return deploy.ExposureUnknown
	}
	if st.rank > set.rank {
		return st.exposure
	}
	return set.exposure
}

// iamPolicy is a partial decode of gcloud run services get-iam-policy.
type iamPolicy struct {
	Bindings []struct {
		Role    string   `json:"role"`
		Members []string `json:"members"`
	} `json:"bindings"`
}

// readPublicInvoker settles PublicInvoker. A disabled invoker check is public whatever the policy says.
// Any member allUsers or allAuthenticatedUsers in any binding counts as public, with or without a condition.
// A failed read gives unknown with a reason, never an error: the old result must not change.
func (r *GcpLiveConfigReader) readPublicInvoker(ctx context.Context, project, region, service string, ann map[string]string) (deploy.Tristate, string) {
	if strings.EqualFold(strings.TrimSpace(ann[annInvokerIAMDisabled]), "true") {
		return deploy.TristateTrue, "invoker IAM check disabled"
	}
	if !r.readIAM {
		return deploy.TristateUnknown, "iam_policy_not_read"
	}
	stdout, stderr, err := r.run(ctx, "run", "services", "get-iam-policy",
		"--project", project, "--region", region, "--format=json", "--quiet", "--", service)
	if err != nil {
		return deploy.TristateUnknown, "iam_policy_read_failed: " + iamFailureCategory(string(stderr))
	}
	var p iamPolicy
	if err := json.Unmarshal(stdout, &p); err != nil {
		return deploy.TristateUnknown, "iam_policy_read_failed: parse"
	}
	for _, b := range p.Bindings {
		for _, m := range b.Members {
			if m == "allUsers" || m == "allAuthenticatedUsers" {
				return deploy.TristateTrue, fmt.Sprintf("binding %s has %s", b.Role, m)
			}
		}
	}
	return deploy.TristateFalse, "no public member in the IAM policy"
}

// iamFailureCategory gives a fixed category. Raw gcloud text can name the active account, so it never goes in a field.
func iamFailureCategory(stderr string) string {
	s := strings.ToUpper(stderr)
	switch {
	case strings.Contains(s, "PERMISSION_DENIED"):
		return "permission_denied"
	case strings.Contains(s, "UNAUTHENTICATED") || strings.Contains(s, "AUTH"):
		return "auth"
	case strings.Contains(s, "NOT_FOUND"):
		return "not_found"
	}
	return "other"
}
