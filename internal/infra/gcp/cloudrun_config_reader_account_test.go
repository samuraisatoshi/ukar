package gcp

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// CD-DEPLOY-SA-DRIFT-GATE, task T01: the reader fills ServiceAccount from spec.template.spec.serviceAccountName.

func readAccount(t *testing.T, stdout string) deploy.LiveServiceConfig {
	t.Helper()
	var calls [][]string
	r := newGcpLiveConfigReaderWithRunner(scriptedRunner(t, gcloudResp{stdout: stdout}, gcloudResp{}, &calls))
	cfg, err := r.ReadService(context.Background(), "p", "r", "acme-api-api")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return cfg
}

func TestReadService_ReadsTheServiceAccountOfTheTemplate(t *testing.T) {
	cfg := readAccount(t, `{"spec":{"template":{"spec":{"serviceAccountName":"api-sa@p.iam.gserviceaccount.com","containers":[]}}}}`)
	if cfg.State != deploy.LiveStateRead || cfg.ServiceAccount != "api-sa@p.iam.gserviceaccount.com" {
		t.Errorf("got state=%q account=%q", cfg.State, cfg.ServiceAccount)
	}
}

// A good read with no account means the revision runs as the default account.
func TestReadService_AnEmptyAccountAfterAGoodReadStaysEmpty(t *testing.T) {
	cfg := readAccount(t, serviceJSON)
	if cfg.State != deploy.LiveStateRead || cfg.ServiceAccount != "" {
		t.Errorf("got state=%q account=%q, want state read and an empty account", cfg.State, cfg.ServiceAccount)
	}
}

func TestReadService_TrimsTheServiceAccount(t *testing.T) {
	cfg := readAccount(t, `{"spec":{"template":{"spec":{"serviceAccountName":"  api-sa@p.iam.gserviceaccount.com \n"}}}}`)
	if cfg.ServiceAccount != "api-sa@p.iam.gserviceaccount.com" {
		t.Errorf("account = %q, want it trimmed", cfg.ServiceAccount)
	}
}

func TestReadService_ServiceAccountDoesNotChangeTheOtherFields(t *testing.T) {
	cfg := readAccount(t, `{"spec":{"template":{"metadata":{"annotations":{"run.googleapis.com/vpc-access-connector":"conn"}},`+
		`"spec":{"serviceAccountName":"a@p.iam.gserviceaccount.com","containers":[{"env":[{"name":"FOO"}]}]}}}}`)
	if cfg.VPCConnector != "conn" || len(cfg.EnvKeys) != 1 || cfg.EnvKeys[0] != "FOO" {
		t.Errorf("other fields lost: %+v", cfg)
	}
}
