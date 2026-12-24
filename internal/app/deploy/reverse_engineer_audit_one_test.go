package depapp_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// CD-DEPLOY-AUDIT-BRIEF-SHAPE: AuditOne reads only the service that is named, by its logical name.
// An unknown name is ErrNotFound and no live read happens. Fakes: reverse_engineer_runtime_name_test.go.
func TestReverseEngineer_AuditOne_ReadsOnlyTheNamedService(t *testing.T) {
	manifests := []deploy.Manifest{{Service: "api"}, {Service: "worker"}, {Service: "mailer"}}
	naming := rnNaming{n: deploy.NewRuntimeNaming("acme-api-", nil)}
	reader := &rnReader{results: map[string]rnResult{
		"acme-api-api":    {cfg: rnRead},
		"acme-api-worker": {cfg: rnRead},
		"acme-api-mailer": {cfg: rnRead},
	}}
	svc, repo, sink := newRN(manifests, reader, naming)

	report, err := svc.AuditOne(context.Background(), "p", "r", "dev", "worker")
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Services) != 1 || report.Services[0].Service != "worker" || report.Services[0].Live.RuntimeName != "acme-api-worker" {
		t.Fatalf("report = %+v", report)
	}
	if want := []string{"acme-api-worker"}; !reflect.DeepEqual(reader.called, want) {
		t.Fatalf("live reads = %v, want only %v", reader.called, want)
	}
	if repo.saves != 0 || repo.deletes != 0 || len(sink.calls) != 0 {
		t.Fatalf("AuditOne is read-only: saves %d, deletes %d, graph writes %v", repo.saves, repo.deletes, sink.calls)
	}

	all, err := svc.Audit(context.Background(), "p", "r", "dev")
	if err != nil || len(all.Services) != 3 {
		t.Fatalf("Audit must still read every service: %d, %v", len(all.Services), err)
	}
}

func TestReverseEngineer_AuditOne_UnknownNameIsNotFoundAndReadsNothing(t *testing.T) {
	reader := &rnReader{results: map[string]rnResult{"api": {cfg: rnRead}}}
	svc, _, _ := newRN([]deploy.Manifest{{Service: "api"}}, reader, nil)

	_, err := svc.AuditOne(context.Background(), "p", "r", "dev", "no-such-service")
	if !errors.Is(err, deploy.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if len(reader.called) != 0 {
		t.Fatalf("an unknown name must read nothing, got %v", reader.called)
	}
	if _, err := svc.AuditOne(context.Background(), "p", "r", "dev", ""); err == nil {
		t.Fatal("an empty service name must be an error")
	}
}
