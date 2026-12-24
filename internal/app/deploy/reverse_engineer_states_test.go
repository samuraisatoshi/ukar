package depapp_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// The four end states in reconcile and audit; only state read touches the graph.
// Fakes live in reverse_engineer_runtime_name_test.go.

// rnReadErr is shaped like the real reader error: it wraps ErrProviderReadFailed
// and names the runtime name and the gcloud message.
func rnReadErr(check, gcloudMsg string) error {
	return fmt.Errorf("gcp: describe %s %q: %w (%s): %w", check, "acme-api-api", deploy.ErrProviderReadFailed, gcloudMsg, errors.New("exit status 1"))
}

func TestReverseEngineer_Reconcile_FourStates(t *testing.T) {
	naming := rnNaming{n: deploy.NewRuntimeNaming("acme-api-", nil)}
	cases := []struct {
		name        string
		res         rnResult
		wantUpdated int
		wantSkipped int
		wantReason  []string
		wantErr     []string
	}{
		{"read", rnResult{cfg: rnRead}, 1, 0, nil, nil},
		{"job-exists-not-read", rnResult{cfg: rnJob}, 0, 1, []string{"acme-api-api", "job"}, nil},
		{"not-found", rnResult{cfg: rnMiss}, 0, 1, []string{"acme-api-api", "no Cloud Run service or job"}, nil},
		{"read-error from the service check", rnResult{err: rnReadErr("service", "ERROR: PERMISSION_DENIED: run.services.get")}, 0, 0, nil,
			[]string{"api", "acme-api-api", "PERMISSION_DENIED", "run.services.get"}},
		{"read-error from the job check", rnResult{err: rnReadErr("job", "ERROR: PERMISSION_DENIED: run.jobs.get")}, 0, 0, nil,
			[]string{"api", "acme-api-api", "PERMISSION_DENIED", "run.jobs.get"}},
		{"reader that reports state read-error without an error", rnResult{cfg: deploy.LiveServiceConfig{State: deploy.LiveStateReadError}}, 0, 0, nil,
			[]string{"api", "acme-api-api", "read-error"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reader := &rnReader{results: map[string]rnResult{"acme-api-api": tc.res}}
			svc, repo, sink := newRN([]deploy.Manifest{{Service: "api"}}, reader, naming)
			res, err := svc.ReconcileToGraph(context.Background(), "p", "r", "dev")

			if repo.saves != 0 || repo.deletes != 0 {
				t.Errorf("manifest repo got a write: saves=%d deletes=%d", repo.saves, repo.deletes)
			}
			if tc.wantErr != nil {
				if err == nil {
					t.Fatalf("read-error must stop the call with an error, got %+v", res)
				}
				if !errors.Is(err, deploy.ErrProviderReadFailed) {
					t.Errorf("error must wrap ErrProviderReadFailed: %v", err)
				}
				for _, s := range tc.wantErr {
					if !strings.Contains(err.Error(), s) {
						t.Errorf("error must contain %q: %v", s, err)
					}
				}
				if len(sink.calls) != 0 {
					t.Errorf("the graph sink got a write after a read-error: %v", sink.calls)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(res.Updated) != tc.wantUpdated || len(res.Skipped) != tc.wantSkipped {
				t.Fatalf("updated=%v skipped=%v, want %d and %d", res.Updated, res.Skipped, tc.wantUpdated, tc.wantSkipped)
			}
			// The graph is written only for state read.
			if wantWrites := tc.wantUpdated; len(sink.calls) != wantWrites {
				t.Errorf("sink writes = %v, want %d", sink.calls, wantWrites)
			}
			for _, s := range tc.wantReason {
				if !strings.Contains(res.Reasons["api"], s) {
					t.Errorf("reason for api must contain %q, got %q", s, res.Reasons["api"])
				}
			}
		})
	}
}

// Every skipped service has a reason, including a service that was read but has
// no ICG entity. A read-error in a LATER service stops the call before any write.
func TestReverseEngineer_Reconcile_MixedStates(t *testing.T) {
	naming := rnNaming{n: deploy.NewRuntimeNaming("p-", nil)}
	manifests := []deploy.Manifest{{Service: "a"}, {Service: "b"}, {Service: "c"}, {Service: "d"}, {Service: "e"}}
	reader := &rnReader{results: map[string]rnResult{
		"p-a": {cfg: rnRead},
		"p-b": {cfg: rnJob},
		"p-c": {cfg: rnMiss},
		"p-d": {cfg: rnRead}, // read, but no graph entity
		"p-e": {cfg: rnRead},
	}}
	svc, repo, sink := newRN(manifests, reader, naming)
	sink.missing = map[string]bool{"d": true}

	res, err := svc.ReconcileToGraph(context.Background(), "p", "r", "dev")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(res.Updated, ","); got != "a,e" {
		t.Errorf("updated = %s, want a,e", got)
	}
	if got := strings.Join(res.Skipped, ","); got != "b,c,d" {
		t.Errorf("skipped = %s, want b,c,d", got)
	}
	for _, s := range res.Skipped {
		if res.Reasons[s] == "" {
			t.Errorf("skipped service %s has no reason", s)
		}
	}
	if res.Reasons["d"] != deploy.SkipReasonNoGraphEntity {
		t.Errorf("reason for d = %q, want the no-graph-entity reason", res.Reasons["d"])
	}
	// Sink sees a, d (merge answered false) and e. Never b (job) or c (not-found).
	if got := strings.Join(sink.calls, ","); got != "dev:service:a,dev:service:d,dev:service:e" {
		t.Errorf("sink calls = %s", got)
	}
	if repo.saves != 0 || repo.deletes != 0 {
		t.Errorf("manifest repo got a write: saves=%d deletes=%d", repo.saves, repo.deletes)
	}

	// A read-error on service e: the graph stays untouched, even for a, c, d.
	reader.results["p-e"] = rnResult{err: rnReadErr("job", "ERROR: PERMISSION_DENIED")}
	svc2, repo2, sink2 := newRN(manifests, reader, naming)
	if _, err := svc2.ReconcileToGraph(context.Background(), "p", "r", "dev"); err == nil || !strings.Contains(err.Error(), " e ") {
		t.Fatalf("read-error must stop the call and name service e: %v", err)
	}
	if len(sink2.calls) != 0 || repo2.saves+repo2.deletes != 0 {
		t.Errorf("nothing may be written when a read-error stops the call: sink=%v", sink2.calls)
	}
}

func TestReverseEngineer_Audit_States(t *testing.T) {
	naming := rnNaming{n: deploy.NewRuntimeNaming("p-", nil)}
	manifests := []deploy.Manifest{{Service: "a"}, {Service: "b"}, {Service: "c"}}
	reader := &rnReader{results: map[string]rnResult{"p-a": {cfg: rnRead}, "p-b": {cfg: rnJob}, "p-c": {cfg: rnMiss}}}
	svc, repo, _ := newRN(manifests, reader, naming)
	report, err := svc.Audit(context.Background(), "p", "r", "dev")
	if err != nil {
		t.Fatal(err)
	}
	want := []deploy.LiveState{deploy.LiveStateRead, deploy.LiveStateJobExistsNotRead, deploy.LiveStateNotFound}
	for i, s := range report.Services {
		if s.Live.State != want[i] || s.Live.RuntimeName != "p-"+s.Service {
			t.Errorf("%s: state=%q runtime=%q, want %q and p-%s", s.Service, s.Live.State, s.Live.RuntimeName, want[i], s.Service)
		}
		if (want[i] == deploy.LiveStateRead) != s.Live.Found {
			t.Errorf("%s: found must be true only for state read, got %v", s.Service, s.Live.Found)
		}
	}
	if repo.saves != 0 || repo.deletes != 0 {
		t.Errorf("audit wrote a manifest: saves=%d deletes=%d", repo.saves, repo.deletes)
	}

	// read-error stops the audit and names the service and the gcloud message.
	reader.results["p-b"] = rnResult{err: rnReadErr("service", "ERROR: PERMISSION_DENIED: run.services.get")}
	if _, err := svc.Audit(context.Background(), "p", "r", "dev"); err == nil ||
		!errors.Is(err, deploy.ErrProviderReadFailed) ||
		!strings.Contains(err.Error(), " b ") || !strings.Contains(err.Error(), "run.services.get") {
		t.Fatalf("read-error must stop the audit with service and gcloud message: %v", err)
	}
}
