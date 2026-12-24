package depapp

// CD-DEPLOY-MANIFEST-SET-SA: the use case behind the ops set-sa and remove-sa of the
// patch tool. The tests read the manifest back from the repo, not from the answer:
// the answer of the tool is masked, so it would hide a real loss.

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

// accountCountingRepo counts the saves and can fail them.
type accountCountingRepo struct {
	*fakeManifestRepo
	saves   int
	saveErr error
}

func (r *accountCountingRepo) SaveManifest(ctx context.Context, m deploy.Manifest) error {
	r.saves++
	if r.saveErr != nil {
		return r.saveErr
	}
	return r.fakeManifestRepo.SaveManifest(ctx, m)
}

// everyFieldManifest sets every field that a manifest can hold, so a test sees any field
// that a change drops or rewrites.
func everyFieldManifest(t *testing.T, accounts ...string) deploy.Manifest {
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
	m.Ownership = shared.Ownership{OwnerWorkspaceID: "WS-OWNER", Consumers: []string{"WS-C"}, DelegatedWriters: []string{"WS-D"}}
	return m
}

func newAccountSvc(t *testing.T, m deploy.Manifest) (*ManifestService, *accountCountingRepo) {
	t.Helper()
	repo := &accountCountingRepo{fakeManifestRepo: newFakeManifestRepo()}
	if err := repo.fakeManifestRepo.SaveManifest(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	return NewManifestService(ManifestPorts{Manifests: repo}, fixedClock{}), repo
}

func storedManifest(t *testing.T, repo *accountCountingRepo, m deploy.Manifest) deploy.Manifest {
	t.Helper()
	got, err := repo.GetManifest(context.Background(), m.Service, m.Env)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	return got
}

func TestChangeServiceAccount_SetLeavesOneAccountAndChangesNothingElse(t *testing.T) {
	orig := everyFieldManifest(t, "old1@p.iam", "old2@p.iam")
	svc, repo := newAccountSvc(t, orig)
	res, err := svc.ChangeServiceAccount(context.Background(), orig.Service, orig.Env, OpSetServiceAccount, " new@p.iam ", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := orig
	want.ServiceAccounts = []string{"new@p.iam"}
	got := storedManifest(t, repo, orig)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stored manifest differs beyond the account list:\n got  %+v\n want %+v", got, want)
	}
	if !reflect.DeepEqual(res.Manifest, want) {
		t.Errorf("the answer must be the stored manifest: %+v", res.Manifest)
	}
	if !reflect.DeepEqual(res.Change.Before, []string{"old1@p.iam", "old2@p.iam"}) || !reflect.DeepEqual(res.Change.After, []string{"new@p.iam"}) {
		t.Errorf("change = %+v", res.Change)
	}
	if repo.saves != 1 {
		t.Errorf("saves = %d, want 1", repo.saves)
	}
}

// Criterion: every secret reference stays byte for byte.
func TestChangeServiceAccount_SecretReferencesStayByteForByte(t *testing.T) {
	orig := everyFieldManifest(t, "old@p.iam")
	for _, op := range []AccountOp{OpSetServiceAccount, OpRemoveServiceAccount} {
		svc, repo := newAccountSvc(t, orig)
		sa := "old@p.iam"
		if op == OpSetServiceAccount {
			sa = "new@p.iam"
		}
		if _, err := svc.ChangeServiceAccount(context.Background(), orig.Service, orig.Env, op, sa, false); err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		got := storedManifest(t, repo, orig).EnvVars
		if len(got) != len(orig.EnvVars) {
			t.Fatalf("%s: %d env vars stored, want %d", op, len(got), len(orig.EnvVars))
		}
		for i, ev := range orig.EnvVars {
			if got[i] != ev {
				t.Errorf("%s: env var %d changed: got %+v, want %+v", op, i, got[i], ev)
			}
			if got[i].Secret && got[i].Value == shared.MaskedValue {
				t.Errorf("%s: env var %q holds the mask", op, got[i].Key)
			}
		}
	}
}

func TestChangeServiceAccount_RemoveKeepsTheOthers(t *testing.T) {
	orig := everyFieldManifest(t, "old1@p.iam", "old2@p.iam")
	svc, repo := newAccountSvc(t, orig)
	if _, err := svc.ChangeServiceAccount(context.Background(), orig.Service, orig.Env, OpRemoveServiceAccount, "old1@p.iam", false); err != nil {
		t.Fatal(err)
	}
	want := orig
	want.ServiceAccounts = []string{"old2@p.iam"}
	if got := storedManifest(t, repo, orig); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestChangeServiceAccount_RemoveTheLastAccountLeavesAnEmptyList(t *testing.T) {
	orig := everyFieldManifest(t, "only@p.iam")
	svc, repo := newAccountSvc(t, orig)
	res, err := svc.ChangeServiceAccount(context.Background(), orig.Service, orig.Env, OpRemoveServiceAccount, "only@p.iam", false)
	if err != nil {
		t.Fatal(err)
	}
	if got := storedManifest(t, repo, orig).ServiceAccounts; len(got) != 0 {
		t.Errorf("accounts = %v, want none", got)
	}
	if res.Change.After == nil {
		t.Error("the new list must be an empty list, not nil")
	}
}

func TestChangeServiceAccount_DryRunWritesNothing(t *testing.T) {
	orig := everyFieldManifest(t, "old1@p.iam", "old2@p.iam")
	for _, op := range []AccountOp{OpSetServiceAccount, OpRemoveServiceAccount} {
		svc, repo := newAccountSvc(t, orig)
		res, err := svc.ChangeServiceAccount(context.Background(), orig.Service, orig.Env, op, "old1@p.iam", true)
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		if repo.saves != 0 {
			t.Errorf("%s: a dry run saved %d times", op, repo.saves)
		}
		if got := storedManifest(t, repo, orig); !reflect.DeepEqual(got, orig) {
			t.Errorf("%s: a dry run changed the stored manifest", op)
		}
		if !reflect.DeepEqual(res.Change.Before, []string{"old1@p.iam", "old2@p.iam"}) {
			t.Errorf("%s: the dry run must show the old list: %v", op, res.Change.Before)
		}
		if !res.Change.Changed() {
			t.Errorf("%s: the dry run must show the new list that a real call gives", op)
		}
	}
}

func TestChangeServiceAccount_AChangeThatChangesNothingWritesNothing(t *testing.T) {
	orig := everyFieldManifest(t, "a@p.iam")
	svc, repo := newAccountSvc(t, orig)
	res, err := svc.ChangeServiceAccount(context.Background(), orig.Service, orig.Env, OpSetServiceAccount, "a@p.iam", false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Change.Changed() || repo.saves != 0 {
		t.Errorf("changed=%v saves=%d, want an unchanged list and no save", res.Change.Changed(), repo.saves)
	}
}

func TestChangeServiceAccount_Refusals(t *testing.T) {
	orig := everyFieldManifest(t, "a@p.iam")
	bad := everyFieldManifest(t, "a@p.iam")
	bad.EnvVars = append(bad.EnvVars, deploy.EnvVar{Key: "EMPTY", Value: ""}) // invalid: a plain env var needs a value
	tests := []struct {
		name    string
		storedM deploy.Manifest
		service string
		op      AccountOp
		sa      string
		want    error
	}{
		{"no such manifest", orig, "other", OpSetServiceAccount, "x@p.iam", deploy.ErrNotFound},
		{"empty account on set", orig, "core-api", OpSetServiceAccount, "  ", deploy.ErrEmptyServiceAccount},
		{"empty account on remove", orig, "core-api", OpRemoveServiceAccount, "", deploy.ErrEmptyServiceAccount},
		{"account not in the list", orig, "core-api", OpRemoveServiceAccount, "zzz@p.iam", deploy.ErrServiceAccountNotInManifest},
		{"unknown op", orig, "core-api", AccountOp("add-sa"), "x@p.iam", ErrUnknownAccountOp},
		{"a stored manifest that is not valid", bad, "core-api", OpSetServiceAccount, "x@p.iam", deploy.ErrManifestInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, repo := newAccountSvc(t, tt.storedM)
			_, err := svc.ChangeServiceAccount(context.Background(), tt.service, deploy.EnvDev, tt.op, tt.sa, false)
			if !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
			if repo.saves != 0 {
				t.Errorf("a refused call saved %d times", repo.saves)
			}
		})
	}
}

func TestChangeServiceAccount_ASaveFailureIsReturnedAndNothingIsStored(t *testing.T) {
	orig := everyFieldManifest(t, "a@p.iam")
	svc, repo := newAccountSvc(t, orig)
	boom := errors.New("disk full")
	repo.saveErr = boom
	_, err := svc.ChangeServiceAccount(context.Background(), orig.Service, orig.Env, OpSetServiceAccount, "b@p.iam", false)
	if !errors.Is(err, boom) {
		t.Fatalf("got %v, want the save error", err)
	}
	if got := storedManifest(t, repo, orig); !reflect.DeepEqual(got, orig) {
		t.Error("a failed save must leave the stored manifest as it was")
	}
}

// The change and the stored manifest do not share a list.
func TestChangeServiceAccount_TheStoredListIsNotTheListOfTheAnswer(t *testing.T) {
	orig := everyFieldManifest(t, "a@p.iam")
	svc, repo := newAccountSvc(t, orig)
	res, err := svc.ChangeServiceAccount(context.Background(), orig.Service, orig.Env, OpSetServiceAccount, "b@p.iam", false)
	if err != nil {
		t.Fatal(err)
	}
	res.Change.After[0] = "changed"
	if got := storedManifest(t, repo, orig).ServiceAccounts; len(got) != 1 || got[0] != "b@p.iam" {
		t.Fatalf("the stored list follows the answer: %v", got)
	}
}

func TestAccountChangeRecord(t *testing.T) {
	ch := deploy.AccountChange{Before: []string{"a@p.iam", "b@p.iam"}, After: []string{"c@p.iam"}}
	rec, err := AccountChangeRecord("WS-1", "core-api", deploy.EnvDev, OpSetServiceAccount, ch, "sess-9")
	if err != nil {
		t.Fatal(err)
	}
	if rec.WorkspaceID != "WS-1" || rec.Service != "core-api" || rec.Env != "dev" || rec.Op != "set-sa" || rec.Actor != "sess-9" {
		t.Errorf("record = %+v", rec)
	}
	if got, want := string(rec.Before), `{"service_accounts":["a@p.iam","b@p.iam"]}`; got != want {
		t.Errorf("before = %s, want %s", got, want)
	}
	if got, want := string(rec.After), `{"service_accounts":["c@p.iam"]}`; got != want {
		t.Errorf("after = %s, want %s", got, want)
	}
	var probe struct {
		ServiceAccounts []string `json:"service_accounts"`
	}
	empty, err := AccountChangeRecord("WS-1", "core-api", deploy.EnvDev, OpRemoveServiceAccount, deploy.AccountChange{Before: []string{"a"}, After: []string{}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(empty.After, &probe); err != nil || probe.ServiceAccounts == nil {
		t.Errorf("an empty new list must encode as [] and not null: %s (err=%v)", empty.After, err)
	}
}
