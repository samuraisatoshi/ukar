package kbhttp

import (
	"context"
	"errors"
	"net/http"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	kbkbapp "github.com/samuraisatoshi/ukar/internal/app/kb"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/sessionqa"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// ---------------------------------------------------------------------------
// Service ports
// ---------------------------------------------------------------------------

// CardSvc is the card use-case surface used by the HTTP layer.
type CardSvc interface {
	Create(ctx context.Context, workspaceID, id, title, description string, priority kanban.Priority, criteria []kanban.Criterion) (kanban.Card, error)
	Move(ctx context.Context, id string, to kanban.CardStatus) error
	MoveForced(ctx context.Context, id string) error
	Assign(ctx context.Context, id, agent string) error
	AssignSprint(ctx context.Context, id, sprintID string) error
	AssignEpic(ctx context.Context, id, epicID string) error
	AddCriterion(ctx context.Context, id, description string) error
	MeetCriterion(ctx context.Context, id string, index int) error
	SetGitState(ctx context.Context, id string, phase kanban.GitPhase, branch string) error
	DependsOn(ctx context.Context, id, dependsOn string) error
	RemoveDependency(ctx context.Context, id, dependsOn string) error
	FieldGet(ctx context.Context, id, key string) (interface{}, error)
	FieldSet(ctx context.Context, id, key, rawValue string) error
	ArrayOp(ctx context.Context, id, array, op, rawValue string, index int) error
	Transpile(ctx context.Context, id, lens string, expandRefs bool) (interface{}, error)
	List(ctx context.Context, f kanban.CardFilter) ([]kanban.Card, error)
	Update(ctx context.Context, id, title, description string, priority kanban.Priority) error
	Delete(ctx context.Context, id string) error
	ScopeDoc(ctx context.Context, id, path string) error
	Close(ctx context.Context, id string) error
	BlockedBy(ctx context.Context, id, blockedByID string) error
	Unblock(ctx context.Context, id, blockedByID string) error
	Brief(ctx context.Context, id string) (kanban.Card, error)
}

// SprintSvc is the sprint lifecycle surface.
type SprintSvc interface {
	Create(ctx context.Context, id, name, goal string, velocityPlanned int) (kanban.Sprint, error)
	Get(ctx context.Context, id string) (kanban.Sprint, error)
	Activate(ctx context.Context, id string) error
	Close(ctx context.Context, id string) error
	Cancel(ctx context.Context, id string) error
	Backlog(ctx context.Context, sprintID string) ([]kanban.Card, error)
	Update(ctx context.Context, id string, name, goal *string, velocityPlanned *int) error
	Swap(ctx context.Context, sprintID, removeCardID, addCardID, reason string) error
	Fork(ctx context.Context, sprintID, cloneID, cloneGoal, emergencyID, emergencyGoal string) (kbapp.ForkResult, error)
	AddInvariant(ctx context.Context, sprintID, invariant string) error
	RemoveInvariant(ctx context.Context, sprintID, invariant string) error
	Replan(ctx context.Context, sprintID string) (kbapp.ReplanResult, error)
	Metrics(ctx context.Context, sprintID string) (kbapp.SprintMetrics, error)
}

// EpicSvc is the epic lifecycle surface.
type EpicSvc interface {
	Create(ctx context.Context, id, title, description string, priority kanban.Priority) (kanban.Epic, error)
	Get(ctx context.Context, id string) (kanban.Epic, error)
	Start(ctx context.Context, id string) error
	Pause(ctx context.Context, id string) error
	Complete(ctx context.Context, id string) error
	Approve(ctx context.Context, id string, byHuman bool) error
	Update(ctx context.Context, id, title, description string, priority kanban.Priority) error
	Delete(ctx context.Context, id string) error
}

// GovSvc is the governance oracle + gate surface.
type GovSvc interface {
	NextStep(ctx context.Context, cardID string) (kanban.Action, error)
	Validate(ctx context.Context, cardID string) (kanban.Action, error)
	Policies(ctx context.Context) ([]kanban.Policy, error)
	ListGates(ctx context.Context, cardID string) ([]kanban.Gate, error)
	RunGate(ctx context.Context, cardID, phase, name string) error
	PassGate(ctx context.Context, cardID, phase, name, evidence string) error
	FailGate(ctx context.Context, cardID, phase, name, evidence string) error
	SkipGate(ctx context.Context, cardID, phase, name, justification string) error
}

// BoardSvc is the read-only board aggregation surface.
type BoardSvc interface {
	View(ctx context.Context, includeDone bool, workspaceID string) (kbapp.BoardView, error)
	WIP(ctx context.Context, workspaceID string) ([]kbapp.WIPColumn, error)
	Statistics(ctx context.Context) (kbapp.Stats, error)
}

// ReassignSvc re-stamps the workspace of a tree of kanban entities.
type ReassignSvc interface {
	Reassign(ctx context.Context, source, target string, epicIDs, sprintIDs, cardIDs []string) (kanban.ReassignResult, error)
}

// CardCostInfo is the accumulated AI cost/usage of a single card (CD-736).
type CardCostInfo struct {
	CostUSD     float64
	TotalTokens int64
	RecordCount int64
}

// CardCostSource yields a card's accumulated cost for card-move surfacing.
type CardCostSource interface {
	CardCost(ctx context.Context, cardID string) (CardCostInfo, bool)
}

// SprintCostInfo is the accumulated AI cost/usage of a sprint (CD-736).
type SprintCostInfo struct {
	CostUSD     float64
	TotalTokens int64
	RecordCount int64
}

// SprintCostSource yields a sprint's accumulated cost for the sprint-close report.
type SprintCostSource interface {
	SprintCost(ctx context.Context, sprintID string) (SprintCostInfo, bool)
}

// KanbanDeps bundles every dependency KanbanHandlers needs.
type KanbanDeps struct {
	Card        CardSvc
	Sprint      SprintSvc
	Epic        EpicSvc
	Gov         GovSvc
	Board       BoardSvc
	Reassign    ReassignSvc
	CardCost    CardCostSource
	SprintCost  SprintCostSource
	Cards       kanban.CardReader
	Sprints     kanban.SprintRepo
	Epics       kanban.EpicRepo
	WorkspaceID string
	// CanonicalWS resolves a possibly-mis-cased workspace identity (a roster
	// alias, a stale UKAR_WORKSPACE_ID env var) to its stored canonical form
	// via case-insensitive lookup (CD-UKAR-WS-ID-NORMALIZATION). nil, or a
	// lookup miss, returns the input unchanged (fail-open, backward-compat).
	CanonicalWS    func(ctx context.Context, raw string) string
	CardFactory    func(workspaceID string) CardSvc
	CardsFactory   func(workspaceID string) kanban.CardReader
	EpicFactory    func(workspaceID string) EpicSvc
	SprintFactory  func(workspaceID string) SprintSvc
	BoardFactory   func(workspaceID string) BoardSvc
	EpicsFactory   func(workspaceID string) kanban.EpicRepo
	SprintsFactory func(workspaceID string) kanban.SprintRepo
	GovFactory     func(workspaceID string) GovSvc
	// EpicGateFactory builds the CD-EPIC-ADVERSARIAL-GATE pre-check for
	// kanban.epic-complete. nil disables the gate (fail-open, back-compat).
	EpicGateFactory func(workspaceID string) *kbapp.EpicAdversarialGateService

	Distiller    *kbkbapp.KBDistillationService     // optional; enriches card-close response with KB draft
	KBAggregator kbkbapp.KBSprintAggregator         // optional; enriches sprint-close with KB summary
	SummaryGen   *kbkbapp.KBCommunitySummaryService // optional; generates narrative summary at sprint close
	// Authorizer gates cross-workspace writes (EP-ORCH-GROUP-OPS, CD-ORCHOPS-A1):
	// an actor (request workspace) may write to a target workspace only when it is
	// the same workspace or authorized over it. nil disables the gate (backward-compat).
	Authorizer WorkspaceAuthorizer
	// EscalationScanFactory builds the CD-KB-ORACLE-AUTOESCALATE candidate
	// scanner for a workspace. nil disables the automatic-surfacing step in
	// kanban.sprint-close (workspace.kb-oracle-escalate keeps working
	// unconditionally either way — this only affects the proactive nudge).
	EscalationScanFactory func(workspaceID string) *kbkbapp.EscalationCandidateService
	// QAAsker surfaces escalation candidates to a human via sessionqa
	// (CD-KB-ORACLE-AUTOESCALATE). nil disables surfacing.
	QAAsker QAAsker
	// SprintOrphanFactory builds the CD-SPRINT-ORPHAN-SENTINEL scan service
	// for kanban.sprint-orphan-scan. nil disables the tool (400 response).
	SprintOrphanFactory func(workspaceID string) *kbapp.SprintOrphanService
	// OnEpicOntology runs fail-open after epic create/update when explicit ontology hints exist.
	OnEpicOntology func(ctx context.Context, workspaceID string, epic kanban.Epic, hints kbapp.EpicOntologyHints)
	// OntologyBrief injects a compact ontology knowledge brief into kanban.next-step.
	OntologyBrief func(ctx context.Context, workspaceID, cardID, cardTitle string) string
}

// QAAsker is the minimal session-qa surface kanban.sprint-close needs to
// surface escalation candidates to a human — never escalates on its own.
type QAAsker interface {
	Ask(ctx context.Context, cmd sessionqa.AskCmd) (sessionqa.QAItem, error)
}

// WorkspaceAuthorizer reports whether requestor may operate on target's workspace.
// Satisfied by app/workspace.WorkspaceAuthService (same-ws | orchestrator→component
// via ParentWorkspaceID | workspace-dep link).
type WorkspaceAuthorizer interface {
	IsAuthorized(ctx context.Context, requestorID, targetID string) (bool, error)
}

// KanbanHandlers dispatches POST /tools/kanban.* requests.
type KanbanHandlers struct {
	d            KanbanDeps
	actorFromReq func(*http.Request) string
}

// WithActorResolver binds server-authenticated actor lookup (API key ID or
// verified live roster session) so gate-skip and formal-drift waivers cannot
// spoof caller identity via headers or request body (ADR-018).
func (h *KanbanHandlers) WithActorResolver(fn func(*http.Request) string) *KanbanHandlers {
	h.actorFromReq = fn
	return h
}

// NewKanbanHandlers constructs KanbanHandlers from its dependencies.
func NewKanbanHandlers(d KanbanDeps) *KanbanHandlers { return &KanbanHandlers{d: d} }

// idReq is the shared request type for single-ID operations.
type idReq struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id,omitempty"`
}

// ---------------------------------------------------------------------------
// Workspace helpers
// ---------------------------------------------------------------------------

func (h *KanbanHandlers) cardsReaderFor(wsID string) kanban.CardReader {
	if h.d.CardsFactory != nil && wsID != "" {
		return h.d.CardsFactory(wsID)
	}
	return h.d.Cards
}

// canonicalizeWS resolves raw to its stored canonical workspace ID casing
// (CD-UKAR-WS-ID-NORMALIZATION). Empty input or a nil/missed CanonicalWS
// resolver returns raw unchanged — never a hard failure, since the gate's
// own authorization/lookup calls already tolerate an unresolved workspace.
func (h *KanbanHandlers) canonicalizeWS(ctx context.Context, raw string) string {
	if raw == "" || h.d.CanonicalWS == nil {
		return raw
	}
	return h.d.CanonicalWS(ctx, raw)
}

func (h *KanbanHandlers) effectiveWS(r *http.Request) string {
	ws := r.Header.Get("X-Ukar-Workspace")
	if ws == "" {
		ws = h.d.WorkspaceID
	}
	return h.canonicalizeWS(r.Context(), ws)
}

func resolveWriteWS(r *http.Request, bodyWS string) (string, bool) {
	if bodyWS != "" {
		return bodyWS, true
	}
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws, true
	}
	return "", false
}

func (h *KanbanHandlers) requireWS(r *http.Request, bodyWS string) (string, bool) {
	ws, ok := resolveWriteWS(r, bodyWS)
	if !ok {
		return "", false
	}
	return h.canonicalizeWS(r.Context(), ws), true
}

func (h *KanbanHandlers) sprintSvcFor(ws string) SprintSvc {
	if h.d.SprintFactory != nil {
		return h.d.SprintFactory(ws)
	}
	return h.d.Sprint
}

func (h *KanbanHandlers) epicSvcFor(ws string) EpicSvc {
	if h.d.EpicFactory != nil {
		return h.d.EpicFactory(ws)
	}
	return h.d.Epic
}

// epicGateSvc returns the CD-EPIC-ADVERSARIAL-GATE service for the request's
// workspace, or nil when the gate isn't wired (fail-open).
func (h *KanbanHandlers) epicGateSvc(r *http.Request) *kbapp.EpicAdversarialGateService {
	if h.d.EpicGateFactory == nil {
		return nil
	}
	return h.d.EpicGateFactory(h.effectiveWS(r))
}

// sprintOrphanSvc returns the CD-SPRINT-ORPHAN-SENTINEL scan service for the
// request's workspace, or nil when it isn't wired.
func (h *KanbanHandlers) sprintOrphanSvc(r *http.Request) *kbapp.SprintOrphanService {
	if h.d.SprintOrphanFactory == nil {
		return nil
	}
	return h.d.SprintOrphanFactory(h.effectiveWS(r))
}

func (h *KanbanHandlers) epicSvc(r *http.Request) EpicSvc {
	if h.d.EpicFactory != nil {
		return h.d.EpicFactory(h.effectiveWS(r))
	}
	return h.d.Epic
}

func (h *KanbanHandlers) sprintSvc(r *http.Request) SprintSvc {
	if h.d.SprintFactory != nil {
		return h.d.SprintFactory(h.effectiveWS(r))
	}
	return h.d.Sprint
}

func (h *KanbanHandlers) boardSvc(r *http.Request) BoardSvc {
	if h.d.BoardFactory != nil {
		return h.d.BoardFactory(h.effectiveWS(r))
	}
	return h.d.Board
}

func (h *KanbanHandlers) govSvc(r *http.Request) GovSvc {
	if h.d.GovFactory != nil {
		return h.d.GovFactory(h.effectiveWS(r))
	}
	return h.d.Gov
}

func (h *KanbanHandlers) epicsRepo(r *http.Request) kanban.EpicRepo {
	if h.d.EpicsFactory != nil {
		return h.d.EpicsFactory(h.effectiveWS(r))
	}
	return h.d.Epics
}

func (h *KanbanHandlers) sprintsRepo(r *http.Request) kanban.SprintRepo {
	if h.d.SprintsFactory != nil {
		return h.d.SprintsFactory(h.effectiveWS(r))
	}
	return h.d.Sprints
}

func (h *KanbanHandlers) cardSvcFor(r *http.Request, reqWS string) CardSvc {
	ws := reqWS
	if ws == "" {
		ws = h.effectiveWS(r)
	} else {
		ws = h.canonicalizeWS(r.Context(), ws)
	}
	if h.d.CardFactory != nil && ws != "" {
		return h.d.CardFactory(ws)
	}
	return h.d.Card
}

func (h *KanbanHandlers) cardsReaderForReq(r *http.Request, reqWS string) kanban.CardReader {
	ws := reqWS
	if ws == "" {
		ws = h.effectiveWS(r)
	} else {
		ws = h.canonicalizeWS(r.Context(), ws)
	}
	return h.cardsReaderFor(ws)
}

// ---------------------------------------------------------------------------
// Route registration
// ---------------------------------------------------------------------------

// Register is an alias for RegisterRoutes kept for backward compatibility with
// test code that calls h.Register(mux).
func (h *KanbanHandlers) Register(mux *http.ServeMux) { h.RegisterRoutes(mux) }

// RegisterRoutes attaches every kanban tool endpoint to mux via sub-registrars.
func (h *KanbanHandlers) RegisterRoutes(mux *http.ServeMux) {
	h.registerBoard(mux)
	h.registerSprint(mux)
	h.registerCardWrite(mux)
	h.registerCardRead(mux)
	h.registerLifecycle(mux)
}

// ---------------------------------------------------------------------------
// Error mapping
// ---------------------------------------------------------------------------

func kanbanErr(err error) int {
	switch {
	case errors.Is(err, kanban.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, kanban.ErrEmptyEvidence),
		errors.Is(err, kanban.ErrEmptyInvariant):
		return http.StatusBadRequest
	case errors.Is(err, kanban.ErrInvalidTransition),
		errors.Is(err, kanban.ErrWipExceeded),
		errors.Is(err, kanban.ErrNotGroomed),
		errors.Is(err, kanban.ErrNoSprint),
		errors.Is(err, kanban.ErrNoAgent),
		errors.Is(err, kanban.ErrGateNotMet),
		errors.Is(err, kanban.ErrEpicInProgress),
		errors.Is(err, kanban.ErrApprovalRequired),
		errors.Is(err, kanban.ErrInvalidPriority),
		errors.Is(err, kanban.ErrEmptyCardID),
		errors.Is(err, kanban.ErrEmptyTitle),
		errors.Is(err, kanban.ErrCriteriaNotMet),
		errors.Is(err, kanban.ErrNoACsMet),
		errors.Is(err, kanban.ErrDependencyOpen),
		errors.Is(err, kanban.ErrDependencyCycle),
		errors.Is(err, kanban.ErrSddTlaPreconditionNotMet),
		errors.Is(err, kanban.ErrEpicAdversarialGateRefuted),
		errors.Is(err, kanban.ErrSprintGoalRequired),
		errors.Is(err, kanban.ErrSprintFrozen),
		errors.Is(err, kanban.ErrNoCardTasks),
		errors.Is(err, kanban.ErrReviewGateStale),
		errors.Is(err, kanban.ErrScopeDocStale),
		errors.Is(err, kanban.ErrCardShape),
		errors.Is(err, kanban.ErrCardInsufficient),
		errors.Is(err, kanban.ErrCardNotInSprint),
		errors.Is(err, kanban.ErrOntologyGateBlocked):
		return http.StatusUnprocessableEntity
	case errors.Is(err, kanban.ErrCollision),
		errors.Is(err, kanban.ErrCardAlreadyExists),
		errors.Is(err, kanban.ErrSprintAlreadyExists):
		return http.StatusConflict
	case errors.Is(err, workspace.ErrUnauthorized),
		errors.Is(err, kanban.ErrSelfWaiveForbidden):
		return http.StatusForbidden
	default:
		return http.StatusInternalServerError
	}
}
