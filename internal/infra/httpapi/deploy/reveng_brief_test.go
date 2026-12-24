package deployhttp

// reveng_brief_test.go — format=brief and the service filter of deploy.reverse-engineer and
// deploy.reconcile-graph (CD-DEPLOY-AUDIT-BRIEF-SHAPE). Full stays the default.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// callRevEngBody posts a custom JSON body to the reverse-engineer or reconcile-graph handler.
func callRevEngBody(t *testing.T, svc stateRevEng, reconcile bool, body string) *httptest.ResponseRecorder {
	t.Helper()
	h := &DeployHandlers{d: DeployDeps{BootWorkspaceID: "BOOT", ReverseEngineer: svc}}
	req := httptest.NewRequest(http.MethodPost, "/tools/deploy.reverse-engineer", strings.NewReader(body))
	rec := httptest.NewRecorder()
	if reconcile {
		h.handleReconcileGraph(rec, req)
	} else {
		h.handleReverseEngineer(rec, req)
	}
	return rec
}

const revEngBase = `"project":"acme-api-dev","region":"us-central1","env":"dev"`

// bigReport has 27 services over the four live states; read services carry two gaps and 40 env keys.
func bigReport() deploy.ReverseEngineerReport {
	r := deploy.ReverseEngineerReport{Env: "dev", Provider: "gcp", Project: "acme-api-dev", Region: "us-central1"}
	states := []deploy.LiveState{deploy.LiveStateRead, deploy.LiveStateRead, deploy.LiveStateJobExistsNotRead, deploy.LiveStateNotFound}
	for i := 0; i < 27; i++ {
		st := states[i%len(states)]
		name := fmt.Sprintf("service-number-%02d", i)
		a := deploy.ServiceAudit{
			Service: name,
			Live:    deploy.LiveServiceConfig{State: st, Found: st == deploy.LiveStateRead, RuntimeName: "acme-api-" + name},
		}
		for k := 0; k < 40; k++ {
			a.ManifestEnvKeys = append(a.ManifestEnvKeys, fmt.Sprintf("ENV_KEY_NUMBER_%02d", k))
			a.Live.EnvKeys = append(a.Live.EnvKeys, fmt.Sprintf("ENV_KEY_NUMBER_%02d", k))
		}
		if st == deploy.LiveStateRead {
			a.Gaps = []string{"env key declarada no manifest e ausente na revisao viva: A", "env key da revisao viva e ausente no manifest: B"}
		} else {
			a.Gaps = []string{"service not found in live cloud run"}
		}
		r.Services = append(r.Services, a)
	}
	return r
}

func TestHandleReverseEngineer_BriefFor27ServicesIsSmall(t *testing.T) {
	svc := stateRevEng{report: bigReport()}
	full := callRevEngBody(t, svc, false, `{`+revEngBase+`}`)
	brief := callRevEngBody(t, svc, false, `{`+revEngBase+`,"format":"brief"}`)
	if full.Code != http.StatusOK || brief.Code != http.StatusOK {
		t.Fatalf("want 200, got full %d, brief %d: %s", full.Code, brief.Code, brief.Body.String())
	}
	if !strings.Contains(full.Body.String(), "manifest_env_keys") {
		t.Fatal("full must stay the default and keep every field")
	}
	var out struct {
		States     map[string]int `json:"states"`
		DriftItems int            `json:"drift_items"`
		Next       string         `json:"next"`
		Services   []struct {
			Service     string `json:"service"`
			State       string `json:"state"`
			RuntimeName string `json:"runtime_name"`
			Gaps        int    `json:"gaps"`
			Reason      string `json:"reason"`
		} `json:"services"`
	}
	if err := json.Unmarshal(brief.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Services) != 27 {
		t.Fatalf("one line per service: got %d", len(out.Services))
	}
	// 27 services over 4 slots: 7+7 read (slots 0 and 1: i%4==0 gives 7, ==1 gives 7), 7 job, 6 not-found.
	if out.States["read"] != 14 || out.States["job-exists-not-read"] != 7 || out.States["not-found"] != 6 {
		t.Fatalf("states = %v", out.States)
	}
	wantDrift := 14*2 + 13*1
	if out.DriftItems != wantDrift {
		t.Fatalf("drift_items = %d, want %d", out.DriftItems, wantDrift)
	}
	for _, s := range out.Services {
		if s.RuntimeName != "acme-api-"+s.Service || s.Gaps == 0 {
			t.Fatalf("line = %+v", s)
		}
		if (s.State == "read") != (s.Reason == "") {
			t.Fatalf("only a service that is not read has a reason: %+v", s)
		}
	}
	if out.Next == "" {
		t.Fatal("the brief must say how to get the detail")
	}
	if strings.Contains(brief.Body.String(), "manifest_env_keys") || strings.Contains(brief.Body.String(), "env_keys") {
		t.Fatal("the brief must not carry the env key lists")
	}
	// Token accounting of the contract: serialized characters divided by 4.
	if tokens := (brief.Body.Len() + 3) / 4; tokens > 1500 {
		t.Fatalf("brief for 27 services is %d tokens, budget 1500", tokens)
	}
	if full.Body.Len() < 5*brief.Body.Len() {
		t.Fatalf("the brief should be far smaller than full: brief %d bytes, full %d", brief.Body.Len(), full.Body.Len())
	}
}

func TestHandleReverseEngineer_ServiceFilterKnownAndUnknown(t *testing.T) {
	svc := stateRevEng{report: bigReport()}

	known := callRevEngBody(t, svc, false, `{`+revEngBase+`,"service":"service-number-03"}`)
	if known.Code != http.StatusOK {
		t.Fatalf("known name: want 200, got %d: %s", known.Code, known.Body.String())
	}
	var one deploy.ReverseEngineerReport
	if err := json.Unmarshal(known.Body.Bytes(), &one); err != nil {
		t.Fatal(err)
	}
	if len(one.Services) != 1 || one.Services[0].Service != "service-number-03" || len(one.Services[0].ManifestEnvKeys) != 40 {
		t.Fatalf("the filter must return the full detail of that one service: %s", known.Body.String())
	}

	unknown := callRevEngBody(t, svc, false, `{`+revEngBase+`,"service":"no-such-service"}`)
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown name: want 404, got %d: %s", unknown.Code, unknown.Body.String())
	}
	if !strings.Contains(unknown.Body.String(), "no-such-service") {
		t.Fatalf("the error must name the service: %s", unknown.Body.String())
	}
}

func TestHandleReverseEngineer_UnknownFormatIs400(t *testing.T) {
	for _, reconcile := range []bool{false, true} {
		rec := callRevEngBody(t, stateRevEng{report: bigReport()}, reconcile, `{`+revEngBase+`,"format":"tiny"}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("reconcile=%v: want 400, got %d: %s", reconcile, rec.Code, rec.Body.String())
		}
	}
}

// The four live states in deploy.reconcile-graph: read is updated, or skipped when no graph entity
// exists; job-exists-not-read and not-found are skipped with a reason; read-error stops the call (422).
func TestHandleReconcileGraph_BriefCoversTheFourLiveStates(t *testing.T) {
	var res deploy.ReconcileGraphResult
	res.Env = "dev"
	res.Updated = []string{"api", "worker"}
	res.Skip("no-entity", deploy.SkipReasonNoGraphEntity)
	res.Skip("job-svc", deploy.SkipReason(deploy.LiveStateJobExistsNotRead, "acme-api-job-svc"))
	res.Skip("gone-svc", deploy.SkipReason(deploy.LiveStateNotFound, "acme-api-gone-svc"))

	rec := callRevEngBody(t, stateRevEng{result: res}, true, `{`+revEngBase+`,"format":"brief"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Env     string   `json:"env"`
		Updated []string `json:"updated"`
		Skipped []struct {
			Service string `json:"service"`
			Reason  string `json:"reason"`
		} `json:"skipped"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Env != "dev" || len(out.Updated) != 2 || len(out.Skipped) != 3 {
		t.Fatalf("body = %s", rec.Body.String())
	}
	want := map[string]string{"no-entity": deploy.SkipReasonNoGraphEntity, "job-svc": "acme-api-job-svc", "gone-svc": "acme-api-gone-svc"}
	for _, s := range out.Skipped {
		if s.Reason == "" || !strings.Contains(s.Reason, want[s.Service]) {
			t.Errorf("skip %q reason = %q, want it to contain %q", s.Service, s.Reason, want[s.Service])
		}
	}
	if strings.Contains(rec.Body.String(), "reasons") {
		t.Fatal("the brief puts each reason beside its service, with no separate map")
	}

	full := callRevEngBody(t, stateRevEng{result: res}, true, `{`+revEngBase+`}`)
	if !strings.Contains(full.Body.String(), `"reasons"`) {
		t.Fatal("full must stay the default and keep the reasons map")
	}

	cause := fmt.Errorf("depapp: read live api (runtime name acme-api-api): %w (ERROR: PERMISSION_DENIED)", deploy.ErrProviderReadFailed)
	errRec := callRevEngBody(t, stateRevEng{err: cause}, true, `{`+revEngBase+`,"format":"brief"}`)
	if errRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("read-error: want 422, got %d: %s", errRec.Code, errRec.Body.String())
	}
}
