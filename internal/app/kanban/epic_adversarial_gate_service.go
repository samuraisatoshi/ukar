package kbapp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	acapp "github.com/samuraisatoshi/ukar/internal/app/agentcontext"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// EpicAdversarialGateService runs AntagonistService against an epic's
// aggregate deliverable before kanban.epic-complete accepts the transition
// (CD-EPIC-ADVERSARIAL-GATE, closing EP-AGENT-PROFILE-HIERARCHY). The
// premise under attack is every Sprint.Invariant declared by the epic's own
// cards; the produced artefact is the epic's full recorded file ledger
// (CD-CARD-ARTIFACT-LEDGER's LedgerService.ListByEpic) — never a diff or a
// summary, the same "real artefact only" contract Challenge already enforces.
type EpicAdversarialGateService struct {
	epics       kanban.EpicRepo
	cards       kanban.CardReader
	sprints     kanban.SprintRepo
	ledger      *acapp.LedgerService
	antagonist  *AntagonistService
	workspaceID string
	ontoGate    OntologyGatePort
}

// WithOntologyGate attaches active ontology rule enrichment to epic evaluations (ADR-018).
func (s *EpicAdversarialGateService) WithOntologyGate(workspaceID string, port OntologyGatePort) *EpicAdversarialGateService {
	s.workspaceID = workspaceID
	s.ontoGate = port
	return s
}

// NewEpicAdversarialGateService wires an EpicAdversarialGateService.
func NewEpicAdversarialGateService(
	epics kanban.EpicRepo,
	cards kanban.CardReader,
	sprints kanban.SprintRepo,
	ledger *acapp.LedgerService,
	antagonist *AntagonistService,
) *EpicAdversarialGateService {
	return &EpicAdversarialGateService{epics: epics, cards: cards, sprints: sprints, ledger: ledger, antagonist: antagonist}
}

// Evaluate challenges the epic's produced artefacts against its declared
// Sprint.Invariants. When the epic has neither invariants nor recorded
// artifacts there is nothing to attack, so it clears without calling the
// antagonist — an empty ResolutionPremise/ProducedResolution would only
// manufacture a spurious incomplete_contract indeterminate, never a real
// signal.
func (s *EpicAdversarialGateService) Evaluate(ctx context.Context, epicID string) (AntagonistVerdict, error) {
	epic, err := s.epics.GetEpic(ctx, epicID)
	if err != nil {
		return AntagonistVerdict{}, fmt.Errorf("epic-adversarial-gate: get epic %q: %w", epicID, err)
	}

	invariants, err := s.collectInvariants(ctx, epicID)
	if err != nil {
		return AntagonistVerdict{}, err
	}

	artifacts, err := s.ledger.ListByEpic(ctx, epicID)
	if err != nil {
		return AntagonistVerdict{}, fmt.Errorf("epic-adversarial-gate: list artifacts %q: %w", epicID, err)
	}

	if len(invariants) == 0 && len(artifacts) == 0 {
		cleared := false
		return AntagonistVerdict{Outcome: AntagonistNotRefuted, Refuted: &cleared, Findings: []string{}, Confidence: 1}, nil
	}

	req := AntagonistRequest{
		ProblemContext:     fmt.Sprintf("Epic %s: %s\n%s", epic.ID, epic.Title, epic.Description),
		ResolutionPremise:  strings.Join(invariants, "\n"),
		ProducedResolution: strings.Join(artifacts, "\n"),
	}
	req = EnrichAntagonistRequest(ctx, s.workspaceID, artifacts, req, s.ontoGate)
	return s.antagonist.Challenge(ctx, req), nil
}

// collectInvariants gathers the deduplicated Sprint.Invariants of every
// sprint referenced by a card in the epic — an epic has no direct sprint
// link of its own, only through its cards. IncludeDone is required: by the
// time epic-complete runs, the epic's cards are virtually all Done, and
// CardFilter excludes done/discarded cards unless told otherwise — omitting
// it here would silently starve the gate of every invariant on any epic
// that actually finished its work.
func (s *EpicAdversarialGateService) collectInvariants(ctx context.Context, epicID string) ([]string, error) {
	cards, err := s.cards.ListCards(ctx, kanban.CardFilter{EpicID: epicID, IncludeDone: true})
	if err != nil {
		return nil, fmt.Errorf("epic-adversarial-gate: list cards %q: %w", epicID, err)
	}

	seenSprint := map[string]bool{}
	seenInvariant := map[string]bool{}
	var out []string
	for _, c := range cards {
		if c.SprintID == "" || seenSprint[c.SprintID] {
			continue
		}
		seenSprint[c.SprintID] = true
		sprint, err := s.sprints.GetSprint(ctx, c.SprintID)
		if err != nil {
			// A sprint referenced by an old (often Done) card may have been
			// deleted since — this is orphan data, not a reason to fail the
			// whole epic-complete (CD-EPIC-GATE-STALE-SPRINT-REF). Any other
			// error (infra/connection) still propagates normally.
			if errors.Is(err, kanban.ErrNotFound) {
				continue
			}
			return nil, fmt.Errorf("epic-adversarial-gate: get sprint %q: %w", c.SprintID, err)
		}
		for _, inv := range sprint.Invariants {
			if inv == "" || seenInvariant[inv] {
				continue
			}
			seenInvariant[inv] = true
			out = append(out, inv)
		}
	}
	return out, nil
}
