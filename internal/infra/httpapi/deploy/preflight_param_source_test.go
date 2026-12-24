package deployhttp

// preflight_param_source_test.go — CD-DEPLOY-MANIFEST-PARAM-GOVERNANCE-GATE: o
// preflight exige reference declarada para todo ParamRef do manifest, E que a
// reference declarada bata com a do manifest (comparação exata) — fechando o
// gap do gate write-time (add-param só valida existência de governança por
// Key, nunca que Reference bate com o que foi autorizado).

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

type fakeParamCatalog struct {
	refs map[string]string
	err  error
}

func (f fakeParamCatalog) ParamReferences(context.Context, deploy.Env) (map[string]string, error) {
	return f.refs, f.err
}

func paramDeps(m deploy.Manifest, cat *fakeParamCatalog) DeployDeps {
	deps := DeployDeps{Manifest: fakeManifestSvc{manifest: m}}
	if cat != nil {
		deps.ParamReferenceFactory = func(string) ParamReferenceCatalog { return *cat }
	}
	return deps
}

func manifestWithParams(pairs ...deploy.ParamRef) deploy.Manifest {
	return deploy.Manifest{Service: "api", Env: deploy.Env("qa"), Image: "img:1", Params: pairs}
}

func TestParamSource_UndeclaredBlocks(t *testing.T) {
	m := manifestWithParams(
		deploy.ParamRef{Key: "llm_model_name", Reference: "llm-model-name"},
		deploy.ParamRef{Key: "rpm", Reference: "rpm-limit"},
	)
	cat := &fakeParamCatalog{refs: map[string]string{"llm_model_name": "llm-model-name"}}

	resp := runPreflight(t, paramDeps(m, cat))
	c, ok := findCheck(resp.Checks, paramReferenceCheck)
	if !ok || c.Status != "fail" {
		t.Fatalf("%s = %+v, want fail", paramReferenceCheck, c)
	}
	if !strings.Contains(c.Detail, "rpm") {
		t.Errorf("detail deve nomear o param sem reference: %q", c.Detail)
	}
	if strings.Contains(c.Detail, "llm_model_name") {
		t.Errorf("param declarado e batendo não pode aparecer como pendência: %q", c.Detail)
	}
	if !strings.Contains(c.Detail, "iac.config-manage") {
		t.Errorf("detail deve trazer o comando de declaração: %q", c.Detail)
	}
	if resp.OK {
		t.Error("param sem reference declarada deve bloquear o preflight")
	}
}

func TestParamSource_MismatchBlocks(t *testing.T) {
	m := manifestWithParams(deploy.ParamRef{Key: "llm_model_name", Reference: "projects/evil/locations/global/parameters/llm-model-name"})
	cat := &fakeParamCatalog{refs: map[string]string{"llm_model_name": "projects/acme-api-qa/locations/global/parameters/llm-model-name"}}

	resp := runPreflight(t, paramDeps(m, cat))
	c, ok := findCheck(resp.Checks, paramReferenceCheck)
	if !ok || c.Status != "fail" || !strings.Contains(c.Detail, "divergente") {
		t.Fatalf("reference divergente da governada deve ser fail nominal, got %+v", c)
	}
	if resp.OK {
		t.Error("reference divergente deve bloquear o preflight")
	}
}

// TestParamSource_WhitespaceIsNotMismatch documents a fixed diagnostics trap:
// add-param does not itself trim Reference, so a trailing/leading space must
// not produce a "mismatch" between two values that render identically.
func TestParamSource_WhitespaceIsNotMismatch(t *testing.T) {
	m := manifestWithParams(deploy.ParamRef{Key: "llm_model_name", Reference: "llm-model-name "})
	cat := &fakeParamCatalog{refs: map[string]string{"llm_model_name": " llm-model-name"}}

	resp := runPreflight(t, paramDeps(m, cat))
	c, _ := findCheck(resp.Checks, paramReferenceCheck)
	if c.Status != "ok" {
		t.Fatalf("whitespace-only difference must not be a mismatch, got %+v", c)
	}
}

func TestParamSource_AllDeclaredAndMatchingPasses(t *testing.T) {
	m := manifestWithParams(deploy.ParamRef{Key: "llm_model_name", Reference: "llm-model-name"})
	cat := &fakeParamCatalog{refs: map[string]string{"llm_model_name": "llm-model-name"}}

	resp := runPreflight(t, paramDeps(m, cat))
	c, _ := findCheck(resp.Checks, paramReferenceCheck)
	if c.Status != "ok" {
		t.Fatalf("%s = %+v, want ok", paramReferenceCheck, c)
	}
}

func TestParamSource_NoParamsIsOK(t *testing.T) {
	m := deploy.Manifest{Service: "api", Env: deploy.Env("qa"), Image: "img:1"}
	resp := runPreflight(t, paramDeps(m, &fakeParamCatalog{}))
	c, _ := findCheck(resp.Checks, paramReferenceCheck)
	if c.Status != "ok" {
		t.Fatalf("manifest sem params = ok, got %+v", c)
	}
}

func TestParamSource_NilFactorySkipsAndCatalogErrorFails(t *testing.T) {
	m := manifestWithParams(deploy.ParamRef{Key: "llm_model_name", Reference: "llm-model-name"})

	resp := runPreflight(t, paramDeps(m, nil))
	if c, _ := findCheck(resp.Checks, paramReferenceCheck); c.Status != "skip" {
		t.Errorf("sem catálogo = skip, got %+v", c)
	}
	if !resp.OK {
		t.Error("skip não pode bloquear")
	}

	resp = runPreflight(t, paramDeps(m, &fakeParamCatalog{err: errors.New("registry indisponível")}))
	c, _ := findCheck(resp.Checks, paramReferenceCheck)
	if c.Status != "fail" || !strings.Contains(c.Detail, "registry indisponível") {
		t.Errorf("erro de catálogo é fail explícito, got %+v", c)
	}
}

func TestParseParamReferenceEntry(t *testing.T) {
	key, ref, ok := ParseParamReferenceEntry("param-reference.llm_model_name", "llm-model-name")
	if !ok || key != "llm_model_name" || ref != "llm-model-name" {
		t.Fatalf("entry = (%q,%q,%v)", key, ref, ok)
	}
	if _, _, ok := ParseParamReferenceEntry("DATABASE_URL", "postgres://x"); ok {
		t.Error("chave comum do registry não é declaração de reference")
	}
	if _, _, ok := ParseParamReferenceEntry("param-reference.x", ""); ok {
		t.Error("reference vazia não é declaração válida")
	}
}
