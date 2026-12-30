package kbapp

import (
	"context"
	"fmt"
	"strings"

	cardtaskdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// failedApproachKeywords triggers a KB capture hint when found in a doing card's description.
var failedApproachKeywords = []string{
	"tentativa", "tentativas", "falhou", "failed attempt", "workaround",
	"não funcionou", "tried", "rejected", "alternative approach",
}

// GovernanceService is the application-layer oracle and gate manager. It
// answers "what is the next step for this card?" using the pure domain FSM and
// records/evaluates quality gates per phase.
type GovernanceService struct {
	cards        kanban.CardReader
	gates        kanban.GateRepo
	clock        kanban.Clock
	policies     kanban.PolicyReader
	sprints      kanban.SprintRepo
	cardTasks    cardtaskdomain.CardTaskRepository
	toolGate     *toolIntegrityGate
	vaultCtx     VaultRAGPort
	ontoCtx      OntologyContextPort
	ontoWS       string
	ontoGate     OntologyGatePort
	ontoWorkflow OntologyWorkflowPort
	// policyV2 tells whether the workspace follows card policy v2 (EP-GROOMING-DETERMINISM). Nil means v1.
	policyV2 func(context.Context) bool
}

// NewGovernanceService wires a GovernanceService. sprints and cardTasks are
// optional (nil-safe): when supplied they enable the sprint-active and
// card-tasks pre-doing gates introduced by EP-067.
func NewGovernanceService(cards kanban.CardReader, gates kanban.GateRepo, clock kanban.Clock, policies kanban.PolicyReader, sprints kanban.SprintRepo, cardTasks cardtaskdomain.CardTaskRepository) *GovernanceService {
	return &GovernanceService{cards: cards, gates: gates, clock: clock, policies: policies, sprints: sprints, cardTasks: cardTasks}
}

// WithVaultContext enables vault context briefs for backlog/grooming cards.
// When a card is in backlog or grooming, NextStep appends a non-blocking
// advisory listing the top related vault documents (scope-docs, ADRs, tips).
func (s *GovernanceService) WithVaultContext(port VaultRAGPort) *GovernanceService {
	s.vaultCtx = port
	return s
}

// WithOntologyContext enables ontology context briefs during backlog and grooming.
func (s *GovernanceService) WithOntologyContext(port OntologyContextPort) *GovernanceService {
	s.ontoCtx = port
	return s
}

// WithOntologyGates wires the same ontology completeness and diff conformance gates
// enforced by CardService.Move into NextStep and Validate pre-flight checks (#30).
func (s *GovernanceService) WithOntologyGates(workspaceID string, gate OntologyGatePort, workflow OntologyWorkflowPort) *GovernanceService {
	s.ontoWS = workspaceID
	s.ontoGate = gate
	s.ontoWorkflow = workflow
	return s
}

// WithToolIntegrity enables the tool-integrity gate for feat(mcp)/feat(tool)
// cards. rag may be nil (gate runs name-convention check only).
func (s *GovernanceService) WithToolIntegrity(rag ToolIntegrityPort, workspaceID string) *GovernanceService {
	s.toolGate = &toolIntegrityGate{rag: rag, workspaceID: workspaceID}
	return s
}

// WithCardShapeRule sets the check of the card policy. enabled is called for each groom step and returns true
// only for a workspace on policy v2. With no check, which is the default, every answer is the previous one.
func (s *GovernanceService) WithCardPolicyV2(enabled func(context.Context) bool) *GovernanceService {
	s.policyV2 = enabled
	return s
}

// NextStep returns the recommended governance action for a card, computed from
// its current state via the pure domain FSM. When the card is in grooming,
// pending grooming-phase gates are consulted to determine if the card may
// advance to ready. When the card is in ready, EP-067 gates (sprint-active and
// card-tasks) are evaluated before allowing the doing transition.
func (s *GovernanceService) NextStep(ctx context.Context, cardID string) (kanban.Action, error) {
	action, err := s.nextStep(ctx, cardID)
	if err != nil {
		return action, err
	}
	// Enrich explicitly opted-in actions with task-typed playbook steps and principles
	// without calling policyV2, preserving golden v1/v2 contract tests (CD-SWARM-05).
	// HTTP handleNextStep also enriches live responses for all cards.
	if c, gerr := s.cards.GetCard(ctx, cardID); gerr == nil {
		if c.Metadata != nil && (c.Metadata["work_type"] != "" || c.Metadata["playbook_strict"] == "true") {
			wt := kanban.ClassifyWorkType(c)
			action.WorkType = wt
			action.PlaybookSteps = kanban.PlaybookFor(wt, c.Status)
			action.Principles = kanban.PrinciplesFor(wt, c.Status)
		}
		// Block doing cards when any active CardTask awaits root premise verification (CD-SWARM-06).
		if c.Status == kanban.StatusDoing && s.cardTasks != nil {
			if tasks, terr := s.cardTasks.ListByCard(ctx, cardID); terr == nil {
				for _, t := range tasks {
					if t.Status == cardtaskdomain.StatusDoing && t.PremiseCheckRequired {
						action.Blocked = true
						action.Intent = "verify-premise"
						action.Description = fmt.Sprintf(
							"Task %s reached %d consecutive failures. Test and verify a new root premise with measured evidence before retrying (failed premise: %q).",
							t.ID, t.ConsecutiveFailures, t.FailedPremiseID,
						)
						break
					}
				}
			}
		}
	}
	if s.policyV2 == nil || !action.TeachesCardShape() || !s.policyV2(ctx) {
		return action, nil
	}
	return action.WithCardShapeRule(), nil
}

// nextStep is the answer of the policy v1: the previous one.
func (s *GovernanceService) nextStep(ctx context.Context, cardID string) (kanban.Action, error) {
	c, err := s.cards.GetCard(ctx, cardID)
	if err != nil {
		return kanban.Action{}, err
	}

	// CD-GROOMING-DET-CARD-SUFFICIENCY: under card policy v2 a card in grooming that is not sufficient gets a blocked
	// groom step that names the missing items. The policy is read only for such a card.
	if c.Status == kanban.StatusGrooming && s.policyV2 != nil {
		if orders := kanban.SufficiencyOrders(c); len(orders) > 0 && s.policyV2(ctx) {
			return kanban.Action{Intent: "groom", ToStatus: kanban.StatusGrooming, Blocked: true,
				Description: "Make the card sufficient before readying. " + strings.Join(orders, " ")}, nil
		}
	}

	// Tool integrity gate: runs for feat(mcp)/feat(tool) cards in backlog or grooming.
	if s.toolGate != nil && isFeatToolCard(c.Title) &&
		(c.Status == kanban.StatusBacklog || c.Status == kanban.StatusGrooming) {
		if blocked := s.applyToolIntegrityGate(ctx, c); blocked != nil {
			return *blocked, nil
		}
	}

	if c.Status != kanban.StatusGrooming {
		action := kanban.NextStep(c)
		if c.Status == kanban.StatusReady && !action.Blocked {
			if blocked := s.checkSprintActive(ctx, c); blocked != nil {
				return *blocked, nil
			}
			if blocked := s.checkCardTasks(ctx, c); blocked != nil {
				return *blocked, nil
			}
		}
		if c.Status == kanban.StatusBacklog {
			action.Advisory = appendAdvisory(action.Advisory, vaultContextBrief(ctx, c, s.vaultCtx))
			action.Advisory = appendAdvisory(action.Advisory, ontologyContextBrief(ctx, c, s.ontoCtx))
		}
		if c.Status == kanban.StatusDoing {
			if hint := failedApproachHint(c); hint != "" {
				action.KBHint = hint
			}
			if !action.Blocked && action.ToStatus == kanban.StatusReview {
				if blocked := s.checkOntologyReviewPreflight(ctx, c); blocked != nil {
					return *blocked, nil
				}
			}
		}
		if !action.Blocked && action.ToStatus == kanban.StatusDone {
			if blocked := s.checkOntologyDonePreflight(ctx, c); blocked != nil {
				return *blocked, nil
			}
		}
		return action, nil
	}
	gates, err := s.gates.ListGatesByPhase(ctx, cardID, "grooming")
	if err != nil {
		return kanban.Action{}, err
	}
	action := kanban.NextStepWithGates(c, gates)
	action.Advisory = appendAdvisory(action.Advisory, vaultContextBrief(ctx, c, s.vaultCtx))
	action.Advisory = appendAdvisory(action.Advisory, ontologyContextBrief(ctx, c, s.ontoCtx))
	return action, nil
}

// applyToolIntegrityGate runs the tool integrity gate and, if an overlap is
// found, persists a required grooming gate before returning a blocked Action.
func (s *GovernanceService) applyToolIntegrityGate(ctx context.Context, c kanban.Card) *kanban.Action {
	result := s.toolGate.check(ctx, c)
	action := kanban.NextStep(c)

	if len(result.advisories) > 0 {
		action.Advisory = strings.Join(result.advisories, "; ")
	}

	if result.blockReason == "" {
		return nil // no block, but advisories may have been set
	}

	// Save a required grooming gate so the block persists.
	g, _ := kanban.NewGate(c.ID, "grooming", "tool-overlap", result.blockReason, true, nil)
	_ = s.gates.SaveGate(ctx, g) // best-effort; block is surfaced regardless

	blocked := true
	action.Blocked = blocked
	action.Description = result.blockReason
	return &action
}

// checkSprintActive verifies that the card's assigned sprint is in active
// status. Returns a blocked Action when the sprint exists but is not active.
// Nil-safe: skipped when sprints repo is not wired or card has no sprint.
func (s *GovernanceService) checkSprintActive(ctx context.Context, c kanban.Card) *kanban.Action {
	if s.sprints == nil || c.SprintID == "" {
		return nil
	}
	sprint, err := s.sprints.GetSprint(ctx, c.SprintID)
	if err != nil {
		return nil
	}
	if sprint.Status != kanban.SprintActive {
		return &kanban.Action{
			Intent:      "prepare",
			ToStatus:    kanban.StatusDoing,
			Blocked:     true,
			Description: "Cannot start: " + kanban.ErrSprintNotActive.Error(),
		}
	}
	return nil
}

// checkCardTasks verifies that the card has at least one decomposed task.
// Returns a blocked Action when no tasks exist. Nil-safe: skipped when
// cardTasks repo is not wired.
func (s *GovernanceService) checkCardTasks(ctx context.Context, c kanban.Card) *kanban.Action {
	if s.cardTasks == nil {
		return nil
	}
	tasks, err := s.cardTasks.ListByCard(ctx, c.ID)
	if err != nil || len(tasks) == 0 {
		return &kanban.Action{
			Intent:      "decompose",
			ToStatus:    kanban.StatusDoing,
			Blocked:     true,
			Description: "Decompose first: " + kanban.ErrNoCardTasks.Error() + " — run cardtask_decompose before implementing.",
			Tool:        "cardtask_decompose",
			// workspace_id is explicit here (CD-ORCHOPS-B3) so the suggested remediation
			// is self-contained: cardtask.create/decompose resolve their target workspace
			// from the request body, not from c.WorkspaceID, so a caller whose own
			// X-Ukar-Workspace differs from the card's workspace (e.g. an orchestrator
			// remediating a component's card) must pass it explicitly or the task lands
			// in the wrong workspace and this same gate blocks again.
			Args: map[string]string{"card_id": c.ID, "workspace_id": c.WorkspaceID},
		}

	}
	return nil
}

// RunGate registers a pending gate for a card/phase (idempotent via upsert).
// Checks the card exists first, for the same reason as resolveGate below.
func (s *GovernanceService) RunGate(ctx context.Context, cardID, phase, name string) error {
	if _, err := s.cards.GetCard(ctx, cardID); err != nil {
		return err
	}
	g, err := kanban.NewGate(cardID, phase, name, "", true, nil)

	if err != nil {
		return err
	}
	return s.gates.SaveGate(ctx, g)
}

// PassGate marks a gate passed with evidence and a resolution timestamp.
func (s *GovernanceService) PassGate(ctx context.Context, cardID, phase, name, evidence string) error {
	return s.resolveGate(ctx, cardID, phase, name, kanban.GatePassed, evidence)
}

// FailGate marks a gate failed with evidence; a failed gate blocks phase
// advancement.
func (s *GovernanceService) FailGate(ctx context.Context, cardID, phase, name, evidence string) error {
	return s.resolveGate(ctx, cardID, phase, name, kanban.GateFailed, evidence)
}

// SkipGate waives a gate with a justification recorded as evidence.
func (s *GovernanceService) SkipGate(ctx context.Context, cardID, phase, name, justification string) error {
	return s.resolveGate(ctx, cardID, phase, name, kanban.GateSkipped, justification)
}

// SkipGateWithActor waives a gate while requiring a non-empty actor distinct from the card author (ADR-018).
func (s *GovernanceService) SkipGateWithActor(ctx context.Context, cardID, phase, name, actor, justification string) error {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return kanban.ErrSelfWaiveForbidden
	}
	c, err := s.cards.GetCard(ctx, cardID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(c.Agent) != "" && strings.EqualFold(actor, strings.TrimSpace(c.Agent)) {
		return kanban.ErrSelfWaiveForbidden
	}
	return s.resolveGate(ctx, cardID, phase, name, kanban.GateSkipped, justification)
}

// resolveGate sets a gate's terminal status + evidence + resolution time.
// Evidence must be non-empty — a gate resolution without a rationale provides
// no audit value and is therefore rejected with ErrEmptyEvidence. The card's
// existence is checked explicitly (returning kanban.ErrNotFound, mapped to
// 404) before SaveGate ever runs: kb_gates.card_id has an ON DELETE CASCADE
// foreign key to kb_cards, so resolving a gate for a nonexistent card used to
// surface the raw Postgres FK-violation error, which kanbanErr doesn't
// recognise and falls through to a generic 500 (CD-GATEPASS-500).
func (s *GovernanceService) resolveGate(ctx context.Context, cardID, phase, name string, status kanban.GateStatus, evidence string) error {
	if strings.TrimSpace(evidence) == "" {
		return kanban.ErrEmptyEvidence
	}
	if _, err := s.cards.GetCard(ctx, cardID); err != nil {
		return err
	}
	g, err := kanban.NewGate(cardID, phase, name, "", true, nil)

	if err != nil {
		return err
	}
	g.Status = status
	g.Evidence = evidence
	g.ResolvedAt = s.clock.Now()
	return s.gates.SaveGate(ctx, g)
}

// Validate returns the recommended governance action for a card without
// mutating any state. It is semantically identical to NextStep but signals
// to callers that this is a read-only query.
func (s *GovernanceService) Validate(ctx context.Context, cardID string) (kanban.Action, error) {
	return s.NextStep(ctx, cardID)
}

// Policies delegates to the injected PolicyReader, returning all active
// governance rules loaded from config/governance/*.yaml at startup.
func (s *GovernanceService) Policies(ctx context.Context) ([]kanban.Policy, error) {
	return s.policies.Policies(ctx)
}

// ListGates returns all quality gates registered for the given card.
func (s *GovernanceService) ListGates(ctx context.Context, cardID string) ([]kanban.Gate, error) {
	if cardID == "" {
		return nil, kanban.ErrEmptyCardID
	}
	return s.gates.ListGates(ctx, cardID)
}

// PhaseGatesMet reports whether every gate registered for the card's phase is
// resolved (passed or skipped). A pending or failed gate blocks the phase. A
// phase with no gates is considered met (vacuously true).
func (s *GovernanceService) PhaseGatesMet(ctx context.Context, cardID, phase string) (bool, error) {
	gates, err := s.gates.ListGatesByPhase(ctx, cardID, phase)
	if err != nil {
		return false, err
	}
	for _, g := range gates {
		if g.Blocks() {
			return false, nil
		}
	}
	return true, nil
}

// failedApproachHint returns a KB capture suggestion when the card description
// contains signals of documented failed attempts (CD-963).
func failedApproachHint(c kanban.Card) string {
	lower := strings.ToLower(c.Description + " " + c.Title)
	for _, kw := range failedApproachKeywords {
		if strings.Contains(lower, kw) {
			return "Esta card documenta tentativas/abordagens — considere capturar as decisões de design no KB via workspace_kb-add."
		}
	}
	return ""
}
