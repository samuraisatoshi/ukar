package depapp

// param_ingest_test.go — CD-DEPLOY-PARAM-REGISTRY-INGEST: fixtures extraídas
// dos formatos REAIS de parameter-seeds.ts e gcp-parameters.tf do acme-api,
// incluindo os casos que quebraram o parser na primeira execução contra as
// fontes vivas: valor com `}` (JSON inline / URL com {placeholder}), aspas
// simples, template literal interpolado, o comentário de cabeçalho contendo a
// palavra "parameters" e os prompts que só existem no TF.

import (
	"strings"
	"testing"
)

const seedsFixture = "\n" + `
export interface ParamSeed {
  name:  string
  value: string
}

export function buildParamSeeds(project: string): ParamSeed[] {
  const env = envSuffix(project)
  return [
    { name: "mo-d-infra-gcsBucket",           value: bucketName(env, "uploads") },
    { name: "mo-d-infra-gcsBucketDownloads",  value: bucketName(env, "downloads") }, // CD-202 SSOT role=downloads
    { name: "mo-d-infra-backendBaseUrl",      value: backendBaseUrl },
    { name: "mo-d-infra-clientUrl",           value: clientUrl },
    { name: "mo-d-infra-adminApiUrl",         value: adminApiUrl },
    { name: "mo-d-infra-logLevel",            value: "info" },
    { name: "mo-d-curation-coalesceWindow",   value: "10000" },
    { name: "mo-d-infra-pubsubSa",            value: ` + "`pubsub-invoker@${project}.iam.gserviceaccount.com`" + ` },
    { name: "mo-d-cportal-routeToggles",      value: '{"analytics":false}' }, // CD-308
    { name: "mo-d-kb-endpointTemplate",       value: "https://api.example.com/v2/search?category={category}&page_size={limit}&json=1" },
    { name: "mo-d-mvisit-cancellationReasons", value: '["Estabelecimento fechado","Sem acesso ao responsável"]' },
    { name: "mo-d-prompt-menu-extract-content", value: readPrompt("menu-extract.content") },
  ]
}
`

const tfFixture = `
# GCP Parameters — scaffolded; Source: deploy.acme-api.back-end.yaml parameters section
locals {
  parameters = {
    pubsub_service_account = ""
    mo_d_infra_gcsbucket           = var.environment == "prod" ? "acme-api-uploads-prod" : "acme-api-${var.environment}-uploads" # CD-196
    mo_d_infra_gcsbucketdownloads  = var.environment == "prod" ? "acme-api-downloads-prod" : "acme-api-${var.environment}-downloads"
    mo_d_infra_backendbaseurl      = var.backend_base_url
    mo_d_infra_loglevel            = "info"
    mo_d_curation_coalescewindow   = "999"
    mo_d_cportal_routetoggles      = "{\"analytics\":false}" # CD-308
    mo_d_prompt_general_default_system = file("${path.module}/../../prompts/general-default.system.prompt")
  }
}
`

func TestParseParamSeedsTS_RealFormat(t *testing.T) {
	entries := ParseParamSeedsTS(seedsFixture)
	if len(entries) != 12 {
		t.Fatalf("entries = %d, want 12: %+v", len(entries), entries)
	}
	byName := map[string]ParamEntry{}
	for _, e := range entries {
		byName[e.Name] = e
	}
	if e := byName["mo-d-infra-gcsBucket"]; e.Kind != ParamBucket || e.Role != "uploads" {
		t.Errorf("gcsBucket = %+v, want bucket/uploads", e)
	}
	if e := byName["mo-d-infra-gcsBucketDownloads"]; e.Kind != ParamBucket || e.Role != "downloads" {
		t.Errorf("downloads com comentário inline = %+v", e)
	}
	if e := byName["mo-d-infra-backendBaseUrl"]; e.Kind != ParamURL || e.URLKind != "backend" {
		t.Errorf("backendBaseUrl = %+v", e)
	}
	if e := byName["mo-d-infra-logLevel"]; e.Kind != ParamLiteral || e.Literal != "info" {
		t.Errorf("logLevel = %+v", e)
	}
	// aspas simples + JSON com `}` no valor: literal COMPLETO, nunca truncado
	if e := byName["mo-d-cportal-routeToggles"]; e.Kind != ParamLiteral || e.Literal != `{"analytics":false}` {
		t.Errorf("routeToggles (single-quote + JSON) = %+v", e)
	}
	// URL com {category}/{limit}: o `}` não pode encerrar a entrada
	if e := byName["mo-d-kb-endpointTemplate"]; e.Kind != ParamLiteral || !strings.HasSuffix(e.Literal, "&json=1") {
		t.Errorf("endpointTemplate truncado = %+v", e)
	}
	if e := byName["mo-d-mvisit-cancellationReasons"]; e.Kind != ParamLiteral || !strings.Contains(e.Literal, "Estabelecimento fechado") {
		t.Errorf("cancellationReasons = %+v", e)
	}
	// template literal interpolado é derivation rule, não needs-source
	if e := byName["mo-d-infra-pubsubSa"]; e.Kind != ParamTemplate || !strings.Contains(e.Expr, "${project}") {
		t.Errorf("pubsubSa deve ser template = %+v", e)
	}
	if e := byName["mo-d-prompt-menu-extract-content"]; e.Kind != ParamPromptRef || e.Path != "deployment/prompts/menu-extract.content.prompt" {
		t.Errorf("prompt = %+v, want prompt-ref com path", e)
	}
}

func TestParseParamsTF_AnchorAndComments(t *testing.T) {
	tf := ParseParamsTF(tfFixture)
	// a chave do próprio bloco não é um parâmetro
	if _, ok := tf["parameters"]; ok {
		t.Errorf("chave do bloco `parameters` não pode virar parâmetro: %v", tf)
	}
	if got := tf["mo_d_infra_loglevel"]; got != `"info"` {
		t.Errorf("loglevel = %q", got)
	}
	// comentário inline removido, ternário preservado
	if got := tf["mo_d_infra_gcsbucket"]; strings.Contains(got, "#") || !strings.Contains(got, "acme-api-uploads-prod") {
		t.Errorf("gcsbucket = %q", got)
	}
	if got := tf["mo_d_cportal_routetoggles"]; got != `"{\"analytics\":false}"` {
		t.Errorf("routetoggles = %q", got)
	}
}

func TestIngestParams_DiffPromotionAndFindings(t *testing.T) {
	rep := IngestParams(seedsFixture, tfFixture)

	// bucket TS × ternary TF com mesmo role: classe igual, NÃO diverge
	for _, d := range rep.Divergent {
		if strings.Contains(d.Param, "gcsBucket") {
			t.Errorf("bucket classe igual não pode divergir: %+v", d)
		}
	}
	// literal divergente (coalesceWindow 10000 × 999) É finding nominal
	found := false
	for _, d := range rep.Divergent {
		if d.Param == "mo-d-curation-coalesceWindow" && strings.Contains(d.Finding, "999") {
			found = true
		}
	}
	if !found {
		t.Fatalf("divergência literal 10000×999 deve virar finding: %+v", rep.Divergent)
	}
	// literal com escape no TF (routeToggles) casa com o single-quote do TS
	for _, d := range rep.Divergent {
		if d.Param == "mo-d-cportal-routeToggles" {
			t.Errorf("routeToggles não diverge (mesmo JSON): %+v", d)
		}
	}
	// tf-only real (legado sem contraparte) reportado
	if !contains(rep.TFOnly, "pubsub_service_account") {
		t.Errorf("tf-only = %v", rep.TFOnly)
	}
	// prompt que só existe no TF é PROMOVIDO a entry prompt-ref (não fica tf-only)
	if contains(rep.TFOnly, "mo_d_prompt_general_default_system") {
		t.Errorf("prompt do TF deve ser promovido, não tf-only: %v", rep.TFOnly)
	}
	if !contains(rep.Prompts, "mo-d-prompt-general-default-system") {
		t.Errorf("prompts = %v", rep.Prompts)
	}
	var promoted *ParamEntry
	for i := range rep.Entries {
		if rep.Entries[i].Name == "mo-d-prompt-general-default-system" {
			promoted = &rep.Entries[i]
		}
	}
	if promoted == nil || promoted.Origin != OriginTF || promoted.Path != "deployment/prompts/general-default.system.prompt" {
		t.Fatalf("promoted = %+v", promoted)
	}
	// com o scanner correto NADA do fixture fica sem fonte
	if len(rep.NeedsSource) != 0 {
		t.Errorf("needs-source deveria estar vazio: %v", rep.NeedsSource)
	}
	// origem both para os que existem nas duas fontes
	for _, e := range rep.Entries {
		if e.Name == "mo-d-infra-logLevel" && e.Origin != OriginBoth {
			t.Errorf("logLevel origin = %s, want both", e.Origin)
		}
	}
}

func TestMaterializeParam(t *testing.T) {
	bucket := ParamEntry{Name: "x", Kind: ParamBucket, Role: "uploads"}
	if v, _ := MaterializeParam(bucket, "prod", "acme-api-prod"); v != "acme-api-uploads-prod" {
		t.Errorf("bucket prod role-first: %s", v)
	}
	if v, _ := MaterializeParam(bucket, "dev", "acme-api-dev"); v != "acme-api-dev-uploads" {
		t.Errorf("bucket dev env-first: %s", v)
	}
	url := ParamEntry{Kind: ParamURL, URLKind: "backend"}
	if v, _ := MaterializeParam(url, "prod", "acme-api-prod"); v != "https://api.example.com" {
		t.Errorf("url prod: %s", v)
	}
	if v, _ := MaterializeParam(url, "dev", "acme-api-dev"); v != "https://dev.api.example.com" {
		t.Errorf("url dev: %s", v)
	}
	admin := ParamEntry{Kind: ParamURL, URLKind: "admin"}
	if v, _ := MaterializeParam(admin, "qa", "acme-api-qa"); v != "https://qa.api.example.com/api/v1" {
		t.Errorf("admin qa: %s", v)
	}
	tpl := ParamEntry{Kind: ParamTemplate, Expr: "pubsub-invoker@${project}.iam.gserviceaccount.com"}
	if v, needs := MaterializeParam(tpl, "prod", "acme-api-prod"); needs || v != "pubsub-invoker@acme-api-prod.iam.gserviceaccount.com" {
		t.Errorf("template: %s needs=%v", v, needs)
	}
	unresolved := ParamEntry{Kind: ParamTemplate, Expr: "x-${tenant}"}
	if v, needs := MaterializeParam(unresolved, "dev", "acme-api-dev"); !needs || v != "{{x-${tenant}}}" {
		t.Errorf("template não resolvido: %s needs=%v", v, needs)
	}
	prompt := ParamEntry{Name: "mo-d-prompt-menu-extract-content", Kind: ParamPromptRef, Path: "deployment/prompts/menu-extract.content.prompt"}
	if v, _ := MaterializeParam(prompt, "dev", "acme-api-dev"); v != "prompt-ref:deployment/prompts/menu-extract.content.prompt" {
		t.Errorf("prompt ref: %s", v)
	}
	varE := ParamEntry{Kind: ParamVar, Expr: "pubsubInvokerSa"}
	if v, needs := MaterializeParam(varE, "dev", "acme-api-dev"); !needs || v != "{{pubsubInvokerSa}}" {
		t.Errorf("var: %s needs=%v", v, needs)
	}
}

func TestSeedPlan_CreateOnlyWithVersionAndQuoting(t *testing.T) {
	entries := []ParamEntry{
		{Name: "mo-d-cportal-routeToggles", Kind: ParamLiteral, Literal: `{"analytics":false}`},
		{Name: "mo-d-x-inject", Kind: ParamLiteral, Literal: "a'; rm -rf /; echo '"},
		{Name: "mo-d-y-needs", Kind: ParamVar, Expr: "someIdent"},
		{Name: "bad name;rm", Kind: ParamLiteral, Literal: "x"},
	}
	plan := SeedPlan(entries, "prod", "acme-api-prod")
	joined := strings.Join(plan, "\n")

	// greenfield exige o parâmetro E a versão com o payload — o id da versão é
	// o MESMO do executor real (GcpParamSeeder), senão plano e executor divergem
	if !strings.Contains(joined, "parameters create mo-d-cportal-routeToggles") ||
		!strings.Contains(joined, "parameters versions create "+seedVersionID+" --parameter=mo-d-cportal-routeToggles") {
		t.Fatalf("plano sem create+version:\n%s", joined)
	}
	if !strings.Contains(joined, `--payload-data='{"analytics":false}'`) {
		t.Errorf("payload não quotado:\n%s", joined)
	}
	// valor hostil fica INERTE dentro de aspas simples
	if !strings.Contains(joined, `--payload-data='a'\''; rm -rf /; echo '\'''`) {
		t.Errorf("injeção não neutralizada:\n%s", joined)
	}
	if !strings.Contains(joined, "# SKIP mo-d-y-needs — needs-source") {
		t.Errorf("needs-source deve virar SKIP:\n%s", joined)
	}
	if !strings.Contains(joined, "# SKIP bad name;rm — nome de parâmetro fora do charset") {
		t.Errorf("nome fora do charset deve virar SKIP:\n%s", joined)
	}
	if p := SeedPlan(entries, "prod", "acme-api-prod; rm -rf /"); len(p) != 1 || !strings.HasPrefix(p[0], "# ABORT") {
		t.Errorf("project hostil deve abortar o plano: %v", p)
	}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
