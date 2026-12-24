package gcp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// CD-DEPLOY-REVERSE-ENGINEER-RUNTIME-NAME: the reader ends each runtime name in
// one of four states. The gcloud call is a fake runner — no gcloud binary.

const (
	serviceJSON = `{"spec":{"template":{"metadata":{"annotations":{` +
		`"run.googleapis.com/vpc-access-connector":"conn","run.googleapis.com/vpc-access-egress":"private-ranges-only"}},` +
		`"spec":{"containers":[{"env":[{"name":"FOO"}],"startupProbe":{"httpGet":{}},"livenessProbe":null}]}}}}`
	svcNotFound = "ERROR: (gcloud.run.services.describe) Cannot find service [acme-api-api]"
	// Measured on the live gcloud (2026-11-29), probe name ukar-nonexistent-probe.
	jobNotFound = "ERROR: (gcloud.run.jobs.describe) Cannot find job [acme-api-api]."
	svcDenied   = "ERROR: (gcloud.run.services.describe) PERMISSION_DENIED: Permission 'run.services.get' denied"
	jobDenied   = "ERROR: (gcloud.run.jobs.describe) PERMISSION_DENIED: Permission 'run.jobs.get' denied"
)

type gcloudResp struct {
	stdout, stderr string
	fail           bool
}

// scriptedRunner answers `run services describe` and `run jobs describe` and
// fails the test on any other gcloud command (the reader must stay read-only).
func scriptedRunner(t *testing.T, svc, job gcloudResp, calls *[][]string) gcloudRunner {
	t.Helper()
	return func(_ context.Context, args ...string) ([]byte, []byte, error) {
		*calls = append(*calls, args)
		if len(args) < 3 || args[0] != "run" || args[2] != "describe" {
			t.Errorf("reader ran a command that is not a read-only run describe: %v", args)
			return nil, nil, errors.New("unexpected command")
		}
		r := svc
		if args[1] == "jobs" {
			r = job
		} else if args[1] != "services" {
			t.Errorf("unexpected run subcommand: %v", args)
		}
		var err error
		if r.fail {
			err = errors.New("exit status 1")
		}
		return []byte(r.stdout), []byte(r.stderr), err
	}
}

func TestReadService_FourStates(t *testing.T) {
	cases := []struct {
		name      string
		svc, job  gcloudResp
		wantState deploy.LiveState
		wantFound bool
		wantCalls int
	}{
		{"read", gcloudResp{stdout: serviceJSON}, gcloudResp{}, deploy.LiveStateRead, true, 1},
		{"job exists, no service", gcloudResp{stderr: svcNotFound, fail: true}, gcloudResp{stdout: "acme-api-api"}, deploy.LiveStateJobExistsNotRead, false, 2},
		{"neither exists", gcloudResp{stderr: svcNotFound, fail: true}, gcloudResp{stderr: jobNotFound, fail: true}, deploy.LiveStateNotFound, false, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls [][]string
			r := newGcpLiveConfigReaderWithRunner(scriptedRunner(t, tc.svc, tc.job, &calls))
			cfg, err := r.ReadService(context.Background(), "acme-api-dev", "us-central1", "acme-api-api")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg.State != tc.wantState || cfg.Found != tc.wantFound || cfg.RuntimeName != "acme-api-api" {
				t.Fatalf("got state=%q found=%v runtime=%q, want state=%q found=%v", cfg.State, cfg.Found, cfg.RuntimeName, tc.wantState, tc.wantFound)
			}
			if len(calls) != tc.wantCalls {
				t.Fatalf("gcloud calls = %d, want %d: %v", len(calls), tc.wantCalls, calls)
			}
		})
	}
}

func TestReadService_ReadStateKeepsConfig(t *testing.T) {
	var calls [][]string
	r := newGcpLiveConfigReaderWithRunner(scriptedRunner(t, gcloudResp{stdout: serviceJSON}, gcloudResp{}, &calls))
	cfg, err := r.ReadService(context.Background(), "p", "r", "acme-api-api")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.VPCConnector != "conn" || cfg.VPCEgress != "private-ranges-only" || !cfg.StartupProbe || cfg.LivenessProbe {
		t.Errorf("config not parsed: %+v", cfg)
	}
	if len(cfg.EnvKeys) != 1 || cfg.EnvKeys[0] != "FOO" {
		t.Errorf("env keys = %v, want [FOO]", cfg.EnvKeys)
	}
}

// The job check is ONE read-only jobs describe under the same runtime name.
func TestReadService_JobCheckCommand(t *testing.T) {
	var calls [][]string
	r := newGcpLiveConfigReaderWithRunner(scriptedRunner(t, gcloudResp{stderr: svcNotFound, fail: true}, gcloudResp{stdout: "x"}, &calls))
	if _, err := r.ReadService(context.Background(), "acme-api-dev", "us-central1", "acme-api-api"); err != nil {
		t.Fatal(err)
	}
	want := "run jobs describe --project acme-api-dev --region us-central1 --format=value(name) --quiet -- acme-api-api"
	if got := strings.Join(calls[1], " "); got != want {
		t.Fatalf("job command = %q, want %q", got, want)
	}
}

// read-error: any failure that is not a not-found is an error, in either check.
func TestReadService_ReadError(t *testing.T) {
	cases := []struct {
		name      string
		svc, job  gcloudResp
		wantCalls int
		wantText  []string
	}{
		{"permission denied in the service check", gcloudResp{stderr: svcDenied, fail: true}, gcloudResp{}, 1, []string{"acme-api-api", "PERMISSION_DENIED", "run.services.get", "service"}},
		{"permission denied in the job check", gcloudResp{stderr: svcNotFound, fail: true}, gcloudResp{stderr: jobDenied, fail: true}, 2, []string{"acme-api-api", "PERMISSION_DENIED", "run.jobs.get", "job"}},
		{"project-level NOT_FOUND in the job check", gcloudResp{stderr: svcNotFound, fail: true}, gcloudResp{stderr: "ERROR: NOT_FOUND: Project 'projects/acme-api-x' not found or deleted.", fail: true}, 2, []string{"acme-api-api", "not found or deleted", "job"}},
		{"reauth in the job check", gcloudResp{stderr: svcNotFound, fail: true}, gcloudResp{stderr: "ERROR: Reauthentication failed. cannot prompt during non-interactive execution", fail: true}, 2, []string{"Reauthentication failed"}},
		{"service JSON that does not parse", gcloudResp{stdout: "not json"}, gcloudResp{}, 1, []string{"acme-api-api", "parse"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls [][]string
			r := newGcpLiveConfigReaderWithRunner(scriptedRunner(t, tc.svc, tc.job, &calls))
			cfg, err := r.ReadService(context.Background(), "acme-api-dev", "us-central1", "acme-api-api")
			if err == nil {
				t.Fatalf("expected an error, got config %+v", cfg)
			}
			if !errors.Is(err, deploy.ErrProviderReadFailed) {
				t.Errorf("error must wrap ErrProviderReadFailed: %v", err)
			}
			for _, s := range tc.wantText {
				if !strings.Contains(err.Error(), s) {
					t.Errorf("error must contain %q: %v", s, err)
				}
			}
			if cfg.Found || cfg.State != deploy.LiveStateReadError {
				t.Errorf("result must be state read-error and not found, got %+v", cfg)
			}
			if len(calls) != tc.wantCalls {
				t.Errorf("gcloud calls = %d, want %d", len(calls), tc.wantCalls)
			}
		})
	}
}

func TestReadService_RequiresProjectRegionService(t *testing.T) {
	var calls [][]string
	r := newGcpLiveConfigReaderWithRunner(scriptedRunner(t, gcloudResp{}, gcloudResp{}, &calls))
	for _, a := range [][3]string{{"", "r", "s"}, {"p", "", "s"}, {"p", "r", ""}} {
		if _, err := r.ReadService(context.Background(), a[0], a[1], a[2]); err == nil {
			t.Errorf("expected an error for %v", a)
		}
	}
	if len(calls) != 0 {
		t.Errorf("no gcloud call is allowed on invalid input, got %d", len(calls))
	}
}

func TestIsJobNotFoundMsg(t *testing.T) {
	cases := []struct {
		name string
		msg  string
		job  string
		want bool
	}{
		{"measured gcloud wording", "ERROR: (gcloud.run.jobs.describe) Cannot find job [ukar-nonexistent-probe].", "ukar-nonexistent-probe", true},
		{"mixed case", "CANNOT FIND JOB [x]", "x", true},
		{"generic not found naming the job is an error", "Job [acme-api-api] does not exist", "acme-api-api", false},
		{"name only as a substring of another job", "ERROR: (gcloud.run.jobs.describe) Cannot find job [acme-api-api-2].", "acme-api-api", false},
		{"project NOT_FOUND with the name as a substring", "ERROR: NOT_FOUND: Project 'projects/p' not found. Enable run.googleapis.com", "api", false},
		{"project-level NOT_FOUND is operational", "ERROR: NOT_FOUND: Project 'projects/acme-api-x' not found or deleted.", "acme-api-api", false},
		{"permission denied is operational", jobDenied, "acme-api-api", false},
		{"service wording is not a job miss", svcNotFound, "acme-api-api", false},
		{"empty message", "", "acme-api-api", false},
		{"not-found family with empty job is operational", "ERROR: job not found", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isJobNotFoundMsg(tc.msg, tc.job); got != tc.want {
				t.Fatalf("isJobNotFoundMsg(%q, %q) = %v, want %v", tc.msg, tc.job, got, tc.want)
			}
		})
	}
}
