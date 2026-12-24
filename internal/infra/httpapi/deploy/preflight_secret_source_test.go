package deployhttp

// preflight_secret_source_test.go — CD-DEPLOY-PASS-SECRETS-VAULT: o preflight
// exige fonte declarada para todo secret do manifest, e o catálogo só guarda
// PATH (nunca valor).

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

type fakeSecretCatalog struct {
	sources map[string]string
	err     error
}

func (f fakeSecretCatalog) SecretSources(context.Context, deploy.Env) (map[string]string, error) {
	return f.sources, f.err
}

func secretDeps(m deploy.Manifest, cat *fakeSecretCatalog) DeployDeps {
	deps := DeployDeps{Manifest: fakeManifestSvc{manifest: m}}
	if cat != nil {
		deps.SecretSourceFactory = func(string) SecretSourceCatalog { return *cat }
	}
	return deps
}

func manifestWithSecrets(refs ...string) deploy.Manifest {
	m := deploy.Manifest{Service: "api", Env: deploy.Env("qa"), Image: "img:1"}
	for i, ref := range refs {
		m.EnvVars = append(m.EnvVars, deploy.EnvVar{Key: string(rune('A' + i)), Value: ref, Secret: true})
	}
	return m
}

func TestSecretSource_UndeclaredBlocks(t *testing.T) {
	m := manifestWithSecrets("db-password:latest", "sendgrid-key:2")
	cat := &fakeSecretCatalog{sources: map[string]string{"db-password": "acme-api/qa/db-password"}}

	resp := runPreflight(t, secretDeps(m, cat))
	c, ok := findCheck(resp.Checks, secretSourceCheck)
	if !ok || c.Status != "fail" {
		t.Fatalf("%s = %+v, want fail", secretSourceCheck, c)
	}
	if !strings.Contains(c.Detail, "sendgrid-key") {
		t.Errorf("detail deve nomear o secret sem fonte: %q", c.Detail)
	}
	if strings.Contains(c.Detail, "db-password") {
		t.Errorf("secret declarado não pode aparecer como pendência: %q", c.Detail)
	}
	if !strings.Contains(c.Detail, "iac.config-manage") {
		t.Errorf("detail deve trazer o comando de declaração: %q", c.Detail)
	}
	if resp.OK {
		t.Error("secret sem fonte declarada deve bloquear o preflight")
	}
}

func TestSecretSource_AllDeclaredPasses(t *testing.T) {
	m := manifestWithSecrets("db-password:latest")
	cat := &fakeSecretCatalog{sources: map[string]string{"db-password": "acme-api/qa/db-password"}}

	resp := runPreflight(t, secretDeps(m, cat))
	c, _ := findCheck(resp.Checks, secretSourceCheck)
	if c.Status != "ok" {
		t.Fatalf("%s = %+v, want ok", secretSourceCheck, c)
	}
}

func TestSecretSource_InvalidPathIsFinding(t *testing.T) {
	m := manifestWithSecrets("db-password:latest")
	cat := &fakeSecretCatalog{sources: map[string]string{"db-password": "acme-api/qa/$(id)"}}

	resp := runPreflight(t, secretDeps(m, cat))
	c, _ := findCheck(resp.Checks, secretSourceCheck)
	if c.Status != "fail" || !strings.Contains(c.Detail, "fonte inválida") {
		t.Fatalf("path hostil deve ser finding: %+v", c)
	}
}

func TestSecretSource_NoSecretsIsOK(t *testing.T) {
	m := deploy.Manifest{Service: "api", Env: deploy.Env("qa"), Image: "img:1",
		EnvVars: []deploy.EnvVar{{Key: "PLAIN", Value: "x"}}}
	resp := runPreflight(t, secretDeps(m, &fakeSecretCatalog{}))
	c, _ := findCheck(resp.Checks, secretSourceCheck)
	if c.Status != "ok" {
		t.Fatalf("manifest sem secret = ok, got %+v", c)
	}
}

func TestSecretSource_NilFactorySkipsAndCatalogErrorFails(t *testing.T) {
	m := manifestWithSecrets("db-password:latest")

	resp := runPreflight(t, secretDeps(m, nil))
	if c, _ := findCheck(resp.Checks, secretSourceCheck); c.Status != "skip" {
		t.Errorf("sem catálogo = skip, got %+v", c)
	}
	if !resp.OK {
		t.Error("skip não pode bloquear")
	}

	resp = runPreflight(t, secretDeps(m, &fakeSecretCatalog{err: errors.New("registry indisponível")}))
	c, _ := findCheck(resp.Checks, secretSourceCheck)
	if c.Status != "fail" || !strings.Contains(c.Detail, "registry indisponível") {
		t.Errorf("erro de catálogo é fail explícito, got %+v", c)
	}
}

func TestParseSecretSourceEntry(t *testing.T) {
	name, path, ok := ParseSecretSourceEntry("secret-source.db-password", "pass:acme-api/qa/db-password")
	if !ok || name != "db-password" || path != "acme-api/qa/db-password" {
		t.Fatalf("entry = (%q,%q,%v)", name, path, ok)
	}
	if _, _, ok := ParseSecretSourceEntry("DATABASE_URL", "postgres://x"); ok {
		t.Error("chave comum do registry não é declaração de fonte")
	}
	if _, _, ok := ParseSecretSourceEntry("secret-source.x", "vault:algum/caminho"); ok {
		t.Error("referência de outro cofre não é reconhecida como pass")
	}
}
