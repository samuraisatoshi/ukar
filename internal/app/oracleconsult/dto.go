package oracleconsult

import "github.com/samuraisatoshi/ukar/internal/domain/kanban"

// ConsultRequest is the single input to ConsultService.Consult. WorkspaceID
// is optional: when empty, the pipeline skips workspace KB/tip enrichment
// and lifecycle card lookups still work from the intent text alone (a bare
// CD-/EP- id needs no workspace scoping to call kanban next-step).
type ConsultRequest struct {
	Intent      string
	WorkspaceID string
}

// ProximaAcao is the single recommended next action: the MCP tool to call
// and an example parameter set. Both fields are always sourced from real
// data — either a chunk's -parameters/-example section, or the fixed,
// well-known kanban_next-step contract (card_id) — never invented.
type ProximaAcao struct {
	Tool          string            `json:"tool"`
	ExemploParams map[string]string `json:"exemplo_params,omitempty"`
}

// LifecycleMatch records whether the intent matched the kanban lifecycle
// pattern (see isLifecycleIntent) and, when a CD-/EP- id was present and a
// CardNextStepper was wired, the actual governance Action returned for it.
type LifecycleMatch struct {
	Matched bool           `json:"matched"`
	CardID  string         `json:"card_id,omitempty"`
	Action  *kanban.Action `json:"action,omitempty"`
}

// ConsultResponse is the single dense briefing returned by Consult. When
// Covered is false, only Covered/MissRegistrado/Sugestao are populated (the
// wizard is honest about not having a good answer instead of guessing).
type ConsultResponse struct {
	Covered        bool   `json:"covered"`
	MissRegistrado bool   `json:"misses_registrado,omitempty"`
	Sugestao       string `json:"sugestao,omitempty"`

	ProximaAcao  *ProximaAcao `json:"proxima_acao,omitempty"`
	Racional     string       `json:"racional,omitempty"`
	ErrosComuns  []string     `json:"erros_comuns,omitempty"`
	Alternativas []string     `json:"alternativas,omitempty"`
	Fontes       []string     `json:"fontes,omitempty"`

	Lifecycle *LifecycleMatch `json:"lifecycle,omitempty"`
}

