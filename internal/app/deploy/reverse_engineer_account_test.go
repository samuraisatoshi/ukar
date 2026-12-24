package depapp_test

import (
	"context"
	"strings"
	"testing"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// CD-DEPLOY-SA-DRIFT-GATE, task T03: the audit gets the declared accounts of each manifest.

const (
	declaredSA  = "api-sa@acme-api-qa.iam.gserviceaccount.com"
	liveOtherSA = "web-sa@acme-api-qa.iam.gserviceaccount.com"
)

// healthyLive has no other gap, so the account is the only thing that can change the report.
func healthyLive(account string) deploy.LiveServiceConfig {
	return deploy.LiveServiceConfig{Found: true, State: deploy.LiveStateRead, VPCConnector: "c", VPCEgress: "e", ServiceAccount: account}
}

func auditWith(t *testing.T, manifests []deploy.Manifest, live map[string]deploy.LiveServiceConfig) deploy.ReverseEngineerReport {
	t.Helper()
	svc := depapp.NewReverseEngineerService(&reFakeManifestRepo{list: manifests}, &reFakeReader{byService: live})
	report, err := svc.Audit(context.Background(), "acme-api-qa", "southamerica-east1", "qa")
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	return report
}

func serviceOf(t *testing.T, r deploy.ReverseEngineerReport, name string) deploy.ServiceAudit {
	t.Helper()
	for _, s := range r.Services {
		if s.Service == name {
			return s
		}
	}
	t.Fatalf("service %s is not in the report", name)
	return deploy.ServiceAudit{}
}

func TestAudit_AMatchingAccountLeavesTheReportOk(t *testing.T) {
	r := auditWith(t,
		[]deploy.Manifest{{Service: "api", Env: "qa", ServiceAccounts: []string{declaredSA}}},
		map[string]deploy.LiveServiceConfig{"api": healthyLive(declaredSA)})
	s := serviceOf(t, r, "api")
	if !r.Ok || len(s.Gaps) != 0 || len(s.Notes) != 0 {
		t.Errorf("ok=%v gaps=%v notes=%v, want a clean report", r.Ok, s.Gaps, s.Notes)
	}
}

func TestAudit_ADifferentAccountIsAGapAndFailsTheReport(t *testing.T) {
	r := auditWith(t,
		[]deploy.Manifest{{Service: "api", Env: "qa", ServiceAccounts: []string{declaredSA}}},
		map[string]deploy.LiveServiceConfig{"api": healthyLive(liveOtherSA)})
	s := serviceOf(t, r, "api")
	if r.Ok {
		t.Error("the report must not be ok when the accounts differ")
	}
	if len(s.Gaps) != 1 || !strings.Contains(s.Gaps[0], declaredSA) || !strings.Contains(s.Gaps[0], liveOtherSA) {
		t.Errorf("gaps = %v, want one gap that names both accounts", s.Gaps)
	}
}

// The acme-api case: a dedicated account is declared and the live revision names none.
func TestAudit_ADedicatedAccountAgainstTheDefaultAccountFailsTheReport(t *testing.T) {
	r := auditWith(t,
		[]deploy.Manifest{{Service: "api", Env: "qa", ServiceAccounts: []string{declaredSA}}},
		map[string]deploy.LiveServiceConfig{"api": healthyLive("")})
	if r.Ok || len(serviceOf(t, r, "api").Gaps) != 1 {
		t.Errorf("ok=%v gaps=%v, want a failed report with one gap", r.Ok, serviceOf(t, r, "api").Gaps)
	}
}

func TestAudit_NoDeclaredAccountGivesANoteAndKeepsTheReportOk(t *testing.T) {
	r := auditWith(t,
		[]deploy.Manifest{{Service: "api", Env: "qa"}},
		map[string]deploy.LiveServiceConfig{"api": healthyLive(liveOtherSA)})
	s := serviceOf(t, r, "api")
	if !r.Ok || len(s.Gaps) != 0 || len(s.Notes) != 1 || !strings.Contains(s.Notes[0], liveOtherSA) {
		t.Errorf("ok=%v gaps=%v notes=%v, want ok, no gap and one note", r.Ok, s.Gaps, s.Notes)
	}
}

// A service that is not found keeps its own gap and gets no account text.
func TestAudit_AServiceNotFoundGetsNoAccountFinding(t *testing.T) {
	r := auditWith(t,
		[]deploy.Manifest{{Service: "ghost", Env: "qa", ServiceAccounts: []string{declaredSA}}},
		map[string]deploy.LiveServiceConfig{"ghost": {Found: false, State: deploy.LiveStateNotFound}})
	s := serviceOf(t, r, "ghost")
	if len(s.Gaps) != 1 || strings.Contains(s.Gaps[0], "account") || len(s.Notes) != 0 {
		t.Errorf("gaps=%v notes=%v, want only the not-found gap", s.Gaps, s.Notes)
	}
}

// Each service uses its own declared accounts.
func TestAudit_EachServiceUsesItsOwnAccounts(t *testing.T) {
	r := auditWith(t,
		[]deploy.Manifest{
			{Service: "api", Env: "qa", ServiceAccounts: []string{declaredSA}},
			{Service: "web", Env: "qa", ServiceAccounts: []string{liveOtherSA}},
		},
		map[string]deploy.LiveServiceConfig{"api": healthyLive(declaredSA), "web": healthyLive(declaredSA)})
	if len(serviceOf(t, r, "api").Gaps) != 0 {
		t.Errorf("api must be clean: %v", serviceOf(t, r, "api").Gaps)
	}
	if len(serviceOf(t, r, "web").Gaps) != 1 || r.Ok {
		t.Errorf("web must have one gap and the report must fail: ok=%v gaps=%v", r.Ok, serviceOf(t, r, "web").Gaps)
	}
}

func TestAuditOne_UsesTheAccountsOfTheNamedService(t *testing.T) {
	svc := depapp.NewReverseEngineerService(
		&reFakeManifestRepo{list: []deploy.Manifest{
			{Service: "api", Env: "qa", ServiceAccounts: []string{declaredSA}},
			{Service: "web", Env: "qa", ServiceAccounts: []string{liveOtherSA}},
		}},
		&reFakeReader{byService: map[string]deploy.LiveServiceConfig{"api": healthyLive(liveOtherSA), "web": healthyLive(liveOtherSA)}})
	r, err := svc.AuditOne(context.Background(), "acme-api-qa", "southamerica-east1", "qa", "api")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Services) != 1 || len(r.Services[0].Gaps) != 1 || r.Ok {
		t.Errorf("want one service with one gap and a failed report: %+v", r)
	}
}
