package gcp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// Synthetic describe fixtures (CD-DEPLOY-LIVE-INGRESS-AUTH). The ingress annotations are on the service metadata.
func describeWith(ann string) string {
	return `{"metadata":{"annotations":{` + ann + `}},"spec":{"template":{"metadata":{"annotations":{}},` +
		`"spec":{"serviceAccountName":"api-sa","containers":[{"env":[{"name":"FOO"}]}]}}}}`
}

const (
	policyEmpty   = `{}`
	policyPrivate = `{"bindings":[{"role":"roles/run.invoker","members":["serviceAccount:caller@p.iam.gserviceaccount.com"]}]}`
	policyPublic  = `{"bindings":[{"role":"roles/run.invoker","members":["allUsers"]}]}`
	policyAuthAll = `{"bindings":[{"role":"projects/p/roles/custom","members":["allAuthenticatedUsers"],"condition":{"title":"c"}}]}`
)

// readOnlyRunner answers describe and get-iam-policy and fails the test on any other call.
func readOnlyRunner(t *testing.T, describe, policy string, policyFails bool, calls *[][]string) gcloudRunner {
	t.Helper()
	return func(_ context.Context, args ...string) ([]byte, []byte, error) {
		*calls = append(*calls, args)
		if len(args) < 4 || args[0] != "run" || args[1] != "services" || args[len(args)-2] != "--" {
			t.Errorf("not a read-only services call with -- before the name: %v", args)
			return nil, nil, errors.New("unexpected")
		}
		switch args[2] {
		case "describe":
			return []byte(describe), nil, nil
		case "get-iam-policy":
			if policyFails {
				return nil, []byte("ERROR: PERMISSION_DENIED: run.services.getIamPolicy\nmore"), errors.New("exit status 1")
			}
			return []byte(policy), nil, nil
		}
		t.Errorf("a write or unknown verb reached gcloud: %v", args)
		return nil, nil, errors.New("unexpected")
	}
}

func TestReadServiceExposureAndPublicInvoker(t *testing.T) {
	cases := []struct {
		name     string
		ann      string
		policy   string
		exposure deploy.Exposure
		public   deploy.Tristate
	}{
		{"internal", `"run.googleapis.com/ingress":"internal"`, policyPrivate, deploy.ExposureInternal, deploy.TristateFalse},
		{"all, private invoker", `"run.googleapis.com/ingress":"all"`, policyPrivate, deploy.ExposureInternet, deploy.TristateFalse},
		{"all with allUsers", `"run.googleapis.com/ingress":"all"`, policyPublic, deploy.ExposureInternet, deploy.TristateTrue},
		{"allAuthenticatedUsers in a custom role with a condition", `"run.googleapis.com/ingress":"all"`, policyAuthAll, deploy.ExposureInternet, deploy.TristateTrue},
		{"load balancer", `"run.googleapis.com/ingress":"internal-and-cloud-load-balancing"`, policyEmpty, deploy.ExposureLoadBalancer, deploy.TristateFalse},
		{"invoker check disabled", `"run.googleapis.com/ingress":"all","run.googleapis.com/invoker-iam-disabled":"true"`, policyEmpty, deploy.ExposureInternet, deploy.TristateTrue},
		{"no ingress annotation", ``, policyEmpty, deploy.ExposureUnknown, deploy.TristateFalse},
		{"unknown ingress value", `"run.googleapis.com/ingress":"internal-only"`, policyEmpty, deploy.ExposureUnknown, deploy.TristateFalse},
		{"status more open than the setting", `"run.googleapis.com/ingress":"internal","run.googleapis.com/ingress-status":"all"`, policyEmpty, deploy.ExposureInternet, deploy.TristateFalse},
		{"status with an unknown value", `"run.googleapis.com/ingress":"all","run.googleapis.com/ingress-status":"x"`, policyEmpty, deploy.ExposureUnknown, deploy.TristateFalse},
	}
	for _, c := range cases {
		var calls [][]string
		r := newGcpLiveConfigReaderWithRunner(readOnlyRunner(t, describeWith(c.ann), c.policy, false, &calls)).WithIAMPolicyRead()
		cfg, err := r.ReadService(context.Background(), "p", "r", "api")
		if err != nil || cfg.State != deploy.LiveStateRead {
			t.Fatalf("%s: err=%v state=%s", c.name, err, cfg.State)
		}
		if cfg.Exposure != c.exposure || cfg.PublicInvoker != c.public || cfg.PublicInvokerReason == "" {
			t.Errorf("%s: got exposure=%q public=%q reason=%q, want %q %q", c.name, cfg.Exposure, cfg.PublicInvoker, cfg.PublicInvokerReason, c.exposure, c.public)
		}
	}
}

// TestReadServiceIAMFailureKeepsTheOldResult: a failed IAM read gives unknown, no error, and the same other fields.
func TestReadServiceIAMFailureKeepsTheOldResult(t *testing.T) {
	desc := describeWith(`"run.googleapis.com/ingress":"all"`)
	var okCalls, badCalls [][]string
	good, err := newGcpLiveConfigReaderWithRunner(readOnlyRunner(t, desc, policyPrivate, false, &okCalls)).WithIAMPolicyRead().ReadService(context.Background(), "p", "r", "api")
	if err != nil {
		t.Fatalf("good read: %v", err)
	}
	bad, err := newGcpLiveConfigReaderWithRunner(readOnlyRunner(t, desc, "", true, &badCalls)).WithIAMPolicyRead().ReadService(context.Background(), "p", "r", "api")
	if err != nil {
		t.Fatalf("a failed IAM read must not be an error: %v", err)
	}
	if bad.PublicInvokerReason != "iam_policy_read_failed: permission_denied" {
		t.Errorf("the reason must be a fixed category with no gcloud text: %q", bad.PublicInvokerReason)
	}
	if bad.PublicInvoker != deploy.TristateUnknown || bad.PublicInvokerReason == "" {
		t.Errorf("a failed IAM read must give unknown with a reason: %+v", bad)
	}
	good.PublicInvoker, good.PublicInvokerReason = "", ""
	bad.PublicInvokerReason = ""
	if good.ServiceAccount != bad.ServiceAccount || good.State != bad.State || good.Exposure != bad.Exposure || len(good.EnvKeys) != len(bad.EnvKeys) {
		t.Errorf("the other fields must not change: %+v vs %+v", good, bad)
	}
}

// TestNoIAMReadWithoutAGoodDescribe: on a miss the new fields stay unknown and no IAM call runs.
func TestNoIAMReadWithoutAGoodDescribe(t *testing.T) {
	var calls [][]string
	r := newGcpLiveConfigReaderWithRunner(scriptedRunner(t, gcloudResp{stderr: svcNotFound, fail: true}, gcloudResp{stderr: jobNotFound, fail: true}, &calls))
	cfg, err := r.ReadService(context.Background(), "acme-api-dev", "us-central1", "acme-api-api")
	if err != nil || cfg.State != deploy.LiveStateNotFound {
		t.Fatalf("state=%s err=%v", cfg.State, err)
	}
	if cfg.Exposure != deploy.ExposureUnknown || cfg.PublicInvoker != deploy.TristateUnknown {
		t.Errorf("a miss must keep the new fields unknown: %+v", cfg)
	}
	for _, c := range calls {
		if len(c) >= 3 && c[2] == "get-iam-policy" {
			t.Errorf("no IAM read may run after a miss: %v", calls)
		}
	}
}

// TestDefaultReaderRunsOnlyDescribe: without the opt-in, a read is one describe call, as before this card.
// Exposure still comes from describe. PublicInvoker is unknown unless the invoker check is disabled.
func TestDefaultReaderRunsOnlyDescribe(t *testing.T) {
	cases := []struct {
		ann    string
		public deploy.Tristate
		reason string
	}{
		{`"run.googleapis.com/ingress":"all"`, deploy.TristateUnknown, "iam_policy_not_read"},
		{`"run.googleapis.com/ingress":"all","run.googleapis.com/invoker-iam-disabled":"true"`, deploy.TristateTrue, "invoker IAM check disabled"},
	}
	for _, c := range cases {
		var calls [][]string
		cfg, err := newGcpLiveConfigReaderWithRunner(readOnlyRunner(t, describeWith(c.ann), policyPublic, false, &calls)).ReadService(context.Background(), "p", "r", "api")
		if err != nil || len(calls) != 1 || calls[0][2] != "describe" {
			t.Fatalf("the default reader must run one describe call: %v, %v", calls, err)
		}
		if cfg.Exposure != deploy.ExposureInternet || cfg.PublicInvoker != c.public || cfg.PublicInvokerReason != c.reason {
			t.Errorf("got %q %q %q, want internet %q %q", cfg.Exposure, cfg.PublicInvoker, cfg.PublicInvokerReason, c.public, c.reason)
		}
	}
}
