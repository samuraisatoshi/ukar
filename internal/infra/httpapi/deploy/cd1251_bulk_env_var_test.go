package deployhttp

// cd1251_bulk_env_var_test.go — deploy.manifest-add-env-var accepts a bulk
// env_vars array (atomic add), while the single env_var form stays
// retrocompatible. The batch is rejected as a whole on empty/duplicate keys or
// a missing EP-117 governance registro; no partial mutation occurs.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// recordingManifestSvc records the add calls it receives. The embedded nil
// interface satisfies DeployManifestSvc; only the overridden methods are called.
type recordingManifestSvc struct {
	DeployManifestSvc
	bulkCalls   int
	gotBulk     []deploy.EnvVar
	singleCalls int
}

func (r *recordingManifestSvc) AddEnvVars(_ context.Context, _ string, _ deploy.Env, evs []deploy.EnvVar) (deploy.Manifest, error) {
	r.bulkCalls++
	r.gotBulk = evs
	return deploy.Manifest{Service: "svc"}, nil
}

func (r *recordingManifestSvc) AddEnvVar(_ context.Context, _ string, _ deploy.Env, _ deploy.EnvVar) (deploy.Manifest, error) {
	r.singleCalls++
	return deploy.Manifest{Service: "svc"}, nil
}

type stubChecker struct{ has bool }

func (s stubChecker) HasEntry(context.Context, string, string) (bool, error) { return s.has, nil }

func postAddEnvVar(t *testing.T, rec *recordingManifestSvc, checker IaCConfigChecker, body string) *httptest.ResponseRecorder {
	t.Helper()
	h := &DeployHandlers{d: DeployDeps{Manifest: rec, IaCConfig: checker}}
	req := httptest.NewRequest(http.MethodPost, "/tools/deploy.manifest-add-env-var", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.handleManifestAddEnvVar(w, req)
	return w
}

func TestAddEnvVar_BulkHappy(t *testing.T) {
	rec := &recordingManifestSvc{}
	w := postAddEnvVar(t, rec, stubChecker{has: true},
		`{"service":"svc","env":"qa","env_vars":[{"key":"A","value":"1"},{"key":"B","value":"2","secret":true}]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	if rec.bulkCalls != 1 {
		t.Fatalf("AddEnvVars must be called once, got %d", rec.bulkCalls)
	}
	if len(rec.gotBulk) != 2 || rec.gotBulk[0].Key != "A" || rec.gotBulk[1].Key != "B" || !rec.gotBulk[1].Secret {
		t.Fatalf("batch not forwarded intact: %+v", rec.gotBulk)
	}
}

func TestAddEnvVar_BulkDryRunDoesNotMutate(t *testing.T) {
	rec := &recordingManifestSvc{}
	w := postAddEnvVar(t, rec, stubChecker{has: true},
		`{"service":"svc","env":"qa","dry_run":true,"env_vars":[{"key":"A"},{"key":"B"}]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", w.Code)
	}
	if rec.bulkCalls != 0 {
		t.Fatalf("dry_run must not persist, AddEnvVars called %d times", rec.bulkCalls)
	}
}

func TestAddEnvVar_BulkEmptyKeyRejected(t *testing.T) {
	rec := &recordingManifestSvc{}
	w := postAddEnvVar(t, rec, stubChecker{has: true},
		`{"service":"svc","env":"qa","env_vars":[{"key":"A"},{"key":""}]}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("empty key must 400, got %d", w.Code)
	}
	if rec.bulkCalls != 0 {
		t.Fatalf("no mutation on invalid batch, got %d", rec.bulkCalls)
	}
}

func TestAddEnvVar_BulkDuplicateRejected(t *testing.T) {
	rec := &recordingManifestSvc{}
	w := postAddEnvVar(t, rec, stubChecker{has: true},
		`{"service":"svc","env":"qa","env_vars":[{"key":"A"},{"key":"A"}]}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("duplicate key must 400, got %d", w.Code)
	}
	if rec.bulkCalls != 0 {
		t.Fatalf("no mutation on duplicate batch, got %d", rec.bulkCalls)
	}
}

func TestAddEnvVar_BulkGateBlocks(t *testing.T) {
	rec := &recordingManifestSvc{}
	w := postAddEnvVar(t, rec, stubChecker{has: false},
		`{"service":"svc","env":"qa","env_vars":[{"key":"A"}]}`)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("ungoverned key must 422, got %d", w.Code)
	}
	if rec.bulkCalls != 0 {
		t.Fatalf("no mutation when gate blocks, got %d", rec.bulkCalls)
	}
}

func TestAddEnvVar_SingleRetrocompat(t *testing.T) {
	rec := &recordingManifestSvc{}
	w := postAddEnvVar(t, rec, stubChecker{has: true},
		`{"service":"svc","env":"qa","env_var":{"key":"A","value":"1"}}`)
	if w.Code != http.StatusOK {
		t.Fatalf("single form must 200, got %d: %s", w.Code, w.Body.String())
	}
	if rec.singleCalls != 1 || rec.bulkCalls != 0 {
		t.Fatalf("single path must use AddEnvVar (single=%d bulk=%d)", rec.singleCalls, rec.bulkCalls)
	}
}
