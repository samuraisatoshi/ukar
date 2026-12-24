package depapp

// secret_runbook_test.go — CD-DEPLOY-PASS-SECRETS-VAULT: os runbooks do cofre
// humano. O que os testes protegem é UM invariante: o valor do secret nunca
// aparece em lugar nenhum do runbook — só o caminho no cofre.

import (
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

func mustSource(t *testing.T, name, path string) deploy.SecretSource {
	t.Helper()
	s, err := deploy.NewSecretSource(name, path, "")
	if err != nil {
		t.Fatalf("NewSecretSource(%q,%q): %v", name, path, err)
	}
	return s
}

func TestSecretSource_RejectsHostilePath(t *testing.T) {
	for _, bad := range []string{
		"acme-api/dev/$(whoami)",
		"acme-api/dev/x;rm -rf /",
		"acme-api/dev/x y",
		"semseparador",
		"acme-api/dev/`id`",
	} {
		if _, err := deploy.NewSecretSource("db-password", bad, ""); err == nil {
			t.Errorf("path %q deveria ser rejeitado", bad)
		}
	}
	if _, err := deploy.NewSecretSource("db password", "acme-api/dev/db-password", ""); err == nil {
		t.Error("nome com espaço deveria ser rejeitado")
	}
	if _, err := deploy.NewSecretSource("db-password", "acme-api/dev/db-password", "vault-hashicorp"); err == nil {
		t.Error("vault não suportado deveria ser rejeitado")
	}
}

func TestSecretPathFor_Convention(t *testing.T) {
	got := deploy.SecretPathFor("acme-api", deploy.Env("prod"), "db-password")
	if got != "acme-api/prod/db-password" {
		t.Errorf("path = %q, want acme-api/prod/db-password", got)
	}
}

func TestSecretsSeedRunbook_PipeNeverInlineValue(t *testing.T) {
	src := mustSource(t, "db-password", "acme-api/prod/db-password")
	rb, err := SecretsSeedRunbook("acme-api", deploy.Env("prod"), "acme-api-prod", []deploy.SecretSource{src})
	if err != nil {
		t.Fatalf("SecretsSeedRunbook: %v", err)
	}
	if rb.ID != "secrets-seed-prod" {
		t.Errorf("id = %q", rb.ID)
	}
	if len(rb.Steps) != 2 {
		t.Fatalf("steps = %d, want 2 (ensure + add)", len(rb.Steps))
	}
	add := rb.Steps[1]
	if !strings.Contains(add.Command, "pass show 'acme-api/prod/db-password' | gcloud secrets versions add") {
		t.Errorf("step de seed sem o pipe do cofre: %q", add.Command)
	}
	if !strings.Contains(add.Command, "--data-file=-") || strings.Contains(add.Command, "--data=") {
		t.Errorf("valor tem de vir por stdin: %q", add.Command)
	}
	for _, s := range rb.Steps {
		if s.Target != "local" || !s.Confirm {
			t.Errorf("step %d deve ser local+confirm: %+v", s.Index, s)
		}
		if s.Interactive && s.TimeoutSec <= 0 {
			t.Errorf("step interativo sem timeout viola o no-hang: %+v", s)
		}
	}
	if !strings.Contains(rb.Steps[0].Command, "|| gcloud secrets create") {
		t.Errorf("container do secret deve ser create-only: %q", rb.Steps[0].Command)
	}
}

func TestSecretsSeedRunbook_RejectsHostileProjectAndEmptySources(t *testing.T) {
	src := mustSource(t, "db-password", "acme-api/prod/db-password")
	if _, err := SecretsSeedRunbook("acme-api", deploy.Env("prod"), "acme-api-prod; rm -rf /", []deploy.SecretSource{src}); err == nil {
		t.Error("project hostil deveria ser rejeitado")
	}
	if _, err := SecretsSeedRunbook("acme-api", deploy.Env("prod"), "acme-api-prod", nil); err == nil {
		t.Error("runbook sem fontes deveria ser erro, não runbook vazio")
	}
}

func TestSecretRotateRunbook_NewVersionThenDisablePrevious(t *testing.T) {
	src := mustSource(t, "sendgrid-key", "acme-api/prod/sendgrid-key")
	rb, err := SecretRotateRunbook("acme-api", deploy.Env("prod"), "acme-api-prod", src)
	if err != nil {
		t.Fatalf("SecretRotateRunbook: %v", err)
	}
	if rb.ID != "secret-rotate-sendgrid-key" {
		t.Errorf("id = %q", rb.ID)
	}
	if !strings.Contains(rb.Steps[0].Command, "pass show 'acme-api/prod/sendgrid-key' |") {
		t.Errorf("rotação deve ler do cofre por pipe: %q", rb.Steps[0].Command)
	}
	if !strings.Contains(rb.Steps[1].Command, "versions disable") {
		t.Errorf("rotação deve desativar a versão anterior: %q", rb.Steps[1].Command)
	}
	for _, s := range rb.Steps {
		if strings.Contains(s.Command, "--data=") {
			t.Errorf("valor inline no comando: %q", s.Command)
		}
	}
}

func TestManifestSecretNames_DedupAndSorted(t *testing.T) {
	m := deploy.Manifest{EnvVars: []deploy.EnvVar{
		{Key: "B", Value: "sendgrid-key:2", Secret: true},
		{Key: "A", Value: "db-password:latest", Secret: true},
		{Key: "C", Value: "db-password:1", Secret: true},
		{Key: "D", Value: "plain", Secret: false},
	}}
	got := deploy.ManifestSecretNames(m)
	if len(got) != 2 || got[0] != "db-password" || got[1] != "sendgrid-key" {
		t.Errorf("nomes = %v", got)
	}
}
