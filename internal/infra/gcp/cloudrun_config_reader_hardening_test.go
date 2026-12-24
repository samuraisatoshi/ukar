package gcp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// Hardening of the reader: only the exact gcloud miss is not-found, and the
// runtime name never reaches gcloud as a flag. Uses scriptedRunner (state test).

const (
	apiSvcMiss    = "ERROR: (gcloud.run.services.describe) Cannot find service [api]"
	projectMiss   = "ERROR: (gcloud.run.%s.describe) NOT_FOUND: Project 'projects/acme-api-dev' not found. Enable run.googleapis.com"
	quotaExceeded = "ERROR: (gcloud.run.%s.describe) RESOURCE_EXHAUSTED: Quota exceeded for run.googleapis.com"
)

func withKind(tpl, kind string) string { return strings.ReplaceAll(tpl, "%s", kind) }

// A not-found-looking message that is not the exact miss is a read-error, even
// when the runtime name ("api") is a substring of it.
func TestReadService_OnlyTheExactMissIsNotFound(t *testing.T) {
	fail := func(msg string) gcloudResp { return gcloudResp{stderr: msg, fail: true} }
	cases := []struct {
		name      string
		svc, job  gcloudResp
		wantCalls int
	}{
		{"service check: project NOT_FOUND with the name as a substring", fail(withKind(projectMiss, "services")), gcloudResp{}, 1},
		{"service check: quota", fail(withKind(quotaExceeded, "services")), gcloudResp{}, 1},
		{"service check: permission denied", fail(svcDenied), gcloudResp{}, 1},
		{"service check: miss of another service", fail("ERROR: (gcloud.run.services.describe) Cannot find service [my-api]"), gcloudResp{}, 1},
		{"job check: project NOT_FOUND with the name as a substring", fail(apiSvcMiss), fail(withKind(projectMiss, "jobs")), 2},
		{"job check: quota", fail(apiSvcMiss), fail(withKind(quotaExceeded, "jobs")), 2},
		{"job check: permission denied", fail(apiSvcMiss), fail(jobDenied), 2},
		{"job check: miss of another job", fail(apiSvcMiss), fail("ERROR: (gcloud.run.jobs.describe) Cannot find job [my-api]."), 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls [][]string
			r := newGcpLiveConfigReaderWithRunner(scriptedRunner(t, tc.svc, tc.job, &calls))
			cfg, err := r.ReadService(context.Background(), "acme-api-dev", "us-central1", "api")
			if err == nil {
				t.Fatalf("expected a read-error, got config %+v", cfg)
			}
			if !errors.Is(err, deploy.ErrProviderReadFailed) || cfg.State != deploy.LiveStateReadError || cfg.Found {
				t.Errorf("want state read-error wrapping ErrProviderReadFailed, got %+v / %v", cfg, err)
			}
			if len(calls) != tc.wantCalls {
				t.Errorf("gcloud calls = %d, want %d", len(calls), tc.wantCalls)
			}
		})
	}
}

// The runtime name is a positional gcloud argument: an invalid name never runs.
func TestReadService_InvalidRuntimeNameNeverReachesGcloud(t *testing.T) {
	bad := []string{
		"--flags-file=x", "--impersonate-service-account=evil@x.iam.gserviceaccount.com", "-flag",
		"has space", "Upper", "trailing-", "under_score", "a\n", "1starts-with-digit",
		"a" + strings.Repeat("b", 63), // 64 characters
	}
	for _, name := range bad {
		t.Run(name, func(t *testing.T) {
			var calls [][]string
			r := newGcpLiveConfigReaderWithRunner(scriptedRunner(t, gcloudResp{stdout: serviceJSON}, gcloudResp{}, &calls))
			_, err := r.ReadService(context.Background(), "p", "r", name)
			if !errors.Is(err, deploy.ErrInvalidRuntimeName) || !errors.Is(err, deploy.ErrManifestInvalid) {
				t.Fatalf("want ErrInvalidRuntimeName (422 class), got %v", err)
			}
			if len(calls) != 0 {
				t.Fatalf("an invalid name must not reach gcloud, got %v", calls)
			}
		})
	}
}

func TestReadService_ValidRuntimeNamesRun(t *testing.T) {
	for _, name := range []string{"a", "acme-api-backend", "a1", "a" + strings.Repeat("b", 62)} { // 63 characters
		var calls [][]string
		r := newGcpLiveConfigReaderWithRunner(scriptedRunner(t, gcloudResp{stdout: serviceJSON}, gcloudResp{}, &calls))
		cfg, err := r.ReadService(context.Background(), "p", "r", name)
		if err != nil || cfg.State != deploy.LiveStateRead || len(calls) != 1 {
			t.Errorf("%q: want state read after one call, got %+v, %d calls, %v", name, cfg, len(calls), err)
		}
	}
}

// Both gcloud calls end with "--" and then the name, and flags come first.
func TestReadService_DoubleDashBeforeTheName(t *testing.T) {
	var calls [][]string
	r := newGcpLiveConfigReaderWithRunner(scriptedRunner(t, gcloudResp{stderr: apiSvcMiss, fail: true}, gcloudResp{stdout: "api"}, &calls))
	if _, err := r.ReadService(context.Background(), "p", "r", "api"); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 {
		t.Fatalf("want a service call and a job call, got %v", calls)
	}
	for _, args := range calls {
		n := len(args)
		if args[n-2] != "--" || args[n-1] != "api" {
			t.Errorf("call must end with -- and the name: %v", args)
		}
		for _, a := range args[:n-2] {
			if a == "api" {
				t.Errorf("the name must only appear after --: %v", args)
			}
		}
	}
}
