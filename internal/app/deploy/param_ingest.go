package depapp

// param_ingest.go — CD-DEPLOY-PARAM-REGISTRY-INGEST. Deterministic ingest of
// the acme-api parameter DOUBLE SOURCE (parameter-seeds.ts ×
// gcp-parameters.tf) into one canonical report: parsed entries with their
// derivation CLASS, a TS×TF diff where divergence is a nominal finding (never
// a silent merge), per-env materialized values, and a create-only seed plan
// whose EXECUTION is human-gated (the core never mutates cloud).
// Pure: no I/O, no clock, no randomness — same input, same output.
//
// O scanner do TS vive em param_ingest_ts.go; o do TF em param_ingest_tf.go.

import (
	"fmt"
	"sort"
	"strings"
)

// ParamKind classifies how a parameter's value is produced.
type ParamKind string

const (
	ParamLiteral   ParamKind = "literal"    // fixed string
	ParamBucket    ParamKind = "bucket"     // bucketName(env, role) convention
	ParamURL       ParamKind = "url"        // env-derived URL (backend|client|admin)
	ParamTemplate  ParamKind = "template"   // template interpolado por project/env
	ParamPromptRef ParamKind = "prompt-ref" // content lives in deployment/prompts/*.prompt
	ParamVar       ParamKind = "var"        // terraform var / TS identifier — needs a source
	ParamExpr      ParamKind = "expr"       // unclassified expression — needs a source
)

// ParamOrigin registra em qual fonte o parâmetro foi encontrado.
type ParamOrigin string

const (
	OriginTS   ParamOrigin = "ts"
	OriginTF   ParamOrigin = "tf"
	OriginBoth ParamOrigin = "both"
)

// ParamEntry is one parsed parameter with its derivation class.
type ParamEntry struct {
	Name    string      `json:"name"`
	Kind    ParamKind   `json:"kind"`
	Origin  ParamOrigin `json:"origin,omitempty"`
	Literal string      `json:"literal,omitempty"`
	Role    string      `json:"role,omitempty"`     // kind=bucket
	URLKind string      `json:"url_kind,omitempty"` // backend|client|admin
	Path    string      `json:"path,omitempty"`     // kind=prompt-ref
	Expr    string      `json:"expr,omitempty"`     // kind=var|expr|template (raw)
	TF      string      `json:"tf,omitempty"`       // expressão TF correspondente (triagem)
}

// ParamDivergence is a TS×TF mismatch — a finding for the owning workspace.
type ParamDivergence struct {
	Param   string `json:"param"`
	TS      string `json:"ts"`
	TF      string `json:"tf"`
	Finding string `json:"finding"`
}

// ParamIngestReport is the deterministic outcome of one ingest.
type ParamIngestReport struct {
	Entries     []ParamEntry      `json:"entries"`
	TSOnly      []string          `json:"ts_only,omitempty"`
	TFOnly      []string          `json:"tf_only,omitempty"`
	Divergent   []ParamDivergence `json:"divergent,omitempty"`
	NeedsSource []string          `json:"needs_source,omitempty"` // var/expr — valor não derivável do ingest
	Prompts     []string          `json:"prompts,omitempty"`
}

// ParseParamSeedsTS extracts the ParamSeed entries from parameter-seeds.ts
// and classifies each value expression.
func ParseParamSeedsTS(src string) []ParamEntry {
	pairs := scanTSSeeds(src)
	out := make([]ParamEntry, 0, len(pairs))
	for _, p := range pairs {
		out = append(out, classifyTS(p.Name, p.Expr))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// IngestParams é a fachada do ingest: lê as duas fontes, promove o que só
// existe no TF e reconhecível (prompts) e produz o diff.
func IngestParams(seedsTS, paramsTF string) ParamIngestReport {
	tf := ParseParamsTF(paramsTF)
	entries := ParseParamSeedsTS(seedsTS)
	entries = append(entries, PromoteTFPrompts(tf)...)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	return DiffParams(entries, tf)
}

// canonParamKey normalizes TS (mo-d-infra-gcsBucket) and TF
// (mo_d_infra_gcsbucket) names into one comparable key.
func canonParamKey(name string) string {
	return strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(name))
}

// DiffParams compares the two sources. Equivalence is by derivation CLASS
// (a TS bucketName(env, role) matches a TF prod-ternary naming the same
// role), never by raw string — raw-string equality would flag every
// formatting difference as divergence.
func DiffParams(entries []ParamEntry, tf map[string]string) ParamIngestReport {
	rep := ParamIngestReport{}
	tfByKey := map[string]string{}
	tfNames := map[string]string{}
	for name, expr := range tf {
		k := canonParamKey(name)
		tfByKey[k] = expr
		tfNames[k] = name
	}
	seen := map[string]bool{}
	for _, e := range entries {
		k := canonParamKey(e.Name)
		tfExpr, ok := tfByKey[k]
		if ok {
			seen[k] = true
			e.TF = tfExpr
			if e.Origin == OriginTS {
				e.Origin = OriginBoth
			}
			if d, divergent := diverges(e, tfExpr); divergent {
				rep.Divergent = append(rep.Divergent, ParamDivergence{Param: e.Name, TS: tsRender(e), TF: tfExpr, Finding: d})
			}
		} else if e.Origin != OriginTF {
			rep.TSOnly = append(rep.TSOnly, e.Name)
		}
		switch e.Kind {
		case ParamVar, ParamExpr:
			rep.NeedsSource = append(rep.NeedsSource, e.Name)
		case ParamPromptRef:
			rep.Prompts = append(rep.Prompts, e.Name)
		}
		rep.Entries = append(rep.Entries, e)
	}
	for k, name := range tfNames {
		if !seen[k] {
			rep.TFOnly = append(rep.TFOnly, name)
		}
	}
	sort.Strings(rep.TSOnly)
	sort.Strings(rep.TFOnly)
	sort.Strings(rep.NeedsSource)
	sort.Strings(rep.Prompts)
	sort.Slice(rep.Divergent, func(i, j int) bool { return rep.Divergent[i].Param < rep.Divergent[j].Param })
	return rep
}

func tsRender(e ParamEntry) string {
	switch e.Kind {
	case ParamLiteral:
		return e.Literal
	case ParamBucket:
		return "bucketName(env, " + e.Role + ")"
	case ParamURL:
		return "url:" + e.URLKind
	case ParamTemplate:
		return "template:" + e.Expr
	case ParamPromptRef:
		return "prompt-ref:" + e.Path
	default:
		return e.Expr
	}
}

func diverges(e ParamEntry, tfExpr string) (string, bool) {
	switch e.Kind {
	case ParamLiteral:
		if lit, ok := tfLiteral(tfExpr); ok {
			if lit != e.Literal {
				return fmt.Sprintf("literal divergente: ts=%q tf=%q", e.Literal, lit), true
			}
			return "", false
		}
		if strings.HasPrefix(tfExpr, "jsonencode(") {
			return "", false // classe diferente (jsonencode) — comparação textual não é veredito
		}
		return "", false // tf não-literal p/ literal ts: var-backed no tf, tolerado
	case ParamBucket:
		if strings.Contains(tfExpr, e.Role) && strings.Contains(tfExpr, "acme-api") {
			return "", false
		}
		return fmt.Sprintf("bucket role %q não reconhecido no tf: %s", e.Role, tfExpr), true
	case ParamPromptRef:
		if m := tfFileRe.FindStringSubmatch(tfExpr); m != nil && promptPath(m[1]) != e.Path {
			return fmt.Sprintf("prompt path divergente: ts=%s tf=%s", e.Path, promptPath(m[1])), true
		}
		return "", false
	default:
		return "", false
	}
}

// MaterializeParam produces the concrete value of e for env/project.
// needsSource is true when the value cannot be derived by the ingest
// (var/expr) — the registry stores a {{template}} marker and the preflight
// value-source check keeps it visible until a source is declared.
func MaterializeParam(e ParamEntry, env, project string) (value string, needsSource bool) {
	switch e.Kind {
	case ParamLiteral:
		return e.Literal, false
	case ParamBucket:
		if env == "prod" {
			return "acme-api-" + e.Role + "-prod", false
		}
		return "acme-api-" + env + "-" + e.Role, false
	case ParamURL:
		base := "https://" + envHost(env, "api")
		switch e.URLKind {
		case "backend":
			return base, false
		case "client":
			return "https://" + envHost(env, "app"), false
		case "admin":
			return base + "/api/v1", false
		}
		return "", true
	case ParamTemplate:
		v := strings.NewReplacer("${project}", project, "${env}", env).Replace(e.Expr)
		if tsInterpRe.MatchString(v) {
			return "{{" + e.Expr + "}}", true // interpolação não resolvida pelo ingest
		}
		return v, false
	case ParamPromptRef:
		if e.Path != "" {
			return "prompt-ref:" + e.Path, false
		}
		return "prompt-ref:" + promptPath(promptSlug(e.Name)), false
	default:
		return "{{" + e.Expr + "}}", true
	}
}

func envHost(env, sub string) string {
	if env == "prod" {
		return sub + ".example.com"
	}
	return env + "." + sub + ".example.com"
}

// promptSlug extracts the prompt file slug from mo-d-prompt-<slug>-content|system.
func promptSlug(name string) string {
	s := strings.TrimPrefix(name, "mo-d-prompt-")
	s = strings.TrimSuffix(s, "-content")
	s = strings.TrimSuffix(s, "-system")
	return s
}

// RuleString renders the normative derivation rule stored in the registry
// Description — the ONE place the formula lives after cutover.
func RuleString(e ParamEntry) string {
	switch e.Kind {
	case ParamLiteral:
		return "literal (valor de fábrica mo-d-*)"
	case ParamBucket:
		return fmt.Sprintf("derivation bucket(role=%s): prod→acme-api-%s-prod; else→acme-api-{env}-%s (CD-196/CD-202 SSOT)", e.Role, e.Role, e.Role)
	case ParamURL:
		return fmt.Sprintf("derivation url(%s): prod→domínio raiz; else→{env}. prefixo (example.com)", e.URLKind)
	case ParamTemplate:
		return "derivation template: " + e.Expr + " (${project}/${env} resolvidos no materialize)"
	case ParamPromptRef:
		return "prompt-ref: conteúdo em " + e.Path + " (path+hash; nunca no registry)"
	default:
		return "needs-source: " + e.Expr + " — declarar fonte (ICG/value-source) antes do deploy"
	}
}

// seedVersionID é o id da versão criada no seed. Mesmo valor usado pelo
// executor real (infra/gcp.GcpParamSeeder): plano e executor têm de convergir
// para o MESMO estado, senão o project fica com duas versões concorrentes.
const seedVersionID = "latest"

// SeedPlan renders the deterministic create-only plan for env/project: um
// greenfield precisa do PARÂMETRO e da sua VERSÃO — criar só o parâmetro
// deixa o project sem valor e o startup do serviço aborta. EXECUTION is
// human-gated via ukar-cli — the core never runs these.
//
// O valor vem de arquivo do workspace dono (dado não-confiável): todo valor
// interpolado é shell-quoted e todo identificador passa por charset estrito —
// sem isso um valor com aspas/newline injeta comando no plano renderizado.
func SeedPlan(entries []ParamEntry, env, project string) []string {
	if !nameRe.MatchString(project) {
		return []string{"# ABORT: project fora do charset permitido — plano não renderizado"}
	}
	plan := make([]string, 0, len(entries)*2)
	for _, e := range entries {
		if !nameRe.MatchString(e.Name) {
			plan = append(plan, "# SKIP "+oneLine(e.Name)+" — nome de parâmetro fora do charset permitido")
			continue
		}
		v, needsSource := MaterializeParam(e, env, project)
		if needsSource {
			plan = append(plan, fmt.Sprintf("# SKIP %s — needs-source (%s)", e.Name, oneLine(e.Expr)))
			continue
		}
		plan = append(plan,
			fmt.Sprintf("gcloud parametermanager parameters create %s --location=global --project=%s --parameter-format=UNFORMATTED || true # create-only", e.Name, project),
			fmt.Sprintf("gcloud parametermanager parameters versions create %s --parameter=%s --location=global --project=%s --payload-data=%s || true # create-only: versão existente NUNCA é atualizada", seedVersionID, e.Name, project, shellQuote(v)),
		)
	}
	return plan
}

// oneLine achata o texto para uma linha — um comentário do plano com quebra de
// linha faria o resto do valor virar comando.
func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("\n", " ", "\r", " ", "\t", " ").Replace(s)), " ")
}
