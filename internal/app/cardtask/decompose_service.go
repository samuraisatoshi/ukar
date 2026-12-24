// Package cardtask provides application-layer use cases for the CardTask
// bounded context. Pure domain orchestration — no infrastructure imports.
package cardtask

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
)

// CardReader is the minimal Card query port needed by DecomposeService.
type CardReader interface {
	Summary(ctx context.Context, cardID string) (CardSummary, error)
}

// CardSummary is the minimal Card projection used by the decomposer.
type CardSummary struct {
	ID                 string
	Title              string
	Description        string
	AcceptanceCriteria []string
	ScopeDoc           string // the ref of the vault doc of the card: a DeliveryReader reads the deliveries from it
	// Ontology defaults inherited by units when caller hints omit them (CD-ONTO-06).
	RuleRefs      []string
	InvariantRefs []string
	ProblemRef    string
	CapabilityID  string
	// RequireSatisfiesCriteria forces every unit to declare a valid
	// SatisfiesCriteria index (CD-KANBAN-CREATION-GATE). The adapter computes
	// this from sprint/origin state the decomposer itself is agnostic of: true
	// when the card's sprint is locked (active) and the card is emergent
	// (added outside that sprint's original plan) — the one case where a
	// disruptive addition needs its value-binding proven, not merely allowed.
	RequireSatisfiesCriteria bool
}

// DecomposeRequest carries the caller-supplied decomposition hints.
type DecomposeRequest struct {
	CardID string
	// Units lists the DDD modules to cover, one CardTask each.
	// If empty, the decomposer derives units from AcceptanceCriteria.
	Units []UnitHint
}

// UnitHint carries caller-supplied DDD module metadata for one task slot.
type UnitHint struct {
	Type           domain.UnitType
	Name           string
	Preconditions  []string
	Postconditions []string
	AllowedTools   []string
	// SatisfiesCriteria lists indices into the parent Card's acceptance
	// criteria this unit advances. Required (non-empty, valid indices) when
	// the card has any criteria — CD-SPRINT-VALUE-BINDING.
	SatisfiesCriteria []int
	InvariantsRef     []string
	ImplementsRules   []string
	TargetsCapability string
	AddressesProblems []string
}

// DecomposeService produces atomic CardTasks from a parent Card.
// Deterministic and stateless — no LLM, no randomness.
type DecomposeService struct {
	cards       CardReader
	repo        domain.CardTaskRepository
	clock       func() time.Time
	deliveries  DeliveryReader // nil: the tasks come from the criteria, as before (CD-GROOMING-DET-DELIVERY-DECOMPOSE)
	onto        OntologyEmitter
	workspaceID string
}

// NewDecomposeService constructs the service with a real system clock.
func NewDecomposeService(cards CardReader, repo domain.CardTaskRepository) *DecomposeService {
	return &DecomposeService{cards: cards, repo: repo, clock: time.Now}
}

// WithOntology wires an optional ontology emitter bound to workspaceID.
func (s *DecomposeService) WithOntology(workspaceID string, onto OntologyEmitter) *DecomposeService {
	s.workspaceID = workspaceID
	s.onto = onto
	return s
}

// Decompose produces one CardTask per UnitHint (or one per AC when hints are
// absent) and persists them. Returns the created tasks.
func (s *DecomposeService) Decompose(ctx context.Context, req DecomposeRequest) ([]domain.CardTask, error) {
	if req.CardID == "" {
		return nil, fmt.Errorf("cardtask.decompose: card_id required")
	}
	card, err := s.cards.Summary(ctx, req.CardID)
	if err != nil {
		return nil, fmt.Errorf("cardtask.decompose: card summary: %w", err)
	}

	units := req.Units
	var deliveries []string // the text of each delivery, set when the tasks come from the spec doc
	if len(units) == 0 && s.deliveries != nil {
		var derr error
		if deliveries, derr = s.readDeliveries(ctx, card); derr != nil {
			return nil, derr
		}
		units = deliveryUnits(card.ID, len(deliveries))
	}
	if len(units) == 0 {
		units = deriveUnitsFromAC(card)
	}
	if len(units) == 0 {
		return nil, fmt.Errorf("cardtask.decompose: no units — supply Units or add AC to Card %s", req.CardID)
	}
	// Validate SatisfiesCriteria. By default it's checked only when the caller
	// declared it — requiring it unconditionally would break every existing
	// decompose caller today (the MCP tool surface doesn't expose
	// satisfies_criteria yet); confirmed live by
	// TestCardTaskDecompose_CrossWorkspace_CardExists breaking on this exact
	// assumption. card.RequireSatisfiesCriteria flips it to mandatory for the
	// one case that needs stricter proof (CD-KANBAN-CREATION-GATE).
	for _, u := range units {
		if len(u.SatisfiesCriteria) == 0 {
			if card.RequireSatisfiesCriteria {
				return nil, fmt.Errorf("cardtask.decompose: unit %q: %w", u.Name, domain.ErrMissingSatisfiesCriteria)
			}
			continue
		}
		if !hasValidCriterionIndex(u.SatisfiesCriteria, len(card.AcceptanceCriteria)) {
			return nil, fmt.Errorf("cardtask.decompose: unit %q: %w", u.Name, domain.ErrMissingSatisfiesCriteria)
		}
	}

	summary := buildCardSummary(card)
	now := s.clock()

	var tasks []domain.CardTask
	for i, u := range units {
		taskID := fmt.Sprintf("%s-T%02d", req.CardID, i+1)

		ac := []string{}
		if i < len(card.AcceptanceCriteria) {
			ac = []string{card.AcceptanceCriteria[i]}
		}
		// A delivery is its own card summary and its own criterion (CD-GROOMING-DET-DELIVERY-DECOMPOSE).
		unitSummary := summary
		if deliveries != nil {
			unitSummary, ac = deliveries[i], []string{deliveries[i]}
		}

		allowed := u.AllowedTools
		if len(allowed) == 0 {
			allowed = defaultAllowedTools(u.Type)
		}

		invariantsRef := firstNonEmptySlice(u.InvariantsRef, card.InvariantRefs)
		implementsRules := firstNonEmptySlice(u.ImplementsRules, card.RuleRefs)
		targetsCap := strings.TrimSpace(u.TargetsCapability)
		if targetsCap == "" {
			targetsCap = strings.TrimSpace(card.CapabilityID)
		}
		var defaultProbs []string
		if card.ProblemRef != "" {
			defaultProbs = []string{card.ProblemRef}
		}
		addressesProbs := firstNonEmptySlice(u.AddressesProblems, defaultProbs)

		contract, err := domain.NewTaskContract(
			taskID, req.CardID, unitSummary,
			domain.Unit{Type: u.Type, Name: u.Name},
			u.Preconditions, u.Postconditions, invariantsRef,
			ac, nil, allowed,
			u.SatisfiesCriteria,
		)
		if err != nil {
			return nil, fmt.Errorf("cardtask.decompose: contract %s: %w", taskID, err)
		}
		contract = contract.WithOntologyRefs(implementsRules, targetsCap, addressesProbs)

		task, err := domain.NewCardTask(taskID, contract, now)
		if err != nil {
			return nil, fmt.Errorf("cardtask.decompose: new task %s: %w", taskID, err)
		}

		if err := s.repo.Save(ctx, task); err != nil {
			// Idempotent re-run: a task left behind by a previous partial
			// decompose (Save loop is not transactional) surfaces as
			// ErrDuplicate. Keep the existing task (first-write-wins) and
			// continue so the re-run completes the missing units instead of
			// failing forever (CD-CARDTASK-DECOMPOSE-500).
			if errors.Is(err, domain.ErrDuplicate) {
				existing, gerr := s.repo.Get(ctx, taskID)
				if gerr != nil {
					return nil, fmt.Errorf("cardtask.decompose: load existing %s: %w", taskID, gerr)
				}
				tasks = append(tasks, existing)
				continue
			}
			return nil, fmt.Errorf("cardtask.decompose: save %s: %w", taskID, err)
		}
		if s.onto != nil && s.workspaceID != "" {
			s.onto.EmitTaskOntology(ctx, s.workspaceID, task)
		}
		tasks = append(tasks, task)
	}
	return tasks, nil
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func firstNonEmptySlice(primary, fallback []string) []string {
	if len(primary) > 0 {
		return primary
	}
	return fallback
}

// buildCardSummary produces a concise, single-sentence card summary — the only
// Card context the teammate will receive (RF-16 minimal context).
func buildCardSummary(c CardSummary) string {
	if c.Title == "" {
		return c.ID
	}
	if idx := strings.Index(c.Description, "."); idx > 0 && idx < 120 {
		return c.Title + ": " + strings.TrimSpace(c.Description[:idx+1])
	}
	if len(c.Description) > 0 && len(c.Description) <= 120 {
		return c.Title + ": " + c.Description
	}
	return c.Title
}

// deriveUnitsFromAC creates one UnitHint per AC as a last-resort heuristic.
// Callers should supply explicit Units for production decompositions.
func deriveUnitsFromAC(c CardSummary) []UnitHint {
	out := make([]UnitHint, 0, len(c.AcceptanceCriteria))
	for i, ac := range c.AcceptanceCriteria {
		fallback := fmt.Sprintf("%s.Task%02d", c.ID, i+1)
		name := fallback
		if words := strings.Fields(ac); len(words) > 0 {
			derived := sanitizeUnitName(strings.ReplaceAll(words[len(words)-1], "/", "."))
			if derived != "" {
				name = derived
			}
		}
		out = append(out, UnitHint{Type: domain.UnitClass, Name: name, SatisfiesCriteria: []int{i}})
	}
	return out
}

// hasValidCriterionIndex reports whether idxs contains at least one index in
// range [0, n) — the minimum bar for a unit to be traceable to a real
// acceptance criterion of its parent card (CD-SPRINT-VALUE-BINDING).
func hasValidCriterionIndex(idxs []int, n int) bool {
	for _, idx := range idxs {
		if idx >= 0 && idx < n {
			return true
		}
	}
	return false
}

// sanitizeUnitName strips punctuation glued to the edges of a name derived
// from free-form AC text (e.g. a trailing comma or semicolon from "...update
// user profile," or "...before sync;") so auto-derivation never trips the
// unit_name atomicity guard in NewTaskContract on its own output — that
// guard is for caller-supplied unit names, not this internal heuristic
// (CD-CARDTASK-ATOMIC-CONTRACT). Only leading/trailing characters are
// trimmed; "/" and "." inside the name (already normalised from paths) are
// preserved.
func sanitizeUnitName(name string) string {
	return strings.Trim(name, " \t,;+&")
}

// defaultAllowedTools returns the minimum tool subset for a DDD unit type.
func defaultAllowedTools(t domain.UnitType) []string {
	base := []string{
		"mcp__ukar-code__file_read",
		"mcp__ukar-code__file_edit-lines",
		"mcp__ukar-system__system_bash",
	}
	switch t {
	case domain.UnitAggregate:
		return append(base,
			"mcp__ukar-code__lsp_workspace-symbols",
			"mcp__ukar-code__domainmap_card-context",
		)
	case domain.UnitInterface:
		return base
	default: // UnitClass
		return append(base, "mcp__ukar-code__lsp_workspace-symbols")
	}
}
