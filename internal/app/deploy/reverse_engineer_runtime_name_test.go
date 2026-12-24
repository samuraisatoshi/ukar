package depapp_test

import (
	"context"
	"testing"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// CD-DEPLOY-REVERSE-ENGINEER-RUNTIME-NAME: services are read under their RUNTIME
// name and the tools stay read-only. Fakes only: no gcloud, no database.

// rnRepo is a manifest repo that counts every write (there must be none).
type rnRepo struct {
	list           []deploy.Manifest
	saves, deletes int
}

func (r *rnRepo) GetManifest(context.Context, string, deploy.Env) (deploy.Manifest, error) {
	return deploy.Manifest{}, deploy.ErrNotFound
}
func (r *rnRepo) SaveManifest(context.Context, deploy.Manifest) error { r.saves++; return nil }
func (r *rnRepo) DeleteManifest(context.Context, string, deploy.Env) error {
	r.deletes++
	return nil
}
func (r *rnRepo) ListManifests(context.Context, deploy.Env) ([]deploy.Manifest, error) {
	return r.list, nil
}

type rnResult struct {
	cfg deploy.LiveServiceConfig
	err error
}

// rnReader answers by RUNTIME name; an unknown name is state not-found, like
// Cloud Run for a logical name when the real name carries a prefix.
type rnReader struct {
	results map[string]rnResult
	called  []string
}

func (r *rnReader) Provider() string { return "gcp" }
func (r *rnReader) ReadService(_ context.Context, _, _, name string) (deploy.LiveServiceConfig, error) {
	r.called = append(r.called, name)
	if res, ok := r.results[name]; ok {
		return res.cfg, res.err
	}
	return deploy.LiveServiceConfig{State: deploy.LiveStateNotFound}, nil
}

type rnSink struct {
	calls   []string // env:type:name
	missing map[string]bool
}

func (s *rnSink) MergeEntityMetadata(_ context.Context, env, entityType, name string, _ map[string]string) (bool, error) {
	s.calls = append(s.calls, env+":"+entityType+":"+name)
	return !s.missing[name], nil
}

type rnNaming struct {
	n   deploy.RuntimeNaming
	err error
}

func (s rnNaming) Naming(context.Context) (deploy.RuntimeNaming, error) { return s.n, s.err }

var (
	rnRead = deploy.LiveServiceConfig{Found: true, State: deploy.LiveStateRead, VPCConnector: "c", VPCEgress: "e"}
	rnJob  = deploy.LiveServiceConfig{State: deploy.LiveStateJobExistsNotRead}
	rnMiss = deploy.LiveServiceConfig{State: deploy.LiveStateNotFound}
)

func newRN(manifests []deploy.Manifest, reader *rnReader, naming depapp.RuntimeNamingSource) (*depapp.ReverseEngineerService, *rnRepo, *rnSink) {
	repo := &rnRepo{list: manifests}
	sink := &rnSink{}
	svc := depapp.NewReverseEngineerService(repo, reader)
	svc.SetGraphSink(sink)
	if naming != nil {
		svc.SetRuntimeNaming(naming)
	}
	return svc, repo, sink
}

func TestReverseEngineer_ReadsUnderRuntimeName(t *testing.T) {
	ov := deploy.ParseRuntimeOverrides("core-api=acme-api-backend")
	cases := []struct {
		name   string
		naming deploy.RuntimeNaming
		m      deploy.Manifest
		want   string
	}{
		{"prefix only", deploy.NewRuntimeNaming("acme-api-", nil), deploy.Manifest{Service: "worker"}, "acme-api-worker"},
		{"override only", deploy.NewRuntimeNaming("", ov), deploy.Manifest{Service: "core-api"}, "acme-api-backend"},
		{"manifest runtime_name", deploy.NewRuntimeNaming("acme-api-", ov), deploy.Manifest{Service: "core-api", RuntimeName: "custom"}, "custom"},
		{"none", deploy.NewRuntimeNaming("", nil), deploy.Manifest{Service: "api"}, "api"},
	}
	for _, tc := range cases {
		for _, op := range []string{"audit", "reconcile"} {
			t.Run(tc.name+"/"+op, func(t *testing.T) {
				reader := &rnReader{results: map[string]rnResult{tc.want: {cfg: rnRead}}}
				svc, _, sink := newRN([]deploy.Manifest{tc.m}, reader, rnNaming{n: tc.naming})
				if op == "audit" {
					report, err := svc.Audit(context.Background(), "p", "r", "dev")
					if err != nil {
						t.Fatal(err)
					}
					live := report.Services[0].Live
					if report.Services[0].Service != tc.m.Service || live.RuntimeName != tc.want || live.State != deploy.LiveStateRead || !live.Found {
						t.Fatalf("audit row = %+v", report.Services[0])
					}
				} else {
					res, err := svc.ReconcileToGraph(context.Background(), "p", "r", "dev")
					if err != nil || len(res.Updated) != 1 || res.Updated[0] != tc.m.Service {
						t.Fatalf("reconcile = %+v, err %v", res, err)
					}
					if want := "dev:service:" + tc.m.Service; len(sink.calls) != 1 || sink.calls[0] != want {
						t.Fatalf("sink key must stay the LOGICAL name: %v, want %s", sink.calls, want)
					}
				}
				if len(reader.called) != 1 || reader.called[0] != tc.want {
					t.Fatalf("reader called with %v, want [%s]", reader.called, tc.want)
				}
			})
		}
	}
}

// acme-api shape: the real workspace env strings, a prefix, one override and
// one manifest runtime_name. Cloud Run knows only the runtime names.
func TestReverseEngineer_AcmeApiRegression(t *testing.T) {
	naming := deploy.NewRuntimeNaming("acme-api-", deploy.ParseRuntimeOverrides("core-api=acme-api-backend"))
	manifests := []deploy.Manifest{
		{Service: "core-api"},
		{Service: "email-sender-go"},
		{Service: "scheduler", RuntimeName: "acme-api-cron"},
	}
	live := map[string]rnResult{
		"acme-api-backend":         {cfg: rnRead},
		"acme-api-email-sender-go": {cfg: rnRead},
		"acme-api-cron":            {cfg: rnRead},
	}

	svc, repo, sink := newRN(manifests, &rnReader{results: live}, rnNaming{n: naming})
	report, err := svc.Audit(context.Background(), "acme-api-dev", "us-central1", "dev")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range report.Services {
		if !s.Live.Found || s.Live.State != deploy.LiveStateRead {
			t.Errorf("%s must be state read under %s, got %+v", s.Service, s.Live.RuntimeName, s.Live)
		}
	}
	res, err := svc.ReconcileToGraph(context.Background(), "acme-api-dev", "us-central1", "dev")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Updated) != 3 || len(res.Skipped) != 0 {
		t.Fatalf("all three services must be updated, got %+v", res)
	}
	if len(sink.calls) != 3 || sink.calls[0] != "dev:service:core-api" || sink.calls[1] != "dev:service:email-sender-go" {
		t.Errorf("sink keys must be logical names: %v", sink.calls)
	}
	if repo.saves != 0 || repo.deletes != 0 {
		t.Errorf("read-only tools must not write manifests: saves=%d deletes=%d", repo.saves, repo.deletes)
	}

	// The old behavior (no naming source): the logical names find nothing in Cloud Run.
	// Only the manifest with its own runtime_name is found.
	old, _, _ := newRN(manifests, &rnReader{results: live}, nil)
	res, err = old.ReconcileToGraph(context.Background(), "acme-api-dev", "us-central1", "dev")
	if err != nil || len(res.Updated) != 1 || res.Updated[0] != "scheduler" || len(res.Skipped) != 2 {
		t.Errorf("without a naming source only the manifest runtime_name is found: %+v, err %v", res, err)
	}
}

func TestReverseEngineer_NamingFailureStopsBeforeAnyRead(t *testing.T) {
	for _, op := range []string{"audit", "reconcile"} {
		t.Run(op, func(t *testing.T) {
			reader := &rnReader{}
			svc, repo, sink := newRN([]deploy.Manifest{{Service: "api"}}, reader, rnNaming{err: context.DeadlineExceeded})
			var err error
			if op == "audit" {
				_, err = svc.Audit(context.Background(), "p", "r", "dev")
			} else {
				_, err = svc.ReconcileToGraph(context.Background(), "p", "r", "dev")
			}
			if err == nil {
				t.Fatal("a naming lookup failure must be an error, never a fallback to the logical name")
			}
			if len(reader.called) != 0 || len(sink.calls) != 0 || repo.saves+repo.deletes != 0 {
				t.Errorf("nothing may run after a naming failure: reads=%v sink=%v", reader.called, sink.calls)
			}
		})
	}
}
