package deployhttp

// CD-DEPLOY-MANIFEST-SET-SA: the ops set-sa and remove-sa of deploy.manifest-patch.
// The handler runs over the real ManifestService and an in-memory repo, so every
// test reads the manifest back from the repo. The answer of the tool is masked,
// and it would hide a real loss of a secret reference.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

type saClock struct{}

func (saClock) Now() time.Time { return time.Unix(1700000000, 0).UTC() }

type saRepo struct {
	data  map[string]deploy.Manifest
	saves int
}

func saKey(service string, env deploy.Env) string { return service + "|" + string(env) }

func (r *saRepo) GetManifest(_ context.Context, service string, env deploy.Env) (deploy.Manifest, error) {
	m, ok := r.data[saKey(service, env)]
	if !ok {
		return deploy.Manifest{}, deploy.ErrNotFound
	}
	return m, nil
}

func (r *saRepo) SaveManifest(_ context.Context, m deploy.Manifest) error {
	r.saves++
	r.data[saKey(m.Service, m.Env)] = m
	return nil
}

func (r *saRepo) DeleteManifest(_ context.Context, service string, env deploy.Env) error {
	delete(r.data, saKey(service, env))
	return nil
}

func (r *saRepo) ListManifests(context.Context, deploy.Env) ([]deploy.Manifest, error) {
	return nil, nil
}

// saLog is the audit trail: it keeps each entry, and it can fail.
type saLog struct {
	got []depapp.ManifestChange
	err error
}

func (l *saLog) RecordManifestChange(_ context.Context, c depapp.ManifestChange) error {
	l.got = append(l.got, c)
	return l.err
}

// saScoper maps every workspace to one governance scope.
type saScoper struct{ scope string }

func (s saScoper) GovernanceScope(context.Context, string) string { return s.scope }

// saManifest sets every field that a manifest can hold.
func saManifest(t *testing.T, accounts ...string) deploy.Manifest {
	t.Helper()
	m, err := deploy.NewManifest("core-api", deploy.EnvDev, "gcr.io/p/core:v9",
		[]deploy.ServiceSpec{{Name: "redis", Version: "7"}},
		[]deploy.EnvVar{
			{Key: "DB_PASS", Value: "db-pass:3", Secret: true},
			{Key: "API_KEY", Value: "", Secret: true},
			{Key: "ROUTING_KEY", Value: "oidc", PlaintextOK: true},
			{Key: "LOG_LEVEL", Value: "debug"},
		},
		[]deploy.Flag{{Name: "beta", Enabled: true}},
		[]deploy.IAMBinding{{Member: "user:a@x.com", Role: "roles/viewer"}},
		accounts,
		[]string{"sub-1"},
		deploy.NetworkSpec{VPC: "vpc-1", Subnet: "sn-1", IngressInternal: true},
		deploy.WorkloadSpec{CPU: "1", Memory: "512Mi", MinInstances: 1, MaxInstances: 4},
		true)
	if err != nil {
		t.Fatalf("NewManifest: %v", err)
	}
	m.RuntimeName = "acme-api-backend"
	m.WorkloadType = deploy.WorkloadCloudRun
	m.Params = []deploy.ParamRef{{Key: "MODEL", Reference: "projects/p/parameters/model"}}
	m.Ownership = shared.Ownership{OwnerWorkspaceID: "WS-OWNER", Consumers: []string{"WS-C"}}
	return m
}

func saHandler(t *testing.T, m deploy.Manifest, log depapp.ManifestChangeLog) (*DeployHandlers, *saRepo) {
	t.Helper()
	repo := &saRepo{data: map[string]deploy.Manifest{saKey(m.Service, m.Env): m}}
	svc := depapp.NewManifestService(depapp.ManifestPorts{Manifests: repo}, saClock{})
	return NewDeployHandlers(DeployDeps{Manifest: svc, ManifestChanges: log, BootWorkspaceID: "WS-BOOT"}), repo
}

func saBody(service, op, account string, dryRun bool) string {
	return fmt.Sprintf(`{"service":%q,"env":"dev","op":%q,"value":{"service_account":%q},"dry_run":%v}`, service, op, account, dryRun)
}

func patchSA(h *DeployHandlers, body string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/tools/deploy.manifest-patch", strings.NewReader(body))
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.handleManifestPatch(w, r)
	return w
}

type saAnswer struct {
	ServiceAccounts []string             `json:"service_accounts"`
	EnvVars         []envVarDTO          `json:"env_vars"`
	Change          deploy.AccountChange `json:"change"`
	AuditRecorded   bool                 `json:"audit_recorded"`
	DryRun          bool                 `json:"dry_run"`
	OK              bool                 `json:"ok"`
}

func decodeSA(t *testing.T, w *httptest.ResponseRecorder) saAnswer {
	t.Helper()
	var a saAnswer
	if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil {
		t.Fatalf("decode %q: %v", w.Body.String(), err)
	}
	return a
}

func storedSA(t *testing.T, repo *saRepo, m deploy.Manifest) deploy.Manifest {
	t.Helper()
	got, err := repo.GetManifest(context.Background(), m.Service, m.Env)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestPatchSA_SetReplacesTheAccountsAndWritesOneAuditEntry(t *testing.T) {
	orig := saManifest(t, "old1@p.iam", "old2@p.iam")
	log := &saLog{}
	h, repo := saHandler(t, orig, log)
	w := patchSA(h, saBody("core-api", "set-sa", "new@p.iam", false), map[string]string{"X-Ukar-Session-ID": "sess-9"})
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", w.Code, w.Body.String())
	}
	ans := decodeSA(t, w)
	if !reflect.DeepEqual(ans.ServiceAccounts, []string{"new@p.iam"}) {
		t.Errorf("answer accounts = %v", ans.ServiceAccounts)
	}
	if !reflect.DeepEqual(ans.Change.Before, []string{"old1@p.iam", "old2@p.iam"}) || !reflect.DeepEqual(ans.Change.After, []string{"new@p.iam"}) {
		t.Errorf("answer change = %+v", ans.Change)
	}
	if !ans.AuditRecorded {
		t.Error("audit_recorded must be true")
	}
	want := orig
	want.ServiceAccounts = []string{"new@p.iam"}
	if got := storedSA(t, repo, orig); !reflect.DeepEqual(got, want) {
		t.Fatalf("the stored manifest changed beyond the account list:\n got  %+v\n want %+v", got, want)
	}
	if len(log.got) != 1 {
		t.Fatalf("audit entries = %d, want 1", len(log.got))
	}
	e := log.got[0]
	if e.WorkspaceID != "WS-BOOT" || e.Service != "core-api" || e.Env != "dev" || e.Op != "set-sa" || e.Actor != "sess-9" {
		t.Errorf("entry = %+v", e)
	}
	if string(e.Before) != `{"service_accounts":["old1@p.iam","old2@p.iam"]}` || string(e.After) != `{"service_accounts":["new@p.iam"]}` {
		t.Errorf("entry before/after = %s / %s", e.Before, e.After)
	}
}

// The answer is masked; the store is not. This is the proof of the criterion.
func TestPatchSA_TheAnswerIsMaskedAndTheStoredReferencesAreNot(t *testing.T) {
	orig := saManifest(t, "old@p.iam")
	for _, op := range []string{"set-sa", "remove-sa"} {
		h, repo := saHandler(t, orig, &saLog{})
		sa := "old@p.iam"
		if op == "set-sa" {
			sa = "new@p.iam"
		}
		w := patchSA(h, saBody("core-api", op, sa, false), nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: want 200, got %d (%s)", op, w.Code, w.Body.String())
		}
		for _, ev := range decodeSA(t, w).EnvVars {
			if ev.Secret && ev.Value != shared.MaskedValue && ev.Value != "" {
				t.Errorf("%s: the answer leaks the secret %q", op, ev.Key)
			}
		}
		if strings.Contains(w.Body.String(), "db-pass:3") {
			t.Errorf("%s: the answer holds a secret reference", op)
		}
		got := storedSA(t, repo, orig).EnvVars
		if !reflect.DeepEqual(got, orig.EnvVars) {
			t.Errorf("%s: the stored env vars changed:\n got  %+v\n want %+v", op, got, orig.EnvVars)
		}
	}
}

func TestPatchSA_RemoveDropsOneAccountAndTheLastLeavesAnEmptyList(t *testing.T) {
	orig := saManifest(t, "a@p.iam", "b@p.iam")
	h, repo := saHandler(t, orig, &saLog{})
	if w := patchSA(h, saBody("core-api", "remove-sa", "a@p.iam", false), nil); w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", w.Code, w.Body.String())
	}
	if got := storedSA(t, repo, orig).ServiceAccounts; !reflect.DeepEqual(got, []string{"b@p.iam"}) {
		t.Fatalf("accounts = %v", got)
	}
	w := patchSA(h, saBody("core-api", "remove-sa", "b@p.iam", false), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"after":[]`) {
		t.Errorf("the new list of the last removal must be [] in the answer: %s", w.Body.String())
	}
}

func TestPatchSA_DryRunShowsTheTwoListsAndWritesNothing(t *testing.T) {
	orig := saManifest(t, "old1@p.iam", "old2@p.iam")
	for _, op := range []string{"set-sa", "remove-sa"} {
		log := &saLog{}
		h, repo := saHandler(t, orig, log)
		w := patchSA(h, saBody("core-api", op, "old1@p.iam", true), nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: want 200, got %d (%s)", op, w.Code, w.Body.String())
		}
		ans := decodeSA(t, w)
		if !ans.DryRun || !ans.OK {
			t.Errorf("%s: want dry_run and ok true: %s", op, w.Body.String())
		}
		if !reflect.DeepEqual(ans.Change.Before, []string{"old1@p.iam", "old2@p.iam"}) || !ans.Change.Changed() {
			t.Errorf("%s: change = %+v", op, ans.Change)
		}
		if repo.saves != 0 || len(log.got) != 0 {
			t.Errorf("%s: a dry run wrote: saves=%d audit=%d", op, repo.saves, len(log.got))
		}
		if got := storedSA(t, repo, orig); !reflect.DeepEqual(got, orig) {
			t.Errorf("%s: a dry run changed the stored manifest", op)
		}
	}
}

// A dry run writes nothing, so it needs no audit trail.
func TestPatchSA_DryRunWorksWithoutAnAuditTrail(t *testing.T) {
	h, _ := saHandler(t, saManifest(t, "a@p.iam"), nil)
	if w := patchSA(h, saBody("core-api", "set-sa", "b@p.iam", true), nil); w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", w.Code, w.Body.String())
	}
}

func TestPatchSA_NoAuditTrailMeansNoChange(t *testing.T) {
	orig := saManifest(t, "a@p.iam")
	h, repo := saHandler(t, orig, nil)
	w := patchSA(h, saBody("core-api", "set-sa", "b@p.iam", false), nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("want 503, got %d (%s)", w.Code, w.Body.String())
	}
	if repo.saves != 0 || !reflect.DeepEqual(storedSA(t, repo, orig), orig) {
		t.Error("the tool must change no manifest when the audit trail is not wired")
	}
}

func TestPatchSA_AFailedAuditWriteKeepsTheChangeAndSaysSo(t *testing.T) {
	orig := saManifest(t, "a@p.iam")
	log := &saLog{err: errors.New("db down")}
	h, repo := saHandler(t, orig, log)
	w := patchSA(h, saBody("core-api", "set-sa", "b@p.iam", false), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", w.Code, w.Body.String())
	}
	if decodeSA(t, w).AuditRecorded {
		t.Error("audit_recorded must be false when the write failed")
	}
	if got := storedSA(t, repo, orig).ServiceAccounts; !reflect.DeepEqual(got, []string{"b@p.iam"}) {
		t.Errorf("the change must stay: %v", got)
	}
}

func TestPatchSA_ACallThatChangesNothingWritesNoAuditEntry(t *testing.T) {
	orig := saManifest(t, "a@p.iam")
	log := &saLog{}
	h, repo := saHandler(t, orig, log)
	w := patchSA(h, saBody("core-api", "set-sa", "a@p.iam", false), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", w.Code, w.Body.String())
	}
	ans := decodeSA(t, w)
	if ans.Change.Changed() || ans.AuditRecorded {
		t.Errorf("want an unchanged list and no audit flag: %+v", ans)
	}
	if len(log.got) != 0 || repo.saves != 0 {
		t.Errorf("nothing changed, yet audit=%d saves=%d", len(log.got), repo.saves)
	}
}

func TestPatchSA_Refusals(t *testing.T) {
	orig := saManifest(t, "a@p.iam")
	tests := []struct {
		name string
		body string
		want int
	}{
		{"empty account on set", saBody("core-api", "set-sa", "  ", false), http.StatusBadRequest},
		{"empty account on remove", saBody("core-api", "remove-sa", "", false), http.StatusBadRequest},
		{"account not in the list", saBody("core-api", "remove-sa", "zzz@p.iam", false), http.StatusUnprocessableEntity},
		{"manifest does not exist", saBody("nope", "set-sa", "b@p.iam", false), http.StatusNotFound},
		{"no value", `{"service":"core-api","env":"dev","op":"set-sa"}`, http.StatusBadRequest},
		{"value is not an object", `{"service":"core-api","env":"dev","op":"set-sa","value":42}`, http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := &saLog{}
			h, repo := saHandler(t, orig, log)
			w := patchSA(h, tt.body, nil)
			if w.Code != tt.want {
				t.Fatalf("want %d, got %d (%s)", tt.want, w.Code, w.Body.String())
			}
			if repo.saves != 0 || len(log.got) != 0 {
				t.Errorf("a refused call wrote: saves=%d audit=%d", repo.saves, len(log.got))
			}
		})
	}
}

func TestPatchSA_TheUnknownOpAnswerListsTheNewOps(t *testing.T) {
	h, _ := saHandler(t, saManifest(t, "a@p.iam"), &saLog{})
	w := patchSA(h, saBody("core-api", "replace-sa", "b@p.iam", false), nil)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "set-sa") || !strings.Contains(w.Body.String(), "remove-sa") {
		t.Fatalf("want 400 that lists set-sa and remove-sa, got %d (%s)", w.Code, w.Body.String())
	}
}

// The audit entry belongs to the governance scope that stores the manifest.
func TestPatchSA_TheAuditEntryCarriesTheGovernanceScope(t *testing.T) {
	orig := saManifest(t, "a@p.iam")
	log := &saLog{}
	repo := &saRepo{data: map[string]deploy.Manifest{saKey(orig.Service, orig.Env): orig}}
	svc := depapp.NewManifestService(depapp.ManifestPorts{Manifests: repo}, saClock{})
	h := NewDeployHandlers(DeployDeps{Manifest: svc, ManifestChanges: log, BootWorkspaceID: "WS-BOOT", Workspaces: saScoper{scope: "ORCH"}})
	w := patchSA(h, saBody("core-api", "set-sa", "b@p.iam", false), map[string]string{"X-Ukar-Workspace": "WS-OWNER"})
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", w.Code, w.Body.String())
	}
	if len(log.got) != 1 || log.got[0].WorkspaceID != "ORCH" {
		t.Fatalf("entry = %+v, want the scope ORCH", log.got)
	}
}

// The ops go through the same ownership check as add-sa: a workspace that is not
// the owner is refused, for a real call and for a dry run.
func TestPatchSA_ANonOwnerIsRefusedAndTheOwnerIsNot(t *testing.T) {
	orig := saManifest(t, "a@p.iam")
	build := func() (*DeployHandlers, *saRepo, *saLog) {
		repo := &saRepo{data: map[string]deploy.Manifest{saKey(orig.Service, orig.Env): orig}}
		svc := depapp.NewManifestService(depapp.ManifestPorts{Manifests: repo}, saClock{})
		log := &saLog{}
		return NewDeployHandlers(DeployDeps{
			ManifestFactory: func(string) DeployManifestSvc { return svc },
			ManifestChanges: log, BootWorkspaceID: "WS-BOOT",
		}), repo, log
	}
	for _, dry := range []bool{false, true} {
		h, repo, log := build()
		w := patchSA(h, saBody("core-api", "set-sa", "b@p.iam", dry), map[string]string{"X-Ukar-Workspace": "WS-OTHER"})
		if w.Code != http.StatusForbidden {
			t.Fatalf("dry=%v: a non-owner wants 403, got %d (%s)", dry, w.Code, w.Body.String())
		}
		if repo.saves != 0 || len(log.got) != 0 {
			t.Errorf("dry=%v: a refused call wrote: saves=%d audit=%d", dry, repo.saves, len(log.got))
		}
	}
	h, repo, _ := build()
	if w := patchSA(h, saBody("core-api", "set-sa", "b@p.iam", false), map[string]string{"X-Ukar-Workspace": "WS-OWNER"}); w.Code != http.StatusOK {
		t.Fatalf("the owner wants 200, got %d (%s)", w.Code, w.Body.String())
	}
	if got := storedSA(t, repo, orig).ServiceAccounts; !reflect.DeepEqual(got, []string{"b@p.iam"}) {
		t.Errorf("accounts = %v", got)
	}
}

// The status of each error of the account ops.
func TestAccountChangeStatus(t *testing.T) {
	tests := []struct {
		err  error
		want int
	}{
		{fmt.Errorf("x: %w", deploy.ErrEmptyServiceAccount), http.StatusBadRequest},
		{fmt.Errorf("x: %w", depapp.ErrUnknownAccountOp), http.StatusBadRequest},
		{fmt.Errorf("x: %w", deploy.ErrServiceAccountNotInManifest), http.StatusUnprocessableEntity},
		{fmt.Errorf("x: %w", deploy.ErrNotFound), http.StatusNotFound},
		{fmt.Errorf("x: %w", deploy.ErrManifestInvalid), http.StatusUnprocessableEntity},
		{fmt.Errorf("x: %w", errForbidden), http.StatusForbidden},
		{errors.New("disk full"), http.StatusInternalServerError},
	}
	for _, tt := range tests {
		if got := accountChangeStatus(tt.err); got != tt.want {
			t.Errorf("%v: status %d, want %d", tt.err, got, tt.want)
		}
	}
}
