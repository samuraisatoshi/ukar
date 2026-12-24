package gcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// fakeRunner scripts gcloud responses per command prefix.
func fakeRunner(responses map[string]struct {
	out string
	err error
}) func(context.Context, ...string) (string, error) {
	return func(_ context.Context, args ...string) (string, error) {
		joined := strings.Join(args, " ")
		for prefix, r := range responses {
			if strings.HasPrefix(joined, prefix) {
				return r.out, r.err
			}
		}
		return "", fmt.Errorf("unexpected gcloud call: %s", joined)
	}
}

type resp = struct {
	out string
	err error
}

func TestCheckAPIs_Statuses(t *testing.T) {
	g := NewGcloudPreflight(nil)

	// all enabled → ok
	g.run = fakeRunner(map[string]resp{"services list": {out: "run.googleapis.com\npubsub.googleapis.com\n"}})
	if c := g.CheckAPIs(context.Background(), "p", []string{"run.googleapis.com"}); c.Status != deploy.CloudCheckOK {
		t.Fatalf("want ok, got %+v", c)
	}
	// missing → will-create (runbook habilita)
	g.run = fakeRunner(map[string]resp{"services list": {out: "run.googleapis.com\n"}})
	c := g.CheckAPIs(context.Background(), "p", []string{"run.googleapis.com", "secretmanager.googleapis.com"})
	if c.Status != deploy.CloudCheckWillCreate || !strings.Contains(c.Detail, "secretmanager") {
		t.Fatalf("want will-create nominal, got %+v", c)
	}
	// reauth → fail com instrução
	g.run = fakeRunner(map[string]resp{"services list": {out: "ERROR: Reauthentication failed. cannot prompt", err: errors.New("exit 1")}})
	c = g.CheckAPIs(context.Background(), "p", []string{"run.googleapis.com"})
	if c.Status != deploy.CloudCheckFail || !strings.Contains(c.Detail, "gcloud auth login") {
		t.Fatalf("reauth deve ser fail com remediação, got %+v", c)
	}
}

func TestCheckSecrets_SingleListAndMissingIsFailNominal(t *testing.T) {
	g := NewGcloudPreflight(nil)
	calls := 0
	g.run = func(_ context.Context, args ...string) (string, error) {
		calls++
		if !strings.HasPrefix(strings.Join(args, " "), "secrets list") {
			return "", fmt.Errorf("unexpected gcloud call: %s", strings.Join(args, " "))
		}
		// resource names completos devem ser normalizados para o short name
		return "projects/123/secrets/jwt-secret\n", nil
	}
	c := g.CheckSecrets(context.Background(), "p", []string{"jwt-secret", "mongodb-uri"})
	if c.Status != deploy.CloudCheckFail || !strings.Contains(c.Detail, "mongodb-uri") || !strings.Contains(c.Detail, "secrets-seed") {
		t.Fatalf("secret ausente = FAIL nominal apontando o seed humano, got %+v", c)
	}
	if calls != 1 {
		t.Fatalf("CheckSecrets deve fazer UM gcloud list (review Major), fez %d", calls)
	}
	// erro de permissão NÃO é not-found → fail com detail cru
	g.run = fakeRunner(map[string]resp{"secrets list": {out: "ERROR: PERMISSION_DENIED", err: errors.New("exit 1")}})
	c = g.CheckSecrets(context.Background(), "p", []string{"x"})
	if c.Status != deploy.CloudCheckFail || !strings.Contains(c.Detail, "PERMISSION_DENIED") {
		t.Fatalf("permission denied deve propagar, got %+v", c)
	}
	// nome fora do charset nunca vai ao shell — fail nominal antes do exec
	g.run = func(_ context.Context, _ ...string) (string, error) {
		t.Fatal("não deve executar gcloud com nome inválido")
		return "", nil
	}
	c = g.CheckSecrets(context.Background(), "p", []string{"--project=evil"})
	if c.Status != deploy.CloudCheckFail || !strings.Contains(c.Detail, "inválido") {
		t.Fatalf("nome com forma de flag deve falhar antes do shell-out, got %+v", c)
	}
}

func TestCheckParams_SingleListAndMissingIsFailNominal(t *testing.T) {
	g := NewGcloudPreflight(nil)
	calls := 0
	g.run = func(_ context.Context, args ...string) (string, error) {
		calls++
		if !strings.HasPrefix(strings.Join(args, " "), "parametermanager parameters list") {
			return "", fmt.Errorf("unexpected gcloud call: %s", strings.Join(args, " "))
		}
		return "projects/123/locations/global/parameters/llm-model-name\n", nil
	}
	refs := []deploy.ParamRef{
		{Key: "llm_model_name", Reference: "llm-model-name"},
		{Key: "rpm", Reference: "rpm-limit"},
	}
	c := g.CheckParams(context.Background(), "p", refs)
	if c.Status != deploy.CloudCheckFail || !strings.Contains(c.Detail, "rpm-limit") || !strings.Contains(c.Detail, "iac_param-seed") {
		t.Fatalf("param ausente = FAIL nominal apontando o seed humano, got %+v", c)
	}
	if calls != 1 {
		t.Fatalf("CheckParams deve fazer UM gcloud list, fez %d", calls)
	}
	// gcloud --format=value(name) devolve o resource path COMPLETO — reference
	// curta (llm-model-name) deve bater contra o path completo listado.
	g.run = fakeRunner(map[string]resp{"parametermanager parameters list": {
		out: "projects/123/locations/global/parameters/llm-model-name\nprojects/123/locations/global/parameters/rpm-limit\n",
	}})
	if c := g.CheckParams(context.Background(), "p", refs); c.Status != deploy.CloudCheckOK {
		t.Fatalf("want ok quando todos existem (reference curta x path completo listado), got %+v", c)
	}
	// reference no manifest TAMBÉM pode vir como path completo — deve bater
	// contra a mesma listagem de paths completos.
	fullRefs := []deploy.ParamRef{
		{Key: "llm_model_name", Reference: "projects/123/locations/global/parameters/llm-model-name"},
	}
	if c := g.CheckParams(context.Background(), "p", fullRefs); c.Status != deploy.CloudCheckOK {
		t.Fatalf("want ok quando reference completa bate com path completo listado, got %+v", c)
	}
	// nenhum param referenciado → ok, sem gcloud
	g.run = func(_ context.Context, _ ...string) (string, error) {
		t.Fatal("não deve executar gcloud sem params referenciados")
		return "", nil
	}
	if c := g.CheckParams(context.Background(), "p", nil); c.Status != deploy.CloudCheckOK {
		t.Fatalf("want ok sem params, got %+v", c)
	}
	// reference fora do charset nunca vai ao shell — fail nominal antes do exec
	g.run = func(_ context.Context, _ ...string) (string, error) {
		t.Fatal("não deve executar gcloud com reference inválida")
		return "", nil
	}
	c = g.CheckParams(context.Background(), "p", []deploy.ParamRef{{Key: "x", Reference: "--project=evil"}})
	if c.Status != deploy.CloudCheckFail || !strings.Contains(c.Detail, "inválida") {
		t.Fatalf("reference com forma de flag deve falhar antes do shell-out, got %+v", c)
	}
}

func TestCheckServiceAccount_MissingIsWillCreate(t *testing.T) {
	g := NewGcloudPreflight(nil)
	// gcloud real NÃO ecoa o email (review Major): NOT_FOUND sem o id basta.
	g.run = fakeRunner(map[string]resp{"iam service-accounts describe": {out: "ERROR: (gcloud.iam.service-accounts.describe) NOT_FOUND: Unknown service account", err: errors.New("exit 1")}})
	c := g.CheckServiceAccount(context.Background(), "p", "sa@p.iam.gserviceaccount.com")
	if c.Status != deploy.CloudCheckWillCreate {
		t.Fatalf("SA ausente = will-create (runbook cria), got %+v", c)
	}
	// permission denied continua fail
	g.run = fakeRunner(map[string]resp{"iam service-accounts describe": {out: "ERROR: PERMISSION_DENIED", err: errors.New("exit 1")}})
	if c := g.CheckServiceAccount(context.Background(), "p", "sa@p.iam.gserviceaccount.com"); c.Status != deploy.CloudCheckFail {
		t.Fatalf("permission denied em SA = fail, got %+v", c)
	}
}

func TestCheckImage_MissingIsFail(t *testing.T) {
	g := NewGcloudPreflight(nil)
	g.run = fakeRunner(map[string]resp{"artifacts docker images describe": {out: "ERROR: image gcr.io/p/i:1 not found", err: errors.New("exit 1")}})
	c := g.CheckImage(context.Background(), "p", "gcr.io/p/i:1")
	if c.Status != deploy.CloudCheckFail || !strings.Contains(c.Detail, "build/push") {
		t.Fatalf("imagem ausente = FAIL (build é externo), got %+v", c)
	}
	// ref com forma de flag nunca vai ao shell
	g.run = func(_ context.Context, _ ...string) (string, error) {
		t.Fatal("não deve executar gcloud com ref inválida")
		return "", nil
	}
	if c := g.CheckImage(context.Background(), "p", "--format=evil"); c.Status != deploy.CloudCheckFail {
		t.Fatalf("ref inválida deve falhar antes do shell-out, got %+v", c)
	}
}

func TestCheckDrift(t *testing.T) {
	// sem audit → fail explícito
	g := NewGcloudPreflight(nil)
	if c := g.CheckDrift(context.Background(), "p", "svc", deploy.Env("dev")); c.Status != deploy.CloudCheckFail {
		t.Fatalf("audit nil = fail explícito, got %+v", c)
	}
	// drift informativo → ok com detail
	g = NewGcloudPreflight(func(_ context.Context, project, service string, _ deploy.Env) ([]string, error) {
		if project != "p" || service != "svc" {
			return nil, fmt.Errorf("unexpected args %s/%s", project, service)
		}
		return []string{"memory: 512Mi != 1Gi"}, nil
	})
	c := g.CheckDrift(context.Background(), "p", "svc", deploy.Env("dev"))
	if c.Status != deploy.CloudCheckOK || !strings.Contains(c.Detail, "512Mi") {
		t.Fatalf("drift é informativo no preflight, got %+v", c)
	}
}
