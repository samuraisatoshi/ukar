// Package kbapp implements the kanban application use cases (card, sprint,
// epic, governance, and board services). It orchestrates the domain model and
// ports, enforcing the governance FSM, WIP limits, and lifecycle pre-conditions.
//
// Layering rule (DIP): this package imports only internal/domain/kanban (and
// the stdlib). It MUST NOT import internal/infra or any concrete adapter —
// repositories and the clock are injected at the composition root. The
// skilltelemetry hook (card_service_telemetry.go) is the one narrow
// exception, importing internal/domain/skilltelemetry for its port type only.
package kbapp

import (
	"context"
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// CardPorts bundles the card-related ports CardService depends on. Grouping the
// fine-grained ISP interfaces keeps the constructor signature small while still
// depending only on abstractions.
type CardPorts struct {
	Reader   kanban.CardReader
	Writer   kanban.CardWriter
	Criteria kanban.CardCriteriaWriter
	Links    kanban.CardLinkWriter
	Board    kanban.BoardRepo
	Gates    kanban.GateRepo
	Metadata kanban.CardMetadataWriter
	// Epics and Sprints are optional; when set, AssignEpic/AssignSprint validate
	// that the target entity exists in the card's workspace before persisting.
	Epics   kanban.EpicRepo
	Sprints kanban.SprintRepo
	// Lifecycle is the optional auto sprint-lifecycle hook (CD-728); when set,
	// card transitions activate/close the sprint and update velocity automatically.
	Lifecycle SprintHooks
	// ScopeDocFreshness is the optional scope-doc freshness checker (CD-843).
	// When wired, card-close checks that the vault scope doc is marked implemented.
	ScopeDocFreshness ScopeDocFreshnessPort
	// ReviewFreshness is the optional review-gate freshness checker (CD-887).
	// When wired, doing→review checks domainmap and RAG index timestamps.
	ReviewFreshness ReviewFreshnessPort
	// CardTaskChecker is the optional doing-gate checker (CD-889).
	// When wired, ready→doing requires at least one cardtask to exist.
	CardTaskChecker CardTaskCheckerPort
	// Ontology is the optional top-down ontology emitter (CD-ONTO-05).
	Ontology OntologyEmitter
	OntologyGate     OntologyGatePort
	OntologyWorkflow OntologyWorkflowPort
	VerdictChecker   VerdictChecker
	FormalDrift      FormalDriftChecker
	DecisionGate     DecisionGateChecker
	OnCardDone       func(context.Context, string, kanban.Card)
}

// SprintHooks is the auto sprint-lifecycle side-effect port (CD-728), satisfied by
// *SprintService. card→doing activates a planning sprint; card→done updates
// velocity_actual and auto-closes the sprint when every assigned card is done.
type SprintHooks interface {
	SyncOnCardDoing(ctx context.Context, sprintID string) error
	SyncOnCardDone(ctx context.Context, sprintID string) error
}

// CardService implements card lifecycle use cases with FSM and WIP enforcement.
// telemetryResolver is the optional skilltelemetry hook (CD-SKILLTELEMETRY-
// DOMAIN-HOOK); see card_service_telemetry.go.
type CardService struct {
	ports             CardPorts
	clock             kanban.Clock
	workspace         string
	telemetryResolver CardCriteriaTelemetryResolver
	// policyV2 tells whether the workspace follows card policy v2 (CD-GROOMING-DET-WRITE-GUARD). Nil means v1.
	policyV2 func(context.Context) bool
}

// NewCardService wires a CardService. workspace identifies the board whose WIP
// limits apply.
func NewCardService(ports CardPorts, clock kanban.Clock, workspace string) *CardService {
	return &CardService{ports: ports, clock: clock, workspace: workspace}
}

// CardServiceFactory creates CardService instances scoped to a given workspace.
// Use this in place of a singleton to support multi-workspace operations on the
// same ukar-core instance (CD-621: workspace isolation EP-066).
type CardServiceFactory func(workspaceID string) *CardService

// Move transitions a card, enforcing (1) the governance FSM, (2) the board's
// WIP limit for the target column (every limited column, not just doing),
// (3) doing pre-conditions (groomed + sprint + agent) and the dependency gate
// (every declared dependency must be done) when entering doing, (4) the
// review gate (at least one AC met) when entering review, and (5) the
// done gate (all acceptance criteria met and no blocking quality gate) when
// entering done. Violations return a sentinel error — never silently ignored.
func (s *CardService) Move(ctx context.Context, id string, to kanban.CardStatus) error {
	c, err := s.ports.Reader.GetCard(ctx, id)
	if err != nil {
		return err
	}
	if !kanban.CanMove(c.Status, to) {
		return kanban.ErrInvalidTransition
	}
	// WIP enforcement applies to any limited column (doing, review, ...), not
	// only doing. Backlog is the unbounded intake column and is never checked;
	// columns with no configured limit are treated as unlimited by checkWIP.
	if to != kanban.StatusBacklog {
		if werr := s.checkWIP(ctx, to); werr != nil {
			return werr
		}
	}
	// CD-CARDTASK-DEPS-ENFORCE: a card with an open dependency must not reach
	// ready either — checkDependenciesDone already covers doing (below); this
	// closes the earlier gap where a dependent card could sit in ready ahead
	// of its predecessor finishing.
	if to == kanban.StatusReady {
		// CD-GROOMING-DET-CARD-SUFFICIENCY: under card policy v2 a card leaves grooming only when it says what it is
		// about, where its docs are, and keeps its criteria in the list. A card that enters ready from another status,
		// and a card that is already in ready, doing or done, is not checked.
		if c.Status == kanban.StatusGrooming && s.v2On(ctx) {
			if serr := kanban.CheckCardSufficient(c); serr != nil {
				return serr
			}
		}
		if derr := s.checkDependenciesDone(ctx, c); derr != nil {
			return derr
		}
		if derr := s.checkSprintDependenciesClosed(ctx, c); derr != nil {
			return derr
		}
		s.autoAttachScopeOntology(ctx, &c)
	}
	if to == kanban.StatusDoing {
		if ok, perr := c.ReadyForDoing(); !ok {
			return perr
		}
		if terr := s.checkCardTasksExist(ctx, c); terr != nil {
			return terr
		}
		if derr := s.checkDependenciesDone(ctx, c); derr != nil {
			return derr
		}
		if derr := s.checkSprintDependenciesClosed(ctx, c); derr != nil {
			return derr
		}
		// Record status + start time atomically via SaveCard.
		c.Status = to
		if c.StartedAt.IsZero() {
			c.StartedAt = s.clock.Now()
		}
		if err := s.ports.Writer.SaveCard(ctx, c); err != nil {
			return err
		}
		s.syncSprint(ctx, c.SprintID, kanban.StatusDoing)
		return nil
	}
	if to == kanban.StatusReview {
		if rerr := s.checkReviewNonFreshnessGates(ctx, &c); rerr != nil {
			return rerr
		}
		if rerr := s.checkReviewFreshnessGate(ctx, c); rerr != nil {
			return rerr
		}
		if derr := s.checkDecisionGate(ctx, c); derr != nil {
			return derr
		}
	}
	if to == kanban.StatusDone {
		if derr := s.checkDecisionGate(ctx, c); derr != nil {
			return derr
		}
		if derr := s.checkDoneGate(ctx, c); derr != nil {
			return derr
		}
		if oerr := s.checkOntologyCompletenessGate(ctx, c); oerr != nil {
			return oerr
		}
		// Record status + completion time atomically via SaveCard (CD-729),
		// mirroring the doing path so done_at is persisted for sprint metrics.
		c.Status = to
		if c.DoneAt.IsZero() {
			c.DoneAt = s.clock.Now()
		}
		if err := s.ports.Writer.SaveCard(ctx, c); err != nil {
			return err
		}
		s.clearCardOntologyDrift(ctx, c)
		if s.ports.OnCardDone != nil {
			s.ports.OnCardDone(ctx, s.workspace, c)
		}
		s.syncSprint(ctx, c.SprintID, kanban.StatusDone)
		return nil
	}
	if to == kanban.StatusTested {
		if derr := s.checkFormalDriftGate(ctx, c); derr != nil {
			return derr
		}
	}
	if err := s.ports.Writer.MoveCard(ctx, id, to); err != nil {
		return err
	}
	if to == kanban.StatusTested {
		s.clearCardOntologyDrift(ctx, c)
	}
	if to == kanban.StatusGrooming || to == kanban.StatusReady {
		c.Status = to
		s.emitCardOntology(ctx, c)
	}
	return nil
}

// MoveForced moves a card to review bypassing the freshness gate (CD-887).
// The AC gate (at least one criterion met) and WIP limit are still enforced.
// Use only when force=true + reason are supplied by the caller.
func (s *CardService) MoveForced(ctx context.Context, id string) error {
	c, err := s.ports.Reader.GetCard(ctx, id)
	if err != nil {
		return err
	}
	if !kanban.CanMove(c.Status, kanban.StatusReview) {
		return kanban.ErrInvalidTransition
	}
	if werr := s.checkWIP(ctx, kanban.StatusReview); werr != nil {
		return werr
	}
	if rerr := s.checkReviewNonFreshnessGates(ctx, &c); rerr != nil {
		return rerr
	}
	return s.ports.Writer.MoveCard(ctx, id, kanban.StatusReview)
}

// syncSprint runs the auto sprint-lifecycle side-effect (CD-728) after a card
// transition succeeds. Best-effort and intentionally non-fatal: a derived sprint
// metric / auto-close update must never fail or roll back the card move the user
// requested. No-op when no hook is wired or the card has no sprint.
func (s *CardService) syncSprint(ctx context.Context, sprintID string, to kanban.CardStatus) {
	if s.ports.Lifecycle == nil || sprintID == "" {
		return
	}
	switch to {
	case kanban.StatusDoing:
		_ = s.ports.Lifecycle.SyncOnCardDoing(ctx, sprintID)
	case kanban.StatusDone:
		_ = s.ports.Lifecycle.SyncOnCardDone(ctx, sprintID)
	}
}

// checkReviewGate enforces the review pre-condition: when a card defines
// acceptance criteria, at least one must be met before entering review.
// Cards with no criteria (len == 0) are exempt — they skip this gate.
func (s *CardService) checkReviewGate(c kanban.Card) error {
	if len(c.Criteria) == 0 {
		return nil
	}
	for _, cr := range c.Criteria {
		if cr.Met {
			return nil
		}
	}
	return kanban.ErrNoACsMet
}

// checkDoneGate enforces the done pre-conditions: every acceptance criterion
// must be met (ErrCriteriaNotMet) and no quality gate may still block the card
// (ErrGateNotMet). A gate repository is required to complete a card; when it is
// not wired, no gate can be evaluated and the move is refused as unmet.
func (s *CardService) checkDoneGate(ctx context.Context, c kanban.Card) error {
	if !c.AllCriteriaMet() {
		return kanban.ErrCriteriaNotMet
	}
	// Guard BEFORE checkScopeDocFreshness: on a stale scope doc that helper
	// also calls s.ports.Gates.SaveGate unconditionally (scope_doc_freshness.go),
	// so a nil Gates port would still panic if this check ran after it.
	if s.ports.Gates == nil {
		return kanban.ErrGateNotMet
	}
	if err := s.checkScopeDocFreshness(ctx, c); err != nil {
		return err
	}
	gates, err := s.ports.Gates.ListGates(ctx, c.ID)
	if err != nil {
		return err
	}
	for _, g := range gates {
		if g.Blocks() {
			return kanban.ErrGateNotMet
		}
	}
	return nil
}

// checkDependenciesDone returns ErrDependencyOpen when any card this card
// declares a dependency on has not yet reached done. Dependencies are read from
// the card's DependsOn slice (populated by the reader); each is fetched to
// inspect its current status. A missing dependency surfaces its read error.
func (s *CardService) checkDependenciesDone(ctx context.Context, c kanban.Card) error {
	for _, dep := range c.DependsOn {
		d, err := s.ports.Reader.GetCard(ctx, dep)
		if err != nil {
			// CD-ORCHOPS-A2: a dangling dependency (deleted or reassigned to another
			// workspace) must be self-identifying, not an opaque 404 (fixes CD-2008).
			return fmt.Errorf("dependency %q not found (deleted or reassigned to another workspace): %w", dep, err)
		}
		if d.Status != kanban.StatusDone {
			return kanban.ErrDependencyOpen
		}
	}
	return nil
}

// checkSprintDependenciesClosed returns ErrSprintDependencyOpen when c
// declares no explicit Card.DependsOn and its sprint (Sprints port must be
// wired) has a Sprint.DependsOn target that has not yet reached closed — the
// implicit dependency-by-value-delivery edge for cards that don't declare an
// explicit predecessor (CD-SPRINT-VALUE-BINDING). No-op when c already has an
// explicit dependency (explicit wins), c has no sprint, or the Sprints port
// isn't wired.
func (s *CardService) checkSprintDependenciesClosed(ctx context.Context, c kanban.Card) error {
	if len(c.DependsOn) > 0 || c.SprintID == "" || s.ports.Sprints == nil {
		return nil
	}
	sp, err := s.ports.Sprints.GetSprint(ctx, c.SprintID)
	if err != nil {
		return fmt.Errorf("sprint %q not found for card %q: %w", c.SprintID, c.ID, err)
	}
	for _, dep := range sp.DependsOn {
		d, err := s.ports.Sprints.GetSprint(ctx, dep)
		if err != nil {
			return fmt.Errorf("sprint dependency %q not found (declared by %q): %w", dep, c.SprintID, err)
		}
		if d.Status != kanban.SprintClosed {
			return kanban.ErrSprintDependencyOpen
		}
	}
	return nil
}

// checkWIP returns ErrWipExceeded when admitting one more card into the target
// column would breach its WIP limit. Columns with no configured limit (or no
// column row) are treated as unlimited.
func (s *CardService) checkWIP(ctx context.Context, to kanban.CardStatus) error {
	board, err := s.ports.Board.GetBoard(ctx, s.workspace)
	if err != nil {
		return err
	}
	col, ok := board.ColumnFor(to)
	if !ok || col.Limit.Unlimited() {
		return nil
	}
	count, err := s.ports.Board.CountInColumn(ctx, to)
	if err != nil {
		return err
	}
	if col.Limit.Exceeds(count + 1) {
		return kanban.ErrWipExceeded
	}
	return nil
}

// Assign sets the worker agent on a card.
func (s *CardService) Assign(ctx context.Context, id, agent string) error {
	return s.mutate(ctx, id, func(c *kanban.Card) { c.Agent = agent })
}

// checkSprintFreeze returns ErrSprintFrozen when sprintID names an active
// sprint (active sprints have frozen scope; use kanban.sprint-swap instead),
// or ErrNotFound (wrapped with workspace/sprint context) when sprintID names
// no sprint. A no-op (nil) when the Sprints port isn't wired or sprintID is
// empty — clearing a card's sprint assignment is always allowed.
func (s *CardService) checkSprintFreeze(ctx context.Context, sprintID string) error {
	if s.ports.Sprints == nil || sprintID == "" {
		return nil
	}
	sp, err := s.ports.Sprints.GetSprint(ctx, sprintID)
	if err != nil {
		// CD-ORCHOPS-A2: identify the sprint + workspace so a cross-workspace or
		// missing sprint is diagnosable, not an opaque 404 (fixes CD-2008).
		return fmt.Errorf("sprint %q not found in workspace %q: %w", sprintID, s.workspace, kanban.ErrNotFound)
	}
	if sp.Status == kanban.SprintActive {
		return kanban.ErrSprintFrozen
	}
	return nil
}

// AssignSprint sets the sprint on a card. Returns ErrNotFound when the sprint
// does not exist; returns ErrSprintFrozen when the sprint is active (use
// kanban.sprint-swap to exchange cards in a frozen sprint).
func (s *CardService) AssignSprint(ctx context.Context, id, sprintID string) error {
	if err := s.checkSprintFreeze(ctx, sprintID); err != nil {
		return err
	}
	return s.mutate(ctx, id, func(c *kanban.Card) { c.SprintID = sprintID })
}

// AssignEpic sets the epic on a card. Returns ErrNotFound when the epic does
// not exist in the card's workspace (requires Epics port to be set).
func (s *CardService) AssignEpic(ctx context.Context, id, epicID string) error {
	if s.ports.Epics != nil {
		if _, err := s.ports.Epics.GetEpic(ctx, epicID); err != nil {
			return fmt.Errorf("assign epic: %w", kanban.ErrNotFound)
		}
	}
	return s.mutate(ctx, id, func(c *kanban.Card) { c.EpicID = epicID })
}

// MeetCriterion is defined in card_service_telemetry.go (kept there,
// alongside the skilltelemetry resolution hook, to keep this file under the
// 550-LOC budget).

// SetGitState records the git phase and branch.
func (s *CardService) SetGitState(ctx context.Context, id string, phase kanban.GitPhase, branch string) error {
	return s.ports.Writer.SetGitState(ctx, id, phase, branch)
}

// DependsOn records that id depends on dependsOn, rejecting self-dependencies
// (ErrSelfDependency), cross-workspace references (ErrNotFound when the target
// card is absent from the same workspace), and cycle-forming edges
// (ErrDependencyCycle) before the link is persisted.
func (s *CardService) DependsOn(ctx context.Context, id, dependsOn string) error {
	if id == dependsOn {
		return kanban.ErrSelfDependency
	}
	// Validate that the target card exists in the same workspace.
	if _, err := s.ports.Reader.GetCard(ctx, dependsOn); err != nil {
		if errors.Is(err, kanban.ErrNotFound) {
			return kanban.ErrNotFound
		}
		return err
	}
	if err := s.checkNoCycle(ctx, id, dependsOn); err != nil {
		return err
	}
	return s.ports.Links.AddDependency(ctx, id, dependsOn)
}

// checkNoCycle returns ErrDependencyCycle if making id depend on target would
// introduce a cycle, i.e. target already (transitively) depends on id. It walks
// the dependency closure of target via the card reader; not-yet-created cards
// (ErrNotFound) are treated as leaves so forward references are allowed.
func (s *CardService) checkNoCycle(ctx context.Context, id, target string) error {
	seen := map[string]bool{}
	stack := []string{target}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if cur == id {
			return kanban.ErrDependencyCycle
		}
		if seen[cur] {
			continue
		}
		seen[cur] = true
		c, err := s.ports.Reader.GetCard(ctx, cur)
		if err != nil {
			if errors.Is(err, kanban.ErrNotFound) {
				continue
			}
			return err
		}
		stack = append(stack, c.DependsOn...)
	}
	return nil
}

// RemoveDependency removes a depends-on link (id no longer depends on
// dependsOn). Unlike DependsOn, this never runs checkNoCycle: removing an edge
// from the dependency graph cannot introduce a cycle. Idempotent — removing an
// absent link is a no-op (mirrors RemoveBlock/Unblock).
func (s *CardService) RemoveDependency(ctx context.Context, id, dependsOn string) error {
	return s.ports.Links.RemoveDependency(ctx, id, dependsOn)
}

// Block records that id blocks blocked.
func (s *CardService) Block(ctx context.Context, id, blocked string) error {
	return s.ports.Links.AddBlock(ctx, id, blocked)
}

// Unblock removes a blocks link (id no longer blocks blocked).
func (s *CardService) Unblock(ctx context.Context, id, blocked string) error {
	return s.ports.Links.RemoveBlock(ctx, id, blocked)
}

// List returns cards matching f, scoped to the service's workspace.
func (s *CardService) List(ctx context.Context, f kanban.CardFilter) ([]kanban.Card, error) {
	return s.ports.Reader.ListCards(ctx, f)
}

// Delete hard-deletes the card and its dependent rows.
func (s *CardService) Delete(ctx context.Context, id string) error {
	return s.ports.Writer.DeleteCard(ctx, id)
}

// ScopeDoc sets the scope_doc field on the card.
func (s *CardService) ScopeDoc(ctx context.Context, id, path string) error {
	return s.mutate(ctx, id, func(c *kanban.Card) { c.ScopeDoc = path })
}

// Close moves the card to done, enforcing the done pre-conditions.
func (s *CardService) Close(ctx context.Context, id string) error {
	return s.Move(ctx, id, kanban.StatusDone)
}

// BlockedBy records that id is blocked by blockedByID.
func (s *CardService) BlockedBy(ctx context.Context, id, blockedByID string) error {
	return s.ports.Links.AddBlock(ctx, blockedByID, id)
}

// Brief returns the full card data for id (same as GetCard; format differs at
// the HTTP layer where a compact text rendering is used).
func (s *CardService) Brief(ctx context.Context, id string) (kanban.Card, error) {
	return s.ports.Reader.GetCard(ctx, id)
}

// mutate loads a card, applies fn, and persists it.
func (s *CardService) mutate(ctx context.Context, id string, fn func(*kanban.Card)) error {
	c, err := s.ports.Reader.GetCard(ctx, id)
	if err != nil {
		return err
	}
	fn(&c)
	return s.ports.Writer.SaveCard(ctx, c)
}

// mutateErr loads a card, applies fn (which may return an error), and
// persists the result via SaveCard on success.
func (s *CardService) mutateErr(ctx context.Context, id string, fn func(*kanban.Card) error) error {
	c, err := s.ports.Reader.GetCard(ctx, id)
	if err != nil {
		return err
	}
	before := c
	before.Criteria = append([]kanban.Criterion(nil), c.Criteria...) // fn may change the criteria in place
	if err := fn(&c); err != nil {
		return err
	}
	if err := s.guardWrite(ctx, before, c); err != nil {
		return err
	}
	return s.ports.Writer.SaveCard(ctx, c)
}
