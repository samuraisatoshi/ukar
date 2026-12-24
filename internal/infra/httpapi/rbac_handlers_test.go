package httpapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
)

type fakeRbacSvc struct {
	showErr error
	shows   int
}

func (f *fakeRbacSvc) Show() (rbac.PolicyShowResult, error) {
	f.shows++
	return rbac.PolicyShowResult{}, f.showErr
}
func (f *fakeRbacSvc) Audit() (rbac.PolicyAuditResult, error) { return rbac.PolicyAuditResult{}, nil }
func (f *fakeRbacSvc) Validate() (rbac.PolicyValidateResult, error) {
	return rbac.PolicyValidateResult{}, nil
}
func (f *fakeRbacSvc) Update(string, string) (rbac.PolicyUpdateResult, error) {
	return rbac.PolicyUpdateResult{}, nil
}

func rbacMux(d RbacDeps) *http.ServeMux {
	mux := http.NewServeMux()
	NewRbacHandlers(d).Register(mux)
	return mux
}

func postRbac(mux *http.ServeMux, route, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, route, strings.NewReader(body)))
	return rec
}

func TestRbacHandlers_NilSvcServesDisabledOnEveryRoute(t *testing.T) {
	mux := rbacMux(RbacDeps{})
	for _, route := range []string{
		"/tools/rbac.policy-show",
		"/tools/rbac.policy-audit",
		"/tools/rbac.policy-validate",
		"/tools/rbac.policy-update",
	} {
		t.Run(route, func(t *testing.T) {
			rec := postRbac(mux, route, "{}")
			if rec.Code != http.StatusOK {
				t.Fatalf("code = %d, want 200; body=%s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), `"status":"disabled"`) {
				t.Fatalf("body = %s, want the disabled status", rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), "AZURE_TENANT_ID or AZURE_DEVOPS_PAT not configured") {
				t.Fatalf("body = %s, want the documented reason", rec.Body.String())
			}
		})
	}
}

func TestRbacHandlers_ConfiguredSvcIsCalled(t *testing.T) {
	svc := &fakeRbacSvc{}
	rec := postRbac(rbacMux(RbacDeps{Svc: svc}), "/tools/rbac.policy-show", "{}")
	if rec.Code != http.StatusOK || svc.shows != 1 {
		t.Fatalf("code=%d shows=%d, want 200 and one Show call", rec.Code, svc.shows)
	}
	if strings.Contains(rec.Body.String(), "disabled") {
		t.Fatalf("configured service answered disabled: %s", rec.Body.String())
	}
}

func TestRbacHandlers_ServiceErrorIsMaskedAs500(t *testing.T) {
	svc := &fakeRbacSvc{showErr: errors.New("pat=hunter2 rejected")}
	rec := postRbac(rbacMux(RbacDeps{Svc: svc}), "/tools/rbac.policy-show", "{}")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("code = %d, want 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "hunter2") {
		t.Fatalf("service error detail leaked: %s", rec.Body.String())
	}
}
