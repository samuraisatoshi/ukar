package depapp_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// An invalid runtime name stops the call before ANY gcloud call; a naming lookup
// failure is 422-class. Fakes: reverse_engineer_runtime_name_test.go.

func TestReverseEngineer_InvalidRuntimeNameStopsBeforeAnyRead(t *testing.T) {
	cases := []struct {
		name       string
		naming     deploy.RuntimeNaming
		bad        deploy.Manifest
		wantSource string
	}{
		{"manifest runtime_name that looks like a flag", deploy.NewRuntimeNaming("", nil), deploy.Manifest{Service: "bad", RuntimeName: "--flags-file=x"}, "manifest runtime_name"},
		{"override that starts with a dash", deploy.NewRuntimeNaming("", deploy.ParseRuntimeOverrides("bad=-x")), deploy.Manifest{Service: "bad"}, "runtime_name_overrides"},
		{"prefix that breaks the rule", deploy.NewRuntimeNaming("Bad_", nil), deploy.Manifest{Service: "bad"}, "runtime_prefix"},
		{"logical name that breaks the rule", deploy.NewRuntimeNaming("", nil), deploy.Manifest{Service: "Bad_Name"}, "logical service name"},
	}
	for _, tc := range cases {
		for _, op := range []string{"audit", "reconcile"} {
			t.Run(tc.name+"/"+op, func(t *testing.T) {
				// The valid manifest comes first: it must NOT be read either.
				manifests := []deploy.Manifest{{RuntimeName: "good", Service: "good"}, tc.bad}
				reader := &rnReader{results: map[string]rnResult{"good": {cfg: rnRead}}}
				svc, repo, sink := newRN(manifests, reader, rnNaming{n: tc.naming})
				var err error
				if op == "audit" {
					_, err = svc.Audit(context.Background(), "p", "r", "dev")
				} else {
					_, err = svc.ReconcileToGraph(context.Background(), "p", "r", "dev")
				}
				if err == nil || !errors.Is(err, deploy.ErrInvalidRuntimeName) || !errors.Is(err, deploy.ErrManifestInvalid) {
					t.Fatalf("want ErrInvalidRuntimeName (422 class), got %v", err)
				}
				if !strings.Contains(err.Error(), tc.bad.Service) || !strings.Contains(err.Error(), tc.wantSource) {
					t.Errorf("error must name the service %q and the source %q: %v", tc.bad.Service, tc.wantSource, err)
				}
				if len(reader.called) != 0 || len(sink.calls) != 0 || repo.saves+repo.deletes != 0 {
					t.Errorf("nothing may run: reads=%v sink=%v", reader.called, sink.calls)
				}
			})
		}
	}
}

// A workspace lookup failure keeps its reason and wraps ErrProviderReadFailed
// (handlers answer 422), and it never falls back to the logical name.
func TestReverseEngineer_NamingFailureWrapsProviderReadFailed(t *testing.T) {
	cause := fmt.Errorf("workspace %q lookup failed: %w", "ORCH", errors.New("db down"))
	for _, op := range []string{"audit", "reconcile"} {
		t.Run(op, func(t *testing.T) {
			reader := &rnReader{}
			svc, _, sink := newRN([]deploy.Manifest{{Service: "api"}}, reader, rnNaming{err: cause})
			var err error
			if op == "audit" {
				_, err = svc.Audit(context.Background(), "p", "r", "dev")
			} else {
				_, err = svc.ReconcileToGraph(context.Background(), "p", "r", "dev")
			}
			if !errors.Is(err, deploy.ErrProviderReadFailed) || !errors.Is(err, cause) {
				t.Fatalf("error must wrap ErrProviderReadFailed and the cause: %v", err)
			}
			if !strings.Contains(err.Error(), "ORCH") || !strings.Contains(err.Error(), "db down") {
				t.Errorf("the reason must reach the caller: %v", err)
			}
			if len(reader.called) != 0 || len(sink.calls) != 0 {
				t.Errorf("fail-closed: nothing may run, reads=%v sink=%v", reader.called, sink.calls)
			}
		})
	}
}
