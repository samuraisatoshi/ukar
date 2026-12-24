package deployhttp

// reveng_state_test.go — the handlers carry live.state, live.runtime_name and
// reasons, and map a read-error to 422 with the gcloud message.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

type stateRevEng struct {
	report deploy.ReverseEngineerReport
	result deploy.ReconcileGraphResult
	err    error
}

func (f stateRevEng) Audit(context.Context, string, string, deploy.Env) (deploy.ReverseEngineerReport, error) {
	return f.report, f.err
}

// AuditOne keeps the service named, or answers deploy.ErrNotFound for an unknown name.
func (f stateRevEng) AuditOne(_ context.Context, _, _ string, _ deploy.Env, service string) (deploy.ReverseEngineerReport, error) {
	if f.err != nil {
		return deploy.ReverseEngineerReport{}, f.err
	}
	out := f.report
	out.Services = nil
	for _, s := range f.report.Services {
		if s.Service == service {
			out.Services = append(out.Services, s)
		}
	}
	if len(out.Services) == 0 {
		return deploy.ReverseEngineerReport{}, fmt.Errorf("service %q is not in the manifests: %w", service, deploy.ErrNotFound)
	}
	return out, nil
}

func (f stateRevEng) ReconcileToGraph(context.Context, string, string, deploy.Env) (deploy.ReconcileGraphResult, error) {
	return f.result, f.err
}

func callRevEng(t *testing.T, svc stateRevEng, reconcile bool) *httptest.ResponseRecorder {
	t.Helper()
	h := &DeployHandlers{d: DeployDeps{BootWorkspaceID: "BOOT", ReverseEngineer: svc}}
	body := strings.NewReader(`{"project":"acme-api-dev","region":"us-central1","env":"dev"}`)
	req := httptest.NewRequest(http.MethodPost, "/tools/deploy.reverse-engineer", body)
	rec := httptest.NewRecorder()
	if reconcile {
		h.handleReconcileGraph(rec, req)
	} else {
		h.handleReverseEngineer(rec, req)
	}
	return rec
}

func TestHandleReverseEngineer_JSONCarriesStateAndRuntimeName(t *testing.T) {
	svc := stateRevEng{report: deploy.ReverseEngineerReport{Services: []deploy.ServiceAudit{{
		Service: "core-api",
		Live:    deploy.LiveServiceConfig{State: deploy.LiveStateNotFound, RuntimeName: "acme-api-backend"},
	}}}}
	rec := callRevEng(t, svc, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Services []struct {
			Service string `json:"service"`
			Live    struct {
				Found       bool   `json:"found"`
				State       string `json:"state"`
				RuntimeName string `json:"runtime_name"`
			} `json:"live"`
		} `json:"services"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	l := out.Services[0].Live
	if l.Found || l.State != "not-found" || l.RuntimeName != "acme-api-backend" || out.Services[0].Service != "core-api" {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

func TestHandleReconcileGraph_JSONCarriesReasons(t *testing.T) {
	var res deploy.ReconcileGraphResult
	res.Updated = []string{"api"}
	res.Skip("job-svc", deploy.SkipReason(deploy.LiveStateJobExistsNotRead, "acme-api-job-svc"))
	rec := callRevEng(t, stateRevEng{result: res}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Updated []string          `json:"updated"`
		Skipped []string          `json:"skipped"`
		Reasons map[string]string `json:"reasons"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Updated) != 1 || len(out.Skipped) != 1 || !strings.Contains(out.Reasons["job-svc"], "acme-api-job-svc") {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

// read-error: the handler answers 422 and the actionable gcloud message crosses the wire.
func TestHandleReverseEngineer_ReadErrorIs422WithMessage(t *testing.T) {
	cause := fmt.Errorf("depapp: read live core-api (runtime name acme-api-backend): gcp: describe job %q: %w (ERROR: PERMISSION_DENIED: run.jobs.get)",
		"acme-api-backend", deploy.ErrProviderReadFailed)
	for _, reconcile := range []bool{false, true} {
		rec := callRevEng(t, stateRevEng{err: cause}, reconcile)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("reconcile=%v: want 422, got %d: %s", reconcile, rec.Code, rec.Body.String())
		}
		for _, s := range []string{"core-api", "acme-api-backend", "PERMISSION_DENIED"} {
			if !strings.Contains(rec.Body.String(), s) {
				t.Errorf("reconcile=%v: body must contain %q: %s", reconcile, s, rec.Body.String())
			}
		}
	}
}
