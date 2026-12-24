package icg

// InfraState is the observable state the ICG lifecycle engine reasons over. It
// is assembled from cheap graph reads (entities, edges, gate) plus optional
// drift facts the caller supplies after running icg.test-drift.
type InfraState struct {
	Env    string
	Intent string // provision | onboard | audit | ""

	EntityCount int
	EdgeCount   int
	GateOpen    bool
	GateReason  string

	// DriftAssessed is true when the caller provided drift results (below). Drift
	// requires cloud credentials, so the engine never runs it — the agent runs
	// icg.test-drift and feeds the counts back.
	DriftAssessed     bool
	MissingInGCP      int // declared in ICG but absent in cloud -> pending apply
	UndeclaredInGraph int // present in cloud but not declared -> created out-of-band
}

// InfraAction is the prescribed next step of the declare-first journey. It
// mirrors kanban.Action: a machine-actionable recommendation plus human
// guidance. The agent calls icg.lifecycle-next repeatedly and is driven by the
// real state, not by static text.
type InfraAction struct {
	Step        string            `json:"step"`        // route|declare|dependencies|resolve-status|cross-check|apply|onboard-undeclared|done
	Intent      string            `json:"intent"`      // short verb
	Description string            `json:"description"` // faca + nao esqueca
	Tool        string            `json:"tool,omitempty"`
	Args        map[string]string `json:"args,omitempty"`
	Blocked     bool              `json:"blocked"`
	Blockers    []string          `json:"blockers,omitempty"`
	Checklist   []string          `json:"checklist,omitempty"` // "nao esqueca" items to confirm before advancing
	GuideRef    string            `json:"guide_ref"`           // oracle section id in the icg-lifecycle guide
	Done        bool              `json:"done"`
}

// NextInfraStep returns the recommended next step of the ICG declare-first
// lifecycle given the observable state. Pure function: no I/O. The ladder
// mirrors the icg-lifecycle wizard guide; each action carries the guide section
// id so the human guidance and the engine stay in sync.
func NextInfraStep(s InfraState) InfraAction {
	// Step 0/1-2: empty graph -> route by intent, then declare.
	if s.EntityCount == 0 {
		if s.Intent == "onboard" || s.Intent == "audit" {
			return InfraAction{
				Step: "route", Intent: "discover",
				Description: "Grafo vazio e infra ja existe (onboard/audit): traga a infra real para o grafo antes de qualquer coisa. Nao esqueca: prefira import-from-state (tfstate/CAI) ao discover ao vivo quando houver artefato.",
				Tool:        "icg.import-from-state",
				Args:        map[string]string{"env": s.Env, "source": "terraform", "dry_run": "true"},
				Checklist:   []string{"revisar o diff em dry_run antes de persistir", "depois deste passo, va para cross-check (test-drift)"},
				GuideRef:    "icg-lifecycle-step-0-rota",
			}
		}
		return InfraAction{
			Step: "declare", Intent: "declare",
			Description: "Grafo vazio (greenfield): declare cada recurso no ICG ANTES de cria-lo na nuvem, com ID logico env:type:name. Nao esqueca: registre o entity type se for novo; um entity type_id=project com metadata.project_id ajuda o discover depois.",
			Tool:        "icg.entity-register",
			Args:        map[string]string{"env": s.Env},
			Checklist:   []string{"ID no padrao env:type:name", "metadata (region, project_id) preenchida", "declarar antes de existir na nuvem"},
			GuideRef:    "icg-lifecycle-step-2-declarar",
		}
	}

	// Step 3: entities exist but no edges among multiple entities -> model deps.
	if s.EntityCount >= 2 && s.EdgeCount == 0 {
		return InfraAction{
			Step: "dependencies", Intent: "link-edges",
			Description: "Ha entities sem nenhuma dependencia declarada. Modele as relacoes com icg.edge-link (ex: service uses bucket) para definir a ordem topologica de apply. Nao esqueca: se os recursos forem genuinamente independentes, confirme isso e avance.",
			Tool:        "icg.edge-link",
			Args:        map[string]string{"env": s.Env},
			Checklist:   []string{"arestas refletem dependencias reais", "sem ciclos", "relation types registrados"},
			GuideRef:    "icg-lifecycle-step-3-dependencias",
		}
	}

	// Step 4: gate closed -> resolve before applying (blocking).
	if !s.GateOpen {
		reason := s.GateReason
		if reason == "" {
			reason = "gate fechado"
		}
		return InfraAction{
			Step: "resolve-status", Intent: "resolve", Blocked: true,
			Description: "Gate FECHADO: resolva as violacoes de compliance no grafo ANTES de aplicar. Nunca aplique com gate fechado.",
			Tool:        "icg.compliance-report",
			Args:        map[string]string{"env": s.Env},
			Blockers:    []string{reason},
			Checklist:   []string{"rodar icg.compliance-report", "corrigir entities/politicas", "gate voltar a OPEN"},
			GuideRef:    "icg-lifecycle-step-4-status",
		}
	}

	// Step 7 (pre-apply verification): gate open but drift not yet assessed ->
	// run test-drift to learn what is pending apply / created out-of-band.
	if !s.DriftAssessed {
		return InfraAction{
			Step: "cross-check", Intent: "verify",
			Description: "Gate OPEN e grafo consistente. Rode icg.test-drift para descobrir o que esta declarado-mas-nao-aplicado (missing_in_gcp) e o que existe fora do grafo (undeclared_in_graph), e re-chame icg.lifecycle-next passando os resultados.",
			Tool:        "icg.test-drift",
			Args:        map[string]string{"env": s.Env},
			Checklist:   []string{"re-chamar lifecycle-next com drift_missing_in_gcp e drift_undeclared_in_graph"},
			GuideRef:    "icg-lifecycle-step-7-crosscheck",
		}
	}

	// Step 5: declared entities missing in cloud -> generate + apply.
	if s.MissingInGCP > 0 {
		return InfraAction{
			Step: "apply", Intent: "apply",
			Description: "Ha recursos declarados ainda nao aplicados na nuvem. Gere os artefatos a partir do grafo (icg.codegen-compile / icg.deploy-script-gen, na ordem topologica) e aplique via terraform/gcp-ops. Nao esqueca: o apply e derivado do grafo, nunca escrito por fora; depois re-rode o cross-check.",
			Tool:        "icg.codegen-compile",
			Args:        map[string]string{"env": s.Env},
			Checklist:   []string{"aplicar respeitando a ordem das arestas", "confirmar env e blast radius", "apos aplicar, re-rodar icg.test-drift"},
			GuideRef:    "icg-lifecycle-step-5-aplicar",
		}
	}

	// Step 6/7: resources exist in cloud but not declared -> onboard them.
	if s.UndeclaredInGraph > 0 {
		return InfraAction{
			Step: "onboard-undeclared", Intent: "onboard",
			Description: "Ha recursos na nuvem que NAO estao no grafo (criados por fora — o anti-pattern). Traga-os para o grafo com discovery e reavalie.",
			Tool:        "icg.discover",
			Args:        map[string]string{"env": s.Env, "provider": "gcp", "dry_run": "true"},
			Checklist:   []string{"revisar diff em dry_run", "depois re-rodar icg.test-drift"},
			GuideRef:    "icg-lifecycle-step-7-crosscheck",
		}
	}

	// Terminal: gate open, drift clean -> journey complete, run audit.
	return InfraAction{
		Step: "done", Intent: "audit", Done: true,
		Description: "Jornada completa: gate OPEN e drift zero. Produza a auditoria — inventario (icg.graph-view/entity-list), conformidade (test-drift/gate-check) e trilha (icg.entity-history/edge-history) — e apresente a prontidao para o proximo passo (proximo env ou proximo conjunto).",
		Tool:        "icg.graph-view",
		Args:        map[string]string{"env": s.Env},
		Checklist:   []string{"inventario apresentado", "drift zero confirmado", "proximo passo explicito"},
		GuideRef:    "icg-lifecycle-auditoria",
	}
}
